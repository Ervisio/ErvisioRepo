package runner

import (
	"archive/tar"
	"context"
	"io"
	"maps"
	"path"
	"runtime"
	"strings"
	"time"

	"gitea.com/gitea/runner/act/common"
	"gitea.com/gitea/runner/act/container"
	"gitea.com/gitea/runner/act/lookpath"
)

// Ervisio patches (see third_party/gitea-runner/PATCHES.md).

const (
	// ervisioAPIPath is ErvisioRepo's GitHub-compatible REST API.
	ervisioAPIPath = "/api/v3"
	// ervisioGraphQLPath is ErvisioRepo's GitHub-compatible GraphQL API.
	ervisioGraphQLPath = "/api/graphql"
)

// serverEnvKeys are the variables withGithubEnv forces on every step and
// that a step's own env: may override.
var serverEnvKeys = []string{"GITHUB_SERVER_URL", "GITHUB_API_URL", "GITHUB_GRAPHQL_URL"}

// githubArtifactActions are the actions/* repos built on @actions/artifact.
var githubArtifactActions = map[string]bool{
	"upload-artifact":   true,
	"download-artifact": true,
}

// Hooks lets the runner act at some points of a job (build cache). Every
// function may be nil and none can fail the job. They run on the context
// of the job, which may be cancelled.
type Hooks struct {
	// Starting runs before the environment of the job is created: a container
	// whose image is here already, or the host. It may add volumes to c.
	Starting func(ctx context.Context, c *JobEnvironment)
	// BeforeStep and AfterStep run around the main part of every step, also
	// those of composite actions; uses is what the step uses, "" for run, and
	// env its environment with the inputs (INPUT_<NAME>).
	BeforeStep func(ctx context.Context, uses string, env map[string]string)
	AfterStep  func(ctx context.Context, uses string)
	// Ended runs once the steps are done and the container still exists.
	Ended func(ctx context.Context, failed bool)
	// Stopped runs once the programs of the job are gone and its workspace
	// still exists.
	Stopped func(ctx context.Context)
	// Cancelled reports whether the job was cancelled or ran out of time: on
	// the host everything it started is then stopped.
	Cancelled func() bool
}

// JobEnvironment describes where a job is about to run.
type JobEnvironment struct {
	// Container is the name of the container and of the volume that holds
	// its workspace, "" on the host.
	Container string
	Image     string
	Options   string
	Workspace string
	// Env are the variables of the workflow and of the job, before their
	// expressions are evaluated.
	Env map[string]string
	// Mounted are the folders that are volumes already.
	Mounted []string
	// Volumes are mounted in the job container only: name → folder.
	Volumes map[string]string
}

func (h *Hooks) starting(ctx context.Context, c *JobEnvironment) {
	if h != nil && h.Starting != nil {
		h.Starting(ctx, c)
	}
}

func (h *Hooks) beforeStep(ctx context.Context, stage stepStage, uses string, env map[string]string) {
	if h != nil && h.BeforeStep != nil && stage == stepStageMain {
		h.BeforeStep(ctx, uses, env)
	}
}

func (h *Hooks) afterStep(ctx context.Context, stage stepStage, uses string) {
	if h != nil && h.AfterStep != nil && stage == stepStageMain {
		h.AfterStep(ctx, uses)
	}
}

func (h *Hooks) ended(ctx context.Context, failed bool) {
	if h != nil && h.Ended != nil {
		h.Ended(ctx, failed)
	}
}

func (h *Hooks) cancelled() bool { return h != nil && h.Cancelled != nil && h.Cancelled() }

// stopped may take longer than the minute a clean-up has: it returns a new
// context for the rest of it.
func (h *Hooks) stopped(ctx context.Context) (context.Context, context.CancelFunc) {
	if h == nil || h.Stopped == nil {
		return ctx, func() {}
	}
	h.Stopped(ctx)
	return context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
}

// StepSummaryField is the field of the log entry that carries the Markdown a
// step wrote to GITHUB_STEP_SUMMARY; the entry also has the stepNumber of
// the job step it belongs to.
const StepSummaryField = "stepSummary"

// maxStepSummary bounds the summary of one step, as on GitHub.
const maxStepSummary = 1 << 20

// collectStepSummary hands the summary of the step that just ran to the
// logger hooks. Every step gets a new, empty file, and the steps of a
// composite action write to the same one as the action: once read, the file
// is emptied so that nothing is reported twice.
func collectStepSummary(ctx context.Context, rc *RunContext, name string) {
	dir := rc.JobContainer.GetActPath()
	r, err := rc.JobContainer.GetContainerArchive(ctx, path.Join(dir, name))
	if err != nil {
		return
	}
	defer r.Close()
	tr := tar.NewReader(r)
	if _, err := tr.Next(); err != nil {
		return
	}
	text, err := io.ReadAll(io.LimitReader(tr, maxStepSummary))
	if err != nil || len(text) == 0 {
		return
	}
	common.Logger(ctx).WithField(StepSummaryField, string(text)).Debug("step summary")
	_ = rc.JobContainer.Copy(dir, &container.FileEntry{Name: name, Mode: 0o666})(ctx)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// keepStepServerEnv returns the server URL variables the step sets in its
// own env:, with the values already interpolated by setupEnv.
func keepStepServerEnv(step actionStep) map[string]string {
	declared := step.getStepModel().Environment()
	env := *step.getEnv()
	kept := map[string]string{}
	for _, k := range serverEnvKeys {
		if _, ok := declared[k]; ok {
			kept[k] = env[k]
		}
	}
	return kept
}

// applyServerEnv restores the step's explicit server URLs after
// withGithubEnv and points the artifact actions at github.com.
//
// @actions/artifact v2 (upload-artifact / download-artifact v4+) calls
// isGhes() on GITHUB_SERVER_URL and throws GHESNotSupportedError for any
// host other than github.com, *.ghe.com or *.localhost. It never uses that
// URL afterwards: the twirp calls go to ACTIONS_RESULTS_URL with
// ACTIONS_RUNTIME_TOKEN, both served by ErvisioRepo, so claiming
// github.com only gets past the check.
func applyServerEnv(env, kept map[string]string, ra *remoteAction) {
	if ra != nil && strings.EqualFold(ra.Org, "actions") && githubArtifactActions[strings.ToLower(ra.Repo)] {
		env["GITHUB_SERVER_URL"] = "https://github.com"
	}
	for k, v := range kept {
		env[k] = v
	}
}

// toolCacheVolume is the docker volume holding /opt/hostedtoolcache. The
// runner gives each of its job slots its own volume: setup-* actions delete
// and rewrite a tool's directory while caching it, which breaks a parallel
// job already using that tool.
func (rc *RunContext) toolCacheVolume() string {
	return firstNonEmpty(rc.Config.ToolCacheVolume, "act-toolcache")
}

// pwshFallback runs `shell: pwsh` steps of a Windows host job with Windows
// PowerShell when PowerShell 7 is not installed, as the default shell
// already does. GitHub's images have pwsh; most self-hosted machines don't.
func (sr *stepRun) pwshFallback(ctx context.Context) {
	rc := sr.RunContext
	if sr.Step.Shell != "pwsh" || runtime.GOOS != "windows" {
		return
	}
	if _, ok := rc.JobContainer.(*container.HostEnvironment); !ok {
		return
	}
	lenv := &localEnv{env: maps.Clone(sr.env)}
	if lenv.env == nil {
		lenv.env = map[string]string{}
	}
	rc.ApplyExtraPath(ctx, &lenv.env)
	if _, err := lookpath.LookPath2("pwsh", lenv); err != nil {
		sr.Step.Shell = "powershell"
	}
}
