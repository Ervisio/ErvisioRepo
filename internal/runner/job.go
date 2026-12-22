package runner

// Job execution follows gitea.com/gitea/runner (internal/app/run/runner.go),
// MIT License, Copyright 2022 The Gitea Authors.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gitea.com/gitea/runner/act/common"
	"gitea.com/gitea/runner/act/model"
	actrunner "gitea.com/gitea/runner/act/runner"
	"github.com/moby/moby/api/types/container"
	"github.com/sirupsen/logrus"

	"github.com/Ervisio/ErvisioRepo/internal/runner/config"
	"github.com/Ervisio/ErvisioRepo/internal/runner/report"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1/runnerv1connect"
)

// executor runs tasks with act.
type executor struct {
	cfg     *config.Config
	labels  config.Labels
	client  runnerv1connect.RunnerServiceClient
	name    string
	version string
	server  string // server URL, used when the task context has none
	logger  *slog.Logger
	images  *localImages
	used    *usedImages
	caches  *jobCaches
}

// infraError is a failure of the machine before the job could run: the
// server may give the job to another runner.
type infraError struct{ error }

func (e infraError) Unwrap() error { return e.error }

// taskIDRe guards the task id before it becomes part of paths and
// container names.
var taskIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// repoRe guards owner/name before it becomes part of the workspace path.
var repoRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// run executes task in a job slot of the runner and always reports a final
// result. ctx cancellation (server cancel, forced shutdown) cancels the job.
func (e *executor) run(ctx context.Context, task *runnerv1.Task, slot int) {
	timeout := e.cfg.Runner.JobTimeout.D()
	if m := task.GetTimeoutMinutes(); m > 0 {
		timeout = time.Duration(m) * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	masks := []string{task.GetToken(), task.GetRuntimeToken(), task.GetContext().GetFields()["token"].GetStringValue()}
	for _, v := range task.GetSecrets() {
		masks = append(masks, v)
	}
	rep := report.New(ctx, cancel, e.client, task, masks, report.Options{
		LogReportInterval:   e.cfg.Runner.LogReportInterval.D(),
		LogReportMaxLatency: e.cfg.Runner.LogReportMaxLatency.D(),
		LogBatchSize:        e.cfg.Runner.LogReportBatchSize,
		StateReportInterval: e.cfg.Runner.StateReportInterval.D(),
		CloseTimeout:        e.cfg.Runner.ReportCloseTimeout.D(),
	}, e.logger)
	rep.RunDaemon()
	// Said where the job stops: the errors of the step cut short follow.
	stopAlert := context.AfterFunc(ctx, func() {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			rep.Alert(fmt.Sprintf("The job exceeded its timeout of %s (timeout-minutes): stopping it", timeout))
		}
	})
	defer stopAlert()

	start := time.Now()
	err := e.execute(ctx, task, rep, slot)
	lastWords := ""
	if err != nil {
		lastWords = "##[error]" + err.Error()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			lastWords = fmt.Sprintf("the job exceeded its timeout of %s", timeout)
		}
		var ie infraError
		if errors.As(err, &ie) && ctx.Err() == nil {
			rep.InfrastructureFailure(err.Error())
		}
	}
	if rep.Result() != runnerv1.Result_RESULT_UNSPECIFIED {
		// A step already said what went wrong.
		lastWords = ""
	}
	if cerr := rep.Close(lastWords); cerr != nil {
		e.logger.Error("final job report failed", "task_id", task.GetId(), "err", cerr)
	}
	e.logger.Info("job finished", "task_id", task.GetId(), "result", rep.Result().String(), "duration", time.Since(start).Round(time.Millisecond).String())
}

func (e *executor) execute(ctx context.Context, task *runnerv1.Task, rep *report.Reporter, slot int) (err error) {
	defer func() {
		if p := recover(); p != nil {
			e.logger.Error("job panicked", "task_id", task.GetId(), "panic", fmt.Sprint(p))
			err = fmt.Errorf("runner panic: %v", p)
		}
	}()
	if !taskIDRe.MatchString(task.GetId()) {
		return fmt.Errorf("invalid task id %q", task.GetId())
	}
	tc := task.GetContext().GetFields()
	rep.Logf("%s (ervisio-runner %s) received job %s of %s, triggered by %s",
		e.name, e.version, tc["job"].GetStringValue(), tc["repository"].GetStringValue(), tc["event_name"].GetStringValue())

	wf, jobID, err := generateWorkflow(task)
	if err != nil {
		return err
	}
	plan, err := model.CombineWorkflowPlanner(wf).PlanJob(jobID)
	if err != nil {
		return fmt.Errorf("plan job: %w", err)
	}
	job := wf.GetJob(jobID)
	names, scripts := make([]string, len(job.Steps)), make([]string, len(job.Steps))
	for i, s := range job.Steps {
		names[i], scripts[i] = s.String(), s.Run
	}
	rep.SetSteps(names)

	platform := e.labels.PickPlatform(task.GetLabel(), job.RunsOn())
	if platform == "" {
		return fmt.Errorf("no backend for runs-on %v", job.RunsOn())
	}
	hostMode := platform == "-self-hosted"
	if hostMode && !e.cfg.Host.Enabled {
		return fmt.Errorf("label %q needs the host backend, which is disabled", task.GetLabel())
	}
	forcePull := e.cfg.Container.ForcePull
	if !hostMode {
		if platform, forcePull, err = e.prepareImage(ctx, task, job, platform, forcePull, rep); err != nil {
			return err
		}
	}

	repo := tc["repository"].GetStringValue()
	if !repoRe.MatchString(repo) || strings.Contains(repo, "..") {
		return fmt.Errorf("invalid repository %q in the task context", repo)
	}
	preset := &model.GithubContext{
		Event:           tc["event"].GetStructValue().AsMap(),
		RunID:           tc["run_id"].GetStringValue(),
		RunNumber:       tc["run_number"].GetStringValue(),
		RunAttempt:      tc["run_attempt"].GetStringValue(),
		Actor:           tc["actor"].GetStringValue(),
		Repository:      repo,
		EventName:       tc["event_name"].GetStringValue(),
		Sha:             tc["sha"].GetStringValue(),
		Ref:             tc["ref"].GetStringValue(),
		RefName:         tc["ref_name"].GetStringValue(),
		RefType:         tc["ref_type"].GetStringValue(),
		HeadRef:         tc["head_ref"].GetStringValue(),
		BaseRef:         tc["base_ref"].GetStringValue(),
		Token:           task.GetToken(),
		RepositoryOwner: tc["repository_owner"].GetStringValue(),
		RetentionDays:   tc["retention_days"].GetStringValue(),
	}
	if preset.RunAttempt == "" && task.GetAttempt() > 0 {
		preset.RunAttempt = fmt.Sprint(task.GetAttempt())
	}
	if preset.Event == nil {
		preset.Event = map[string]any{}
	}
	eventJSON, err := json.Marshal(preset.Event)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}

	secrets := maps.Clone(task.GetSecrets())
	if secrets == nil {
		secrets = map[string]string{}
	}
	for _, k := range []string{"GITHUB_TOKEN", "ERVISIO_TOKEN"} {
		if secrets[k] == "" && task.GetToken() != "" {
			secrets[k] = task.GetToken()
		}
	}
	if t := task.GetRuntimeToken(); t != "" {
		secrets["ACTIONS_RUNTIME_TOKEN"] = t
	}

	env := maps.Clone(e.cfg.Runner.Env)
	if env == nil {
		env = map[string]string{}
	}
	env["ERVISIO_ACTIONS"] = "true"
	env["ERVISIO_ACTIONS_RUNNER_VERSION"] = e.version
	env["ACTIONS_CACHE_SERVICE_V2"] = "True"
	if v := task.GetRuntimeUrl(); v != "" {
		env["ACTIONS_RUNTIME_URL"] = withSlash(v)
	}
	if v := task.GetResultsUrl(); v != "" {
		env["ACTIONS_RESULTS_URL"] = v
	}
	if v := task.GetCacheUrl(); v != "" {
		env["ACTIONS_CACHE_URL"] = withSlash(v)
	}
	if v := task.GetRuntimeToken(); v != "" {
		env["ACTIONS_RUNTIME_TOKEN"] = v
	}

	// act derives github.server_url, api_url (/api/v3) and graphql_url from
	// this (third_party/gitea-runner patch).
	instance := tc["server_url"].GetStringValue()
	if instance == "" {
		instance = e.server
	}
	instance = strings.TrimSuffix(instance, "/")

	maxLifetime := e.cfg.Runner.JobTimeout.D()
	if dl, ok := ctx.Deadline(); ok {
		maxLifetime = time.Until(dl)
	}

	cache := e.caches.forJob(ctx, task, hostMode, scripts, rep.Logf, rep.BuildCache)
	// Whatever way the job ends without its clean-up.
	defer cache.drop()
	hooks := &actrunner.Hooks{}
	if cache != nil {
		hooks = cache.hooks()
	}
	hooks.Cancelled = func() bool { return ctx.Err() != nil }

	var workdir string
	if hostMode {
		// What the job starts carries it, also after it left its process group.
		env["RUNNER_TRACKING_ID"] = "ervisio_" + task.GetId()
		workdir = filepath.Join(e.cfg.Host.WorkdirParent, task.GetId(), filepath.FromSlash(repo))
	} else {
		workdir = path.Join("/", strings.Trim(e.cfg.Container.WorkdirParent, "/"), repo)
	}

	inputs := map[string]string{}
	if in, ok := preset.Event["inputs"].(map[string]any); ok {
		for k, v := range in {
			inputs[k] = fmt.Sprint(v)
		}
	}

	rc := &actrunner.Config{
		Workdir:               workdir,
		BindWorkdir:           false,
		ActionCacheDir:        e.cfg.Runner.CacheDir,
		ReuseContainers:       false,
		ForcePull:             forcePull,
		ForceRebuild:          e.cfg.Container.ForceRebuild,
		LogOutput:             true,
		Env:                   env,
		Inputs:                inputs,
		Secrets:               secrets,
		Vars:                  task.GetVars(),
		Token:                 task.GetToken(),
		Privileged:            false,
		ContainerDaemonSocket: e.cfg.Container.Socket(),
		ContainerOptions:      e.cfg.Container.DockerOptions(memoryBytes()),
		ContainerNetworkMode:  container.NetworkMode(e.cfg.Container.Network),
		GitHubInstance:        instance,
		AutoRemove:            true,
		NoSkipCheckout:        true,
		PresetGitHubContext:   preset,
		EventJSON:             string(eventJSON),
		ContainerNamePrefix:   "ERVISIO-ACTIONS-TASK-" + task.GetId(),
		ContainerMaxLifetime:  maxLifetime,
		CleanWorkdir:          true,
		DefaultActionInstance: strings.TrimSuffix(task.GetActionsUrl(), "/"),
		PlatformPicker:        func([]string) string { return platform },
		ValidVolumes:          e.cfg.Container.ValidVolumes,
		InsecureSkipTLS:       e.cfg.Server.InsecureTLS,
		ToolCacheVolume:       toolCacheVolume(slot),
		HostToolCache:         hostToolCache(e.cfg.Runner.CacheDir, slot),
		Hooks:                 hooks,
	}
	if rc.DefaultActionInstance == "" {
		rc.DefaultActionInstance = "https://github.com"
	}
	r, err := actrunner.New(rc)
	if err != nil {
		return fmt.Errorf("init act: %w", err)
	}
	exec := r.NewPlanExecutor(plan)
	rep.Logf("workflow prepared, running on %s", platformName(platform))

	ctx = common.WithLoggerHook(ctx, rep)
	if cache != nil {
		ctx = common.WithLoggerHook(ctx, busyWatch{Hook: rep, cache: cache})
	}
	ctx = actrunner.WithJobLoggerFactory(ctx, nullLogger{})
	execErr := exec(ctx)
	rep.SetOutputs(job.Outputs)
	if execErr != nil {
		return fmt.Errorf("run job: %w", execErr)
	}
	return nil
}

// prepareImage makes the image of a docker job ready and returns it, and
// whether act must still ask the registry for a newer one.
func (e *executor) prepareImage(ctx context.Context, task *runnerv1.Task, job *model.Job, base string, forcePull bool,
	rep *report.Reporter) (string, bool, error) {
	if err := dockerAvailable(ctx); err != nil {
		return "", false, infraError{err}
	}
	// Listed before they are needed, so that a prune in between spares them.
	own := jobImages(job)
	e.used.touch(append(own, base)...)
	if c := job.Container(); c != nil && c.Image != "" && !strings.Contains(c.Image, "${{") {
		// The job brings its own image.
		return base, forcePull, nil
	}
	image := base
	if e.cfg.Container.ExtendImage {
		// The local images exist only here; their base was pulled for them.
		ext, err := e.images.prepare(ctx, extImage, base, forcePull, rep.Logf)
		if err != nil {
			rep.Logf("could not add the system libraries of GitHub's runner images to %s, the job runs in it as is: %v", base, err)
		} else {
			image, forcePull = ext, false
		}
	}
	if arch := macOSArch(task.GetLabel(), job.RunsOn()); arch != "" && e.cfg.Container.MacOS {
		mac, err := e.images.prepare(ctx, macImage(arch), image, forcePull, rep.Logf)
		if err != nil {
			return "", false, fmt.Errorf("build the macOS cross-compilation image: %w", err)
		}
		rep.Logf("macOS job: this Linux runner builds for %s-apple-darwin by default and cannot run macOS programs; runner.os is Linux", arch)
		return mac, false, nil
	}
	if image == base {
		if err := pullImage(quiet(ctx), base, forcePull); err != nil {
			return "", false, infraError{err}
		}
	}
	return image, forcePull, nil
}

// toolCacheVolume and hostToolCache give each job slot its own tool cache,
// as each GitHub runner has: setup-* actions delete and rewrite a tool's
// directory while caching it, under a job of another slot already using
// it. Slot 0 keeps act's names, so existing caches stay in use.
func toolCacheVolume(slot int) string {
	if slot == 0 {
		return ""
	}
	return fmt.Sprintf("act-toolcache-%d", slot)
}

func hostToolCache(cacheDir string, slot int) string {
	if slot == 0 {
		return ""
	}
	return filepath.Join(cacheDir, fmt.Sprintf("tool_cache-%d", slot))
}

func withSlash(s string) string {
	if strings.HasSuffix(s, "/") {
		return s
	}
	return s + "/"
}

func platformName(p string) string {
	if p == "-self-hosted" {
		return "the host"
	}
	return "docker image " + p
}

// nullLogger gives act a job logger that discards its output: entries
// reach the Reporter through the logger hook only.
type nullLogger struct{}

// WithJobLogger implements actrunner.JobLoggerFactory.
func (nullLogger) WithJobLogger() *logrus.Logger {
	l := logrus.New()
	l.SetOutput(io.Discard)
	l.SetLevel(logrus.TraceLevel)
	return l
}
