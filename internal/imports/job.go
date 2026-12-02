package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/defaultbranch"
	"github.com/Ervisio/ErvisioRepo/internal/events"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

const (
	importTimeout = 2 * time.Hour
	busySnooze    = time.Minute
	// scratchNS receives the fetch of an import before its refs are
	// written; scratchParent the default branch of the parent of a fork.
	scratchNS     = "refs/sync/import/"
	scratchParent = "refs/sync/import-parent/head"
	headsPrefix   = "refs/heads/"
	tagsPrefix    = "refs/tags/"
)

// RunArgs runs an import.
type RunArgs struct {
	ImportID uuid.UUID `json:"import_id"`
}

// Kind implements river.JobArgs.
func (RunArgs) Kind() string { return "imports_run" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (RunArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// JobsOption registers the workers and periodic jobs of the service.
func (s *Service) JobsOption() jobs.Option {
	return func(r *jobs.Registry) {
		river.AddWorker(r.Workers, &runWorker{s: s})
		river.AddWorker(r.Workers, &upstreamSyncWorker{s: s})
		river.AddWorker(r.Workers, &upstreamDueWorker{s: s})
		r.Periodic = append(r.Periodic,
			river.NewPeriodicJob(river.PeriodicInterval(upstreamScan),
				func() (river.JobArgs, *river.InsertOpts) { return UpstreamDueArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}))
	}
}

// busy turns a busy repository into a snooze instead of a failed attempt.
func busy(err error) error {
	if errors.Is(err, gitstore.ErrBusy) {
		return river.JobSnooze(busySnooze)
	}
	return err
}

type runWorker struct {
	river.WorkerDefaults[RunArgs]
	s *Service
}

func (w *runWorker) Timeout(*river.Job[RunArgs]) time.Duration { return importTimeout }

func (w *runWorker) Work(ctx context.Context, job *river.Job[RunArgs]) error {
	return busy(w.s.run(ctx, job.Args.ImportID))
}

// errCancelled stops a cancelled import between two steps.
var errCancelled = errors.New("import cancelled")

// run runs an import: the git data, then the steps of its mode, the link
// and the non-git data. Every step can run again after a failure.
func (s *Service) run(ctx context.Context, id uuid.UUID) error {
	imp, err := s.q.GetImport(ctx, id)
	if noRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get import: %w", err)
	}
	if imp.Status == StatusDone || imp.Status == StatusCancelled || imp.Status == StatusError {
		return nil
	}
	if !imp.RepoID.Valid {
		return s.fail(ctx, imp, errors.New("the repository was deleted"))
	}
	if err := s.setStatus(ctx, id, StatusRunning, ""); err != nil {
		return err
	}
	tr := importprogress.New(ctx, importprogress.Decode(imp.Progress), func(ctx context.Context, st importprogress.State) error {
		raw, err := json.Marshal(st)
		if err != nil {
			return fmt.Errorf("encode import progress: %w", err)
		}
		if err := s.q.SetImportProgress(ctx, dbgen.SetImportProgressParams{ID: id, Progress: raw}); err != nil {
			return fmt.Errorf("set import progress: %w", err)
		}
		return nil
	}, s.o.Log.With("import", id))
	ctx = importprogress.With(ctx, tr)
	steps := []struct {
		name string
		run  func(context.Context, dbgen.Import) error
		when bool
	}{
		{StepGit, s.stepGit, true},
		{StepFork, s.stepFork, imp.Mode == ModeFork},
		{StepUpstream, s.stepUpstream, imp.Mode == ModeUpstream},
		{StepLink, s.stepLink, imp.Link != LinkNone},
		{StepReparent, s.stepReparent, imp.ReparentRepoID.Valid},
		{StepMetadata, s.stepMetadata, len(imp.Include) > 0},
		{StepLFS, s.stepLFS, imp.Lfs},
	}
	for _, st := range steps {
		if !st.when {
			continue
		}
		if err := s.step(ctx, imp.ID, st.name); err != nil {
			if errors.Is(err, errCancelled) {
				return nil
			}
			return err
		}
		tr.Step(st.name)
		if err := st.run(ctx, imp); err != nil {
			if errors.Is(err, gitstore.ErrBusy) {
				return err
			}
			return s.fail(ctx, imp, err)
		}
		if st.name == StepGit {
			s.o.GitHub.ResolveCommitAuthors(ctx, imp.RepoID.UUID, true)
		}
	}
	s.o.Log.InfoContext(ctx, "import done", "import", imp.ID, "repo", imp.RepoID.UUID)
	s.o.GitHub.AfterImport(ctx, imp.RepoID.UUID)
	return s.setStatus(ctx, id, StatusDone, "")
}

// step records the step about to run, unless the import was cancelled.
func (s *Service) step(ctx context.Context, id uuid.UUID, name string) error {
	cur, err := s.q.GetImport(ctx, id)
	if err != nil {
		return fmt.Errorf("get import: %w", err)
	}
	if cur.Status == StatusCancelled {
		return errCancelled
	}
	if err := s.q.SetImportStep(ctx, dbgen.SetImportStepParams{ID: id, Step: name}); err != nil {
		return fmt.Errorf("set import step: %w", err)
	}
	return nil
}

func (s *Service) setStatus(ctx context.Context, id uuid.UUID, status, msg string) error {
	if err := s.q.SetImportStatus(ctx, dbgen.SetImportStatusParams{ID: id, Status: status, LastError: msg}); err != nil {
		return fmt.Errorf("set import status: %w", err)
	}
	return nil
}

// fail records a final failure: the job is not retried; the user sees the
// message, and can delete the repository and import again.
func (s *Service) fail(ctx context.Context, imp dbgen.Import, err error) error {
	msg := remotes.SafeError(err)
	s.o.Log.WarnContext(ctx, "import failed", "import", imp.ID, "repo", imp.RepoID.UUID, "error", msg)
	if imp.RepoID.Valid {
		s.o.GitHub.AfterImport(ctx, imp.RepoID.UUID)
	}
	return s.setStatus(ctx, imp.ID, StatusError, msg)
}

func (s *Service) note(ctx context.Context, id uuid.UUID, msg string) {
	if err := s.q.AddImportNote(ctx, dbgen.AddImportNoteParams{ID: id, Note: msg}); err != nil {
		s.o.Log.WarnContext(ctx, "add import note", "import", id, "error", err)
	}
}

func refOf(imp dbgen.Import) remotes.Ref {
	return remotes.Ref{CredentialID: imp.CredentialID.UUID, GitHubConnectionID: imp.GithubConnectionID.UUID}
}

// stepGit fetches every branch and tag of the remote and writes them in
// one transaction through a quiet hook session (journal, protection, no
// push events). A fork import checks first that the remote shares
// history with its parent; an upstream import also fills refs/upstream/.
func (s *Service) stepGit(ctx context.Context, imp dbgen.Import) error {
	r, err := s.o.Remotes.OpenURL(ctx, refOf(imp), imp.Url, imp.Provider)
	if err != nil {
		return err
	}
	env, err := r.GitEnv(ctx)
	if err != nil {
		return err
	}
	l, err := s.o.Tier.Acquire(ctx, imp.RepoID.UUID, gitstore.Write)
	if err != nil {
		return fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	scratch, rem, err := ghsync.FetchInto(ctx, l, r.GitURL(), env, scratchNS)
	if err != nil {
		return remotes.Classify(err)
	}
	if err := s.pickDefaultBranch(ctx, l, rem); err != nil {
		return err
	}
	drop := make([]string, 0, len(scratch)+1)
	for ref := range scratch {
		drop = append(drop, ref)
	}
	if imp.Mode == ModeFork {
		ok, err := s.sharesHistory(ctx, l, imp, rem)
		drop = append(drop, scratchParent)
		if err != nil || !ok {
			if derr := ghsync.DropRefs(ctx, l.Path, drop); derr != nil {
				s.o.Log.WarnContext(ctx, "drop import scratch refs", "import", imp.ID, "error", derr)
			}
			if err != nil {
				return err
			}
			return errors.New("the remote shares no history with the parent repository: it cannot be imported as its fork")
		}
	}
	local, err := ghsync.ListRefs(ctx, l.Path, headsPrefix, tagsPrefix, ghsync.UpstreamPrefix)
	if err != nil {
		return err
	}
	var edits []ghsync.RefEdit
	for ref, sha := range rem {
		if local[ref] != sha { // a retried job finds them written
			edits = append(edits, ghsync.RefEdit{Ref: ref, New: sha, Old: local[ref], Verify: true})
		}
		if imp.Mode == ModeUpstream {
			if up := upstreamRef(ref); local[up] != sha {
				edits = append(edits, ghsync.RefEdit{Ref: up, New: sha})
			}
		}
	}
	for _, ref := range drop {
		edits = append(edits, ghsync.RefEdit{Ref: ref})
	}
	if len(edits) == len(drop) {
		return ghsync.DropRefs(ctx, l.Path, drop)
	}
	return s.o.GitHub.WriteRefs(ctx, l, edits, ghsync.ImportProtocol)
}

// pickDefaultBranch keeps the default branch of the repository when the
// remote has it (the remote HEAD at the start), else takes the branch
// defaultbranch.Pick chooses among those of the remote, in the database
// and as the HEAD of the leased repository (recorded with the refs by the
// journal).
func (s *Service) pickDefaultBranch(ctx context.Context, l *gitstore.Lease, rem map[string]string) error {
	repoID := l.RepoID
	repo, err := s.q.GetRepo(ctx, repoID)
	if err != nil {
		return fmt.Errorf("get repository: %w", err)
	}
	if rem[headsPrefix+repo.Repo.DefaultBranch] != "" {
		return nil
	}
	var branches []string
	for ref := range rem {
		if b, ok := strings.CutPrefix(ref, headsPrefix); ok {
			branches = append(branches, b)
		}
	}
	pick := defaultbranch.Pick(branches)
	if pick == "" {
		return nil // an empty remote
	}
	if err := git.SetHead(ctx, l.Path, pick); err != nil {
		return err
	}
	if err := s.q.SetRepoDefaultBranch(ctx, dbgen.SetRepoDefaultBranchParams{ID: repoID, DefaultBranch: pick}); err != nil {
		return fmt.Errorf("set default branch: %w", err)
	}
	return nil
}

// upstreamRef maps a branch or tag of the upstream to its copy under
// refs/upstream/ (refs/upstream/heads/<b>, refs/upstream/tags/<t>).
func upstreamRef(ref string) string {
	return ghsync.UpstreamPrefix + strings.TrimPrefix(ref, "refs/")
}

// sharesHistory reports whether the default branch of the remote (or any
// branch) has a common ancestor with the default branch of the parent of
// a fork import. The parent tip is fetched into a scratch ref of the
// import (only its missing objects travel).
func (s *Service) sharesHistory(ctx context.Context, l *gitstore.Lease, imp dbgen.Import, rem map[string]string) (bool, error) {
	parent, err := s.q.GetRepo(ctx, imp.ParentRepoID.UUID)
	if noRows(err) {
		return false, errors.New("the parent repository was deleted")
	}
	if err != nil {
		return false, fmt.Errorf("get parent repository: %w", err)
	}
	src, err := s.o.Tier.Acquire(ctx, parent.Repo.ID, gitstore.Read)
	if err != nil {
		return false, fmt.Errorf("acquire parent repository: %w", err)
	}
	defer src.Release()
	head := headsPrefix + parent.Repo.DefaultBranch
	if err := git.FetchBranches(ctx, l.Path, nil, src.Path, "+"+head+":"+scratchParent); err != nil {
		return false, fmt.Errorf("read the parent repository: %w", err)
	}
	tip, err := git.ResolveRef(ctx, l.Path, nil, scratchParent)
	if err != nil || tip == "" {
		return false, errors.New("the parent repository has no default branch")
	}
	repo, err := s.q.GetRepo(ctx, imp.RepoID.UUID)
	if err != nil {
		return false, fmt.Errorf("get repository: %w", err)
	}
	candidates := []string{rem[headsPrefix+repo.Repo.DefaultBranch]}
	for ref, sha := range rem {
		if strings.HasPrefix(ref, headsPrefix) {
			candidates = append(candidates, sha)
		}
	}
	for i, c := range candidates {
		if c == "" || i > 20 {
			continue
		}
		base, err := git.MergeBase(ctx, l.Path, nil, c, tip)
		if err != nil {
			return false, err
		}
		if base != "" {
			return true, nil
		}
	}
	return false, nil
}

// stepFork attaches the repository to the fork network of its parent.
func (s *Service) stepFork(ctx context.Context, imp dbgen.Import) error {
	f, _ := s.forks.Load().(Forks)
	if f == nil {
		return errors.New("fork networks are not available")
	}
	return f.AttachFork(ctx, imp.ParentRepoID.UUID, imp.RepoID.UUID)
}

// stepUpstream records the first sync of the upstream: the git step
// filled refs/upstream/.
func (s *Service) stepUpstream(ctx context.Context, imp dbgen.Import) error {
	return s.finishSync(ctx, imp.RepoID.UUID, 0, nil, nil)
}

// stepLink leaves the link chosen for the import: a GitHub link when a
// GitHub connection authenticates it, a link to the remote otherwise.
func (s *Service) stepLink(ctx context.Context, imp dbgen.Import) error {
	if imp.GithubConnectionID.Valid {
		u, err := remotes.ParseURL(imp.Url)
		if err != nil {
			return err
		}
		owner, name := u.OwnerName()
		return s.o.GitHub.LinkGitHub(ctx, imp.RepoID.UUID, imp.CreatedBy.UUID, imp.GithubConnectionID.UUID, owner, name, imp.Link)
	}
	return s.o.GitHub.LinkRemote(ctx, imp.RepoID.UUID, imp.CreatedBy.UUID, imp.Url, imp.Provider, imp.CredentialID.UUID, imp.Link)
}

// stepReparent makes the repository whose upstream was imported a fork of
// the import, and drops its upstream: the original is local now.
func (s *Service) stepReparent(ctx context.Context, imp dbgen.Import) error {
	f, _ := s.forks.Load().(Forks)
	if f == nil {
		return errors.New("fork networks are not available")
	}
	if err := f.AttachFork(ctx, imp.RepoID.UUID, imp.ReparentRepoID.UUID); err != nil {
		return fmt.Errorf("make the repository a fork of the imported upstream: %w", err)
	}
	if _, err := s.q.DeleteRepoUpstream(ctx, imp.ReparentRepoID.UUID); err != nil {
		return fmt.Errorf("drop the upstream: %w", err)
	}
	return nil
}

// stepMetadata imports the non-git data through the importer of the
// provider; a provider without one notes what was skipped.
func (s *Service) stepMetadata(ctx context.Context, imp dbgen.Import) error {
	im := s.reg.Get(imp.Provider)
	if im == nil || !im.Supported() {
		s.note(ctx, imp.ID, skippedNote(imp.Provider, imp.Include))
		return nil
	}
	r, err := s.o.Remotes.OpenURL(ctx, refOf(imp), imp.Url, imp.Provider)
	if err != nil {
		return err
	}
	api, _ := r.API()
	c := Context{ImportID: imp.ID, RepoID: imp.RepoID.UUID, CreatedBy: imp.CreatedBy.UUID, Remote: r, API: api,
		GitHubConnectionID: imp.GithubConnectionID.UUID, Include: imp.Include,
		Log:  s.o.Log.With("importer", imp.Provider),
		Note: func(ctx context.Context, msg string) { s.note(ctx, imp.ID, msg) },
		Load: func(ctx context.Context, key string, v any) (bool, error) { return s.loadState(ctx, imp.ID, key, v) },
		Save: func(ctx context.Context, key string, v any) error { return s.saveState(ctx, imp.ID, key, v) }}
	err = im.Import(events.Quiet(ctx), c)
	if errors.Is(err, ErrUnsupported) {
		s.note(ctx, imp.ID, skippedNote(imp.Provider, imp.Include))
		return nil
	}
	return err
}

// loadState reads the value saved under key by an earlier attempt.
func (s *Service) loadState(ctx context.Context, id uuid.UUID, key string, v any) (bool, error) {
	raw, err := s.q.GetImportStateValue(ctx, dbgen.GetImportStateValueParams{ID: id, Key: key})
	if err != nil {
		return false, fmt.Errorf("get import state: %w", err)
	}
	if len(raw) == 0 || string(raw) == "null" {
		return false, nil
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return false, fmt.Errorf("decode import state %s: %w", key, err)
	}
	return true, nil
}

// saveState keeps v under key for the next attempts of the import.
func (s *Service) saveState(ctx context.Context, id uuid.UUID, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode import state %s: %w", key, err)
	}
	if err := s.q.SetImportStateValue(ctx, dbgen.SetImportStateValueParams{ID: id, Key: key, Value: raw}); err != nil {
		return fmt.Errorf("set import state: %w", err)
	}
	return nil
}

func skippedNote(provider string, kinds []string) string {
	return fmt.Sprintf("importing %s from %s is not supported yet: only the git data was imported",
		strings.Join(kinds, ", "), provider)
}
