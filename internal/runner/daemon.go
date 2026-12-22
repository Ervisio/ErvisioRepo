package runner

// The polling loop follows gitea.com/gitea/runner (internal/app/poll),
// MIT License, Copyright 2023 The Gitea Authors.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/sirupsen/logrus"

	"github.com/Ervisio/ErvisioRepo/internal/runner/config"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1/runnerv1connect"
)

// ErrIdleShutdown is returned by Run when the runner stopped after
// runner.idle_shutdown without jobs: the caller switches the machine off.
var ErrIdleShutdown = errors.New("idle for runner.idle_shutdown: switching the machine off")

// ErrUnauthorized means the server refused the runner credential.
var ErrUnauthorized = errors.New("the server refused the runner credential (deleted or disabled runner?), register it again")

// Daemon polls the server for tasks and runs them.
type Daemon struct {
	cfg     *config.Config
	state   *State
	labels  config.Labels
	client  runnerv1connect.RunnerServiceClient
	exec    *executor
	logger  *slog.Logger
	version string
	metrics *metricsCollector

	mu      sync.Mutex
	running map[string]context.CancelFunc
	wg      sync.WaitGroup

	// Self-update (update.go): selfUpdate is whether it is allowed,
	// updating guards a single attempt, draining ends the poll loop once a
	// binary is staged (restart; an in-flight fetch is never cut, it may
	// carry a claimed job), and updateErr is reported once in the next
	// heartbeat.
	selfUpdate bool
	updating   atomic.Bool
	ctx        context.Context //nolint:containedctx // the daemon lifetime, for the update goroutine
	draining   atomic.Bool
	restart    *RestartError
	updateErr  [2]string // version, text
	failedVer  string    // hand-off failed at start (not retried)
	failedErr  string

	// Idle shutdown: lastActive is the unix nano time of the last job
	// start or end; idleStop ends the poll loop like draining does.
	lastActive atomic.Int64
	idleStop   atomic.Bool

	// keeper prepares the job images in the background; preparing is set
	// meanwhile and holds back the idle shutdown.
	keeper    *imageKeeper
	preparing atomic.Bool
	caches    *jobCaches
}

// NewDaemon prepares a daemon from the configuration and the state saved
// by "register".
func NewDaemon(cfg *config.Config, st *State, version string, logger *slog.Logger) (*Daemon, error) {
	list := st.Labels
	if cfg.LabelsSet || len(list) == 0 {
		list = cfg.Runner.Labels
	}
	labels, err := cfg.CheckLabels(list)
	if err != nil {
		return nil, fmt.Errorf("labels: %w", err)
	}
	if cfg.Container.MacOS && runtime.GOOS == "linux" {
		labels = labels.WithMacOS()
	}
	server := cfg.Server.URL
	if server == "" {
		server = st.URL
	}
	if err := config.CheckURL(server); err != nil {
		return nil, fmt.Errorf("server url: %w", err)
	}
	client := NewClient(server, st.Credential, version, cfg.Server.InsecureTLS)
	configureLogrus(cfg.Log.Level)
	if h := cfg.Container.Host(); h != "" {
		// act and the runner both find Docker through the environment.
		if err := os.Setenv("DOCKER_HOST", h); err != nil {
			return nil, fmt.Errorf("container.docker_host: %w", err)
		}
	}
	caches := newJobCaches(cfg, st.ID, labels, logger)
	images, used := newLocalImages(), loadUsedImages(cfg.Runner.StateFile, logger)
	d := &Daemon{
		cfg:        cfg,
		state:      st,
		labels:     labels,
		client:     client,
		logger:     logger,
		version:    version,
		metrics:    newMetricsCollector(cfg.Runner.StateFile, cfg.Container.PassesKVM() && labels.HasDocker(), logger),
		running:    map[string]context.CancelFunc{},
		selfUpdate: SelfUpdateSupported(st.Ephemeral),
		exec: &executor{
			cfg:     cfg,
			labels:  labels,
			client:  client,
			name:    st.Name,
			version: version,
			server:  server,
			logger:  logger,
			images:  images,
			used:    used,
			caches:  caches,
		},
		caches: caches,
	}
	d.keeper = &imageKeeper{images: images, used: used, extend: cfg.Container.ExtendImage, macos: cfg.Container.MacOS,
		busy: &d.preparing, log: logger, idle: func() bool { return d.runningCount() == 0 && !d.draining.Load() }}
	for _, l := range labels {
		if l.Scheme == config.SchemeDocker && !slices.Contains(d.keeper.bases, l.Image) {
			d.keeper.bases = append(d.keeper.bases, l.Image)
		}
	}
	return d, nil
}

// configureLogrus sets the global logrus logger used by act: its level
// also decides which act messages reach the job log.
func configureLogrus(level string) {
	logrus.SetFormatter(&logrus.TextFormatter{DisableColors: true, FullTimestamp: true})
	switch level {
	case "debug":
		logrus.SetLevel(logrus.DebugLevel)
	case "warn":
		logrus.SetLevel(logrus.WarnLevel)
	case "error":
		logrus.SetLevel(logrus.ErrorLevel)
	default:
		logrus.SetLevel(logrus.InfoLevel)
	}
}

// Run declares the runner, then polls until ctx is cancelled (or, for an
// ephemeral runner, until its single job ends). On cancellation running
// jobs get shutdown_timeout to finish before they are cancelled.
func (d *Daemon) Run(ctx context.Context) error {
	d.ctx = ctx
	d.lastActive.Store(time.Now().UnixNano())
	if err := d.declare(ctx); err != nil {
		return err
	}
	d.logger.Info("runner started", "name", d.state.Name, "labels", d.labels.Names(),
		"capacity", d.cfg.Runner.Capacity, "ephemeral", d.state.Ephemeral)

	// Jobs outlive ctx: they are cancelled only after the shutdown grace.
	jobsCtx, cancelJobs := context.WithCancel(context.Background())
	defer cancelJobs()

	hbCtx, stopHeartbeat := context.WithCancel(context.Background())
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		d.heartbeatLoop(hbCtx)
	}()

	defer d.caches.close()
	if !d.state.Ephemeral {
		go d.keeper.run(ctx)
		go d.caches.run(jobsCtx)
	}
	pollErr := d.pollLoop(ctx, jobsCtx)

	if re := d.restartTarget(); re != nil && pollErr == nil && ctx.Err() == nil {
		if n := d.runningCount(); n > 0 {
			d.logger.Info("update staged: waiting for the running jobs before restarting", "count", n, "version", re.Version)
		}
		if d.waitJobs(ctx) {
			stopHeartbeat()
			<-hbDone
			d.logger.Info("restarting on the updated binary", "version", re.Version)
			return re
		}
	}

	if d.idleStop.Load() && pollErr == nil && ctx.Err() == nil && d.waitJobs(ctx) {
		stopHeartbeat()
		<-hbDone
		d.logger.Info("no jobs for runner.idle_shutdown, stopping", "idle_shutdown", d.cfg.Runner.IdleShutdown.D().String())
		return ErrIdleShutdown
	}

	d.shutdown(cancelJobs)
	stopHeartbeat()
	<-hbDone
	if pollErr != nil {
		return pollErr
	}
	d.logger.Info("runner stopped")
	return nil
}

func (d *Daemon) declare(ctx context.Context) error {
	wait := d.cfg.Runner.FetchInterval.D()
	for {
		resp, err := d.client.Declare(ctx, connect.NewRequest(&runnerv1.DeclareRequest{
			Version:    d.version,
			Labels:     d.labels.Wire(),
			Capacity:   int32(d.cfg.Runner.Capacity), //nolint:gosec // capacity is at most 64
			Metrics:    d.metrics.collect(ctx),
			SelfUpdate: d.selfUpdate,
			BuildCache: d.caches.declaration(d.state.Ephemeral),
		}))
		if err == nil {
			if r := resp.Msg.GetRunner(); r != nil {
				d.logger.Info("runner declared", "id", r.GetId(), "scope", r.GetScope(), "paused", r.GetPaused())
			}
			d.requestUpdate(resp.Msg.GetUpdate())
			d.caches.setRules(resp.Msg.GetBuildCache())
			return nil
		}
		if isAuthError(err) {
			return ErrUnauthorized
		}
		if ctx.Err() != nil {
			return fmt.Errorf("declare: %w", ctx.Err())
		}
		d.logger.Warn("declare failed, retrying", "err", err, "retry_in", wait.String())
		select {
		case <-ctx.Done():
			return fmt.Errorf("declare: %w", ctx.Err())
		case <-time.After(wait):
		}
		wait = min(wait*2, d.cfg.Runner.FetchIntervalMax.D())
	}
}

// pollLoop fetches tasks while a slot is free. It returns nil when ctx is
// cancelled or the ephemeral job has finished. Slots are numbered: a job
// keeps the caches of its slot to itself (see executor.execute).
func (d *Daemon) pollLoop(ctx, jobsCtx context.Context) error {
	slots := make(chan int, d.cfg.Runner.Capacity)
	for i := range d.cfg.Runner.Capacity {
		slots <- i
	}
	var tasksVersion int64
	failures := 0
	for {
		var slot int
		select {
		case <-ctx.Done():
			return nil
		case slot = <-slots:
		}
		release := func() { slots <- slot }
		if d.draining.Load() {
			release()
			return nil
		}

		asked := time.Now()
		task, version, err := d.fetch(ctx, tasksVersion)
		switch {
		case err != nil && ctx.Err() != nil:
			release()
			return nil
		case err != nil:
			release()
			if isAuthError(err) {
				return ErrUnauthorized
			}
			failures++
			wait := backoff(d.cfg.Runner.FetchInterval.D(), d.cfg.Runner.FetchIntervalMax.D(), failures)
			d.logger.Warn("fetch task failed", "err", err, "retry_in", wait.String())
			if !sleep(ctx, wait) {
				return nil
			}
			continue
		}
		failures = 0
		if version > tasksVersion {
			tasksVersion = version
		}
		if task == nil {
			release()
			// The server held the poll until it had nothing to give: ask again
			// at once, a job queued during a pause would wait for its end. An
			// answer that came right back (paused runner) is spaced out.
			if held := time.Since(asked); held < d.cfg.Runner.FetchInterval.D() {
				if !sleep(ctx, d.cfg.Runner.FetchInterval.D()-held) {
					return nil
				}
			}
			continue
		}

		done := d.start(jobsCtx, task, slot, release)
		if d.state.Ephemeral {
			d.logger.Info("ephemeral runner: no more tasks will be fetched", "task_id", task.GetId())
			select {
			case <-done:
			case <-ctx.Done():
			}
			return nil
		}
	}
}

// fetch long-polls for one task; a timed-out poll is an empty answer.
func (d *Daemon) fetch(ctx context.Context, version int64) (*runnerv1.Task, int64, error) {
	fctx, cancel := context.WithTimeout(ctx, d.cfg.Runner.FetchTimeout.D())
	defer cancel()
	free := d.cfg.Runner.Capacity - d.runningCount()
	resp, err := d.client.FetchTask(fctx, connect.NewRequest(&runnerv1.FetchTaskRequest{
		TasksVersion: version,
		Capacity:     int32(max(free, 1)), //nolint:gosec // capacity is at most 64
	}))
	if err != nil {
		if ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || connect.CodeOf(err) == connect.CodeDeadlineExceeded) {
			return nil, version, nil
		}
		return nil, version, fmt.Errorf("fetch task: %w", err)
	}
	return resp.Msg.GetTask(), resp.Msg.GetTasksVersion(), nil
}

// start runs task in the background and calls release when it ends. The
// returned channel is closed at the end of the job.
func (d *Daemon) start(jobsCtx context.Context, task *runnerv1.Task, slot int, release func()) <-chan struct{} {
	id := task.GetId()
	jctx, cancel := context.WithCancel(jobsCtx)
	d.mu.Lock()
	if _, dup := d.running[id]; dup {
		d.mu.Unlock()
		cancel()
		release()
		d.logger.Warn("task already running, ignored", "task_id", id)
		done := make(chan struct{})
		close(done)
		return done
	}
	d.running[id] = cancel
	d.mu.Unlock()

	d.lastActive.Store(time.Now().UnixNano())
	d.logger.Info("job started", "task_id", id, "label", task.GetLabel())
	done := make(chan struct{})
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer close(done)
		defer release()
		defer func() {
			d.mu.Lock()
			delete(d.running, id)
			d.mu.Unlock()
			d.lastActive.Store(time.Now().UnixNano())
			cancel()
		}()
		d.exec.run(jctx, task, slot)
	}()
	return done
}

func (d *Daemon) runningCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.running)
}

func (d *Daemon) runningIDs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	ids := make([]string, 0, len(d.running))
	for id := range d.running {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// cancelTask cancels a running job; its reporter then sends the cancelled
// result.
func (d *Daemon) cancelTask(id string) {
	d.mu.Lock()
	cancel, ok := d.running[id]
	d.mu.Unlock()
	if ok {
		d.logger.Info("job cancelled by the server", "task_id", id)
		cancel()
	}
}

// heartbeatLoop reports the running jobs and applies the cancellations the
// server returns, until ctx is cancelled.
func (d *Daemon) heartbeatLoop(ctx context.Context) {
	t := time.NewTicker(d.cfg.Runner.HeartbeatInterval.D())
	defer t.Stop()
	paused := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-d.caches.changed:
			// People may be looking at the page that shows it.
		}
		d.checkIdle()
		metrics := d.metrics.collect(ctx)
		failed := d.takeUpdateError()
		cache := d.caches.pending()
		hctx, cancel := context.WithTimeout(ctx, d.cfg.Runner.FetchTimeout.D())
		resp, err := d.client.Heartbeat(hctx, connect.NewRequest(&runnerv1.HeartbeatRequest{
			RunningTaskIds:     d.runningIDs(),
			Capacity:           int32(d.cfg.Runner.Capacity), //nolint:gosec // capacity is at most 64
			Metrics:            metrics,
			UpdateErrorVersion: failed[0],
			UpdateError:        failed[1],
			BuildCache:         cache,
		}))
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				d.logger.Warn("heartbeat failed", "err", err)
			}
			d.restoreUpdateError(failed)
			continue
		}
		d.requestUpdate(resp.Msg.GetUpdate())
		d.caches.accepted(cache)
		d.caches.setRules(resp.Msg.GetBuildCache())
		for _, id := range resp.Msg.GetCancelTaskIds() {
			d.cancelTask(id)
		}
		if p := resp.Msg.GetPaused(); p != paused {
			paused = p
			if p {
				d.logger.Info("runner paused on the server: running jobs finish, no new ones are taken")
			} else {
				d.logger.Info("runner resumed on the server")
			}
		}
	}
}

// checkIdle stops taking jobs once the runner has been idle for
// runner.idle_shutdown; Run then returns ErrIdleShutdown. A job claimed by
// the fetch in flight still runs first. An ephemeral runner only gets here
// before its job: after it, Run returns anyway.
func (d *Daemon) checkIdle() {
	idle := d.cfg.Runner.IdleShutdown.D()
	if d.preparing.Load() {
		// Powering off in the middle of a download would start it over at
		// every wake-up.
		d.lastActive.Store(time.Now().UnixNano())
	}
	if idle <= 0 || d.idleStop.Load() || d.updating.Load() || d.runningCount() > 0 {
		return
	}
	if time.Since(time.Unix(0, d.lastActive.Load())) < idle {
		return
	}
	d.logger.Info("runner idle: no new jobs are taken, the machine is switched off next", "idle_shutdown", idle.String())
	d.idleStop.Store(true)
	d.draining.Store(true)
}

// shutdown waits shutdown_timeout for the running jobs, then cancels them
// and waits for their final reports.
func (d *Daemon) shutdown(cancelJobs context.CancelFunc) {
	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	if n := d.runningCount(); n > 0 {
		d.logger.Info("waiting for running jobs", "count", n, "timeout", d.cfg.Runner.ShutdownTimeout.D().String())
	}
	select {
	case <-done:
		return
	case <-time.After(d.cfg.Runner.ShutdownTimeout.D()):
	}
	d.logger.Warn("shutdown timeout reached, cancelling running jobs", "task_ids", d.runningIDs())
	cancelJobs()
	// Cancelled jobs still flush their logs and result (bounded by
	// report_close_timeout); give them a last fixed budget.
	select {
	case <-done:
	case <-time.After(2*time.Minute + 6*d.cfg.Runner.ReportCloseTimeout.D()):
		d.logger.Error("jobs did not stop after cancellation", "task_ids", d.runningIDs())
	}
}

// backoff returns base*2^(n-1) capped at maxWait, with ±20% jitter.
func backoff(base, maxWait time.Duration, n int) time.Duration {
	shift := min(n-1, 5)
	w := min(base<<shift, maxWait)
	jitter := time.Duration(rand.Int64N(int64(w)/5+1)) - w/10 //nolint:gosec // jitter does not need a CSPRNG
	return max(w+jitter, base)
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// requestUpdate starts the update the server asked for, once.
func (d *Daemon) requestUpdate(u *runnerv1.RunnerUpdate) {
	if u == nil {
		return
	}
	ver := strings.TrimPrefix(u.GetVersion(), "v")
	if !newerVersion(ver, d.version) {
		return
	}
	d.mu.Lock()
	failed, why := d.failedVer == ver, d.failedErr
	d.mu.Unlock()
	if failed {
		// The hand-off to this version already failed in this process:
		// report it again instead of looping on download and restart.
		d.failUpdate(ver, errors.New(why))
		return
	}
	if !d.selfUpdate {
		d.failUpdate(ver, errors.New("this runner cannot update itself (container or ephemeral runner)"))
		return
	}
	if !d.updating.CompareAndSwap(false, true) {
		return
	}
	d.logger.Info("update requested by the server", "from", d.version, "to", ver)
	go func() {
		staged, err := stageUpdate(d.ctx, u, d.cfg.Runner.StateFile, "ervisio-runner/"+d.version)
		if err != nil {
			d.failUpdate(ver, err)
			d.updating.Store(false)
			return
		}
		d.mu.Lock()
		d.restart = &RestartError{Path: staged, Version: ver}
		d.mu.Unlock()
		d.logger.Info("update verified and staged: no new jobs are taken", "version", ver, "path", staged)
		d.draining.Store(true)
	}()
}

// ReportUpdateError records a failed update to version (e.g. a hand-off
// at start that could not exec the staged binary); the next heartbeat
// sends it and the daemon does not retry that version.
func (d *Daemon) ReportUpdateError(version string, err error) {
	ver := strings.TrimPrefix(version, "v")
	d.mu.Lock()
	d.failedVer, d.failedErr = ver, err.Error()
	d.mu.Unlock()
	d.failUpdate(ver, err)
}

func (d *Daemon) failUpdate(ver string, err error) {
	if d.ctx != nil && d.ctx.Err() != nil {
		return
	}
	d.logger.Error("self-update failed", "version", ver, "err", err)
	d.mu.Lock()
	d.updateErr = [2]string{ver, err.Error()}
	d.mu.Unlock()
}

func (d *Daemon) takeUpdateError() [2]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.updateErr
	d.updateErr = [2]string{}
	return e
}

func (d *Daemon) restoreUpdateError(e [2]string) {
	if e[0] == "" {
		return
	}
	d.mu.Lock()
	if d.updateErr[0] == "" {
		d.updateErr = e
	}
	d.mu.Unlock()
}

func (d *Daemon) restartTarget() *RestartError {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.restart
}

// waitJobs waits for every running job; false when ctx ends first.
func (d *Daemon) waitJobs(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}
