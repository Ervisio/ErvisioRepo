package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/bots"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1/runnerv1connect"
)

const (
	// fetchWait is how long FetchTask holds a poll without work.
	fetchWait = 25 * time.Second
	// maxRunnerLabels bounds the labels of one runner.
	maxRunnerLabels = 64
	// runtimeTokenGrace is how long a runtime token outlives the job
	// timeout (artifact uploads at the end of a job).
	runtimeTokenGrace = time.Hour
	// forgottenAfter is how long after its assignment a job must be in the
	// heartbeats of its runner (sent every 30 s).
	forgottenAfter = 2 * time.Minute
	// defaultRegistrationTTL is the lifetime of registration tokens when
	// actions.registration_token_ttl is not set.
	defaultRegistrationTTL = time.Hour
)

// RunnerService implements the ConnectRPC runner protocol.
type RunnerService struct{ s *Service }

var _ runnerv1connect.RunnerServiceHandler = (*RunnerService)(nil)

// Runners is the runner protocol of the service.
func (s *Service) Runners() *RunnerService { return &RunnerService{s: s} }

var errUnauthenticated = connect.NewError(connect.CodeUnauthenticated, errors.New("invalid runner credential"))

// runner authenticates the runner credential of a call.
func (r *RunnerService) runner(ctx context.Context, h http.Header) (dbgen.ActionsRunner, error) {
	tok, ok := strings.CutPrefix(h.Get("Authorization"), "Bearer ")
	if !ok || !validToken(strings.TrimSpace(tok), RunnerCredentialPrefix) {
		return dbgen.ActionsRunner{}, errUnauthenticated
	}
	rn, err := r.s.q.GetActionsRunnerByCredential(ctx, auth.HashToken(strings.TrimSpace(tok)))
	if isNoRows(err) {
		return dbgen.ActionsRunner{}, errUnauthenticated
	}
	if err != nil {
		return dbgen.ActionsRunner{}, internalErr(r.s, "get runner", err)
	}
	if err := r.s.q.TouchActionsRunner(ctx, rn.ID); err != nil {
		r.s.log.Warn("touch runner", "runner_id", rn.ID, "err", err)
	}
	return rn, nil
}

func internalErr(s *Service, what string, err error) error {
	s.log.Error("runner service", "op", what, "err", err)
	return connect.NewError(connect.CodeInternal, errors.New(what+" failed"))
}

func badRequest(format string, a ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, a...))
}

// parseLabels splits runner labels into lower-case names and the raw
// declarations.
func parseLabels(in []string) (names, raw []string, err error) {
	if len(in) > maxRunnerLabels {
		return nil, nil, badRequest("at most %d labels", maxRunnerLabels)
	}
	for _, l := range in {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if len(l) > 1024 {
			return nil, nil, badRequest("label %.40q is too long", l)
		}
		name, _, _ := strings.Cut(l, ":")
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || len(name) > 255 {
			return nil, nil, badRequest("invalid label %.40q", l)
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
		raw = append(raw, l)
	}
	if names == nil {
		names, raw = []string{}, []string{}
	}
	return names, raw, nil
}

// runnerScope is the Runner.scope label of a runner row.
func (s *Service) runnerScope(ctx context.Context, scope string, owner, repo uuid.NullUUID) string {
	switch scope {
	case "org":
		if n, err := s.q.GetActionsNamespaceName(ctx, owner.UUID); err == nil {
			return "org:" + n
		}
	case "repo":
		if d := s.deps.Load(); d != nil && d.Repos != nil {
			if r, err := d.Repos.GetByID(ctx, system, repo.UUID); err == nil {
				return "repo:" + r.FullName()
			}
		}
	}
	return scope
}

func (s *Service) protoRunner(ctx context.Context, rn dbgen.ActionsRunner) *runnerv1.Runner {
	return &runnerv1.Runner{Id: rn.ID.String(), Name: rn.Name, Version: rn.Version, Labels: rn.RawLabels,
		Ephemeral: rn.Ephemeral, Scope: s.runnerScope(ctx, rn.Scope, rn.OwnerID, rn.RepoID), Paused: rn.Paused}
}

// Register exchanges a registration token for a runner credential.
func (r *RunnerService) Register(ctx context.Context, req *connect.Request[runnerv1.RegisterRequest]) (*connect.Response[runnerv1.RegisterResponse], error) {
	m := req.Msg
	tok := strings.TrimSpace(m.GetToken())
	if !validToken(tok, RegistrationTokenPrefix) {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid registration token"))
	}
	rt, err := r.s.q.GetActionsRegistrationToken(ctx, auth.HashToken(tok))
	if isNoRows(err) {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid or expired registration token"))
	}
	if err != nil {
		return nil, internalErr(r.s, "get registration token", err)
	}
	if rt.SingleUse {
		// Device registration tokens work once; a concurrent use loses.
		n, err := r.s.q.DeleteActionsRegistrationToken(ctx, rt.ID)
		if err != nil {
			return nil, internalErr(r.s, "use registration token", err)
		}
		if n == 0 {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid or expired registration token"))
		}
	}
	name := strings.TrimSpace(m.GetName())
	if name == "" || len(name) > 255 {
		return nil, badRequest("the runner name must be 1 to 255 characters")
	}
	if len(m.GetVersion()) > 255 {
		return nil, badRequest("the version is too long")
	}
	labels, raw, err := parseLabels(m.GetLabels())
	if err != nil {
		return nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, internalErr(r.s, "runner id", err)
	}
	cred, hash := newSecretToken(RunnerCredentialPrefix)
	// A token minted for one job (AWS CodeBuild) makes an ephemeral runner
	// that only takes that job.
	rn, err := r.s.q.InsertActionsRunner(ctx, dbgen.InsertActionsRunnerParams{ID: id, Name: name, Scope: rt.Scope,
		OwnerID: rt.OwnerID, RepoID: rt.RepoID, Labels: labels, RawLabels: raw, Version: m.GetVersion(),
		Ephemeral: m.GetEphemeral() || rt.JobID.Valid, CredentialHash: hash, CreatedBy: rt.CreatedBy, JobID: rt.JobID})
	if err != nil {
		return nil, internalErr(r.s, "insert runner", err)
	}
	r.s.log.Info("actions runner registered", "runner_id", rn.ID, "name", rn.Name, "scope", rn.Scope,
		"ephemeral", rn.Ephemeral)
	return connect.NewResponse(&runnerv1.RegisterResponse{Runner: r.s.protoRunner(ctx, rn), Credential: cred}), nil
}

// Declare updates the version and labels of a runner.
func (r *RunnerService) Declare(ctx context.Context, req *connect.Request[runnerv1.DeclareRequest]) (*connect.Response[runnerv1.DeclareResponse], error) {
	rn, err := r.runner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if len(req.Msg.GetVersion()) > 255 {
		return nil, badRequest("the version is too long")
	}
	labels, raw, err := parseLabels(req.Msg.GetLabels())
	if err != nil {
		return nil, err
	}
	rn, err = r.s.q.DeclareActionsRunner(ctx, dbgen.DeclareActionsRunnerParams{Version: req.Msg.GetVersion(),
		Labels: labels, RawLabels: raw, Capacity: clampCapacity(req.Msg.GetCapacity()), SelfUpdate: req.Msg.GetSelfUpdate(),
		ID: rn.ID})
	if err != nil {
		return nil, internalErr(r.s, "declare runner", err)
	}
	r.saveMetrics(ctx, rn.ID, req.Msg.GetMetrics())
	rn = r.saveBuildCaches(ctx, rn, req.Msg.GetBuildCache(), true)
	rn = r.declaredUpdate(ctx, rn)
	return connect.NewResponse(&runnerv1.DeclareResponse{Runner: r.s.protoRunner(ctx, rn), Update: protoUpdate(rn),
		BuildCache: r.buildCacheRules(ctx, rn)}), nil
}

// FetchTask hands the oldest matching queued job to the runner, waiting up
// to fetchWait for one.
func (r *RunnerService) FetchTask(ctx context.Context, req *connect.Request[runnerv1.FetchTaskRequest]) (*connect.Response[runnerv1.FetchTaskResponse], error) {
	rn, err := r.runner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	s := r.s
	empty := func() (*connect.Response[runnerv1.FetchTaskResponse], error) {
		v, err := s.q.GetActionsTasksVersion(ctx)
		if err != nil && ctx.Err() == nil {
			return nil, internalErr(s, "tasks version", err)
		}
		return connect.NewResponse(&runnerv1.FetchTaskResponse{TasksVersion: v}), nil
	}
	if req.Msg.GetCapacity() <= 0 || rn.Paused {
		return empty()
	}
	if rn.Ephemeral {
		used, err := s.q.ActionsRunnerHasJobs(ctx, rn.ID)
		if err != nil {
			return nil, internalErr(s, "runner jobs", err)
		}
		if used {
			return empty()
		}
	}
	d, err := s.d()
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	deadline := s.now().Add(fetchWait)
	recheck := time.Duration(0)
	for {
		changed := s.hub.tasksChanged()
		task, err := r.claim(ctx, d, rn)
		if err != nil {
			return nil, err
		}
		if task != nil {
			v, _ := s.q.GetActionsTasksVersion(ctx)
			return connect.NewResponse(&runnerv1.FetchTaskResponse{Task: task, TasksVersion: v}), nil
		}
		left := deadline.Sub(s.now())
		if left <= 0 || ctx.Err() != nil {
			return empty()
		}
		if recheck > 0 {
			left = min(left, recheck)
		}
		if s.wait(ctx, changed, left) {
			// A job may be held back for a runner with its build cache: ask
			// again when that is over.
			recheck = s.warmWait()
			if recheck > 0 {
				recheck += 100 * time.Millisecond
			}
		} else {
			recheck = 0
		}
		if err := s.q.TouchActionsRunner(ctx, rn.ID); err != nil && ctx.Err() == nil {
			s.log.Warn("touch runner", "runner_id", rn.ID, "err", err)
		}
		// The runner may have been paused or removed meanwhile.
		if cur, err := s.q.GetActionsRunner(ctx, rn.ID); err != nil || cur.Paused {
			return empty()
		}
	}
}

// claim takes one job for the runner and builds its task; nil when there
// is none.
func (r *RunnerService) claim(ctx context.Context, d *Deps, rn dbgen.ActionsRunner) (*runnerv1.Task, error) {
	s := r.s
	token, hash := newSecretToken(auth.JobTokenPrefix)
	job, err := s.q.ClaimActionsJob(ctx, dbgen.ClaimActionsJobParams{RunnerID: nullID(rn.ID), TokenHash: hash,
		Labels: rn.MatchLabels, Scope: rn.Scope, OwnerID: rn.OwnerID.UUID, RepoID: rn.RepoID.UUID, JobID: rn.JobID,
		WarmWait: interval(s.warmWait())})
	if isNoRows(err) || (err != nil && ctx.Err() != nil) {
		return nil, nil
	}
	if err != nil {
		return nil, internalErr(s, "claim job", err)
	}
	s.log.Info("actions job assigned", "job_id", job.ID, "run_id", job.RunID, "runner_id", rn.ID)
	if rn.JobID.Valid {
		if err := s.q.ClaimedActionsCodeBuildBuild(ctx, dbgen.ClaimedActionsCodeBuildBuildParams{RunnerID: nullID(rn.ID),
			JobID: job.ID}); err != nil {
			s.log.Warn("mark codebuild build claimed", "job_id", job.ID, "err", err)
		}
	}
	if s.cfg.BuildCache {
		// A job left to this runner because of its build cache may not be the
		// only one waiting: the others need not hold back any more.
		s.hub.fireTasks()
	}
	task, err := s.buildTask(ctx, d, job, rn, token)
	if err != nil {
		s.log.Error("build actions task", "job_id", job.ID, "err", err)
		s.loseJob(context.WithoutCancel(ctx), job.ID, "The server could not prepare this job: "+err.Error())
		return nil, nil
	}
	if err := s.advance(context.WithoutCancel(ctx), job.RunID); err != nil {
		s.log.Warn("advance run", "run_id", job.RunID, "err", err)
	}
	s.reportRun(ctx, job.RunID)
	return task, nil
}

// buildTask is the task of a claimed job.
func (s *Service) buildTask(ctx context.Context, d *Deps, job dbgen.ActionsJob, rn dbgen.ActionsRunner, token string) (*runnerv1.Task, error) {
	run, err := s.q.GetActionsRun(ctx, job.RunID)
	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}
	repo, err := d.Repos.GetByID(ctx, system, job.RepoID)
	if err != nil {
		return nil, fmt.Errorf("get repository: %w", err)
	}
	extra := decodeExtra(job.Inputs)
	actorID := run.TriggerActorID
	if !actorID.Valid {
		actorID = run.ActorID
	}
	gh := s.githubCtx(run, repo, s.actorName(ctx, actorID, run.SystemActor))
	gh.Token = token
	gh.Job = strings.TrimPrefix(job.JobKey, extra.Prefix)
	gh.JobName = job.Name
	if len(extra.Inputs) > 0 {
		gh.Event["inputs"] = extra.Inputs
	}
	ghJSON, err := json.Marshal(gh)
	if err != nil {
		return nil, fmt.Errorf("github context: %w", err)
	}
	var ghMap map[string]any
	if err := json.Unmarshal(ghJSON, &ghMap); err != nil {
		return nil, fmt.Errorf("github context: %w", err)
	}
	ghStruct, err := structpb.NewStruct(ghMap)
	if err != nil {
		return nil, fmt.Errorf("github context: %w", err)
	}

	vars, err := s.variables(ctx, repo, job.Environment)
	if err != nil {
		return nil, err
	}
	secrets, err := s.jobSecrets(ctx, run, repo, job, extra, vars)
	if err != nil {
		return nil, err
	}
	secrets["GITHUB_TOKEN"] = token
	s.masks.Store(job.ID, slices.Collect(maps.Values(secrets)))

	rows, err := s.q.ListActionsJobs(ctx, dbgen.ListActionsJobsParams{RunID: run.ID, Attempt: job.Attempt})
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	byKey := map[string][]dbgen.ActionsJob{}
	for _, r := range rows {
		byKey[r.JobKey] = append(byKey[r.JobKey], r)
	}
	needs := map[string]*runnerv1.TaskNeed{}
	for _, n := range job.Needs {
		res, _ := aggregate(byKey[n])
		needs[strings.TrimPrefix(n, extra.Prefix)] = &runnerv1.TaskNeed{Outputs: mergedOutputs(byKey[n]), Result: protoResult(res)}
	}

	timeout := s.taskTimeout(job)
	rt, err := signRuntimeToken(s.jwtKey, repo.ID, run.ID, job.ID, s.now(),
		time.Duration(timeout)*time.Minute+runtimeTokenGrace)
	if err != nil {
		return nil, err
	}
	actionsURL := "https://github.com"
	if s.cfg.DefaultActionsURL == "mirror-only" {
		actionsURL = s.public
	}
	return &runnerv1.Task{Id: job.ID.String(), WorkflowPayload: job.Payload, Context: ghStruct, Secrets: secrets,
		Vars: vars, Needs: needs, Token: token,
		RuntimeUrl: s.public + "/api/actions/runtime/", ResultsUrl: s.public + "/api/actions/results/",
		CacheUrl: s.public + "/api/actions/cache/", TimeoutMinutes: timeout, Label: job.Label, Attempt: job.Attempt,
		RuntimeToken: rt, ActionsUrl: actionsURL, BuildCache: s.jobBuildCache(ctx, run, repo, job, rn)}, nil
}

// jobSecrets resolves the stored secrets of a job and passes them through
// the secrets: of the reusable workflow calls above it.
func (s *Service) jobSecrets(ctx context.Context, run dbgen.ActionsRun, repo repos.Repo, job dbgen.ActionsJob,
	extra jobExtra, vars map[string]string) (map[string]string, error) {
	out, err := s.secrets(ctx, run, repo, job.Environment)
	if err != nil {
		return nil, err
	}
	gh := s.githubCtx(run, repo, "")
	for _, lvl := range extra.Secrets {
		if lvl.Inherit {
			continue
		}
		ec := &exprCtx{github: gh, vars: vars, secrets: out}
		next := map[string]string{}
		for k, expr := range lvl.Map {
			v, err := ec.interpolate(expr)
			if err != nil {
				s.log.Warn("reusable workflow secret", "job_id", job.ID, "secret", k, "err", err)
				continue
			}
			next[k] = v
		}
		out = next
	}
	return out, nil
}

// taskTimeout is the timeout in minutes a runner enforces on job: its
// timeout-minutes, bounded by the instance maximum.
func (s *Service) taskTimeout(job dbgen.ActionsJob) int32 {
	timeout := job.TimeoutMinutes
	if timeout <= 0 || timeout > s.maxTimeoutMinutes() {
		timeout = s.maxTimeoutMinutes()
	}
	return timeout
}

// ranOutOfTime reports whether job has run for its whole timeout. A runner
// stops a job at its timeout and reports it as a failure (the runner
// protocol has no timed out result), counting from when it starts the job,
// which is after started_at.
func (s *Service) ranOutOfTime(job dbgen.ActionsJob) bool {
	if !job.StartedAt.Valid {
		return false
	}
	limit := time.Duration(s.taskTimeout(job)) * time.Minute
	return !s.now().Before(job.StartedAt.Time.Add(limit))
}

func protoResult(c string) runnerv1.Result {
	switch c {
	case "success":
		return runnerv1.Result_RESULT_SUCCESS
	case "failure", "timed_out":
		return runnerv1.Result_RESULT_FAILURE
	case "cancelled":
		return runnerv1.Result_RESULT_CANCELLED
	case "skipped":
		return runnerv1.Result_RESULT_SKIPPED
	}
	return runnerv1.Result_RESULT_UNSPECIFIED
}

func conclusionOf(r runnerv1.Result) string {
	switch r {
	case runnerv1.Result_RESULT_SUCCESS:
		return "success"
	case runnerv1.Result_RESULT_FAILURE:
		return "failure"
	case runnerv1.Result_RESULT_CANCELLED:
		return "cancelled"
	case runnerv1.Result_RESULT_SKIPPED:
		return "skipped"
	}
	return ""
}

func pbTime(t *timestamppb.Timestamp) time.Time {
	if t == nil || (t.GetSeconds() == 0 && t.GetNanos() == 0) {
		return time.Time{}
	}
	return t.AsTime()
}

// ownJob loads a job the runner is (or was) running.
func (r *RunnerService) ownJob(ctx context.Context, rn dbgen.ActionsRunner, id string) (dbgen.ActionsJob, error) {
	jobID, err := uuid.Parse(id)
	if err != nil {
		return dbgen.ActionsJob{}, badRequest("invalid task id")
	}
	job, err := r.s.q.GetActionsJob(ctx, jobID)
	if isNoRows(err) || (err == nil && job.RunnerID.UUID != rn.ID) {
		return dbgen.ActionsJob{}, connect.NewError(connect.CodeNotFound, errors.New("unknown task"))
	}
	if err != nil {
		return dbgen.ActionsJob{}, internalErr(r.s, "get job", err)
	}
	return job, nil
}

const (
	maxSteps   = 1000
	maxOutputs = 256
	// maxStepSummary bounds the summary of one step, as on GitHub.
	maxStepSummary = 1 << 20
	// maxSummaries bounds the summaries kept for one job, and the ones
	// returned for a run.
	maxSummaries = 8 << 20
)

// saveSummaries stores the step summaries of an update, secrets masked.
func (r *RunnerService) saveSummaries(ctx context.Context, job dbgen.ActionsJob, list []*runnerv1.StepSummary) error {
	if len(list) == 0 || job.LogExpiredAt.Valid {
		return nil
	}
	mask := r.s.masker(job.ID)
	for _, sm := range list {
		if sm.GetStepIndex() < 0 || sm.GetStepIndex() >= maxSteps {
			continue
		}
		text := sm.GetContent()
		if mask != nil {
			text = mask.Replace(text)
		}
		if err := r.s.q.UpsertActionsStepSummary(ctx, dbgen.UpsertActionsStepSummaryParams{JobID: job.ID, Idx: sm.GetStepIndex(),
			Content: truncate(printable(text), maxStepSummary), MaxBytes: maxSummaries}); err != nil {
			return internalErr(r.s, "store step summary", err)
		}
	}
	return nil
}

// UpdateTask stores the job and step state.
func (r *RunnerService) UpdateTask(ctx context.Context, req *connect.Request[runnerv1.UpdateTaskRequest]) (*connect.Response[runnerv1.UpdateTaskResponse], error) {
	rn, err := r.runner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	s := r.s
	st := req.Msg.GetState()
	if st == nil {
		return nil, badRequest("state is required")
	}
	job, err := r.ownJob(ctx, rn, st.GetId())
	if err != nil {
		return nil, err
	}
	if len(st.GetSteps()) > maxSteps || len(req.Msg.GetOutputs()) > maxOutputs || len(req.Msg.GetSummaries()) > maxSteps {
		return nil, badRequest("too many steps, outputs or summaries")
	}
	for _, step := range st.GetSteps() {
		if step.GetIndex() < 0 {
			continue
		}
		p := dbgen.UpsertActionsStepParams{JobID: job.ID, Idx: step.GetIndex(), Name: truncate(printable(step.GetName()), 1024),
			Status: "queued", LogIndex: max(step.GetLogIndex(), 0), LogLength: max(step.GetLogLength(), 0),
			StartedAt: ts(pbTime(step.GetStartedAt())), CompletedAt: ts(pbTime(step.GetStoppedAt()))}
		if c := conclusionOf(step.GetResult()); c != "" {
			p.Status, p.Conclusion = "completed", c
		} else if p.StartedAt.Valid {
			p.Status, p.CompletedAt.Valid = "in_progress", false
		}
		if err := s.q.UpsertActionsStep(ctx, p); err != nil {
			return nil, internalErr(s, "store step", err)
		}
	}
	if err := r.saveSummaries(ctx, job, req.Msg.GetSummaries()); err != nil {
		return nil, err
	}
	r.saveBuildCacheUse(ctx, job, req.Msg.GetBuildCache())
	stored := job.Outputs
	if outs := req.Msg.GetOutputs(); len(outs) > 0 && job.Status != "completed" {
		clean := map[string]string{}
		for k, v := range outs {
			if k == "" || len(k) > 255 {
				continue
			}
			clean[printable(k)] = truncate(printable(v), 1<<20)
		}
		b, _ := json.Marshal(clean)
		if stored, err = s.q.MergeActionsJobOutputs(ctx, dbgen.MergeActionsJobOutputsParams{Outputs: b, ID: job.ID}); err != nil {
			return nil, internalErr(s, "store outputs", err)
		}
	} else if err := s.q.TouchActionsJob(ctx, job.ID); err != nil {
		return nil, internalErr(s, "touch job", err)
	}
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(stored, &keys)
	sent := slices.Sorted(maps.Keys(keys))
	if sent == nil {
		sent = []string{}
	}
	// Every requested key counts as sent: the runner retries until it
	// sees them all, and keys dropped as invalid will never be stored.
	for k := range req.Msg.GetOutputs() {
		if !slices.Contains(sent, k) {
			sent = append(sent, k)
		}
	}
	if c := conclusionOf(st.GetResult()); c != "" && job.Status != "completed" {
		if c == "failure" && s.ranOutOfTime(job) {
			c = "timed_out"
		}
		if why := req.Msg.GetInfrastructureFailure(); c == "failure" && why != "" {
			s.loseJob(context.WithoutCancel(ctx), job.ID, "The runner "+rn.Name+" could not start this job: "+truncate(why, 1000))
		} else if err := s.completeJob(context.WithoutCancel(ctx), job.ID, c); err != nil {
			return nil, internalErr(s, "complete job", err)
		}
		s.log.Info("actions job finished", "job_id", job.ID, "run_id", job.RunID, "conclusion", c)
	}
	cancelled := job.CancelRequested || (job.Status == "completed" && conclusionOf(st.GetResult()) == "")
	return connect.NewResponse(&runnerv1.UpdateTaskResponse{Cancelled: cancelled, SentOutputs: sent}), nil
}

// UpdateLog appends log rows of a job.
func (r *RunnerService) UpdateLog(ctx context.Context, req *connect.Request[runnerv1.UpdateLogRequest]) (*connect.Response[runnerv1.UpdateLogResponse], error) {
	rn, err := r.runner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	m := req.Msg
	job, err := r.ownJob(ctx, rn, m.GetTaskId())
	if err != nil {
		return nil, err
	}
	rows := make([]logRow, 0, len(m.GetRows()))
	for _, row := range m.GetRows() {
		rows = append(rows, logRow{at: pbTime(row.GetTime()), content: row.GetContent()})
	}
	length, err := r.s.appendLog(ctx, job.ID, m.GetIndex(), rows)
	var ve *ValidationError
	if errors.As(err, &ve) {
		return nil, badRequest("%s", ve.Msg)
	}
	if err != nil {
		return nil, internalErr(r.s, "append log", err)
	}
	if m.GetNoMore() {
		r.s.enqueue(ctx, ArchiveArgs{JobID: job.ID})
	}
	return connect.NewResponse(&runnerv1.UpdateLogResponse{AckIndex: length}), nil
}

// Heartbeat keeps the runner online and lists the jobs to stop.
func (r *RunnerService) Heartbeat(ctx context.Context, req *connect.Request[runnerv1.HeartbeatRequest]) (*connect.Response[runnerv1.HeartbeatResponse], error) {
	rn, err := r.runner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if c := clampCapacity(req.Msg.GetCapacity()); c > 0 && c != rn.Capacity {
		if err := r.s.q.SetActionsRunnerCapacity(ctx, dbgen.SetActionsRunnerCapacityParams{Capacity: c, ID: rn.ID}); err != nil {
			r.s.log.Warn("runner capacity", "runner_id", rn.ID, "err", err)
		}
	}
	r.saveMetrics(ctx, rn.ID, req.Msg.GetMetrics())
	rn = r.saveBuildCaches(ctx, rn, req.Msg.GetBuildCache(), false)
	rn = r.failedUpdate(ctx, rn, req.Msg)
	ids := make([]uuid.UUID, 0, len(req.Msg.GetRunningTaskIds()))
	var bad []string
	for _, s := range req.Msg.GetRunningTaskIds() {
		id, err := uuid.Parse(s)
		if err != nil {
			bad = append(bad, s)
			continue
		}
		ids = append(ids, id)
	}
	out := bad
	if len(ids) > 0 {
		cancel, err := r.s.q.ListActionsJobsToCancel(ctx, dbgen.ListActionsJobsToCancelParams{Ids: ids, RunnerID: nullID(rn.ID)})
		if err != nil {
			return nil, internalErr(r.s, "jobs to cancel", err)
		}
		for _, id := range cancel {
			out = append(out, id.String())
		}
		// The jobs still running are alive.
		if err := r.s.q.TouchRunningActionsJobs(ctx, dbgen.TouchRunningActionsJobsParams{Ids: ids, RunnerID: nullID(rn.ID)}); err != nil {
			r.s.log.Warn("touch jobs", "runner_id", rn.ID, "err", err)
		}
	}
	// Jobs given to this runner that it does not know: the answer that carried
	// them, or the report of their end, got lost.
	forgotten, err := r.s.q.ListForgottenActionsJobs(ctx, dbgen.ListForgottenActionsJobsParams{RunnerID: rn.ID,
		Before: ts(r.s.now().Add(-forgottenAfter)), Running: nonNilIDs(ids)})
	if err != nil {
		return nil, internalErr(r.s, "forgotten jobs", err)
	}
	for _, id := range forgotten {
		r.s.loseJob(context.WithoutCancel(ctx), id, fmt.Sprintf("The runner %s is not running this job any more: it restarted or lost the connection.", rn.Name))
	}
	if out == nil {
		out = []string{}
	}
	return connect.NewResponse(&runnerv1.HeartbeatResponse{CancelTaskIds: out, Paused: rn.Paused, Update: protoUpdate(rn),
		BuildCache: r.buildCacheRules(ctx, rn)}), nil
}

func nonNilIDs(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// clampCapacity bounds a capacity reported by a runner (0 = unknown).
func clampCapacity(c int32) int32 { return min(max(c, 0), 1024) }

// Deregister removes the calling runner (ervisio-runner deregister, run by
// the uninstaller). Its running jobs fail at the next sweep.
func (r *RunnerService) Deregister(ctx context.Context, req *connect.Request[runnerv1.DeregisterRequest]) (*connect.Response[runnerv1.DeregisterResponse], error) {
	rn, err := r.runner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if _, err := r.s.q.DeleteActionsRunner(ctx, rn.ID); err != nil {
		return nil, internalErr(r.s, "delete runner", err)
	}
	r.s.log.Info("actions runner deregistered itself", "runner_id", rn.ID, "name", rn.Name, "scope", rn.Scope)
	return connect.NewResponse(&runnerv1.DeregisterResponse{}), nil
}

// legacyJobAPIBefore is the first runner version that sets GITHUB_API_URL
// to /api/v3 itself; older runners hardcode /api/v1.
const legacyJobAPIBefore = "1.14.2"

// LegacyJobAPI reports whether the job token belongs to a job whose runner
// predates legacyJobAPIBefore. Anything unknown (no job, no runner, a
// development or unparsable version, a database error) answers false.
func (s *Service) LegacyJobAPI(ctx context.Context, token string) bool {
	version, err := s.q.GetActionsRunnerVersionByJobToken(ctx, auth.HashToken(token))
	if err != nil {
		if !isNoRows(err) {
			s.log.Warn("job token runner version", "err", err)
		}
		return false
	}
	return olderVersion(version, legacyJobAPIBefore)
}

// LookupJobToken authenticates a job token (auth.JobTokenLookup): the
// caller acts on the repository of the job only.
func (s *Service) LookupJobToken(ctx context.Context, token string) (auth.Principal, error) {
	row, err := s.q.GetActionsJobByToken(ctx, auth.HashToken(token))
	if isNoRows(err) {
		return auth.Principal{}, auth.ErrNoToken
	}
	if err != nil {
		return auth.Principal{}, fmt.Errorf("get job token: %w", err)
	}
	perms := jobPermissions(row.Permissions)
	contents, packages := perms.of("contents"), perms.of("packages")
	if row.Fork {
		// Fork pull requests get a read-only token.
		if contents == "write" {
			contents = "read"
		}
		if packages == "write" {
			packages = "read"
		}
	}
	grant := &auth.RepoGrant{RepoID: row.RepoID, Permission: "read", JobID: row.ID}
	var scopes []string
	switch contents {
	case "write":
		grant.Permission = "write"
		scopes = append(scopes, auth.ScopeReadRepo, auth.ScopeWriteRepo)
	case "read":
		scopes = append(scopes, auth.ScopeReadRepo)
	default:
		grant.Permission = "none"
	}
	switch packages {
	case "write":
		scopes = append(scopes, auth.ScopeReadPackages, auth.ScopeWritePackages)
	case "read":
		scopes = append(scopes, auth.ScopeReadPackages)
	}
	return auth.Principal{Username: bots.ActionsLogin, Role: auth.RoleUser, Method: auth.MethodToken, Scopes: scopes,
		Grant: grant}, nil
}

// ---- runner administration ----

// Runner is a registered runner as shown to users.
type Runner struct {
	ID    uuid.UUID
	Name  string
	Scope string
	// Labels are declared by the runner (name:docker://image, name:host);
	// CustomLabels are set by an administrator; AutoLabels are derived
	// from the resource report (size-*, gpu, kvm).
	Labels       []string
	CustomLabels []string
	AutoLabels   []string
	Version      string
	Ephemeral    bool
	Online       bool
	Busy         bool
	Paused       bool
	// Status is offline, paused, idle, online (running below capacity)
	// or busy (every slot taken).
	Status string
	// Running is the number of jobs running now; Capacity is what the
	// runner reported (0 when unknown).
	Running    int
	Capacity   int
	LastSeenAt *time.Time
	CreatedAt  time.Time
	// Metrics is the latest resource report (nil before the first one).
	Metrics *RunnerMetrics
	// Jobs are the jobs running now, oldest first.
	Jobs []RunnerJob
	// UpdateAvailable: the runner is older than the server. UpdatePending:
	// an update to UpdateVersion was requested. UpdateError is the last
	// reported failure. SelfUpdate: the runner can update itself.
	UpdateAvailable bool
	UpdatePending   bool
	UpdateVersion   string
	UpdateError     string
	SelfUpdate      bool
	// UpdatePinned: left out of the automatic updates.
	UpdatePinned bool
	// UpdateMode is how it gets a new version (UpdateSelf…); UpdateCommand
	// is what to run on its machine for UpdateByCommand.
	UpdateMode    string
	UpdateCommand string
	// Wake is the on-demand start (nil when none is set).
	Wake *RunnerWake
	// BuildCache is what the runner keeps between jobs (nil for versions
	// without the build cache).
	BuildCache *RunnerBuildCache
}

func (s *Service) runnerFrom(ctx context.Context, rn dbgen.ActionsRunner, running int) Runner {
	out := Runner{ID: rn.ID, Name: rn.Name, Scope: s.runnerScope(ctx, rn.Scope, rn.OwnerID, rn.RepoID),
		Labels: rn.RawLabels, CustomLabels: rn.CustomLabels, AutoLabels: rn.AutoLabels,
		Version: rn.Version, Ephemeral: rn.Ephemeral, CreatedAt: rn.CreatedAt.Time,
		Busy: running > 0, Paused: rn.Paused, Running: running, Capacity: int(rn.Capacity), Metrics: runnerMetrics(rn)}
	out.BuildCache = runnerBuildCache(rn)
	s.updateFields(&out, rn)
	wakeFields(&out, rn)
	if rn.LastSeenAt.Valid {
		t := rn.LastSeenAt.Time
		out.LastSeenAt = &t
		out.Online = s.online(rn)
	}
	switch {
	case !out.Online:
		out.Status = "offline"
	case rn.Paused:
		out.Status = "paused"
	case running == 0:
		out.Status = "idle"
	case out.Capacity > 0 && running < out.Capacity:
		out.Status = "online"
	default:
		out.Status = "busy"
	}
	return out
}

func runnerScopeOK(sc Scope) error {
	switch sc.kind {
	case "instance", "org", "repo":
		return nil
	case "":
		return ErrForbidden
	}
	return invalid("runners cannot be registered at the %s scope", sc.kind)
}

// ListRunners lists the runners registered at a scope; who decides which
// running jobs show their repository.
func (s *Service) ListRunners(ctx context.Context, who auth.Principal, sc Scope) ([]Runner, error) {
	if err := runnerScopeOK(sc); err != nil {
		return nil, err
	}
	owner, repo := sc.params()
	rows, err := s.q.ListActionsRunners(ctx, dbgen.ListActionsRunnersParams{Scope: sc.kind, OwnerID: owner, RepoID: repo})
	if err != nil {
		return nil, fmt.Errorf("list runners: %w", err)
	}
	return s.runnersFrom(ctx, who, rows)
}

// ListRepoRunners lists every runner that can take the jobs of a
// repository (its own, its owner's and the instance runners).
func (s *Service) ListRepoRunners(ctx context.Context, who auth.Principal, sc Scope) ([]Runner, error) {
	if sc.kind != "repo" {
		return nil, invalid("not a repository scope")
	}
	d, err := s.d()
	if err != nil {
		return nil, err
	}
	repo, err := d.Repos.GetByID(ctx, system, sc.repoID)
	if err != nil {
		return nil, fmt.Errorf("get repository: %w", err)
	}
	rows, err := s.q.ListActionsRunnersForRepo(ctx, dbgen.ListActionsRunnersForRepoParams{OwnerID: nullID(repo.OwnerID), RepoID: nullID(repo.ID)})
	if err != nil {
		return nil, fmt.Errorf("list runners: %w", err)
	}
	return s.runnersFrom(ctx, who, rows)
}

// scopedRunner returns runner id when it is registered at sc.
func (s *Service) scopedRunner(ctx context.Context, sc Scope, id uuid.UUID) (dbgen.ActionsRunner, error) {
	if err := runnerScopeOK(sc); err != nil {
		return dbgen.ActionsRunner{}, err
	}
	rn, err := s.q.GetActionsRunner(ctx, id)
	if isNoRows(err) {
		return dbgen.ActionsRunner{}, ErrNotFound
	}
	if err != nil {
		return dbgen.ActionsRunner{}, fmt.Errorf("get runner: %w", err)
	}
	owner, repo := sc.params()
	if rn.Scope != sc.kind || rn.OwnerID != owner || rn.RepoID != repo {
		return dbgen.ActionsRunner{}, ErrNotFound
	}
	return rn, nil
}

// Audit actions of runner administration.
const (
	ActionRunnerPaused    = "actions.runner_paused"
	ActionRunnerResumed   = "actions.runner_resumed"
	ActionRunnerLabelsSet = "actions.runner_labels_set"
)

// SetRunnerLabels replaces the custom labels of a runner registered at a
// scope. They are kept across restarts of the runner and count like the
// labels it declares when jobs are matched.
func (s *Service) SetRunnerLabels(ctx context.Context, who auth.Principal, sc Scope, id uuid.UUID, labels []string, ip string) (Runner, error) {
	if _, err := s.scopedRunner(ctx, sc, id); err != nil {
		return Runner{}, err
	}
	names, err := labelNames(labels)
	if err != nil {
		return Runner{}, err
	}
	var rn dbgen.ActionsRunner
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		var err error
		if rn, err = q.SetActionsRunnerCustomLabels(ctx, dbgen.SetActionsRunnerCustomLabelsParams{CustomLabels: names, ID: id}); err != nil {
			return fmt.Errorf("set runner labels: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: who.UserID, Action: ActionRunnerLabelsSet, TargetType: "actions_runner",
			TargetID: id.String(), IP: ip, OrgID: sc.auditOrg(),
			Data: map[string]any{"name": rn.Name, "scope": sc.label, "labels": names}})
	})
	if isNoRows(err) {
		return Runner{}, ErrNotFound
	}
	if err != nil {
		return Runner{}, err
	}
	s.log.Info("actions runner labels set", "runner_id", id, "labels", names, "by", who.Username)
	// A runner may now match queued jobs.
	s.hub.fireTasks()
	list, err := s.runnersFrom(ctx, who, []dbgen.ActionsRunner{rn})
	if err != nil {
		return Runner{}, err
	}
	return list[0], nil
}

// SetRunnerPaused pauses or resumes a runner registered at a scope. A
// paused runner finishes its jobs and gets no new ones.
func (s *Service) SetRunnerPaused(ctx context.Context, who auth.Principal, sc Scope, id uuid.UUID, paused bool, ip string) (Runner, error) {
	if _, err := s.scopedRunner(ctx, sc, id); err != nil {
		return Runner{}, err
	}
	var rn dbgen.ActionsRunner
	action := ActionRunnerResumed
	if paused {
		action = ActionRunnerPaused
	}
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		var err error
		if rn, err = q.SetActionsRunnerPaused(ctx, dbgen.SetActionsRunnerPausedParams{Paused: paused, ID: id}); err != nil {
			return fmt.Errorf("pause runner: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: who.UserID, Action: action, TargetType: "actions_runner",
			TargetID: id.String(), IP: ip, OrgID: sc.auditOrg(), Data: map[string]any{"name": rn.Name, "scope": sc.label}})
	})
	if isNoRows(err) {
		return Runner{}, ErrNotFound
	}
	if err != nil {
		return Runner{}, err
	}
	s.log.Info("actions runner paused", "runner_id", id, "paused", paused, "by", who.Username)
	// Wake the long polls: a paused runner stops claiming, a resumed one
	// looks for work at once.
	s.hub.fireTasks()
	list, err := s.runnersFrom(ctx, who, []dbgen.ActionsRunner{rn})
	if err != nil {
		return Runner{}, err
	}
	return list[0], nil
}

// auditOrg is the namespace whose audit log shows events of an org scope.
func (s Scope) auditOrg() uuid.UUID {
	if s.kind == "org" {
		return s.ownerID
	}
	return uuid.Nil
}

// DeleteRunner removes a runner registered at a scope; its running jobs
// fail at the next sweep.
func (s *Service) DeleteRunner(ctx context.Context, sc Scope, id uuid.UUID) error {
	if _, err := s.scopedRunner(ctx, sc, id); err != nil {
		return err
	}
	n, err := s.q.DeleteActionsRunner(ctx, id)
	if err != nil {
		return fmt.Errorf("delete runner: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	s.log.Info("actions runner deleted", "runner_id", id, "scope", sc.label)
	return nil
}

// RegistrationToken is a new runner registration token.
type RegistrationToken struct {
	// Token is the errt_… secret, shown only once.
	Token     string
	Scope     string
	ExpiresAt time.Time
}

// CreateRegistrationToken issues a registration token for a scope.
func (s *Service) CreateRegistrationToken(ctx context.Context, who auth.Principal, sc Scope) (RegistrationToken, error) {
	if err := runnerScopeOK(sc); err != nil {
		return RegistrationToken{}, err
	}
	ttl := time.Duration(s.cfg.RegistrationTokenTTL)
	if ttl <= 0 {
		ttl = defaultRegistrationTTL
	}
	id, err := uuid.NewV7()
	if err != nil {
		return RegistrationToken{}, fmt.Errorf("token id: %w", err)
	}
	tok, hash := newSecretToken(RegistrationTokenPrefix)
	exp := s.now().Add(ttl)
	owner, repo := sc.params()
	if _, err := s.q.InsertActionsRegistrationToken(ctx, dbgen.InsertActionsRegistrationTokenParams{ID: id,
		TokenHash: hash, Scope: sc.kind, OwnerID: owner, RepoID: repo, CreatedBy: nullID(who.UserID),
		ExpiresAt: ts(exp), SingleUse: false}); err != nil {
		return RegistrationToken{}, fmt.Errorf("insert registration token: %w", err)
	}
	s.log.Info("actions registration token created", "scope", sc.label, "by", who.Username)
	return RegistrationToken{Token: tok, Scope: sc.label, ExpiresAt: exp}, nil
}
