package actions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/protection"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
	"github.com/Ervisio/ErvisioRepo/internal/runner/buildcache"
	"github.com/Ervisio/ErvisioRepo/internal/runnerapi/runnerv1"
)

// Build cache: what the runners keep on their own disk between the jobs of
// a repository. The runner stores and cleans it (internal/runner/buildcache);
// the server decides who may use what, and shows it.

const (
	// buildCacheDays is how long an unused entry stays by default, and the
	// most a maintainer who is not staff can ask for.
	buildCacheDays = 7
	// maxBuildCacheDays bounds what the staff can ask for; 0 is no limit.
	maxBuildCacheDays = 3650
	// maxBuildCacheFolders bounds the folders of a repository.
	maxBuildCacheFolders = 20
	// maxBuildCacheEntries and maxBuildCacheParts bound a report.
	maxBuildCacheEntries = 5000
	maxBuildCacheParts   = 64
	// warmWait is how long a job is left to an idle runner that has the
	// build cache of its repository before any other may take it.
	warmWait = 3 * time.Second
)

// Audit log actions of the build cache.
const (
	ActionBuildCacheSet     = "actions.build_cache_set"
	ActionBuildCacheCleared = "actions.build_cache_cleared"
	ActionBuildCacheDeleted = "actions.build_cache_deleted"
)

// ErrStaffRequired: only the staff of the instance may do that.
var ErrStaffRequired = errors.New("actions: only the staff of this instance can keep a build cache for more than 7 days or without a limit")

// BuildCacheSettings are the settings of a repository.
type BuildCacheSettings struct {
	Enabled bool
	// KeepDays is how many days an entry stays after its last use, 0 until
	// it is deleted.
	KeepDays int
	Folders  []string
	// Available: the instance has the build cache on. CanExtend: the caller
	// may go past MaxKeepDays.
	Available   bool
	MaxKeepDays int
	CanExtend   bool
	RepoLimit   int64
}

// Extends reports whether keeping entries for days goes past both what
// everybody may ask for and what is set now.
func (b BuildCacheSettings) Extends(days int) bool {
	return keepsLonger(days, b.MaxKeepDays) && keepsLonger(days, b.KeepDays)
}

// BuildCacheInput changes the settings; nil fields keep their value.
type BuildCacheInput struct {
	Enabled  *bool
	KeepDays *int
	Folders  *[]string
}

// BuildCachePart is the cache of a tool or a build folder.
type BuildCachePart struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// BuildCacheEntry is an entry a runner keeps for a repository.
type BuildCacheEntry struct {
	ID           string
	RunnerID     uuid.UUID
	Runner       string
	RunnerOnline bool
	Kind         string
	Scope        string
	Job          string
	Bytes        int64
	Parts        []BuildCachePart
	SavedAt      time.Time
	UsedAt       time.Time
	RunID        uuid.UUID
	RunNumber    int64
	Workflow     string
	// Deleting: somebody deleted it and the runner has not done it yet.
	Deleting bool
}

// BuildCacheUse is how a job used the build cache, stored as JSON in
// actions_jobs.
type BuildCacheUse struct {
	State      string           `json:"state"` // warm, cold, off
	Reason     string           `json:"reason,omitempty"`
	Detail     string           `json:"detail,omitempty"`
	RunID      string           `json:"run_id,omitempty"`
	RunNumber  int64            `json:"run_number,omitempty"`
	Workflow   string           `json:"workflow,omitempty"`
	Scope      string           `json:"scope,omitempty"`
	Bytes      int64            `json:"bytes,omitempty"`
	Parts      []BuildCachePart `json:"parts,omitempty"`
	ReadOnly   bool             `json:"read_only,omitempty"`
	Saved      bool             `json:"saved,omitempty"`
	SavedBytes int64            `json:"saved_bytes,omitempty"`
}

// RunnerBuildCache is the total of a runner, stored as JSON in
// actions_runners.
type RunnerBuildCache struct {
	Problem string `json:"problem,omitempty"`
	Bytes   int64  `json:"bytes"`
	Limit   int64  `json:"limit"`
	// Repos are the repositories it keeps something of, also deleted ones.
	Repos []uuid.UUID `json:"repos,omitempty"`
}

func runnerBuildCache(rn dbgen.ActionsRunner) *RunnerBuildCache {
	if len(rn.BuildCache) == 0 {
		return nil
	}
	var b RunnerBuildCache
	if json.Unmarshal(rn.BuildCache, &b) != nil {
		return nil
	}
	return &b
}

func buildCacheUse(j dbgen.ActionsJob) *BuildCacheUse {
	if len(j.BuildCache) == 0 {
		return nil
	}
	var u BuildCacheUse
	if json.Unmarshal(j.BuildCache, &u) != nil || u.State == "" {
		return nil
	}
	return &u
}

func interval(d time.Duration) pgtype.Interval {
	return pgtype.Interval{Microseconds: d.Microseconds(), Valid: true}
}

// warmWait is how long a queued job waits for the runner with its cache.
func (s *Service) warmWait() time.Duration {
	if !s.cfg.BuildCache {
		return 0
	}
	return warmWait
}

// ---- what a job may use ----

// jobBuildCache decides what the job may use of the build cache of its
// repository. When it is nothing, the reason is stored with the job.
func (s *Service) jobBuildCache(ctx context.Context, run dbgen.ActionsRun, repo repos.Repo, job dbgen.ActionsJob, rn dbgen.ActionsRunner) *runnerv1.BuildCache {
	set, err := s.buildCacheSettings(ctx, repo.ID)
	if err != nil {
		s.log.Warn("build cache settings", "repo_id", repo.ID, "err", err)
		return nil
	}
	off := func(reason string) *runnerv1.BuildCache {
		s.storeBuildCacheUse(ctx, job.ID, BuildCacheUse{State: "off", Reason: reason})
		return nil
	}
	fork := run.Fork || (run.HeadRepoID.Valid && run.HeadRepoID.UUID != repo.ID)
	switch {
	case !s.cfg.BuildCache:
		return off("instance_disabled")
	case !set.Enabled:
		return off("disabled")
	case fork && repo.Visibility != authz.Public:
		return off("fork")
	case len(rn.BuildCache) == 0:
		return off("runner_old")
	}
	tags, err := s.q.ListTagRules(ctx, repo.ID)
	if err != nil {
		s.log.Warn("tag rules", "repo_id", repo.ID, "err", err)
		return nil
	}
	write, read := buildCacheScopes(run, repo.DefaultBranch, fork, func(tag string) bool {
		return slices.ContainsFunc(tags, func(r dbgen.TagRule) bool { return protection.Match(r.Pattern, tag) })
	})
	return &runnerv1.BuildCache{RepositoryId: repo.ID.String(), WriteScope: write, ReadScopes: read, JobKey: buildCacheJob(run, job),
		Folders: set.Folders, Limits: s.buildCacheLimits(set.KeepDays, set.Epoch)}
}

// savingEvents are the events whose jobs run code of the ref they are for,
// pushed by somebody with write access. The others (comments, issues,
// pull_request_target) run on the default branch but may well check out
// something else: they only read.
var savingEvents = map[string]bool{"push": true, "schedule": true, "workflow_dispatch": true, "repository_dispatch": true, "release": true}

// buildCacheScopes returns the scope the jobs of a run save to, "" for none,
// and the ones they start from, best first. Branches and pull requests each
// have their own, so that nothing a branch does reaches the default one.
// Tags share one, which a release can start from; the tags with a protection
// rule have another, or whoever can push any tag could prepare the cache of
// the next release.
func buildCacheScopes(run dbgen.ActionsRun, defaultBranch string, fork bool, protected func(tag string) bool) (write string, read []string) {
	add := func(scope string) {
		if !slices.Contains(read, scope) {
			read = append(read, scope)
		}
	}
	var ev struct {
		PullRequest *struct {
			Number int64 `json:"number"`
			Base   struct {
				Ref string `json:"ref"`
			} `json:"base"`
		} `json:"pull_request"`
	}
	_ = json.Unmarshal(run.EventPayload, &ev)
	if pr := ev.PullRequest; pr != nil {
		if run.Event == "pull_request" && !fork && pr.Number > 0 {
			write = "pull:" + strconv.FormatInt(pr.Number, 10)
			add(write)
		}
		if base := strings.TrimPrefix(pr.Base.Ref, "refs/heads/"); base != "" {
			add("branch:" + base)
		}
	} else if branch, ok := strings.CutPrefix(run.Ref, "refs/heads/"); ok {
		add("branch:" + branch)
		if savingEvents[run.Event] {
			write = "branch:" + branch
		}
	} else if tag, ok := strings.CutPrefix(run.Ref, "refs/tags/"); ok {
		scope := "tags"
		if protected(tag) {
			scope = "protected-tags"
		}
		add(scope)
		if savingEvents[run.Event] {
			write = scope
		}
	}
	if fork {
		write = ""
	}
	if defaultBranch != "" {
		add("branch:" + defaultBranch)
	}
	return write, read
}

// buildCacheJob names a job across runs: its workflow file, its key and its
// matrix combination.
func buildCacheJob(run dbgen.ActionsRun, job dbgen.ActionsJob) string {
	key := run.WorkflowPath[strings.LastIndexByte(run.WorkflowPath, '/')+1:] + " / " + job.JobKey
	var matrix map[string]any
	if json.Unmarshal(job.Matrix, &matrix) == nil && len(matrix) > 0 {
		var vals []string
		for _, k := range slices.Sorted(mapsKeys(matrix)) {
			v, ok := matrix[k].(string)
			if !ok {
				b, _ := json.Marshal(matrix[k])
				v = string(b)
			}
			vals = append(vals, k+"="+v)
		}
		key += " (" + strings.Join(vals, ", ") + ")"
	}
	if key = printable(key); len(key) > 300 {
		h := sha256.Sum256([]byte(key))
		key = truncate(key, 280) + "~" + hex.EncodeToString(h[:6])
	}
	return key
}

func mapsKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func (s *Service) buildCacheLimits(days int32, epoch int64) *runnerv1.BuildCacheLimits {
	return &runnerv1.BuildCacheLimits{KeepSeconds: int64(days) * 24 * 3600, MaxBytes: int64(s.cfg.BuildCacheRepoSize), Epoch: epoch}
}

// storeBuildCacheUse records how a job used the cache; a failure only costs
// the line on its page.
func (s *Service) storeBuildCacheUse(ctx context.Context, job uuid.UUID, u BuildCacheUse) {
	b, err := json.Marshal(u)
	if err == nil {
		err = s.q.SetActionsJobBuildCache(ctx, dbgen.SetActionsJobBuildCacheParams{BuildCache: b, ID: job})
	}
	if err != nil {
		s.log.Warn("store the build cache use of a job", "job_id", job, "err", err)
	}
}

// saveBuildCacheUse stores what the runner says about a job.
func (r *RunnerService) saveBuildCacheUse(ctx context.Context, job dbgen.ActionsJob, u *runnerv1.BuildCacheUse) {
	if u == nil {
		return
	}
	out := BuildCacheUse{Reason: clipText(u.GetReason(), 40), Detail: truncate(printable(u.GetDetail()), 500),
		RunNumber: max(u.GetRunNumber(), 0), Workflow: truncate(printable(u.GetWorkflow()), 255), Scope: truncate(printable(u.GetScope()), 1100), Bytes: max(u.GetBytes(), 0),
		Parts: buildCacheParts(u.GetParts()), ReadOnly: u.GetReadOnly(), Saved: u.GetSaved(), SavedBytes: max(u.GetSavedBytes(), 0)}
	if id, err := uuid.Parse(u.GetRunId()); err == nil {
		out.RunID = id.String()
	}
	switch u.GetState() {
	case runnerv1.BuildCacheUse_STATE_WARM:
		out.State = "warm"
	case runnerv1.BuildCacheUse_STATE_COLD:
		out.State = "cold"
	case runnerv1.BuildCacheUse_STATE_OFF:
		out.State = "off"
		if out.Reason == "off" {
			out.Reason = "runner_off"
		}
	default:
		return
	}
	r.s.storeBuildCacheUse(ctx, job.ID, out)
}

func buildCacheParts(in []*runnerv1.BuildCachePart) []BuildCachePart {
	out := []BuildCachePart{}
	for _, p := range in[:min(len(in), maxBuildCacheParts)] {
		out = append(out, BuildCachePart{Name: truncate(printable(p.GetName()), 255), Bytes: max(p.GetBytes(), 0)})
	}
	return out
}

// ---- reports of the runners ----

// saveBuildCaches stores the report of a runner, when there is one. At a
// start (declared) a runner that says nothing does not know the build cache.
func (r *RunnerService) saveBuildCaches(ctx context.Context, rn dbgen.ActionsRunner, rep *runnerv1.BuildCacheReport, declared bool) dbgen.ActionsRunner {
	s := r.s
	if rep == nil && !declared {
		return rn
	}
	var raw []byte
	have := runnerBuildCache(rn)
	if p := rep.GetProblem(); have != nil && p != "" && p != "off" && p != "ephemeral" && len(rep.GetEntries()) == 0 {
		// It does not know yet what it keeps (it is starting, Docker is down):
		// what is known here, and what is to be deleted, stays.
		if p == "starting" {
			return rn
		}
		have.Problem = truncate(printable(p), 500)
		raw, _ = json.Marshal(have)
	} else if rep == nil {
		// An older version was put back: it does not look after what is there.
		if err := s.q.DeleteMissingActionsBuildCaches(ctx, dbgen.DeleteMissingActionsBuildCachesParams{RunnerID: rn.ID, Present: []string{}}); err != nil {
			s.log.Warn("delete build cache entries", "runner_id", rn.ID, "err", err)
		}
	} else {
		sum := RunnerBuildCache{Problem: truncate(printable(rep.GetProblem()), 500), Bytes: max(rep.GetBytes(), 0), Limit: max(rep.GetLimitBytes(), 0)}
		present := []string{}
		entries := rep.GetEntries()
		for _, e := range entries[:min(len(entries), maxBuildCacheEntries)] {
			repo, err := uuid.Parse(e.GetRepositoryId())
			if err != nil || e.GetId() == "" || len(e.GetId()) > 64 || (e.GetKind() != buildcache.KindTools && e.GetKind() != buildcache.KindFolders) {
				continue
			}
			if !slices.Contains(sum.Repos, repo) {
				sum.Repos = append(sum.Repos, repo)
			}
			parts, _ := json.Marshal(buildCacheParts(e.GetParts()))
			run, _ := uuid.Parse(e.GetRunId())
			if err := s.q.UpsertActionsBuildCache(ctx, dbgen.UpsertActionsBuildCacheParams{RunnerID: rn.ID, RepoID: repo, Entry: printable(e.GetId()),
				Kind: e.GetKind(), Scope: truncate(printable(e.GetScope()), 1100), JobKey: truncate(printable(e.GetJobKey()), 1024),
				Bytes: max(e.GetBytes(), 0), Parts: parts, RunID: nullID(run), RunNumber: max(e.GetRunNumber(), 0), Workflow: truncate(printable(e.GetWorkflow()), 255),
				SavedAt: ts(pbTime(e.GetSavedAt())), UsedAt: ts(pbTime(e.GetUsedAt()))}); err != nil {
				s.log.Warn("store build cache entry", "runner_id", rn.ID, "err", err)
				return rn
			}
			present = append(present, repo.String()+"/"+printable(e.GetId()))
		}
		if err := s.q.DeleteMissingActionsBuildCaches(ctx, dbgen.DeleteMissingActionsBuildCachesParams{RunnerID: rn.ID, Present: present}); err != nil {
			s.log.Warn("delete build cache entries", "runner_id", rn.ID, "err", err)
			return rn
		}
		raw, _ = json.Marshal(sum)
	}
	if err := s.q.SetActionsRunnerBuildCache(ctx, dbgen.SetActionsRunnerBuildCacheParams{BuildCache: raw, ID: rn.ID}); err != nil {
		s.log.Warn("store build cache report", "runner_id", rn.ID, "err", err)
		return rn
	}
	rn.BuildCache = raw
	return rn
}

// buildCacheRules is what the runner must respect: nil for one that keeps no
// build cache.
func (r *RunnerService) buildCacheRules(ctx context.Context, rn dbgen.ActionsRunner) *runnerv1.BuildCacheRules {
	s := r.s
	have := runnerBuildCache(rn)
	if have == nil {
		return nil
	}
	out := &runnerv1.BuildCacheRules{LimitBytes: int64(s.cfg.BuildCacheRunnerSize)}
	if len(have.Repos) == 0 {
		return out
	}
	rows, err := s.q.ListActionsBuildCacheRules(ctx, dbgen.ListActionsBuildCacheRulesParams{RepoIds: have.Repos, RunnerID: rn.ID})
	if err != nil {
		s.log.Warn("build cache rules", "runner_id", rn.ID, "err", err)
		return nil
	}
	drops, err := s.q.ListDeletedActionsBuildCaches(ctx, rn.ID)
	if err != nil {
		s.log.Warn("deleted build cache entries", "runner_id", rn.ID, "err", err)
		return nil
	}
	for _, row := range rows {
		rule := &runnerv1.BuildCacheRepository{RepositoryId: row.RepoID.String(), Limits: s.buildCacheLimits(row.KeepDays, row.Epoch),
			Forget: !row.Found || !row.Enabled || !s.cfg.BuildCache}
		for _, d := range drops {
			if d.RepoID == row.RepoID {
				rule.Drop = append(rule.Drop, &runnerv1.BuildCacheDrop{Id: d.Entry, SavedAt: timestamppb.New(d.SavedAt.Time)})
			}
		}
		out.Repositories = append(out.Repositories, rule)
	}
	return out
}

// ---- settings and entries of a repository ----

// buildCacheSettings are the stored settings, or the defaults.
func (s *Service) buildCacheSettings(ctx context.Context, repo uuid.UUID) (dbgen.ActionsBuildCacheSetting, error) {
	row, err := s.q.GetActionsBuildCacheSettings(ctx, repo)
	if isNoRows(err) {
		return dbgen.ActionsBuildCacheSetting{RepoID: repo, Enabled: true, KeepDays: buildCacheDays, Folders: []string{}}, nil
	}
	if err != nil {
		return row, fmt.Errorf("build cache settings: %w", err)
	}
	return row, nil
}

func (s *Service) buildCacheView(who auth.Principal, row dbgen.ActionsBuildCacheSetting) BuildCacheSettings {
	return BuildCacheSettings{Enabled: row.Enabled, KeepDays: int(row.KeepDays), Folders: row.Folders, Available: s.cfg.BuildCache,
		MaxKeepDays: buildCacheDays, CanExtend: who.IsStaff(), RepoLimit: int64(s.cfg.BuildCacheRepoSize)}
}

// BuildCache returns the settings of a repository and what the runners keep
// for it.
func (s *Service) BuildCache(ctx context.Context, who auth.Principal, owner, name string) (BuildCacheSettings, []BuildCacheEntry, error) {
	repo, err := s.manageRepo(ctx, who, owner, name)
	if err != nil {
		return BuildCacheSettings{}, nil, err
	}
	row, err := s.buildCacheSettings(ctx, repo.ID)
	if err != nil {
		return BuildCacheSettings{}, nil, err
	}
	rows, err := s.q.ListActionsBuildCaches(ctx, repo.ID)
	if err != nil {
		return BuildCacheSettings{}, nil, fmt.Errorf("list build caches: %w", err)
	}
	out := make([]BuildCacheEntry, 0, len(rows))
	for _, c := range rows {
		e := BuildCacheEntry{ID: c.Entry, RunnerID: c.RunnerID, Runner: c.RunnerName, Kind: c.Kind, Scope: c.Scope, Job: c.JobKey,
			RunnerOnline: c.RunnerOnline && c.RunnerSeenAt.Valid && s.now().Sub(c.RunnerSeenAt.Time) < s.offlineAfter(),
			Bytes:        c.Bytes, SavedAt: c.SavedAt.Time, UsedAt: c.UsedAt.Time, RunID: c.RunID.UUID, RunNumber: c.RunNumber, Workflow: c.Workflow, Deleting: c.DeletedAt.Valid}
		_ = json.Unmarshal(c.Parts, &e.Parts)
		out = append(out, e)
	}
	return s.buildCacheView(who, row), out, nil
}

// SetBuildCache changes the settings of a repository. Keeping entries for
// longer than everybody may, or for ever, is up to the staff; a value the
// staff set can be kept, or lowered, by the others.
func (s *Service) SetBuildCache(ctx context.Context, who auth.Principal, owner, name string, in BuildCacheInput, ip string) (BuildCacheSettings, error) {
	repo, err := s.manageRepo(ctx, who, owner, name)
	if err != nil {
		return BuildCacheSettings{}, err
	}
	row, err := s.buildCacheSettings(ctx, repo.ID)
	if err != nil {
		return BuildCacheSettings{}, err
	}
	next := row
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if in.KeepDays != nil {
		d := *in.KeepDays
		if d < 0 || d > maxBuildCacheDays {
			return BuildCacheSettings{}, invalid("keepDays must be between 0 and %d", maxBuildCacheDays)
		}
		if set := s.buildCacheView(who, row); set.Extends(d) && !set.CanExtend {
			return BuildCacheSettings{}, ErrStaffRequired
		}
		next.KeepDays = int32(d) //nolint:gosec // bounded above
	}
	if in.Folders != nil {
		if next.Folders, err = checkBuildCacheFolders(*in.Folders); err != nil {
			return BuildCacheSettings{}, err
		}
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		row, err = q.PutActionsBuildCacheSettings(ctx, dbgen.PutActionsBuildCacheSettingsParams{RepoID: repo.ID, Enabled: next.Enabled,
			KeepDays: next.KeepDays, Folders: next.Folders, UpdatedBy: nullID(who.UserID)})
		if err != nil {
			return fmt.Errorf("store build cache settings: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: who.UserID, Action: ActionBuildCacheSet, TargetType: "repo", TargetID: repo.ID.String(),
			IP: ip, OrgID: repo.OrgID(), Data: map[string]any{"repo": repo.FullName(), "enabled": row.Enabled, "keep_days": row.KeepDays, "folders": row.Folders}})
	})
	if err != nil {
		return BuildCacheSettings{}, err
	}
	return s.buildCacheView(who, row), nil
}

// keepsLonger compares days to keep an entry, 0 being for ever.
func keepsLonger(a, b int) bool { return b != 0 && (a == 0 || a > b) }

func checkBuildCacheFolders(in []string) ([]string, error) {
	out := []string{}
	for _, f := range in {
		f = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(f), "./"), "/")
		if f == "" || slices.Contains(out, f) {
			continue
		}
		if err := buildcache.CheckFolder(f); err != nil {
			return nil, invalid("%s", err)
		}
		out = append(out, f)
	}
	if len(out) > maxBuildCacheFolders {
		return nil, invalid("at most %d folders", maxBuildCacheFolders)
	}
	return out, nil
}

// ClearBuildCache deletes everything the runners keep for a repository; the
// ones that are offline do it when they come back. It returns the number of
// entries and their bytes.
func (s *Service) ClearBuildCache(ctx context.Context, who auth.Principal, owner, name, ip string) (int64, int64, error) {
	return s.deleteBuildCaches(ctx, who, owner, name, uuid.Nil, "", ip)
}

// DeleteBuildCacheEntry deletes one entry of a runner.
func (s *Service) DeleteBuildCacheEntry(ctx context.Context, who auth.Principal, owner, name string, runner uuid.UUID, entry, ip string) error {
	n, _, err := s.deleteBuildCaches(ctx, who, owner, name, runner, entry, ip)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Service) deleteBuildCaches(ctx context.Context, who auth.Principal, owner, name string, runner uuid.UUID, entry, ip string) (n, bytes int64, err error) {
	repo, err := s.manageRepo(ctx, who, owner, name)
	if err != nil {
		return 0, 0, err
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		n, bytes = 0, 0
		action, data := ActionBuildCacheDeleted, map[string]any{"repo": repo.FullName(), "runner_id": runner, "entry": entry}
		if entry == "" {
			if err := q.ClearActionsBuildCaches(ctx, dbgen.ClearActionsBuildCachesParams{RepoID: repo.ID, UpdatedBy: nullID(who.UserID)}); err != nil {
				return fmt.Errorf("clear build caches: %w", err)
			}
			action, data = ActionBuildCacheCleared, map[string]any{"repo": repo.FullName()}
		}
		list, err := q.MarkActionsBuildCachesDeleted(ctx, dbgen.MarkActionsBuildCachesDeletedParams{RepoID: repo.ID, RunnerID: nullID(runner),
			Entry: pgtype.Text{String: entry, Valid: entry != ""}})
		if err != nil {
			return fmt.Errorf("delete build caches: %w", err)
		}
		for _, b := range list {
			n++
			bytes += b
		}
		if entry != "" && n == 0 {
			return nil
		}
		data["entries"], data["bytes"] = n, bytes
		return audit.Record(ctx, q, audit.Event{Actor: who.UserID, Action: action, TargetType: "repo", TargetID: repo.ID.String(),
			IP: ip, OrgID: repo.OrgID(), Data: data})
	})
	return n, bytes, err
}
