package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// errSkip ends a run without recording it (repository cold or gone);
// errUnchanged ends a backup run with nothing to push.
var (
	errSkip      = errors.New("ghsync: run skipped")
	errUnchanged = errors.New("ghsync: nothing to push")
)

// remote is an opened connection ready for git and the API.
type remote struct {
	api  *API
	url  string
	env  []string
	kind string
	base string // web URL of the GitHub server
}

// open authenticates the connection of a link (or an import) and returns
// the clone URL of owner/name with the git environment carrying the token.
func (s *Service) open(ctx context.Context, connID uuid.UUID, owner, name string) (remote, error) {
	row, err := s.q.GetGitHubConnection(ctx, connID)
	if noRows(err) {
		return remote{}, errors.New("the GitHub connection was deleted")
	}
	if err != nil {
		return remote{}, fmt.Errorf("get GitHub connection: %w", err)
	}
	cred, err := s.credential(row.GithubConnection)
	if err != nil {
		return remote{}, err
	}
	tok, err := s.tokens.token(ctx, cred)
	if err != nil {
		return remote{}, err
	}
	return remote{
		api: &API{base: APIURL(cred.baseURL), token: tok, http: s.tokens.http,
			source: func(ctx context.Context) (string, error) { return s.tokens.token(ctx, cred) }},
		url:  cloneURL(cred.baseURL, owner, name),
		env:  gitAuthEnv(tok),
		kind: cred.kind,
		base: cred.baseURL,
	}, nil
}

// acquire takes a lease on a hot repository; errSkip when it is cold or
// gone, so that a sync never hydrates a repository by itself.
func (s *Service) acquire(ctx context.Context, repoID uuid.UUID, mode gitstore.Mode) (*gitstore.Lease, error) {
	row, err := s.q.GetRepoStorage(ctx, repoID)
	if noRows(err) {
		return nil, errSkip
	}
	if err != nil {
		return nil, fmt.Errorf("load repository state: %w", err)
	}
	if row.StorageState != gitstore.StateHot {
		return nil, errSkip
	}
	l, err := s.o.Tier.Acquire(ctx, repoID, mode)
	if errors.Is(err, gitstore.ErrNotFound) || errors.Is(err, gitstore.ErrCold) {
		return nil, errSkip
	}
	if err != nil {
		return nil, fmt.Errorf("acquire repository: %w", err)
	}
	return l, nil
}

// saveStates writes the per-ref state of a run; refs gone on both sides
// lose their row.
func (s *Service) saveStates(ctx context.Context, link linkRow, states, prev map[string]refState) error {
	for ref, st := range states {
		if old, ok := prev[ref]; ok && old == st {
			continue
		}
		if err := s.saveRef(ctx, link, ref, st); err != nil {
			return err
		}
	}
	for ref := range prev {
		if _, ok := states[ref]; !ok {
			if err := s.deleteRef(ctx, link, ref); err != nil {
				return err
			}
		}
	}
	return nil
}

// finish records the outcome of a run on the link: a failure (of the run
// or of a ref) schedules the next attempt after an exponential backoff.
func (s *Service) finish(ctx context.Context, link linkRow, runErr error, states map[string]refState, lfs bool) error {
	status, msg := stateOK, ""
	refErrs, diverged := 0, 0
	for _, st := range states {
		switch st.status {
		case stateError:
			refErrs++
		case stateDiverged:
			diverged++
		}
	}
	switch {
	case runErr != nil:
		status, msg = stateError, safeError(runErr)
	case refErrs > 0:
		status, msg = stateError, fmt.Sprintf("%d refs could not be synchronized", refErrs)
	case diverged > 0:
		status, msg = stateDiverged, fmt.Sprintf("%d branches diverged from %s", diverged, link.peer.label)
	}
	failures := int32(0)
	next := pgtype.Timestamptz{}
	if status == stateError {
		failures = link.failures + 1
		next = pgtype.Timestamptz{Time: time.Now().Add(backoff(failures)), Valid: true}
	}
	if err := s.finishRun(ctx, link, status, msg, failures, next, lfs); err != nil {
		return err
	}
	if runErr != nil {
		s.o.Log.WarnContext(ctx, "sync link failed", "repo", link.repoID, "kind", link.kind, "mode", link.mode, "error", msg)
	}
	return nil
}

// runLink runs the GitHub link of a repository once. force skips the
// equal-SHA shortcut of a backup (scheduled checks). It returns
// gitstore.ErrBusy when the repository is busy, so that the job is
// retried.
func (s *Service) runLink(ctx context.Context, repoID uuid.UUID, force bool) error {
	link, err := s.q.GetGitHubSyncLinkByRepo(ctx, repoID)
	if noRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get sync link: %w", err)
	}
	return s.runRow(ctx, githubRow(link), force)
}

// runRemoteLink runs the link of a repository to a Git remote once (see
// runLink).
func (s *Service) runRemoteLink(ctx context.Context, repoID uuid.UUID, force bool) error {
	link, err := s.remoteRowOf(ctx, repoID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.runRow(ctx, link, force)
}

func (s *Service) runRow(ctx context.Context, link linkRow, force bool) error {
	if !link.enabled {
		return nil
	}
	prev, err := s.prevStates(ctx, link)
	if err != nil {
		return err
	}
	states, lfs, err := s.runMode(ctx, link, prev, force)
	if errors.Is(err, errSkip) {
		return nil
	}
	if errors.Is(err, gitstore.ErrBusy) {
		return err
	}
	changed := !errors.Is(err, errUnchanged)
	if !changed {
		err = nil
	}
	if err == nil && states != nil {
		if serr := s.saveStates(ctx, link, states, prev); serr != nil {
			err = serr
		}
	}
	if reconcile := s.releaseSync.Load(); err == nil && link.kind == linkGitHub && link.mode == ModeSync && reconcile != nil {
		err = s.syncReleases(ctx, link.gh, states, *reconcile)
	}
	if states == nil {
		states = prev
	}
	if ferr := s.finish(ctx, link, err, states, lfs); ferr != nil {
		return ferr
	}
	if fn := s.after.Load(); fn != nil && err == nil && link.kind == linkGitHub {
		(*fn)(ctx, link.repoID)
	}
	fromGitHub := link.kind == linkGitHub || link.rl.Provider == remotes.ProviderGitHub
	if err == nil && changed && link.mode != ModeBackup && fromGitHub {
		s.ResolveCommitAuthors(ctx, link.repoID, false) // new commits may bring new authors
	}
	return nil
}

func (s *Service) syncReleases(ctx context.Context, link dbgen.GithubSyncLink, states map[string]refState, reconcile func(context.Context, ImportContext) error) error {
	tags := make(map[string]bool)
	for ref, state := range states {
		if tag, ok := strings.CutPrefix(ref, tagsPrefix); ok && state.status == stateOK && state.local != "" && state.local == state.remote {
			tags[tag] = true
		}
	}
	if len(tags) == 0 {
		return nil
	}
	local, err := s.q.GetRepo(ctx, link.RepoID)
	if err != nil {
		return fmt.Errorf("get local repository for release sync: %w", err)
	}
	r, err := s.open(ctx, link.ConnectionID, link.RemoteOwner, link.RemoteName)
	if err != nil {
		return err
	}
	repo, err := getRepo(ctx, r.api, link.RemoteOwner, link.RemoteName)
	if err != nil {
		return fmt.Errorf("get GitHub repository for release sync: %w", err)
	}
	visibility := repo.Visibility
	if visibility == "" {
		visibility = "public"
		if repo.Private {
			visibility = "private"
		}
	}
	if repo.Archived || visibility != local.Repo.Visibility || visibility == "internal" {
		return nil
	}
	if err := reconcile(ctx, ImportContext{
		RepoID: link.RepoID, RemoteOwner: link.RemoteOwner, RemoteName: link.RemoteName,
		API: r.api, BaseURL: r.base, Log: s.o.Log, SyncedTags: tags,
	}); err != nil {
		return fmt.Errorf("sync GitHub releases: %w", err)
	}
	return nil
}

func (s *Service) runMode(ctx context.Context, link linkRow, prev map[string]refState, force bool) (map[string]refState, bool, error) {
	lfs := false
	if link.mode != ModeMirror {
		has, err := s.q.RepoHasLFSObjects(ctx, link.repoID)
		if err != nil {
			return nil, false, fmt.Errorf("check LFS objects: %w", err)
		}
		lfs = has
	}
	mode := gitstore.Write
	if link.mode == ModeBackup {
		mode = gitstore.Read
	}
	l, err := s.acquire(ctx, link.repoID, mode)
	if err != nil {
		return nil, lfs, err
	}
	defer l.Release()
	local, err := listRefs(ctx, l.Path, headsPrefix, tagsPrefix)
	if err != nil {
		return nil, lfs, err
	}
	if link.mode == ModeBackup && !force && unchanged(local, prev) {
		return nil, lfs, errUnchanged // loop prevention: nothing new since the last run
	}
	r, err := s.openRow(ctx, link)
	if err != nil {
		return nil, lfs, err
	}
	if link.kind == linkGitHub && link.createMissing && link.mode != ModeMirror {
		gh := link.gh
		if _, err := getRepo(ctx, r.api, gh.RemoteOwner, gh.RemoteName); notFound(err) {
			if err := createRepo(ctx, r.api, r.kind, gh.RemoteOwner, gh.RemoteName); err != nil {
				return nil, lfs, err
			}
		} else if err != nil {
			return nil, lfs, fmt.Errorf("get GitHub repository: %w", err)
		}
	}
	var states map[string]refState
	switch link.mode {
	case ModeBackup:
		states, err = s.runBackup(ctx, l, link, r, local, prev)
	case ModeMirror:
		states, err = s.runMirror(ctx, l, link, r, local, prev)
	default:
		states, err = s.runSync(ctx, l, link, r, local, prev)
	}
	return states, lfs, err
}

// unchanged reports whether every local branch and tag has the value
// recorded by the last successful push.
func unchanged(local map[string]string, prev map[string]refState) bool {
	n := 0
	for ref, sha := range local {
		if !syncable(ref) {
			continue
		}
		n++
		st, ok := prev[ref]
		if !ok || st.status != stateOK || st.local != sha || st.remote != sha {
			return false
		}
	}
	tracked := 0
	for _, st := range prev {
		if st.local == "" {
			continue // deleted here, kept on the remote (no prune)
		}
		tracked++
	}
	return n == tracked
}

// runBackup pushes every branch and tag to the remote; deletions only with
// prune. LFS objects are not sent.
func (s *Service) runBackup(ctx context.Context, l *gitstore.Lease, link linkRow, r remote, local map[string]string, prev map[string]refState) (map[string]refState, error) {
	var opts []string
	if link.prune {
		opts = append(opts, "--prune")
	}
	res, err := push(ctx, l.Path, r.url, link.peer.label, r.env, opts, []string{
		"+" + headsPrefix + "*:" + headsPrefix + "*", "+" + tagsPrefix + "*:" + tagsPrefix + "*"})
	if err != nil {
		return nil, err
	}
	states := map[string]refState{}
	for ref, sha := range local {
		if !syncable(ref) {
			continue
		}
		st := refState{local: sha, remote: sha, status: stateOK}
		if pr, ok := res[ref]; ok && !pr.ok {
			st = refState{local: sha, remote: prev[ref].remote, status: stateError,
				lastError: link.peer.label + " refused the push: " + pr.summary, retries: prev[ref].retries + 1}
		}
		states[ref] = st
	}
	if !link.prune {
		// Refs deleted here stay on the remote; keep them visible.
		for ref, st := range prev {
			if _, ok := local[ref]; !ok && st.remote != "" {
				states[ref] = refState{remote: st.remote, status: stateOK}
			}
		}
	}
	return states, nil
}

// fetchRemote fetches the remote into the scratch namespace of p and
// returns the scratch refs and the remote refs.
func fetchRemote(ctx context.Context, l *gitstore.Lease, r remote, p peer) (map[string]string, map[string]string, error) {
	if err := fetch(ctx, l.Path, r.url, r.env, p); err != nil {
		return nil, nil, err
	}
	scratch, err := listRefs(ctx, l.Path, p.scratch)
	if err != nil {
		return nil, nil, err
	}
	return scratch, remoteRefs(scratch, p), nil
}

// runMirror makes the repository follow the remote.
func (s *Service) runMirror(ctx context.Context, l *gitstore.Lease, link linkRow, r remote, local map[string]string, prev map[string]refState) (map[string]refState, error) {
	scratch, rem, err := fetchRemote(ctx, l, r, link.peer)
	if err != nil {
		return nil, err
	}
	p := planMirror(link.prune, local, rem)
	failed := s.apply(ctx, l, link.protocol(), p.groups, cleanup(scratch))
	markFailed(p.states, failed, local, rem, prev)
	return p.states, nil
}

// runSync fast-forwards both sides and records divergences.
func (s *Service) runSync(ctx context.Context, l *gitstore.Lease, link linkRow, r remote, local map[string]string, prev map[string]refState) (map[string]refState, error) {
	scratch, rem, err := fetchRemote(ctx, l, r, link.peer)
	if err != nil {
		return nil, err
	}
	p, err := s.planSync(ctx, l.Path, link, local, rem, prev)
	if err != nil {
		_ = updateRefsRaw(ctx, l.Path, cleanup(scratch).edits)
		return nil, err
	}
	p.groups = append(p.groups, resolvedConflicts(local, p.states, prev, link.peer)...)
	failed := s.apply(ctx, l, link.protocol(), p.groups, cleanup(scratch))
	markFailed(p.states, failed, local, rem, prev)
	if err := pushSpecs(ctx, l.Path, r.url, link.peer.label, r.env, p.pushes, p.states, prev); err != nil {
		return nil, err
	}
	return p.states, nil
}

// resolvedConflicts deletes the conflict branch of every divergence that
// the run found settled, if it still holds the remote commit.
func resolvedConflicts(local map[string]string, states, prev map[string]refState, p peer) []group {
	var gs []group
	for _, ref := range sortedKeys(toSet(prev)) {
		old, st := prev[ref], states[ref]
		if old.status != stateDiverged || st.status == stateDiverged || old.conflict == "" {
			continue
		}
		cref := p.conflictRef(ref)
		if local[cref] == old.conflict {
			gs = append(gs, group{ref: cref, edits: []edit{{ref: cref, oldSHA: old.conflict, verify: true}}})
		}
	}
	return gs
}

func toSet(m map[string]refState) map[string]string {
	out := make(map[string]string, len(m))
	for k := range m {
		out[k] = ""
	}
	return out
}

// markFailed turns the refs whose local write failed into errors that keep
// both observed values.
func markFailed(states map[string]refState, failed map[string]error, local, rem map[string]string, prev map[string]refState) {
	for ref, err := range failed {
		if !syncable(ref) {
			continue // conflict branch cleanup: retried next run
		}
		states[ref] = refState{local: local[ref], remote: rem[ref], status: stateError,
			lastError: "local update refused: " + refError(err), retries: prev[ref].retries + 1,
			conflict: prev[ref].conflict, resolution: prev[ref].resolution}
	}
}

// branchRef validates a branch name of the API and returns its ref.
func branchRef(branch string) (string, error) {
	branch = strings.TrimPrefix(branch, headsPrefix)
	if branch == "" || strings.HasPrefix(headsPrefix+branch, conflictPrefix) {
		return "", invalidf("invalid branch")
	}
	return headsPrefix + branch, nil
}
