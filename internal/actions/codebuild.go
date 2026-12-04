package actions

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/actions/codebuild"
	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// AWS CodeBuild as a reserve of runners (migration 00620). When a queued
// job waited overflow_after seconds for a self-hosted runner, or asked for
// a codebuild label (runs-on: codebuild, codebuild-large, …), the server
// starts one CodeBuild build for it. The build downloads ervisio-runner of
// the server version and registers it as an ephemeral runner bound to that
// job (registration token and runner carry job_id), so it takes that job
// and nothing else, then exits. Builds whose job went elsewhere are
// stopped; failed starts are retried once.

const (
	cbInterval = 15 * time.Second
	// cbMaxAttempts failed starts per job, then the job is left to the
	// self-hosted runners.
	cbMaxAttempts = 2
	cbTokenTTL    = time.Hour
	// cbQueuedMinutes is how long CodeBuild may keep a build in its own
	// queue (account concurrency) before giving up.
	cbQueuedMinutes = 30
	// cbIdleShutdown stops a runner that got no job (fallback: the server
	// stops such builds itself).
	cbIdleShutdown = "10m"
	// cbStartGrace: a build row still without a CodeBuild id after this
	// long belongs to a start that was cut off.
	cbStartGrace = 2 * time.Minute
	// cbUnusedRunner: a bound runner without its job, silent this long, is
	// removed.
	cbUnusedRunner   = 10 * time.Minute
	cbPauseThrottled = 60
	cbPauseError     = 300
	cbDataDir        = "/tmp/ervisio-runner/data"
	cbLabel          = "codebuild"
	cbMaxLabels      = 20
)

// Audit actions of the CodeBuild reserve.
const (
	ActionCodeBuildSet     = "actions.codebuild_set"
	ActionCodeBuildRemoved = "actions.codebuild_removed"
)

// CodeBuildSizes are the sizes in order, with the CodeBuild compute type.
var CodeBuildSizes = []string{"small", "medium", "large", "xlarge", "2xlarge"}

var cbComputeTypes = map[string]string{
	"small":   "BUILD_GENERAL1_SMALL",
	"medium":  "BUILD_GENERAL1_MEDIUM",
	"large":   "BUILD_GENERAL1_LARGE",
	"xlarge":  "BUILD_GENERAL1_XLARGE",
	"2xlarge": "BUILD_GENERAL1_2XLARGE",
}

// cbDefaultLabels are the labels ervisio-runner has by default on Linux
// x86_64 (internal/runner/config DefaultLabels/HostLabels): they are not
// passed again, or a bare name would replace the mapped image.
var (
	cbDockerDefaults = []string{"ubuntu-latest", "ubuntu-24.04", "ubuntu-22.04", "self-hosted", "linux", "x64"}
	cbHostDefaults   = []string{"self-hosted", "linux", "x64"}
)

var (
	cbLabelRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	cbImageRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9./:@_-]{0,254}$`)
	cbVersionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	cbSecretRe  = regexp.MustCompile(`^[A-Za-z0-9/+=]{16,128}$`)
)

// cbBuildspec runs the runner in the build. Every value comes from the
// environment of the build; the runner reads its ERVISIO_RUNNER_* values.
const cbBuildspec = `version: 0.2
phases:
  build:
    commands:
      - |
        set -eu
        case "$(uname -m)" in
          x86_64) arch=amd64 ;;
          aarch64) arch=arm64 ;;
          *) echo "unsupported machine $(uname -m)"; exit 1 ;;
        esac
        ver="$ERVISIO_RUNNER_VERSION"
        asset="ervisio-runner_${ver}_linux_${arch}.tar.gz"
        work=/tmp/ervisio-runner
        mkdir -p "$work/data"
        cd "$work"
        curl -fsSL --retry 3 -o "$asset" "$ERVISIO_RUNNER_RELEASES$ver/$asset"
        curl -fsSL --retry 3 -o checksums.txt "$ERVISIO_RUNNER_RELEASES$ver/ervisio-runner_${ver}_checksums.txt"
        grep "  $asset\$" checksums.txt | sha256sum -c -
        tar -xzf "$asset" ervisio-runner
        if [ "$ERVISIO_RUNNER_HOST" != "true" ] && ! docker info >/dev/null 2>&1; then
          nohup dockerd >/tmp/dockerd.log 2>&1 &
          timeout 60 sh -c 'until docker info >/dev/null 2>&1; do sleep 1; done'
        fi
        ./ervisio-runner daemon --config "$work/config.toml"
`

// CodeBuild is the reserve configuration as shown to admins. The secret
// access key is write-only.
type CodeBuild struct {
	Configured     bool
	Enabled        bool
	Region         string
	Project        string
	AccessKeyID    string
	HasSecret      bool
	DefaultSize    string
	Sizes          []string
	Overflow       bool
	OverflowAfter  int
	OverflowLabels []string
	MaxBuilds      int
	HostMode       bool
	Image          string
	RunnerVersion  string
	LiveBuilds     int
	PausedUntil    *time.Time
	LastError      string
	LastErrorAt    *time.Time
	UpdatedAt      *time.Time
}

// CodeBuildInput replaces the configuration. A nil SecretKey keeps the
// stored one.
type CodeBuildInput struct {
	Enabled        bool
	Region         string
	Project        string
	AccessKeyID    string
	SecretKey      *string
	DefaultSize    string
	Sizes          []string
	Overflow       bool
	OverflowAfter  int
	OverflowLabels []string
	MaxBuilds      int
	HostMode       bool
	Image          string
	RunnerVersion  string
}

// CodeBuildTest is the outcome of a connection test.
type CodeBuildTest struct {
	OK              bool
	Message         string
	EnvironmentType string
	Image           string
	ComputeType     string
	Privileged      bool
}

// CodeBuildBuild is one build started for a job.
type CodeBuildBuild struct {
	ID            uuid.UUID
	BuildID       string
	ConsoleURL    string
	Size          string
	Reason        string
	Status        string
	Claimed       bool
	Error         string
	CreatedAt     time.Time
	FinishedAt    *time.Time
	JobID         uuid.UUID
	JobName       string
	JobStatus     string
	JobConclusion string
	RunID         uuid.UUID
	RunNumber     int64
	Owner         string
	Repo          string
}

func cbAAD() []byte { return []byte("actions-codebuild") }

func cbDefaults() dbgen.ActionsCodebuild {
	return dbgen.ActionsCodebuild{DefaultSize: "medium", Sizes: []string{"small", "medium", "large"}, Overflow: true,
		OverflowAfter: 120, OverflowLabels: slices.Clone(cbDockerDefaults), MaxBuilds: 4}
}

func (s *Service) codeBuildRow(ctx context.Context) (dbgen.ActionsCodebuild, bool, error) {
	row, err := s.q.GetActionsCodeBuild(ctx)
	if isNoRows(err) {
		return cbDefaults(), false, nil
	}
	if err != nil {
		return dbgen.ActionsCodebuild{}, false, fmt.Errorf("get codebuild settings: %w", err)
	}
	return row, true, nil
}

// GetCodeBuild returns the reserve configuration (instance scope only).
func (s *Service) GetCodeBuild(ctx context.Context, sc Scope) (CodeBuild, error) {
	if sc.kind != "instance" {
		return CodeBuild{}, ErrForbidden
	}
	row, ok, err := s.codeBuildRow(ctx)
	if err != nil {
		return CodeBuild{}, err
	}
	return s.codeBuildView(ctx, row, ok)
}

func (s *Service) codeBuildView(ctx context.Context, row dbgen.ActionsCodebuild, configured bool) (CodeBuild, error) {
	live, err := s.q.CountLiveActionsCodeBuildBuilds(ctx)
	if err != nil {
		return CodeBuild{}, fmt.Errorf("count codebuild builds: %w", err)
	}
	out := CodeBuild{Configured: configured, Enabled: row.Enabled, Region: row.Region, Project: row.Project,
		AccessKeyID: row.AccessKeyID, HasSecret: len(row.SecretKey) > 0, DefaultSize: row.DefaultSize,
		Sizes: row.Sizes, Overflow: row.Overflow, OverflowAfter: int(row.OverflowAfter),
		OverflowLabels: row.OverflowLabels, MaxBuilds: int(row.MaxBuilds), HostMode: row.HostMode, Image: row.Image,
		RunnerVersion: row.RunnerVersion, LiveBuilds: int(live), LastError: row.LastError}
	if row.PausedUntil.Valid && row.PausedUntil.Time.After(s.now()) {
		t := row.PausedUntil.Time
		out.PausedUntil = &t
	}
	if row.LastErrorAt.Valid {
		t := row.LastErrorAt.Time
		out.LastErrorAt = &t
	}
	if configured {
		t := row.UpdatedAt.Time
		out.UpdatedAt = &t
	}
	return out, nil
}

func cbCleanList(in []string) []string {
	var out []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (in *CodeBuildInput) normalize() error {
	in.Region = strings.TrimSpace(in.Region)
	in.Project = strings.TrimSpace(in.Project)
	in.AccessKeyID = strings.TrimSpace(in.AccessKeyID)
	in.Image = strings.TrimSpace(in.Image)
	in.RunnerVersion = strings.TrimPrefix(strings.TrimSpace(in.RunnerVersion), "v")
	in.Sizes = cbCleanList(in.Sizes)
	in.OverflowLabels = cbCleanList(in.OverflowLabels)
	if in.Region != "" && !codebuild.ValidRegion(in.Region) {
		return invalid("invalid AWS region %q (e.g. eu-west-3)", in.Region)
	}
	if in.Project != "" && !codebuild.ValidProject(in.Project) {
		return invalid("invalid CodeBuild project name %q", in.Project)
	}
	if in.AccessKeyID != "" && !codebuild.ValidAccessKeyID(in.AccessKeyID) {
		return invalid("invalid access key id")
	}
	if len(in.Sizes) == 0 {
		return invalid("allow at least one size")
	}
	for _, sz := range in.Sizes {
		if _, ok := cbComputeTypes[sz]; !ok {
			return invalid("unknown size %q (one of %s)", sz, strings.Join(CodeBuildSizes, ", "))
		}
	}
	slices.SortFunc(in.Sizes, func(a, b string) int {
		return slices.Index(CodeBuildSizes, a) - slices.Index(CodeBuildSizes, b)
	})
	if in.DefaultSize == "" {
		in.DefaultSize = in.Sizes[0]
	}
	if !slices.Contains(in.Sizes, in.DefaultSize) {
		return invalid("the default size must be one of the allowed sizes")
	}
	if in.OverflowAfter < 0 || in.OverflowAfter > 3600 {
		return invalid("the overflow wait must be between 0 and 3600 seconds")
	}
	if len(in.OverflowLabels) > cbMaxLabels {
		return invalid("at most %d overflow labels", cbMaxLabels)
	}
	for _, l := range in.OverflowLabels {
		if !cbLabelRe.MatchString(l) {
			return invalid("invalid label %q", l)
		}
		if l == cbLabel || strings.HasPrefix(l, cbLabel+"-") {
			return invalid("the codebuild labels are added by the server: remove %q", l)
		}
	}
	if in.Overflow && len(in.OverflowLabels) == 0 {
		return invalid("overflow needs at least one label")
	}
	if in.MaxBuilds < 1 || in.MaxBuilds > 100 {
		return invalid("the maximum of builds must be between 1 and 100")
	}
	if in.Image != "" && !cbImageRe.MatchString(in.Image) {
		return invalid("invalid image name")
	}
	if in.RunnerVersion != "" && !cbVersionRe.MatchString(in.RunnerVersion) {
		return invalid("the runner version must be x.y.z")
	}
	return nil
}

// SetCodeBuild replaces the reserve configuration.
func (s *Service) SetCodeBuild(ctx context.Context, who auth.Principal, sc Scope, in CodeBuildInput, ip string) (CodeBuild, error) {
	if sc.kind != "instance" {
		return CodeBuild{}, ErrForbidden
	}
	if err := in.normalize(); err != nil {
		return CodeBuild{}, err
	}
	cur, _, err := s.codeBuildRow(ctx)
	if err != nil {
		return CodeBuild{}, err
	}
	secret := cur.SecretKey
	if in.SecretKey != nil {
		secret = nil
		if v := strings.TrimSpace(*in.SecretKey); v != "" {
			if !cbSecretRe.MatchString(v) {
				return CodeBuild{}, invalid("invalid secret access key")
			}
			if !s.seal.ok() {
				return CodeBuild{}, fmt.Errorf("%w: %w", ErrConflict, ErrNoMasterKey)
			}
			if secret, err = s.seal.seal([]byte(v), cbAAD()); err != nil {
				return CodeBuild{}, fmt.Errorf("seal codebuild secret: %w", err)
			}
		}
	}
	if in.Enabled {
		switch {
		case in.Region == "" || in.Project == "" || in.AccessKeyID == "" || len(secret) == 0:
			return CodeBuild{}, invalid("region, project, access key id and secret access key are needed to turn it on")
		case s.public == "":
			return CodeBuild{}, fmt.Errorf("%w: the server has no public URL for the runners to reach", ErrConflict)
		}
	}
	var row dbgen.ActionsCodebuild
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		var err error
		row, err = q.UpsertActionsCodeBuild(ctx, dbgen.UpsertActionsCodeBuildParams{Enabled: in.Enabled,
			Region: in.Region, Project: in.Project, AccessKeyID: in.AccessKeyID, SecretKey: secret,
			DefaultSize: in.DefaultSize, Sizes: in.Sizes, Overflow: in.Overflow,
			OverflowAfter: int32(in.OverflowAfter), OverflowLabels: in.OverflowLabels, //nolint:gosec // checked
			MaxBuilds: int32(in.MaxBuilds), HostMode: in.HostMode, Image: in.Image, //nolint:gosec // checked
			RunnerVersion: in.RunnerVersion, UpdatedBy: nullID(who.UserID)})
		if err != nil {
			return fmt.Errorf("save codebuild settings: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: who.UserID, Action: ActionCodeBuildSet, TargetType: "actions_codebuild",
			TargetID: "instance", IP: ip, Data: map[string]any{"enabled": in.Enabled, "region": in.Region,
				"project": in.Project, "sizes": in.Sizes, "overflow": in.Overflow, "max_builds": in.MaxBuilds}})
	})
	if err != nil {
		return CodeBuild{}, err
	}
	s.log.Info("actions codebuild settings updated", "enabled", in.Enabled, "region", in.Region, "project", in.Project,
		"by", who.Username)
	if in.Enabled {
		s.hub.fireTasks()
	}
	return s.codeBuildView(ctx, row, true)
}

// DeleteCodeBuild removes the configuration and the stored key. Builds
// still running are stopped first, as far as AWS answers.
func (s *Service) DeleteCodeBuild(ctx context.Context, who auth.Principal, sc Scope, ip string) error {
	if sc.kind != "instance" {
		return ErrForbidden
	}
	row, ok, err := s.codeBuildRow(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if c, err := s.cbClient(row); err == nil {
		s.cbStopAll(ctx, c)
	}
	return s.tx(ctx, func(q *dbgen.Queries) error {
		if _, err := q.DeleteActionsCodeBuild(ctx); err != nil {
			return fmt.Errorf("delete codebuild settings: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: who.UserID, Action: ActionCodeBuildRemoved,
			TargetType: "actions_codebuild", TargetID: "instance", IP: ip})
	})
}

// TestCodeBuild checks the stored credentials against the project.
func (s *Service) TestCodeBuild(ctx context.Context, sc Scope) (CodeBuildTest, error) {
	if sc.kind != "instance" {
		return CodeBuildTest{}, ErrForbidden
	}
	row, ok, err := s.codeBuildRow(ctx)
	if err != nil {
		return CodeBuildTest{}, err
	}
	if !ok {
		return CodeBuildTest{Message: "Save the region, the project and the access key first."}, nil
	}
	c, err := s.cbClient(row)
	if err != nil {
		return CodeBuildTest{Message: err.Error()}, nil
	}
	p, err := c.GetProject(ctx, row.Project)
	if err != nil {
		return CodeBuildTest{Message: err.Error()}, nil
	}
	out := CodeBuildTest{OK: true, EnvironmentType: p.Environment.Type, Image: p.Environment.Image,
		ComputeType: p.Environment.ComputeType, Privileged: p.Environment.PrivilegedMode,
		Message: "Connected: the project exists and the key can read it."}
	if p.Environment.Type != "LINUX_CONTAINER" {
		out.Message = "Connected, but the project runs " + p.Environment.Type +
			": the runner expects a Linux x86_64 environment (LINUX_CONTAINER)."
	}
	if v, err := cbRunnerVersion(row.RunnerVersion); err != nil {
		out.Message += " " + err.Error()
	} else {
		out.Message += " Builds download ervisio-runner " + v + "."
	}
	return out, nil
}

// ListCodeBuildBuilds returns the latest builds, newest first.
func (s *Service) ListCodeBuildBuilds(ctx context.Context, sc Scope, limit int) ([]CodeBuildBuild, error) {
	if sc.kind != "instance" {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	row, _, err := s.codeBuildRow(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListActionsCodeBuildBuilds(ctx, int32(limit)) //nolint:gosec // bounded above
	if err != nil {
		return nil, fmt.Errorf("list codebuild builds: %w", err)
	}
	out := make([]CodeBuildBuild, 0, len(rows))
	for _, r := range rows {
		b := r.ActionsCodebuildBuild
		item := CodeBuildBuild{ID: b.ID, BuildID: b.BuildID, Size: b.Size, Reason: b.Reason, Status: b.Status,
			Claimed: b.Claimed, Error: b.Error, CreatedAt: b.CreatedAt.Time, JobID: b.JobID, JobName: r.JobName,
			JobStatus: r.JobStatus, JobConclusion: r.JobConclusion, RunID: r.RunID, RunNumber: r.RunNumber,
			Owner: r.OwnerName, Repo: r.RepoName}
		if b.FinishedAt.Valid {
			t := b.FinishedAt.Time
			item.FinishedAt = &t
		}
		if b.BuildID != "" && row.Region != "" {
			project, _, _ := strings.Cut(b.BuildID, ":")
			item.ConsoleURL = "https://" + row.Region + ".console.aws.amazon.com/codesuite/codebuild/projects/" +
				url.PathEscape(project) + "/build/" + url.PathEscape(b.BuildID) + "/?region=" + row.Region
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) cbClient(row dbgen.ActionsCodebuild) (*codebuild.Client, error) {
	if row.Region == "" || row.Project == "" || row.AccessKeyID == "" || len(row.SecretKey) == 0 {
		return nil, errors.New("the region, the project and the access key are not all set")
	}
	secret, err := s.seal.open(row.SecretKey, cbAAD())
	if err != nil {
		return nil, fmt.Errorf("cannot read the stored secret access key: %w", err)
	}
	return &codebuild.Client{Region: row.Region, AccessKeyID: row.AccessKeyID, SecretKey: string(secret)}, nil
}

// cbRunnerVersion is the ervisio-runner release the builds download.
func cbRunnerVersion(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if v := serverVersion(); v != "" {
		return v, nil
	}
	return "", errors.New("this server is a development build: set the runner version to a released one")
}

// CodeBuildLoop starts, follows and stops CodeBuild builds until ctx ends.
func (s *Service) CodeBuildLoop(ctx context.Context) {
	var refreshed time.Time
	for ctx.Err() == nil {
		ch := s.hub.tasksChanged()
		refresh := time.Since(refreshed) >= cbInterval
		if refresh {
			refreshed = time.Now()
		}
		s.codeBuildPass(ctx, refresh)
		t := time.NewTimer(cbInterval)
		select {
		case <-ctx.Done():
		case <-ch:
			// Let a burst settle and the self-hosted runners claim first.
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		case <-t.C:
		}
		t.Stop()
	}
}

func (s *Service) codeBuildPass(ctx context.Context, refresh bool) {
	if n, err := s.q.DeleteUnusedBoundActionsRunners(ctx, ts(s.now().Add(-cbUnusedRunner))); err != nil {
		if ctx.Err() == nil {
			s.log.Warn("delete unused codebuild runners", "err", err)
		}
	} else if n > 0 {
		s.log.Info("removed codebuild runners that got no job", "count", n)
	}
	row, ok, err := s.codeBuildRow(ctx)
	if err != nil || !ok {
		if err != nil && ctx.Err() == nil {
			s.log.Warn("codebuild settings", "err", err)
		}
		return
	}
	c, cerr := s.cbClient(row)
	if refresh {
		s.cbRefresh(ctx, c)
	}
	if !row.Enabled || cerr != nil || (row.PausedUntil.Valid && row.PausedUntil.Time.After(s.now())) {
		return
	}
	s.cbStart(ctx, c, row)
}

// cbRefresh records ended builds and stops those whose job went to another
// runner or was cancelled before the build runner took it.
func (s *Service) cbRefresh(ctx context.Context, c *codebuild.Client) {
	rows, err := s.q.ListLiveActionsCodeBuildBuilds(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("list live codebuild builds", "err", err)
		}
		return
	}
	var ids []string
	for _, b := range rows {
		if b.BuildID == "" {
			if b.CreatedAt.Time.Before(s.now().Add(-cbStartGrace)) {
				s.cbFinish(ctx, b.ID, "failed", "the build start was interrupted")
			}
			continue
		}
		ids = append(ids, b.BuildID)
	}
	if c == nil || len(ids) == 0 {
		return
	}
	found := map[string]codebuild.Build{}
	for chunk := range slices.Chunk(ids, 100) {
		builds, err := c.GetBuilds(ctx, chunk)
		if err != nil {
			s.log.Warn("read codebuild builds", "err", err)
			return
		}
		for _, b := range builds {
			found[b.ID] = b
		}
	}
	for _, b := range rows {
		if b.BuildID == "" {
			continue
		}
		bd, ok := found[b.BuildID]
		switch {
		case !ok:
			s.cbFinish(ctx, b.ID, "failed", "CodeBuild no longer knows this build")
		case bd.Done():
			status, msg := cbOutcome(bd)
			if status == "succeeded" && !b.Claimed {
				msg = "the runner ended without taking the job"
			}
			s.cbFinish(ctx, b.ID, status, msg)
		case !b.Claimed && b.JobStatus != "queued":
			if err := c.StopBuild(ctx, b.BuildID); err != nil {
				s.log.Warn("stop codebuild build", "build_id", b.BuildID, "err", err)
				continue
			}
			s.log.Info("codebuild build stopped: its job went elsewhere", "build_id", b.BuildID, "job_id", b.JobID)
			s.cbFinish(ctx, b.ID, "stopped", "the job went to another runner or was cancelled")
		}
	}
}

func cbOutcome(b codebuild.Build) (string, string) {
	switch b.BuildStatus {
	case "SUCCEEDED":
		return "succeeded", ""
	case "STOPPED":
		return "stopped", b.Failure()
	case "TIMED_OUT":
		return "failed", "the build timed out"
	}
	msg := b.Failure()
	if msg == "" {
		msg = "the build ended with " + b.BuildStatus
	}
	return "failed", msg
}

func (s *Service) cbFinish(ctx context.Context, id uuid.UUID, status, msg string) {
	if r := []rune(msg); len(r) > 500 {
		msg = string(r[:500])
	}
	if err := s.q.FinishActionsCodeBuildBuild(context.WithoutCancel(ctx), dbgen.FinishActionsCodeBuildBuildParams{
		Status: status, Error: msg, ID: id}); err != nil {
		s.log.Warn("finish codebuild build", "id", id, "err", err)
	}
}

func (s *Service) cbStopAll(ctx context.Context, c *codebuild.Client) {
	rows, err := s.q.ListLiveActionsCodeBuildBuilds(ctx)
	if err != nil {
		return
	}
	for _, b := range rows {
		if b.BuildID != "" {
			if err := c.StopBuild(ctx, b.BuildID); err != nil {
				s.log.Warn("stop codebuild build", "build_id", b.BuildID, "err", err)
			}
		}
		s.cbFinish(ctx, b.ID, "stopped", "the CodeBuild reserve was removed")
	}
}

// cbExplicitLabels are the labels that send a job to CodeBuild at once.
func cbExplicitLabels(sizes []string) []string {
	out := []string{cbLabel}
	for _, sz := range sizes {
		out = append(out, cbLabel+"-"+sz)
	}
	return out
}

// cbPick is the size of the build for a job and why it runs there.
func cbPick(runsOn []string, row dbgen.ActionsCodebuild) (string, string) {
	reason := "overflow"
	size := row.DefaultSize
	for _, l := range runsOn {
		if l == cbLabel {
			reason = "label"
			continue
		}
		if sz, ok := strings.CutPrefix(l, cbLabel+"-"); ok && slices.Contains(row.Sizes, sz) {
			return sz, "label"
		}
	}
	return size, reason
}

// cbRunnerLabels are the extra labels of the build runner: the overflow
// labels, the codebuild ones of its size and those of the job.
func cbRunnerLabels(row dbgen.ActionsCodebuild, size string, runsOn []string) []string {
	defaults := cbDockerDefaults
	if row.HostMode {
		defaults = cbHostDefaults
	}
	var out []string
	add := func(l string) {
		if !slices.Contains(defaults, l) && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	for _, l := range row.OverflowLabels {
		add(l)
	}
	add(cbLabel)
	add(cbLabel + "-" + size)
	for _, l := range runsOn {
		add(l)
	}
	return out
}

func (s *Service) cbStart(ctx context.Context, c *codebuild.Client, row dbgen.ActionsCodebuild) {
	live, err := s.q.CountLiveActionsCodeBuildBuilds(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("count codebuild builds", "err", err)
		}
		return
	}
	free := int64(row.MaxBuilds) - live
	if free <= 0 {
		return
	}
	jobs, err := s.q.ListActionsCodeBuildCandidates(ctx, dbgen.ListActionsCodeBuildCandidatesParams{
		OverflowLabels: row.OverflowLabels, ExplicitLabels: cbExplicitLabels(row.Sizes), Overflow: row.Overflow,
		QueuedBefore: ts(s.now().Add(-time.Duration(row.OverflowAfter) * time.Second)), MaxAttempts: cbMaxAttempts,
		Lim: int32(free)}) //nolint:gosec // at most max_builds
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("codebuild candidates", "err", err)
		}
		return
	}
	if len(jobs) == 0 {
		return
	}
	version, err := cbRunnerVersion(row.RunnerVersion)
	if err != nil {
		s.cbPause(ctx, err.Error(), cbPauseError)
		return
	}
	for _, j := range jobs {
		if err := s.cbLaunch(ctx, c, row, j, version); err != nil {
			pause := cbPauseError
			if ae := (*codebuild.APIError)(nil); errors.As(err, &ae) && ae.Throttled() {
				pause = cbPauseThrottled
			}
			s.cbPause(ctx, err.Error(), pause)
			return
		}
	}
	if row.LastError != "" {
		if err := s.q.ClearActionsCodeBuildError(ctx); err != nil {
			s.log.Warn("clear codebuild error", "err", err)
		}
	}
}

func (s *Service) cbPause(ctx context.Context, msg string, secs int) {
	s.log.Warn("codebuild reserve paused", "err", msg, "seconds", secs)
	if r := []rune(msg); len(r) > 500 {
		msg = string(r[:500])
	}
	if err := s.q.SetActionsCodeBuildError(context.WithoutCancel(ctx), dbgen.SetActionsCodeBuildErrorParams{
		Error: msg, Pause: int32(secs)}); err != nil { //nolint:gosec // constant
		s.log.Warn("record codebuild error", "err", err)
	}
}

// cbLaunch starts the build of one job. A job that already has a live
// build (another server process) is skipped.
func (s *Service) cbLaunch(ctx context.Context, c *codebuild.Client, row dbgen.ActionsCodebuild,
	j dbgen.ListActionsCodeBuildCandidatesRow, version string) error {
	size, reason := cbPick(j.RunsOn, row)
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("build id: %w", err)
	}
	b, err := s.q.InsertActionsCodeBuildBuild(ctx, dbgen.InsertActionsCodeBuildBuildParams{ID: id, JobID: j.ID,
		Size: size, Reason: reason})
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("insert codebuild build: %w", err)
	}
	tokID, err := uuid.NewV7()
	if err != nil {
		s.cbFinish(ctx, b.ID, "failed", err.Error())
		return fmt.Errorf("token id: %w", err)
	}
	tok, hash := newSecretToken(RegistrationTokenPrefix)
	if _, err := s.q.InsertActionsRegistrationToken(ctx, dbgen.InsertActionsRegistrationTokenParams{ID: tokID,
		TokenHash: hash, Scope: "instance", ExpiresAt: ts(s.now().Add(cbTokenTTL)), SingleUse: true,
		JobID: nullID(j.ID)}); err != nil {
		s.cbFinish(ctx, b.ID, "failed", "could not create the registration token")
		return fmt.Errorf("insert codebuild registration token: %w", err)
	}
	timeout := int(j.TimeoutMinutes)
	if timeout <= 0 {
		timeout = 360
	}
	host := "false"
	if row.HostMode {
		host = "true"
	}
	name := cbLabel + "-" + size + "-" + id.String()[len(id.String())-8:]
	env := []codebuild.EnvVar{
		{Name: "ERVISIO_RUNNER_URL", Value: s.public},
		{Name: "ERVISIO_RUNNER_TOKEN", Value: tok},
		{Name: "ERVISIO_RUNNER_NAME", Value: name},
		{Name: "ERVISIO_RUNNER_LABELS", Value: strings.Join(cbRunnerLabels(row, size, j.RunsOn), ",")},
		{Name: "ERVISIO_RUNNER_EPHEMERAL", Value: "true"},
		{Name: "ERVISIO_RUNNER_CAPACITY", Value: "1"},
		{Name: "ERVISIO_RUNNER_HOST", Value: host},
		{Name: "ERVISIO_RUNNER_DATA_DIR", Value: cbDataDir},
		{Name: "ERVISIO_RUNNER_IDLE_SHUTDOWN", Value: cbIdleShutdown},
		{Name: "ERVISIO_RUNNER_VERSION", Value: version},
		{Name: "ERVISIO_RUNNER_RELEASES", Value: runnerReleaseURL},
	}
	for i := range env {
		env[i].Type = "PLAINTEXT"
	}
	bd, err := c.StartBuild(ctx, codebuild.StartInput{Project: row.Project, Buildspec: cbBuildspec, Env: env,
		ComputeType: cbComputeTypes[size], Image: row.Image, Privileged: true,
		TimeoutMinutes: min(max(timeout+20, 5), 2160), QueuedMinutes: cbQueuedMinutes,
		IdempotencyToken: id.String()})
	if err != nil {
		s.cbFinish(ctx, b.ID, "failed", err.Error())
		if _, derr := s.q.DeleteActionsRegistrationToken(context.WithoutCancel(ctx), tokID); derr != nil {
			s.log.Warn("delete codebuild registration token", "err", derr)
		}
		return err
	}
	if err := s.q.StartedActionsCodeBuildBuild(context.WithoutCancel(ctx), dbgen.StartedActionsCodeBuildBuildParams{
		BuildID: bd.ID, ID: b.ID}); err != nil {
		s.log.Warn("record codebuild build", "build_id", bd.ID, "err", err)
	}
	s.log.Info("actions codebuild runner started", "job_id", j.ID, "build_id", bd.ID, "size", size, "reason", reason,
		"timeout_minutes", strconv.Itoa(min(max(timeout+20, 5), 2160)))
	return nil
}
