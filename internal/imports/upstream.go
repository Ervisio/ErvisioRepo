package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// An external upstream is the repository of another server a local one
// follows, like the parent of a fork: refs/upstream/heads/* and
// refs/upstream/tags/* keep a copy of its branches and tags (written by
// the server only), Sync fast-forwards the local branches to it and
// Compare counts how far each branch is ahead and behind.

const (
	upstreamScan           = time.Minute
	upstreamBatch          = 100
	minUpstreamMinutes     = 10
	maxUpstreamMinutes     = 7 * 24 * 60
	defaultUpstreamMinutes = 60
	maxUpstreamBackoff     = 6 * time.Hour
	scratchUpstream        = "refs/sync/upstream/"
	upstreamHeads          = ghsync.UpstreamPrefix + "heads/"
)

// Upstream is the external upstream of a repository.
type Upstream struct {
	RepoID                           uuid.UUID
	URL, Provider                    string
	CredentialID, GitHubConnectionID uuid.UUID
	AutoSync                         bool
	IntervalMinutes                  int
	Status, LastError                string
	Failures                         int
	// LastResult is the outcome per branch of the last sync.
	LastResult                               []BranchResult
	NextAttemptAt, LastSyncAt, LastSuccessAt *time.Time
	CreatedAt, UpdatedAt                     time.Time
}

func toUpstream(u dbgen.RepoUpstream) Upstream {
	var res []BranchResult
	if len(u.LastResult) > 0 {
		_ = json.Unmarshal(u.LastResult, &res)
	}
	if res == nil {
		res = []BranchResult{}
	}
	return Upstream{RepoID: u.RepoID, URL: u.Url, Provider: u.Provider, CredentialID: u.CredentialID.UUID,
		GitHubConnectionID: u.GithubConnectionID.UUID, AutoSync: u.AutoSync, IntervalMinutes: int(u.IntervalSeconds / 60),
		Status: u.Status, LastError: u.LastError, Failures: int(u.Failures), LastResult: res,
		NextAttemptAt: ts(u.NextAttemptAt), LastSyncAt: ts(u.LastSyncAt), LastSuccessAt: ts(u.LastSuccessAt),
		CreatedAt: u.CreatedAt.Time, UpdatedAt: u.UpdatedAt.Time}
}

// UpstreamInput sets the upstream of a repository; nil fields take their
// default.
type UpstreamInput struct {
	URL, Provider                    string
	CredentialID, GitHubConnectionID uuid.UUID
	AutoSync                         *bool
	IntervalMinutes                  *int
}

// Results of the sync of a branch.
const (
	ResultUpToDate    = "up_to_date"
	ResultFastForward = "fast_forward"
	ResultAhead       = "ahead"
	ResultDiverged    = "diverged"
	ResultRefused     = "refused"
)

// BranchResult is the outcome of the sync of one branch.
type BranchResult struct {
	Branch string `json:"branch"`
	Result string `json:"result"`
	// SHA is the local tip after the sync.
	SHA     string `json:"sha,omitempty"`
	Message string `json:"message,omitempty"`
}

// Comparison is how far a branch is from the same branch upstream.
type Comparison struct {
	Branch        string
	LocalSHA      string // "" when the branch exists upstream only
	UpstreamSHA   string // "" when the branch exists here only
	Ahead, Behind int
}

func (s *Service) upstreamOf(ctx context.Context, repoID uuid.UUID) (dbgen.RepoUpstream, error) {
	u, err := s.q.GetRepoUpstream(ctx, repoID)
	if noRows(err) {
		return u, ErrNotUpstream
	}
	if err != nil {
		return u, fmt.Errorf("get upstream: %w", err)
	}
	return u, nil
}

// GetUpstream returns the upstream of a repository (readers: the UI
// shows "fork of <url>").
func (s *Service) GetUpstream(ctx context.Context, who auth.Principal, owner, name string) (Upstream, error) {
	rs, err := s.repoSvc()
	if err != nil {
		return Upstream{}, err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActRead)
	if err != nil {
		return Upstream{}, err
	}
	u, err := s.upstreamOf(ctx, repo.ID)
	if err != nil {
		return Upstream{}, err
	}
	return toUpstream(u), nil
}

// PutUpstream sets the external upstream of a repository (repository
// admins) and schedules its first sync. A repository that is a fork of a
// local one, or a mirror, cannot have one.
func (s *Service) PutUpstream(ctx context.Context, who auth.Principal, owner, name string, in UpstreamInput) (Upstream, error) {
	rs, err := s.repoSvc()
	if err != nil {
		return Upstream{}, err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return Upstream{}, err
	}
	if f, err := s.q.GetRepoFork(ctx, repo.ID); err == nil && f.ParentID.Valid {
		return Upstream{}, invalidf("the repository is a fork of a local repository: it follows that one")
	} else if err != nil && !noRows(err) {
		return Upstream{}, fmt.Errorf("get fork: %w", err)
	}
	if m, err := s.q.GetSyncLinkModeByRepo(ctx, repo.ID); err == nil && m.Mode == ghsync.ModeMirror {
		return Upstream{}, invalidf("the repository is a mirror: it follows its remote already")
	}
	u, err := remotes.ParseURL(in.URL)
	if err != nil {
		return Upstream{}, err
	}
	ref := remotes.Ref{CredentialID: in.CredentialID, GitHubConnectionID: in.GitHubConnectionID}
	hint, err := s.o.Remotes.Authorize(ctx, who, ref, repo.OwnerID, u)
	if err != nil {
		return Upstream{}, err
	}
	if in.Provider != "" {
		hint = in.Provider
	}
	interval := 0
	if in.IntervalMinutes != nil {
		interval = *in.IntervalMinutes
		if interval < minUpstreamMinutes || interval > maxUpstreamMinutes {
			return Upstream{}, invalidf("intervalMinutes must be between %d and %d", minUpstreamMinutes, maxUpstreamMinutes)
		}
	}
	if err := s.saveUpstream(ctx, repo.ID, who.UserID, u, s.o.Remotes.Detect(ctx, u, hint), ref,
		in.AutoSync != nil && *in.AutoSync, interval); err != nil {
		return Upstream{}, err
	}
	if err := s.enqueue(ctx, UpstreamSyncArgs{RepoID: repo.ID}); err != nil {
		s.o.Log.WarnContext(ctx, "enqueue upstream sync", "repo", repo.ID, "error", err)
	}
	row, err := s.upstreamOf(ctx, repo.ID)
	if err != nil {
		return Upstream{}, err
	}
	return toUpstream(row), nil
}

func (s *Service) saveUpstream(ctx context.Context, repoID, createdBy uuid.UUID, u remotes.URL, provider string, ref remotes.Ref, auto bool, minutes int) error {
	if minutes == 0 {
		minutes = defaultUpstreamMinutes
	}
	if _, err := s.q.UpsertRepoUpstream(ctx, dbgen.UpsertRepoUpstreamParams{RepoID: repoID, Url: u.String(),
		UrlKey: u.Key(), Provider: provider, CredentialID: ref.CredentialNull(), GithubConnectionID: ref.ConnectionNull(),
		AutoSync: auto, IntervalSeconds: int32(minutes * 60), CreatedBy: nullID(createdBy)}); err != nil { //nolint:gosec // bounded by the callers
		return fmt.Errorf("save upstream: %w", err)
	}
	return nil
}

// DeleteUpstream removes the upstream of a repository (repository
// admins) and its copy under refs/upstream/.
func (s *Service) DeleteUpstream(ctx context.Context, who auth.Principal, owner, name string) error {
	rs, err := s.repoSvc()
	if err != nil {
		return err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteRepoUpstream(ctx, repo.ID)
	if err != nil {
		return fmt.Errorf("delete upstream: %w", err)
	}
	if n == 0 {
		return ErrNotUpstream
	}
	if err := s.dropUpstreamRefs(ctx, repo.ID); err != nil {
		s.o.Log.WarnContext(ctx, "drop upstream refs", "repo", repo.ID, "error", err)
	}
	return nil
}

func (s *Service) dropUpstreamRefs(ctx context.Context, repoID uuid.UUID) error {
	l, err := s.o.Tier.Acquire(ctx, repoID, gitstore.Write)
	if err != nil {
		return err
	}
	defer l.Release()
	refs, err := ghsync.ListRefs(ctx, l.Path, ghsync.UpstreamPrefix)
	if err != nil || len(refs) == 0 {
		return err
	}
	var edits []ghsync.RefEdit
	for ref, sha := range refs {
		edits = append(edits, ghsync.RefEdit{Ref: ref, Old: sha, Verify: true})
	}
	return s.o.GitHub.WriteRefs(ctx, l, edits, ghsync.UpstreamProtocol)
}

// SyncUpstream fetches the upstream of a repository into refs/upstream/
// and fast-forwards every local branch that is behind the same branch
// upstream (users who may push). A branch ahead of or diverged from the
// upstream is left as it is.
func (s *Service) SyncUpstream(ctx context.Context, who auth.Principal, owner, name string) ([]BranchResult, error) {
	rs, err := s.repoSvc()
	if err != nil {
		return nil, err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActPush)
	if err != nil {
		return nil, err
	}
	up, err := s.upstreamOf(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	res, err := s.syncRepo(ctx, up)
	if errors.Is(err, gitstore.ErrBusy) {
		return nil, err
	}
	if ferr := s.finishSync(ctx, repo.ID, up.Failures, res, err); ferr != nil {
		return nil, ferr
	}
	if err != nil {
		return nil, invalidf("the upstream could not be synchronized: %s", remotes.SafeError(err))
	}
	return res, nil
}

// syncRepo runs a sync of the upstream up.
func (s *Service) syncRepo(ctx context.Context, up dbgen.RepoUpstream) ([]BranchResult, error) {
	ref := remotes.Ref{CredentialID: up.CredentialID.UUID, GitHubConnectionID: up.GithubConnectionID.UUID}
	r, err := s.o.Remotes.OpenURL(ctx, ref, up.Url, up.Provider)
	if err != nil {
		return nil, err
	}
	env, err := r.GitEnv(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.o.Tier.Acquire(ctx, up.RepoID, gitstore.Write)
	if err != nil {
		return nil, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	scratch, rem, err := ghsync.FetchInto(ctx, l, r.GitURL(), env, scratchUpstream)
	if err != nil {
		return nil, remotes.Classify(err)
	}
	local, err := ghsync.ListRefs(ctx, l.Path, headsPrefix, ghsync.UpstreamPrefix)
	if err != nil {
		return nil, err
	}
	// The copy of the upstream, then the scratch refs, in one quiet write.
	var edits []ghsync.RefEdit
	for ref, sha := range rem {
		if up := upstreamRef(ref); local[up] != sha {
			edits = append(edits, ghsync.RefEdit{Ref: up, New: sha})
		}
	}
	for ref, sha := range local {
		if rest, ok := strings.CutPrefix(ref, ghsync.UpstreamPrefix); ok && rem["refs/"+rest] == "" {
			edits = append(edits, ghsync.RefEdit{Ref: ref, Old: sha, Verify: true})
		}
	}
	drop := make([]string, 0, len(scratch))
	for ref := range scratch {
		drop = append(drop, ref)
		edits = append(edits, ghsync.RefEdit{Ref: ref})
	}
	if len(edits) == len(drop) {
		err = ghsync.DropRefs(ctx, l.Path, drop)
	} else {
		err = s.o.GitHub.WriteRefs(ctx, l, edits, ghsync.UpstreamProtocol)
	}
	if err != nil {
		return nil, err
	}
	return s.fastForward(ctx, l, local, rem)
}

// fastForward moves every local branch behind the upstream to it, in one
// write by the sync bot (push events, branch protection); a refused write
// is retried branch by branch.
func (s *Service) fastForward(ctx context.Context, l *gitstore.Lease, local, rem map[string]string) ([]BranchResult, error) {
	var res []BranchResult
	var ffs []ghsync.RefEdit
	branches := make([]string, 0)
	for ref := range local {
		if strings.HasPrefix(ref, headsPrefix) && rem[ref] != "" {
			branches = append(branches, ref)
		}
	}
	slices.Sort(branches)
	for _, ref := range branches {
		mine, theirs := local[ref], rem[ref]
		b := BranchResult{Branch: strings.TrimPrefix(ref, headsPrefix), SHA: mine}
		switch mine {
		case theirs:
			b.Result = ResultUpToDate
		default:
			behind, err := git.IsAncestor(ctx, l.Path, nil, mine, theirs)
			if err != nil {
				return nil, fmt.Errorf("compare %s: %w", b.Branch, err)
			}
			if behind {
				b.Result, b.SHA = ResultFastForward, theirs
				ffs = append(ffs, ghsync.RefEdit{Ref: ref, New: theirs, Old: mine, Verify: true})
				break
			}
			ahead, err := git.IsAncestor(ctx, l.Path, nil, theirs, mine)
			if err != nil {
				return nil, fmt.Errorf("compare %s: %w", b.Branch, err)
			}
			b.Result = ResultDiverged
			if ahead {
				b.Result = ResultAhead
			}
		}
		res = append(res, b)
	}
	if len(ffs) == 0 {
		return res, nil
	}
	if err := s.o.GitHub.WriteRefs(ctx, l, ffs, ghsync.Protocol); err == nil {
		return res, nil
	}
	for _, e := range ffs {
		if err := s.o.GitHub.WriteRefs(ctx, l, []ghsync.RefEdit{e}, ghsync.Protocol); err != nil {
			i := slices.IndexFunc(res, func(b BranchResult) bool { return headsPrefix+b.Branch == e.Ref })
			res[i] = BranchResult{Branch: res[i].Branch, Result: ResultRefused, SHA: e.Old, Message: remotes.SafeError(err)}
		}
	}
	return res, nil
}

// finishSync records the outcome of a sync; a failure schedules the next
// automatic attempt after an exponential backoff.
func (s *Service) finishSync(ctx context.Context, repoID uuid.UUID, failures int32, res []BranchResult, runErr error) error {
	status, msg := "ok", ""
	next := pgtype.Timestamptz{}
	if runErr != nil {
		status, msg = "error", remotes.SafeError(runErr)
		failures++
		next = pgtype.Timestamptz{Time: time.Now().Add(backoff(failures)), Valid: true}
		s.o.Log.WarnContext(ctx, "upstream sync failed", "repo", repoID, "error", msg)
	} else {
		failures = 0
		if slices.ContainsFunc(res, func(b BranchResult) bool { return b.Result == ResultDiverged }) {
			status = "diverged" // not a failure: the sync goes on, the branch waits for a merge
		}
	}
	if res == nil {
		res = []BranchResult{}
	}
	data, err := json.Marshal(res)
	if err != nil {
		return fmt.Errorf("encode sync result: %w", err)
	}
	if err := s.q.FinishRepoUpstreamSync(ctx, dbgen.FinishRepoUpstreamSyncParams{RepoID: repoID, Status: status,
		LastError: msg, Failures: failures, NextAttemptAt: next, LastResult: data}); err != nil {
		return fmt.Errorf("finish upstream sync: %w", err)
	}
	if runErr == nil {
		s.o.GitHub.ResolveCommitAuthors(ctx, repoID, false) // an upstream on GitHub may bring new authors
	}
	return nil
}

func backoff(n int32) time.Duration {
	if n <= 0 {
		return 0
	}
	if n > 9 {
		return maxUpstreamBackoff
	}
	return min(time.Duration(1<<n)*time.Minute, maxUpstreamBackoff)
}

// CompareUpstream counts, for each branch (or the one given), the commits
// the local branch has that the upstream copy has not (ahead) and the
// other way round (behind), as of the last sync.
func (s *Service) CompareUpstream(ctx context.Context, who auth.Principal, owner, name, branch string) ([]Comparison, error) {
	rs, err := s.repoSvc()
	if err != nil {
		return nil, err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActRead)
	if err != nil {
		return nil, err
	}
	if _, err := s.upstreamOf(ctx, repo.ID); err != nil {
		return nil, err
	}
	if branch != "" && git.ValidateBranchName(branch) != nil {
		return nil, invalidf("invalid branch name")
	}
	l, err := s.o.Tier.Acquire(ctx, repo.ID, gitstore.Read)
	if err != nil {
		return nil, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	refs, err := ghsync.ListRefs(ctx, l.Path, headsPrefix, upstreamHeads)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for ref := range refs {
		if b, ok := strings.CutPrefix(ref, headsPrefix); ok {
			names[b] = true
		} else if b, ok := strings.CutPrefix(ref, upstreamHeads); ok {
			names[b] = true
		}
	}
	var out []Comparison
	for _, b := range slices.Sorted(func(yield func(string) bool) {
		for k := range names {
			if !yield(k) {
				return
			}
		}
	}) {
		if branch != "" && b != branch {
			continue
		}
		c := Comparison{Branch: b, LocalSHA: refs[headsPrefix+b], UpstreamSHA: refs[upstreamHeads+b]}
		if c.LocalSHA != "" && c.UpstreamSHA != "" && c.LocalSHA != c.UpstreamSHA {
			if c.Ahead, c.Behind, err = git.AheadBehind(ctx, l.Path, nil, c.LocalSHA, c.UpstreamSHA); err != nil {
				return nil, fmt.Errorf("compare %s: %w", b, err)
			}
		}
		out = append(out, c)
	}
	if branch != "" && len(out) == 0 {
		return nil, ErrNotFound
	}
	if out == nil {
		out = []Comparison{}
	}
	return out, nil
}

// ImportUpstreamInput names the repository the upstream is imported into.
type ImportUpstreamInput struct {
	Owner, Name, Description, Visibility string
	// Include lists the kinds of non-git data to import (see StartInput).
	Include []string
}

// ImportUpstream imports the upstream of a repository as a new local
// repository (repository admins); when the import is done the repository
// becomes a local fork of it and loses its external upstream.
func (s *Service) ImportUpstream(ctx context.Context, who auth.Principal, owner, name string, in ImportUpstreamInput, c identity.Client) (Import, error) {
	rs, err := s.repoSvc()
	if err != nil {
		return Import{}, err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return Import{}, err
	}
	up, err := s.upstreamOf(ctx, repo.ID)
	if err != nil {
		return Import{}, err
	}
	visibility := in.Visibility
	if visibility == "" {
		visibility = string(repo.Visibility)
	}
	return s.Start(ctx, who, StartInput{URL: up.Url, Provider: up.Provider, CredentialID: up.CredentialID.UUID,
		GitHubConnectionID: up.GithubConnectionID.UUID, Owner: in.Owner, Name: in.Name, Description: in.Description,
		Visibility: visibility, Include: in.Include, reparent: repo.ID}, c)
}

// ---- automatic sync ----

// UpstreamDueArgs schedules the syncs of the upstreams whose interval
// elapsed.
type UpstreamDueArgs struct{}

// Kind implements river.JobArgs.
func (UpstreamDueArgs) Kind() string { return "imports_upstream_due" }

// UpstreamSyncArgs syncs the upstream of a repository once.
type UpstreamSyncArgs struct {
	RepoID uuid.UUID `json:"repo_id"`
}

// Kind implements river.JobArgs.
func (UpstreamSyncArgs) Kind() string { return "imports_upstream_sync" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (UpstreamSyncArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Minute}}
}

type upstreamDueWorker struct {
	river.WorkerDefaults[UpstreamDueArgs]
	s *Service
}

func (w *upstreamDueWorker) Work(ctx context.Context, _ *river.Job[UpstreamDueArgs]) error {
	ids, err := w.s.q.ListDueRepoUpstreams(ctx, upstreamBatch)
	if err != nil {
		return fmt.Errorf("list due upstreams: %w", err)
	}
	for _, id := range ids {
		if err := w.s.enqueue(ctx, UpstreamSyncArgs{RepoID: id}); err != nil {
			return fmt.Errorf("enqueue upstream sync: %w", err)
		}
	}
	return nil
}

type upstreamSyncWorker struct {
	river.WorkerDefaults[UpstreamSyncArgs]
	s *Service
}

func (w *upstreamSyncWorker) Timeout(*river.Job[UpstreamSyncArgs]) time.Duration {
	return importTimeout
}

func (w *upstreamSyncWorker) Work(ctx context.Context, job *river.Job[UpstreamSyncArgs]) error {
	up, err := w.s.upstreamOf(ctx, job.Args.RepoID)
	if errors.Is(err, ErrNotUpstream) {
		return nil
	}
	if err != nil {
		return err
	}
	res, err := w.s.syncRepo(ctx, up)
	if errors.Is(err, gitstore.ErrBusy) {
		return busy(err)
	}
	return w.s.finishSync(ctx, up.RepoID, up.Failures, res, err)
}
