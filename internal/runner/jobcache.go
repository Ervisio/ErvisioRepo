package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gitea.com/gitea/runner/act/common"
	"gitea.com/gitea/runner/act/container"
	actrunner "gitea.com/gitea/runner/act/runner"
	"github.com/moby/moby/client"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ervisio/ErvisioRepo/internal/runner/buildcache"
	"github.com/Ervisio/ErvisioRepo/internal/runner/config"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1"
)

const (
	// cacheUpkeepEvery is how often limits, expiry and free space are
	// checked; cacheReportEvery how often an unchanged report is repeated.
	cacheUpkeepEvery = 2 * time.Minute
	cacheReportEvery = 15 * time.Minute
	// cacheOpTimeout bounds one operation at the end of a job.
	cacheOpTimeout = 15 * time.Minute
	// defaultCachePercent is the share of the disk for all caches until the
	// server says otherwise.
	defaultCachePercent = 25
	// placeAttempts is after how many steps the runner stops looking for the
	// sources a build folder belongs to, checkouts aside.
	placeAttempts = 10
)

// cacheBackend runs operations on a store (see buildcache.Store.Do).
type cacheBackend interface {
	call(ctx context.Context, op string, in, out any) error
}

// hostCache is the build cache of the jobs that run on this machine without
// a container: it belongs to the user of the runner.
type hostCache struct {
	dir   string
	mu    sync.Mutex
	store *buildcache.Store // nil until it could be opened
}

func (h *hostCache) call(ctx context.Context, op string, in, out any) error {
	store, err := h.open()
	if err == nil {
		err = buildcache.Call(ctx, store, op, in, out)
	}
	if err != nil {
		return fmt.Errorf("build cache: %w", err)
	}
	return nil
}

func (h *hostCache) open() (*buildcache.Store, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var err error
	if h.store == nil {
		h.store, err = buildcache.Open(h.dir)
	}
	return h.store, err //nolint:wrapcheck // by the caller
}

// jobCaches is the build cache of the runner.
type jobCaches struct {
	cfg    *config.Config
	log    *slog.Logger
	docker *dockerCache // nil without docker labels
	host   *hostCache   // nil without host labels
	// off is why there is none at all.
	off string

	// fresh clears what a crash left behind, before the first job.
	freshMu     sync.Mutex
	freshDocker bool
	freshHost   bool

	kick chan struct{}
	// changed wakes the heartbeat when there is something new to report.
	changed chan struct{}

	mu       sync.Mutex
	rules    *runnerv1.BuildCacheRules
	report   *runnerv1.BuildCacheReport
	sent     *runnerv1.BuildCacheReport
	sentAt   time.Time
	perStore map[cacheBackend]int64
	problems map[cacheBackend]string
}

func newJobCaches(cfg *config.Config, labels config.Labels, log *slog.Logger) *jobCaches {
	c := &jobCaches{cfg: cfg, log: log.With("component", "build-cache"), kick: make(chan struct{}, 1), changed: make(chan struct{}, 1),
		perStore: map[cacheBackend]int64{}, problems: map[cacheBackend]string{}}
	if !cfg.BuildCache.Enabled {
		c.off = "off"
		c.report = &runnerv1.BuildCacheReport{Problem: c.off}
		return c
	}
	if labels.HasDocker() {
		c.docker = newDockerCache(cfg.Runner.StateFile, c.log)
	}
	if slices.ContainsFunc(labels, func(l config.Label) bool { return l.Scheme == config.SchemeHost }) {
		c.host = &hostCache{dir: filepath.Join(cfg.Runner.CacheDir, "build-cache")}
	}
	return c
}

func (c *jobCaches) backends() []cacheBackend {
	var out []cacheBackend
	if c.docker != nil {
		out = append(out, c.docker)
	}
	if c.host != nil {
		out = append(out, c.host)
	}
	return out
}

// prepare clears what the jobs of an earlier process left in b. It succeeds
// once per process, before any job uses b.
func (c *jobCaches) prepare(ctx context.Context, b cacheBackend) error {
	c.freshMu.Lock()
	defer c.freshMu.Unlock()
	done := &c.freshHost
	docker := c.docker != nil && b == cacheBackend(c.docker)
	if docker {
		done = &c.freshDocker
	}
	if *done {
		return nil
	}
	if docker {
		// First, since the mounts alone keep a full disk from being freed.
		c.docker.clearJobs(ctx, nil)
		var jobs []string
		if err := b.call(ctx, buildcache.OpJobs, nil, &jobs); err != nil {
			return err
		}
		c.docker.clearJobs(ctx, jobs)
	}
	if err := c.apply(ctx, b, true); err != nil {
		return err
	}
	*done = true
	return nil
}

// apply enforces the rules on one store and remembers what it holds.
func (c *jobCaches) apply(ctx context.Context, b cacheBackend, fresh bool) error {
	c.mu.Lock()
	in := buildcache.ApplyIn{Fresh: fresh, Limit: c.cfg.BuildCache.MaxBytes(), LimitPercent: defaultCachePercent, Repos: map[string]buildcache.RepoRules{}}
	for other, n := range c.perStore {
		if other != b {
			in.Elsewhere += n
		}
	}
	if r := c.rules; r != nil {
		if in.Limit == 0 {
			in.Limit = r.GetLimitBytes()
		}
		if p := r.GetLimitPercent(); p > 0 {
			in.LimitPercent = int64(p)
		}
		for _, repo := range r.GetRepositories() {
			rules := buildcache.RepoRules{Limits: limitsOf(repo.GetLimits()), Forget: repo.GetForget(), Drop: map[string]int64{}}
			for _, d := range repo.GetDrop() {
				if id, ok := strings.CutPrefix(d.GetId(), c.prefix(b)); ok {
					rules.Drop[id] = d.GetSavedAt().AsTime().UnixMilli()
				}
			}
			in.Repos[repo.GetRepositoryId()] = rules
		}
	}
	c.mu.Unlock()
	var rep buildcache.Report
	if err := b.call(ctx, buildcache.OpApply, in, &rep); err != nil {
		return err
	}
	c.keep(b, &rep)
	return nil
}

func limitsOf(l *runnerv1.BuildCacheLimits) buildcache.Limits {
	return buildcache.Limits{KeepSeconds: l.GetKeepSeconds(), MaxBytes: l.GetMaxBytes(), Epoch: l.GetEpoch()}
}

// prefix tells the entries of the two stores apart in the ids the server
// knows.
func (c *jobCaches) prefix(b cacheBackend) string {
	if c.docker != nil && b == cacheBackend(c.docker) {
		return "d-"
	}
	return "h-"
}

// keep merges the report of one store into the one for the server.
func (c *jobCaches) keep(b cacheBackend, rep *buildcache.Report) {
	prefix := c.prefix(b)
	c.mu.Lock()
	defer c.mu.Unlock()
	next := &runnerv1.BuildCacheReport{LimitBytes: rep.Limit}
	if c.report != nil {
		for _, e := range c.report.GetEntries() {
			if !strings.HasPrefix(e.GetId(), prefix) {
				next.Entries = append(next.Entries, e)
			}
		}
	}
	for _, e := range rep.Entries {
		p := &runnerv1.BuildCacheEntry{Id: prefix + e.ID, RepositoryId: e.Repository, Kind: e.Kind, Scope: e.Scope, JobKey: e.Job, Bytes: e.Bytes,
			SavedAt: timestamppb.New(e.Saved), UsedAt: timestamppb.New(e.Used), RunId: e.Run.ID, RunNumber: e.Run.Number, Workflow: e.Run.Workflow}
		for _, x := range e.Parts {
			p.Parts = append(p.Parts, &runnerv1.BuildCachePart{Name: x.Name, Bytes: x.Bytes})
		}
		next.Entries = append(next.Entries, p)
	}
	c.perStore[b] = rep.Bytes
	for _, n := range c.perStore {
		next.Bytes += n
	}
	delete(c.problems, b)
	c.publish(next)
}

// publish makes next the report for the server, with the problems of the
// stores. The caller holds mu.
func (c *jobCaches) publish(next *runnerv1.BuildCacheReport) {
	next.Problem = ""
	for _, b := range c.backends() {
		if next.Problem = c.problems[b]; next.Problem != "" {
			break
		}
	}
	if !proto.Equal(c.report, next) {
		select {
		case c.changed <- struct{}{}:
		default:
		}
	}
	c.report = next
}

// setRules takes the rules sent by the server.
func (c *jobCaches) setRules(r *runnerv1.BuildCacheRules) {
	if r == nil || c.off != "" {
		return
	}
	c.mu.Lock()
	changed := !proto.Equal(c.rules, r)
	c.rules = r
	c.mu.Unlock()
	if changed {
		c.wake()
	}
}

func (c *jobCaches) wake() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// declaration tells the server that this runner knows the build cache. An
// ephemeral runner keeps nothing: its machine goes with it.
func (c *jobCaches) declaration(ephemeral bool) *runnerv1.BuildCacheReport {
	if ephemeral && c.off == "" {
		c.off = "ephemeral"
		c.docker, c.host = nil, nil
		c.report = &runnerv1.BuildCacheReport{Problem: c.off}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.report == nil {
		return &runnerv1.BuildCacheReport{Problem: "starting"}
	}
	return c.report
}

// pending returns the report to send, nil when the server has it already.
func (c *jobCaches) pending() *runnerv1.BuildCacheReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.report == nil || (proto.Equal(c.report, c.sent) && time.Since(c.sentAt) < cacheReportEvery) {
		return nil
	}
	return c.report
}

// accepted records that the server got rep.
func (c *jobCaches) accepted(rep *runnerv1.BuildCacheReport) {
	if rep == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent, c.sentAt = rep, time.Now()
}

// run keeps the stores within their limits until ctx ends.
func (c *jobCaches) run(ctx context.Context) {
	if c.off != "" {
		c.purge(ctx)
		return
	}
	t := time.NewTicker(cacheUpkeepEvery)
	defer t.Stop()
	last := ""
	for {
		for _, b := range c.backends() {
			octx, cancel := context.WithTimeout(ctx, cacheOpTimeout)
			err := c.prepare(octx, b)
			if err == nil {
				err = c.apply(octx, b, false)
			}
			cancel()
			if err != nil && ctx.Err() == nil {
				if err.Error() != last {
					last = err.Error()
					c.log.Warn("build cache not usable", "err", err)
				}
				c.trouble(b, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.kick:
		}
	}
}

// purge deletes what was kept before the build cache was switched off here.
func (c *jobCaches) purge(ctx context.Context) {
	dir := filepath.Join(c.cfg.Runner.CacheDir, "build-cache")
	if _, err := os.Stat(dir); err == nil {
		c.log.Info("the build cache is off: deleting it", "path", dir)
		if err := os.RemoveAll(dir); err != nil {
			c.log.Warn("build cache not deleted", "path", dir, "err", err)
		}
	}
	id := filepath.Join(filepath.Dir(c.cfg.Runner.StateFile), cacheIDFile)
	if _, err := os.Stat(id); err != nil {
		return
	}
	if err := newDockerCache(c.cfg.Runner.StateFile, c.log).remove(ctx); err != nil {
		c.log.Warn("build cache volume not deleted", "err", err)
		return
	}
	_ = os.Remove(id)
}

// problemOf is err for people who may not know this machine.
func problemOf(err error) string {
	if diskFull(err) {
		return "the disk of the runner is full"
	}
	return err.Error()
}

// trouble reports that a store does not work.
func (c *jobCaches) trouble(b cacheBackend, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.problems[b] = problemOf(err)
	next := &runnerv1.BuildCacheReport{}
	if c.report != nil {
		next = proto.CloneOf(c.report)
	}
	c.publish(next)
}

func (c *jobCaches) close() {
	if c.docker != nil {
		c.docker.close()
	}
}

// ---- one job ----

// jobCache is the build cache of a running job. The hooks of act call it;
// none of its failures fails the job.
type jobCache struct {
	c      *jobCaches
	b      cacheBackend
	docker bool
	job    context.Context //nolint:containedctx // cancelled with the job
	task   string
	policy buildcache.Policy
	// scripts are the ones of the steps.
	scripts []string
	say     logf
	tell    func(*runnerv1.BuildCacheUse)

	use     *runnerv1.BuildCacheUse
	env     *actrunner.JobEnvironment
	begun   *buildcache.Begun
	paths   map[string]string // tool → folder in the container
	vols    []string
	mounted []string    // folders of the mounted caches in the container
	busy    atomic.Bool // a program could not delete or move one of them

	cloning   chan struct{} // closed once the copies are ready
	cloneErr  error
	checkouts int
	parked    bool
	left      int
	attempts  int
	ended     bool
	failed    bool
	harvested map[string]string
}

// forJob returns the hooks that give a job its build cache. use reports how
// it goes to the server.
func (c *jobCaches) forJob(ctx context.Context, task *runnerv1.Task, hostMode bool, scripts []string, say logf, tell func(*runnerv1.BuildCacheUse)) *jobCache {
	bc := task.GetBuildCache()
	if bc == nil || bc.GetRepositoryId() == "" {
		return nil
	}
	tc := task.GetContext().GetFields()
	number, _ := strconv.ParseInt(tc["run_number"].GetStringValue(), 10, 64)
	j := &jobCache{c: c, docker: !hostMode, job: ctx, task: task.GetId(), scripts: scripts, say: say, tell: tell, use: &runnerv1.BuildCacheUse{},
		policy: buildcache.Policy{Repository: bc.GetRepositoryId(), Job: bc.GetJobKey(), Write: bc.GetWriteScope(), Read: bc.GetReadScopes(),
			Folders: bc.GetFolders(), Limits: limitsOf(bc.GetLimits()), Run: buildcache.Run{ID: tc["run_id"].GetStringValue(), Number: number, Workflow: tc["workflow"].GetStringValue()}}}
	switch {
	case c.off != "":
		j.off(c.off, "")
		return nil
	case hostMode && c.host != nil:
		j.b = c.host
	case !hostMode && c.docker != nil:
		j.b = c.docker
	default:
		j.off("unsupported", "")
		return nil
	}
	return j
}

func (j *jobCache) off(reason, detail string) {
	j.use = &runnerv1.BuildCacheUse{State: runnerv1.BuildCacheUse_STATE_OFF, Reason: reason, Detail: detail}
	j.tell(j.use)
	switch reason {
	case "off":
		j.say("Build cache: switched off on this runner")
	case "ephemeral":
		j.say("Build cache: none, this runner is thrown away after the job")
	default:
		if detail != "" {
			detail = ": " + detail
		}
		j.say("Build cache: not used%s", detail)
	}
}

func (j *jobCache) hooks() *actrunner.Hooks {
	return &actrunner.Hooks{Starting: j.starting, BeforeStep: j.beforeStep, AfterStep: j.afterStep, Ended: j.end, Stopped: j.stopped}
}

// starting picks the caches of the job and prepares them.
func (j *jobCache) starting(ctx context.Context, env *actrunner.JobEnvironment) {
	j.env = env
	if err := j.begin(ctx); err != nil {
		if ctx.Err() != nil {
			return
		}
		j.c.log.Warn("build cache not used", "task_id", j.task, "err", err)
		reason := "error"
		var no unsupported
		if errors.As(err, &no) {
			reason = "unsupported"
		}
		j.off(reason, problemOf(err))
		j.drop()
		return
	}
	j.announce()
	j.cloning = make(chan struct{})
	j.left = len(j.begun.Folders)
	if j.left == 0 {
		close(j.cloning)
		return
	}
	go func() {
		defer close(j.cloning)
		j.cloneErr = j.b.call(j.job, buildcache.OpClone, buildcache.TaskIn{Task: j.task}, nil)
	}()
}

func (j *jobCache) begin(ctx context.Context) error {
	if err := j.c.prepare(ctx, j.b); err != nil {
		return err
	}
	in := buildcache.BeginIn{Task: j.task, Policy: j.policy, Env: hostSystem(), Mounts: []string{}}
	var cli client.APIClient
	if j.docker {
		var err error
		if cli, err = container.GetDockerClient(ctx); err != nil {
			return err
		}
		defer func() { _ = cli.Close() }()
		img, err := j.c.docker.imageOf(ctx, cli, j.env.Image, j.env.Options)
		if err != nil {
			return err
		}
		in.Env = runtime.GOARCH + "/" + j.env.Image + "/" + img.system
		if img.root {
			// Docker creates the folders above a mount as root: another user
			// could not write to them.
			var own []string
			if j.paths, own = toolPaths(img, j.env, j.scripts); len(own) > 0 {
				j.say("Build cache: without %s, a step of this job creates, deletes or looks for the folder itself", strings.Join(own, ", "))
			}
			in.Mounts = slices.Sorted(maps.Keys(j.paths))
		} else {
			in.Env += " " + img.user
			j.say("Build cache: only build folders, the container does not run as root")
		}
	}
	begun := &buildcache.Begun{}
	if err := j.b.call(ctx, buildcache.OpBegin, in, begun); err != nil {
		return err
	}
	j.begun = begun
	if begun.Plain {
		j.paths = nil
		j.say("Build cache: only build folders, a script of this job deletes or moves the folder of a cache")
	}
	for _, m := range begun.Tools {
		name, err := j.c.docker.mountCache(ctx, cli, j.task, m)
		if err != nil {
			return err
		}
		j.vols = append(j.vols, name)
		j.env.Volumes[name] = j.paths[m.Tool]
		j.mounted = append(j.mounted, j.paths[m.Tool])
	}
	return nil
}

// toolPaths are the folders of the caches in the container, without the ones
// the job mounts itself. own are the tools whose folder one of the scripts
// deals with itself (see ownFolders).
func toolPaths(img imageFacts, job *actrunner.JobEnvironment, scripts []string) (paths map[string]string, own []string) {
	env := maps.Clone(img.env)
	maps.Copy(env, job.Env)
	home := img.home
	if h := job.Env["HOME"]; h != "" {
		home = h
	}
	folders := ownFolders(scripts, env, home)
	out := map[string]string{}
	taken := map[string]bool{}
	for _, t := range buildcache.Tools {
		p := t.Path(env, home, job.Workspace)
		if p == "" || taken[p] || strings.Contains(job.Options, p) ||
			slices.ContainsFunc(job.Mounted, func(m string) bool { return m == p || strings.HasPrefix(p, m+"/") || strings.HasPrefix(m, p+"/") }) {
			continue
		}
		taken[p] = true
		if covers(folders, p, home) {
			own = append(own, t.Name)
			continue
		}
		out[t.Name] = p
	}
	return out, own
}

// hostSystem names this machine: build folders compiled for another system
// are not reused.
func hostSystem() string {
	text, _ := os.ReadFile("/etc/os-release")
	return strings.TrimSpace("host " + runtime.GOOS + "/" + runtime.GOARCH + " " + osRelease(string(text)))
}

var coldTexts = map[string]string{
	buildcache.ColdFirst:   "nothing kept yet on this runner",
	buildcache.ColdExpired: "the one kept here was not used for too long",
	buildcache.ColdCleared: "it was cleared",
	buildcache.ColdSpace:   "there was no room for it on this runner",
}

// announce says at the top of the job what it starts from.
func (j *jobCache) announce() {
	b := j.begun
	if b.Cold != "" {
		j.use = &runnerv1.BuildCacheUse{State: runnerv1.BuildCacheUse_STATE_COLD, Reason: b.Cold}
		j.say("Build cache: starting without one, %s", coldTexts[b.Cold])
	} else {
		j.use = &runnerv1.BuildCacheUse{State: runnerv1.BuildCacheUse_STATE_WARM, RunId: b.From.ID, RunNumber: b.From.Number, Workflow: b.From.Workflow, Scope: b.Scope, Bytes: b.Bytes}
		var list []string
		for _, t := range b.Tools {
			j.use.Parts = append(j.use.Parts, &runnerv1.BuildCachePart{Name: t.Tool, Bytes: t.Bytes})
			list = append(list, t.Tool+" "+byteSize(t.Bytes))
		}
		for _, f := range b.Folders {
			j.use.Parts = append(j.use.Parts, &runnerv1.BuildCachePart{Name: f.Path, Bytes: f.Bytes})
			list = append(list, f.Path+" "+byteSize(f.Bytes))
		}
		j.say("Build cache: from %s #%d (%s): %s", b.From.Workflow, b.From.Number, scopeName(b.Scope), strings.Join(list, ", "))
	}
	if j.policy.Write == "" {
		j.use.ReadOnly = true
		j.say("Build cache: this job only reads it")
	}
	j.tell(j.use)
}

// scopeName is a scope in words.
func scopeName(scope string) string {
	kind, name, _ := strings.Cut(scope, ":")
	switch kind {
	case "branch":
		return name
	case "pull":
		return "pull request " + name
	}
	return kind
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d KiB", (n+1023)>>10)
}

var checkoutRe = regexp.MustCompile(`(?i)(^|/)actions/checkout@`)

func (j *jobCache) workspace() string {
	if j.docker {
		return j.c.docker.workspace(j.env.Container)
	}
	return j.env.Workspace
}

// beforeStep puts the build folders aside before a checkout, whose clean-up
// would delete them. The others stay as they are: the job may still need what
// it built.
func (j *jobCache) beforeStep(ctx context.Context, uses string, env map[string]string) {
	if j.begun == nil || j.parked || !checkoutRe.MatchString(uses) {
		return
	}
	if j.checkouts++; j.checkouts == 1 {
		// There is nothing in the workspace yet, normally.
		return
	}
	if clean := strings.TrimSpace(env["INPUT_CLEAN"]); clean != "" && !strings.EqualFold(clean, "true") {
		return
	}
	in := buildcache.TaskIn{Task: j.task, Workspace: j.workspace(), JobWorkspace: j.env.Workspace, Folders: j.policy.Folders,
		Below: path.Clean(strings.ReplaceAll(strings.TrimSpace(env["INPUT_PATH"]), `\`, "/"))}
	if err := j.b.call(ctx, buildcache.OpPark, in, nil); err != nil {
		j.c.log.Warn("build folders not put aside", "task_id", j.task, "err", err)
		return
	}
	j.parked = true
}

// afterStep puts the build folders into the workspace as soon as the sources
// they belong to are there.
func (j *jobCache) afterStep(ctx context.Context, uses string) {
	if j.begun == nil || (j.left == 0 && !j.parked) || ctx.Err() != nil {
		return
	}
	checkout := checkoutRe.MatchString(uses)
	if !checkout && !j.parked {
		if j.attempts++; j.attempts > placeAttempts {
			return
		}
	}
	start := time.Now()
	select {
	case <-j.cloning:
	case <-ctx.Done():
		return
	}
	log := common.Logger(ctx).WithField("raw_output", true)
	if j.cloneErr != nil {
		log.Warnf("Build cache: the build folders could not be copied: %v", j.cloneErr)
		j.left = 0
		return
	}
	var res buildcache.Placed
	err := j.b.call(ctx, buildcache.OpPlace, buildcache.TaskIn{Task: j.task, Workspace: j.workspace(), CheckedOut: checkout}, &res)
	if err != nil {
		j.c.log.Warn("build folders not put back", "task_id", j.task, "err", err)
		log.Warnf("Build cache: %v", err)
		j.left = 0
		return
	}
	if len(res.Placed) > 0 {
		log.Infof("Build cache: %s put back in %.1f s", strings.Join(res.Placed, ", "), time.Since(start).Seconds())
	}
	j.parked, j.left = false, res.Left
}

// saves reports whether what the job did is worth keeping: it ended by
// itself, and well, or at least it did not start from anything a failure
// could have damaged.
func (j *jobCache) saves() bool {
	return j.begun != nil && j.ended && j.job.Err() == nil && j.policy.Write != "" && (!j.failed || j.begun.Cold != "")
}

// end copies the caches that were not mounted out of the container, which
// still exists but does not run any more.
func (j *jobCache) end(ctx context.Context, failed bool) {
	j.ended, j.failed = true, failed
	if !j.docker || len(j.paths) == 0 || !j.saves() {
		return
	}
	hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cacheOpTimeout)
	defer cancel()
	stop := context.AfterFunc(j.job, cancel)
	defer stop()
	cli, err := container.GetDockerClient(hctx)
	if err != nil {
		return
	}
	defer func() { _ = cli.Close() }()
	if _, err := cli.ContainerPause(hctx, j.env.Container, client.ContainerPauseOptions{}); err != nil {
		j.c.log.Warn("job container not paused, its caches are not kept", "task_id", j.task, "err", err)
		return
	}
	j.harvested = map[string]string{}
	for _, t := range buildcache.Tools {
		dir := j.paths[t.Name]
		if dir == "" || slices.ContainsFunc(j.begun.Tools, func(m buildcache.Mount) bool { return m.Tool == t.Name }) {
			continue
		}
		ok, err := j.c.docker.harvest(hctx, cli, j.env.Container, dir, j.task, t.Name, j.policy.Limits.MaxBytes)
		if err != nil {
			j.c.log.Warn("cache of a tool not kept", "task_id", j.task, "tool", t.Name, "err", err)
			j.say("Build cache: %s not kept: %s", t.Name, problemOf(err))
			continue
		}
		if ok {
			j.harvested[t.Name] = filepath.Base(dir)
		}
	}
}

// stopped stores what the job added, once its programs are gone and before
// its workspace is deleted. act also calls it before it creates the
// container.
func (j *jobCache) stopped(ctx context.Context) {
	if j.begun == nil {
		return
	}
	if j.cloning != nil {
		// A copy still going on ends with the job, or soon.
		select {
		case <-j.cloning:
		case <-time.After(cacheOpTimeout):
		}
	}
	octx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cacheOpTimeout)
	defer cancel()
	j.unmount(octx)
	if j.busy.Load() {
		if err := j.b.call(octx, buildcache.OpPlain, buildcache.TaskIn{Task: j.task}, nil); err != nil {
			j.c.log.Warn("build cache not marked", "task_id", j.task, "err", err)
		} else {
			j.say("Build cache: a step tried to delete or move the folder of a cache, which this runner had mounted: from now on this job runs without it")
		}
	}
	if !j.saves() {
		if j.ended && j.job.Err() == nil && j.policy.Write != "" {
			j.say("Build cache: not saved, the job failed")
		}
		j.drop()
		return
	}
	var res buildcache.Finished
	start := time.Now()
	err := j.b.call(octx, buildcache.OpFinish, buildcache.FinishIn{Task: j.task, Policy: j.policy, Workspace: j.workspace(),
		JobWorkspace: j.env.Workspace, Harvested: j.harvested}, &res)
	if err != nil {
		j.c.log.Warn("build cache not saved", "task_id", j.task, "err", err)
		j.say("Build cache: not saved: %s", problemOf(err))
		j.drop()
		return
	}
	j.begun = nil
	switch {
	case res.Saved:
		var list []string
		for _, p := range res.Parts {
			list = append(list, p.Name+" "+byteSize(p.Bytes))
		}
		j.say("Build cache: saved for %s in %.1f s: %s", scopeName(j.policy.Write), time.Since(start).Seconds(), strings.Join(list, ", "))
		j.use.Saved, j.use.SavedBytes = true, res.Bytes
		j.tell(j.use)
	case res.Skipped == buildcache.ColdCleared:
		j.say("Build cache: not saved, it was cleared while the job ran")
	case res.Skipped == buildcache.ColdSpace:
		j.say("Build cache: not saved, it is larger than the limit of the repository")
	}
	j.c.wake()
}

// unmount removes the volumes of the caches; Docker unmounts them with the
// container.
func (j *jobCache) unmount(ctx context.Context) {
	if len(j.vols) == 0 {
		return
	}
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return
	}
	defer func() { _ = cli.Close() }()
	for _, v := range j.vols {
		if _, err := cli.VolumeRemove(ctx, v, client.VolumeRemoveOptions{Force: true}); err != nil {
			// Still mounted somewhere: what is below may change.
			j.c.log.Warn("build cache mount not removed", "volume", v, "err", err)
			j.failed, j.begun.Cold = true, ""
		}
	}
	j.vols = nil
}

// drop gives up what the job was given.
func (j *jobCache) drop() {
	if j == nil || j.b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), cacheOpTimeout)
	defer cancel()
	j.unmount(ctx)
	if j.begun != nil {
		if err := j.b.call(ctx, buildcache.OpEnd, buildcache.TaskIn{Task: j.task}, nil); err != nil {
			j.c.log.Warn("build cache of the job not released", "task_id", j.task, "err", err)
		}
	}
	j.begun = nil
	j.c.wake()
}
