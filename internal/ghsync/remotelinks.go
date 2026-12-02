package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// RemoteLink is the link of a repository to any Git remote: a pull
// mirror, a backup or a fast-forward sync, run by the same engine as the
// GitHub links (releases are reconciled with GitHub only).
type RemoteLink struct {
	ID       uuid.UUID
	RepoID   uuid.UUID
	URL      string
	Provider string
	// CredentialID is the saved credential (uuid.Nil: anonymous).
	CredentialID    uuid.UUID
	Mode            string
	Prune           bool
	TrustRemote     []string
	IntervalMinutes int
	Enabled         bool
	RunActions      bool
	Status          string
	LastError       string
	Failures        int
	NextAttemptAt   *time.Time
	LastRunAt       *time.Time
	LastSuccessAt   *time.Time
	LFSSkipped      bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func toRemoteLink(l dbgen.RemoteLink) RemoteLink {
	trust := l.TrustRemote
	if trust == nil {
		trust = []string{}
	}
	return RemoteLink{ID: l.ID, RepoID: l.RepoID, URL: l.Url, Provider: l.Provider, CredentialID: l.CredentialID.UUID,
		Mode: l.Mode, Prune: l.Prune, TrustRemote: trust, IntervalMinutes: int(l.IntervalSeconds / 60),
		Enabled: l.Enabled, RunActions: l.RunActions, Status: l.Status, LastError: l.LastError,
		Failures: int(l.Failures), NextAttemptAt: ts(l.NextAttemptAt), LastRunAt: ts(l.LastRunAt),
		LastSuccessAt: ts(l.LastSuccessAt), LFSSkipped: l.LfsSkipped, CreatedAt: l.CreatedAt.Time, UpdatedAt: l.UpdatedAt.Time}
}

func toRemoteRef(r dbgen.RemoteLinkRef) Ref {
	out := Ref{Ref: r.Ref, LocalSHA: r.LocalSha, RemoteSHA: r.RemoteSha, Status: r.Status,
		LastError: r.LastError, Retries: int(r.Retries), ConflictSHA: r.ConflictSha,
		Resolution: r.Resolution, UpdatedAt: r.UpdatedAt.Time}
	if r.ConflictSha != "" {
		out.ConflictRef = remotePeer.conflictRef(r.Ref)
	}
	return out
}

// RemoteLinkInput sets the link of a repository to a Git remote; nil
// fields take their default.
type RemoteLinkInput struct {
	URL string
	// Provider is detected from the URL when empty.
	Provider        string
	CredentialID    uuid.UUID
	Mode            string
	Prune           *bool
	TrustRemote     []string
	IntervalMinutes *int
	Enabled         *bool
	RunActions      *bool
}

func (s *Service) remoteSvc() (*remotes.Service, error) {
	rs := s.remotes.Load()
	if rs == nil {
		return nil, errors.New("links to Git remotes are not available")
	}
	return rs, nil
}

// GetRemoteLink returns the link of a repository to a Git remote (readers
// of the repository see it, for the mirror banner and the backup state).
func (s *Service) GetRemoteLink(ctx context.Context, who auth.Principal, owner, name string) (RemoteLink, error) {
	repo, err := s.settingsRepo(ctx, who, owner, name, authz.ActRead)
	if err != nil {
		return RemoteLink{}, err
	}
	l, err := s.q.GetRemoteLinkByRepo(ctx, repo.ID)
	if noRows(err) {
		return RemoteLink{}, ErrNotFound
	}
	if err != nil {
		return RemoteLink{}, fmt.Errorf("get remote link: %w", err)
	}
	return toRemoteLink(l), nil
}

// PutRemoteLink creates or replaces the link of a repository to a Git
// remote (repository admins). The credential must be one the caller may
// use for the host of the URL; private addresses are refused unless the
// admin allows them. A repository has one link: ErrLinked while it has a
// GitHub link.
func (s *Service) PutRemoteLink(ctx context.Context, who auth.Principal, owner, name string, in RemoteLinkInput) (RemoteLink, error) {
	repo, err := s.settingsRepo(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return RemoteLink{}, err
	}
	rs, err := s.remoteSvc()
	if err != nil {
		return RemoteLink{}, err
	}
	u, err := remotes.ParseURL(in.URL)
	if err != nil {
		return RemoteLink{}, err
	}
	ref := remotes.Ref{CredentialID: in.CredentialID}
	provider, err := rs.Authorize(ctx, who, ref, repo.OwnerID, u)
	if err != nil {
		return RemoteLink{}, err
	}
	if in.Provider != "" {
		provider = in.Provider
	}
	return s.saveRemoteLink(ctx, repo.ID, who.UserID, u, rs.Detect(ctx, u, provider), ref, in, true)
}

// LinkRemote links a repository to a Git remote for the import that just
// created it (internal/imports): the caller checked the URL and the
// credential.
func (s *Service) LinkRemote(ctx context.Context, repoID, createdBy uuid.UUID, rawURL, provider string, credentialID uuid.UUID, mode string) error {
	u, err := remotes.ParseURL(rawURL)
	if err != nil {
		return err
	}
	_, err = s.saveRemoteLink(ctx, repoID, createdBy, u, provider, remotes.Ref{CredentialID: credentialID},
		RemoteLinkInput{Mode: mode}, false)
	return err
}

func (s *Service) saveRemoteLink(ctx context.Context, repoID, createdBy uuid.UUID, u remotes.URL, provider string, ref remotes.Ref, in RemoteLinkInput, checkImport bool) (RemoteLink, error) {
	switch in.Mode {
	case ModeMirror, ModeBackup, ModeSync:
	default:
		return RemoteLink{}, invalidf("mode must be mirror, backup or sync")
	}
	trust, err := checkTrust(in.TrustRemote)
	if err != nil {
		return RemoteLink{}, err
	}
	if len(trust) > 0 && in.Mode != ModeSync {
		return RemoteLink{}, invalidf("trustRemote applies to sync links only")
	}
	if in.Mode != ModeMirror && ref.None() {
		return RemoteLink{}, invalidf("backup and sync links push to the remote: they need a credential")
	}
	interval := int(MinInterval / time.Minute)
	if in.IntervalMinutes != nil {
		interval = *in.IntervalMinutes
	}
	if interval < int(MinInterval/time.Minute) || interval > maxIntervalMins {
		return RemoteLink{}, invalidf("intervalMinutes must be between %d and %d", int(MinInterval/time.Minute), maxIntervalMins)
	}
	if err := s.linkable(ctx, repoID, linkRemote, checkImport); err != nil {
		return RemoteLink{}, err
	}
	old, oldErr := s.q.GetRemoteLinkByRepo(ctx, repoID)
	if oldErr != nil && !noRows(oldErr) {
		return RemoteLink{}, fmt.Errorf("get remote link: %w", oldErr)
	}
	id := uuid.New()
	if oldErr == nil {
		id = old.ID
	}
	row, err := s.q.UpsertRemoteLink(ctx, dbgen.UpsertRemoteLinkParams{ID: id, RepoID: repoID, Url: u.String(),
		UrlKey: u.Key(), Provider: provider, CredentialID: ref.CredentialNull(), Mode: in.Mode,
		Prune: in.Prune != nil && *in.Prune, TrustRemote: trust, IntervalSeconds: int32(interval * 60), //nolint:gosec // bounded above
		Enabled: in.Enabled == nil || *in.Enabled, RunActions: in.RunActions != nil && *in.RunActions && in.Mode != ModeBackup,
		CreatedBy: nullUser(createdBy)})
	if err != nil {
		return RemoteLink{}, fmt.Errorf("save remote link: %w", err)
	}
	if oldErr == nil && (old.Mode != row.Mode || old.UrlKey != row.UrlKey || old.CredentialID != row.CredentialID) {
		if err := s.q.ResetRemoteLinkRefs(ctx, row.ID); err != nil {
			return RemoteLink{}, fmt.Errorf("reset remote link refs: %w", err)
		}
	}
	if row.Enabled {
		if err := s.enqueue(ctx, RemoteRunArgs{RepoID: row.RepoID}); err != nil {
			s.o.Log.WarnContext(ctx, "enqueue remote link run", "repo", repoID, "error", err)
		}
	}
	s.o.Log.InfoContext(ctx, "remote link saved", "repo", repoID, "mode", row.Mode, "host", u.Host)
	return toRemoteLink(row), nil
}

// DeleteRemoteLink removes the link of a repository to a Git remote.
// Refs already written stay.
func (s *Service) DeleteRemoteLink(ctx context.Context, who auth.Principal, owner, name string) error {
	repo, err := s.settingsRepo(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return err
	}
	n, err := s.q.DeleteRemoteLinkByRepo(ctx, repo.ID)
	if err != nil {
		return fmt.Errorf("delete remote link: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRemoteRefs returns the per-ref state of the link of a repository to
// a Git remote.
func (s *Service) ListRemoteRefs(ctx context.Context, who auth.Principal, owner, name string) ([]Ref, error) {
	repo, err := s.settingsRepo(ctx, who, owner, name, authz.ActRead)
	if err != nil {
		return nil, err
	}
	l, err := s.remoteRowOf(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListRemoteLinkRefs(ctx, l.id)
	if err != nil {
		return nil, fmt.Errorf("list remote link refs: %w", err)
	}
	out := make([]Ref, 0, len(rows))
	for _, r := range rows {
		out = append(out, toRemoteRef(r))
	}
	return out, nil
}

// RunRemote schedules a run of the link to a Git remote now, ignoring
// the backoff (repository admins).
func (s *Service) RunRemote(ctx context.Context, who auth.Principal, owner, name string) error {
	repo, err := s.settingsRepo(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return err
	}
	l, err := s.remoteRowOf(ctx, repo.ID)
	if err != nil {
		return err
	}
	if !l.enabled {
		return invalidf("the link is disabled")
	}
	if err := s.enqueue(ctx, RemoteRunArgs{RepoID: l.repoID, Force: true}); err != nil {
		return fmt.Errorf("enqueue remote link run: %w", err)
	}
	return nil
}

// ResolveRemote settles a divergence of a sync link to a Git remote (see
// Resolve; keep_remote moves the local branch to the remote commit).
func (s *Service) ResolveRemote(ctx context.Context, who auth.Principal, owner, name, ref, resolution string) (Ref, error) {
	repo, err := s.settingsRepo(ctx, who, owner, name, authz.ActSettings)
	if err != nil {
		return Ref{}, err
	}
	l, err := s.remoteRowOf(ctx, repo.ID)
	if err != nil {
		return Ref{}, err
	}
	return s.resolve(ctx, l, ref, resolution)
}

// LinkGitHub links a repository to the GitHub repository owner/name for
// the import that just created it (internal/imports): the caller checked
// that the connection may be used.
func (s *Service) LinkGitHub(ctx context.Context, repoID, createdBy, connectionID uuid.UUID, owner, name, mode string) error {
	switch mode {
	case ModeMirror, ModeBackup, ModeSync:
	default:
		return invalidf("mode must be mirror, backup or sync")
	}
	if err := checkRemote(owner, strings.TrimSuffix(name, ".git")); err != nil {
		return err
	}
	if err := s.linkable(ctx, repoID, linkGitHub, false); err != nil {
		return err
	}
	row, err := s.q.UpsertGitHubSyncLink(ctx, dbgen.UpsertGitHubSyncLinkParams{ID: uuid.New(), RepoID: repoID,
		ConnectionID: connectionID, Mode: mode, RemoteOwner: owner, RemoteName: strings.TrimSuffix(name, ".git"),
		TrustGithub: []string{}, IntervalSeconds: int32(MinInterval / time.Second), Enabled: true,
		CreatedBy: nullUser(createdBy)})
	if err != nil {
		return fmt.Errorf("save sync link: %w", err)
	}
	if err := s.enqueue(ctx, RunArgs{RepoID: row.RepoID}); err != nil {
		s.o.Log.WarnContext(ctx, "enqueue github sync", "repo", repoID, "error", err)
	}
	return nil
}
