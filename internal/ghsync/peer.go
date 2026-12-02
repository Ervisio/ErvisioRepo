package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// The engine runs two kinds of links with the same code: the GitHub links
// (github_sync_links, authenticated by a GitHub connection, with releases
// and the API) and the links to any Git remote (remote_links, with a
// saved credential or none). linkRow is a link of either table as the
// engine needs it, peer what differs in the refs and the messages.

// Kinds of link.
const (
	linkGitHub = "github"
	linkRemote = "remote"
)

const scratchRemote = "refs/sync/remote/"

// ConflictRemote holds the commit of the remote of a diverged branch of a
// link to a Git remote other than GitHub.
const ConflictRemote = conflictPrefix + "remote/"

// peer describes the other side of a link.
type peer struct {
	label    string // in messages
	scratch  string // namespace a fetch lands in
	conflict string // branch prefix keeping the remote commit of a divergence
}

var (
	githubPeer = peer{label: "GitHub", scratch: scratchPrefix, conflict: ConflictGitHub}
	remotePeer = peer{label: "the remote", scratch: scratchRemote, conflict: ConflictRemote}
)

func (p peer) heads() string { return p.scratch + "heads/" }
func (p peer) tags() string  { return p.scratch + "tags/" }

// conflictRef is the branch holding the remote commit of a divergence on
// ref (refs/heads/<branch>).
func (p peer) conflictRef(ref string) string {
	return p.conflict + strings.TrimPrefix(ref, headsPrefix)
}

// linkRow is a link of either kind.
type linkRow struct {
	kind                                      string
	id, repoID                                uuid.UUID
	mode                                      string
	prune, enabled, runActions, createMissing bool
	trust                                     []string
	failures                                  int32
	peer                                      peer
	gh                                        dbgen.GithubSyncLink // kind github
	rl                                        dbgen.RemoteLink     // kind remote
}

func githubRow(l dbgen.GithubSyncLink) linkRow {
	return linkRow{kind: linkGitHub, id: l.ID, repoID: l.RepoID, mode: l.Mode, prune: l.Prune, enabled: l.Enabled,
		runActions: l.RunActions, createMissing: l.CreateMissing, trust: l.TrustGithub, failures: l.Failures,
		peer: githubPeer, gh: l}
}

func remoteRow(l dbgen.RemoteLink) linkRow {
	return linkRow{kind: linkRemote, id: l.ID, repoID: l.RepoID, mode: l.Mode, prune: l.Prune, enabled: l.Enabled,
		runActions: l.RunActions, trust: l.TrustRemote, failures: l.Failures, peer: remotePeer, rl: l}
}

// protocol is the hook session protocol of the local writes of a link.
func (l linkRow) protocol() string {
	if l.runActions && l.mode != ModeBackup {
		return ActionsProtocol
	}
	return Protocol
}

// remoteRowOf loads the link of a repository to a Git remote;
// ErrNotFound when it has none.
func (s *Service) remoteRowOf(ctx context.Context, repoID uuid.UUID) (linkRow, error) {
	l, err := s.q.GetRemoteLinkByRepo(ctx, repoID)
	if noRows(err) {
		return linkRow{}, ErrNotFound
	}
	if err != nil {
		return linkRow{}, fmt.Errorf("get remote link: %w", err)
	}
	return remoteRow(l), nil
}

// SetRemotes sets the remotes service that opens the links to any Git
// remote (built after this service).
func (s *Service) SetRemotes(r *remotes.Service) { s.remotes.Store(r) }

// openRow opens the remote of a link for git (and the API for GitHub).
func (s *Service) openRow(ctx context.Context, l linkRow) (remote, error) {
	if l.kind == linkGitHub {
		return s.open(ctx, l.gh.ConnectionID, l.gh.RemoteOwner, l.gh.RemoteName)
	}
	rs := s.remotes.Load()
	if rs == nil {
		return remote{}, errors.New("links to Git remotes are not available")
	}
	r, err := rs.OpenURL(ctx, remotes.Ref{CredentialID: l.rl.CredentialID.UUID}, l.rl.Url, l.rl.Provider)
	if err != nil {
		return remote{}, err
	}
	env, err := r.GitEnv(ctx)
	if err != nil {
		return remote{}, err
	}
	return remote{url: r.GitURL(), env: env}, nil
}

// ---- per-ref state and run outcome, by kind ----

func (s *Service) prevStates(ctx context.Context, l linkRow) (map[string]refState, error) {
	m := map[string]refState{}
	if l.kind == linkGitHub {
		rows, err := s.q.ListGitHubSyncRefs(ctx, l.id)
		if err != nil {
			return nil, fmt.Errorf("list sync refs: %w", err)
		}
		for _, r := range rows {
			m[r.Ref] = stateOf(r)
		}
		return m, nil
	}
	rows, err := s.q.ListRemoteLinkRefs(ctx, l.id)
	if err != nil {
		return nil, fmt.Errorf("list remote link refs: %w", err)
	}
	for _, r := range rows {
		m[r.Ref] = remoteStateOf(r)
	}
	return m, nil
}

func remoteStateOf(r dbgen.RemoteLinkRef) refState {
	return refState{local: r.LocalSha, remote: r.RemoteSha, status: r.Status, lastError: r.LastError,
		conflict: r.ConflictSha, resolution: r.Resolution, retries: r.Retries}
}

func (s *Service) saveRef(ctx context.Context, l linkRow, ref string, st refState) error {
	var err error
	if l.kind == linkGitHub {
		err = s.q.UpsertGitHubSyncRef(ctx, dbgen.UpsertGitHubSyncRefParams{LinkID: l.id, Ref: ref,
			LocalSha: st.local, RemoteSha: st.remote, Status: st.status, LastError: st.lastError,
			Retries: st.retries, ConflictSha: st.conflict, Resolution: st.resolution})
	} else {
		err = s.q.UpsertRemoteLinkRef(ctx, dbgen.UpsertRemoteLinkRefParams{LinkID: l.id, Ref: ref,
			LocalSha: st.local, RemoteSha: st.remote, Status: st.status, LastError: st.lastError,
			Retries: st.retries, ConflictSha: st.conflict, Resolution: st.resolution})
	}
	if err != nil {
		return fmt.Errorf("save sync ref: %w", err)
	}
	return nil
}

func (s *Service) deleteRef(ctx context.Context, l linkRow, ref string) error {
	var err error
	if l.kind == linkGitHub {
		err = s.q.DeleteGitHubSyncRef(ctx, dbgen.DeleteGitHubSyncRefParams{LinkID: l.id, Ref: ref})
	} else {
		err = s.q.DeleteRemoteLinkRef(ctx, dbgen.DeleteRemoteLinkRefParams{LinkID: l.id, Ref: ref})
	}
	if err != nil {
		return fmt.Errorf("delete sync ref: %w", err)
	}
	return nil
}

// getRef returns the state of one ref; ok is false when it has none.
func (s *Service) getRef(ctx context.Context, l linkRow, ref string) (refState, bool, error) {
	if l.kind == linkGitHub {
		r, err := s.q.GetGitHubSyncRef(ctx, dbgen.GetGitHubSyncRefParams{LinkID: l.id, Ref: ref})
		if noRows(err) {
			return refState{}, false, nil
		}
		if err != nil {
			return refState{}, false, fmt.Errorf("get sync ref: %w", err)
		}
		return stateOf(r), true, nil
	}
	r, err := s.q.GetRemoteLinkRef(ctx, dbgen.GetRemoteLinkRefParams{LinkID: l.id, Ref: ref})
	if noRows(err) {
		return refState{}, false, nil
	}
	if err != nil {
		return refState{}, false, fmt.Errorf("get sync ref: %w", err)
	}
	return remoteStateOf(r), true, nil
}

func (s *Service) finishRun(ctx context.Context, l linkRow, status, msg string, failures int32, next pgtype.Timestamptz, lfs bool) error {
	var err error
	if l.kind == linkGitHub {
		err = s.q.FinishGitHubSyncRun(ctx, dbgen.FinishGitHubSyncRunParams{ID: l.id, Status: status,
			LastError: msg, Failures: failures, NextAttemptAt: next, LfsSkipped: lfs})
	} else {
		err = s.q.FinishRemoteLinkRun(ctx, dbgen.FinishRemoteLinkRunParams{ID: l.id, Status: status,
			LastError: msg, Failures: failures, NextAttemptAt: next, LfsSkipped: lfs})
	}
	if err != nil {
		return fmt.Errorf("finish sync run: %w", err)
	}
	return nil
}
