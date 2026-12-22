package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Temporary Git access of the AI connections: a credential for Git over
// HTTPS and LFS, for one repository and about an hour. Only its hash is
// stored. It is bounded by the connection each time it is used, and deleted
// when what the connection may do changes. What a push may do is checked by
// the hooks (internal/protection).

const (
	// GitCredentialTTL is how long a Git credential works, unless the
	// connection expires before.
	GitCredentialTTL = time.Hour
	// maxGitCredentials bounds the valid ones of a connection.
	maxGitCredentials = 100
	// auditedRefs bounds the refs of a push kept in the activity.
	auditedRefs = 20
)

// Audit actions of the Git access of a connection.
const (
	ActionConnectorGitCredential = "connector.git_credential" //nolint:gosec // an action name
	ActionConnectorGitPush       = "connector.git_push"
)

// errGitCredentialEnded refuses a credential that exists and cannot be used
// any more. It is a known token: nobody is guessing.
var errGitCredentialEnded = fmt.Errorf("%w: temporary Git credential", auth.ErrTokenExpired)

// GitCredential is a new temporary Git credential; Secret is shown once.
type GitCredential struct {
	Secret    string
	Username  string
	Write     bool
	ExpiresAt time.Time
}

// GitCredentialRepo is the repository a Git credential is for, as the
// connection sees it.
type GitCredentialRepo struct {
	ID, OwnerID uuid.UUID
	FullName    string
}

// IssueGitCredential returns a credential of the connection of p for repo,
// to push too when write is set. A refusal is an *auth.ConnectorDenied.
func (s *Service) IssueGitCredential(ctx context.Context, p auth.Principal, repo GitCredentialRepo, write bool, ip string) (GitCredential, error) {
	g := p.Connector
	switch {
	case !s.mcpEnabled:
		return GitCredential{}, ErrConnectorsDisabled
	case g == nil || g.Expired():
		return GitCredential{}, auth.ErrNoToken
	case !g.GitAccess:
		return GitCredential{}, deniedGitAccess()
	case !g.Covers(repo.ID, repo.OwnerID):
		return GitCredential{}, &auth.ConnectorDenied{Status: 403, Msg: "the connection does not cover this repository"}
	}
	if err := contentsAllowed(p, write); err != nil {
		return GitCredential{}, err
	}
	id, err := newID()
	if err != nil {
		return GitCredential{}, err
	}
	secret, hash := auth.NewGitCredential()
	out := GitCredential{Secret: secret, Username: p.Username, Write: write, ExpiresAt: s.now().Add(GitCredentialTTL)}
	if !g.ExpiresAt.IsZero() && g.ExpiresAt.Before(out.ExpiresAt) {
		out.ExpiresAt = g.ExpiresAt
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		// One at a time, for the limit, and after a revocation under way: the
		// credentials it deletes would not include this one.
		if err := q.LockConnectorGrant(ctx, g.ID); err != nil {
			return fmt.Errorf("lock connector grant: %w", err)
		}
		stands, err := q.ConnectorSignInStands(ctx, dbgen.ConnectorSignInStandsParams{
			ConnectorGrantID:  uuid.NullUUID{UUID: g.ID, Valid: true},
			ConnectorFamilyID: uuid.NullUUID{UUID: g.FamilyID, Valid: true}})
		if err != nil {
			return fmt.Errorf("get connector sign-in: %w", err)
		}
		if !stands {
			return auth.ErrNoToken
		}
		n, err := q.CountGitCredentials(ctx, g.ID)
		if err != nil {
			return fmt.Errorf("count git credentials: %w", err)
		}
		if n >= maxGitCredentials {
			return inputErr("the connection has %d Git credentials that still work: use one of them, or wait until one expires", n)
		}
		if err := q.InsertGitCredential(ctx, dbgen.InsertGitCredentialParams{ID: id, GrantID: g.ID, FamilyID: g.FamilyID,
			RepoID: repo.ID, TokenHash: hash, Write: write, ExpiresAt: pgTime(out.ExpiresAt)}); err != nil {
			return fmt.Errorf("insert git credential: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: p.UserID, Action: ActionConnectorGitCredential,
			TargetType: "connector_grant", TargetID: g.ID.String(), IP: ip,
			Data: map[string]any{"client_id": g.ClientID, "repo": repo.FullName, "write": write, "credential_id": id.String(),
				"expires_at": out.ExpiresAt.UTC().Format(time.RFC3339), "outcome": "ok"}})
	})
	if err != nil {
		return GitCredential{}, err
	}
	return out, nil
}

// MsgNoGitAccess refuses a connection without the Git switch.
const MsgNoGitAccess = "the connection does not allow Git access"

func deniedGitAccess() *auth.ConnectorDenied {
	return &auth.ConnectorDenied{Status: 403, Msg: MsgNoGitAccess, Scope: "git"}
}

// contentsAllowed checks the permission for code of a connection: Git gives
// nothing but code.
func contentsAllowed(p auth.Principal, write bool) error {
	level := authz.AppRead
	if write {
		level = authz.AppWrite
	}
	if !p.ConnectorAllows(authz.AppContents, level) {
		return auth.DeniedPermission(authz.AppContents, level, "")
	}
	return nil
}

// LookupGitCredential implements auth.GitCredentialLookup. The answer is
// bounded by the connection as it is now, on the repository of the
// credential only.
func (s *Service) LookupGitCredential(ctx context.Context, token string) (auth.Principal, error) {
	if !s.mcpEnabled {
		return auth.Principal{}, auth.ErrTokenAudience
	}
	row, err := s.q.GetGitCredential(ctx, auth.HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Principal{}, auth.ErrNoToken
	}
	if err != nil {
		return auth.Principal{}, fmt.Errorf("get git credential: %w", err)
	}
	perms := authz.AppPermissions{}
	if err := json.Unmarshal(row.Permissions, &perms); err != nil {
		return auth.Principal{}, fmt.Errorf("decode connector permissions: %w", err)
	}
	g := &auth.ConnectorGrant{ID: row.GrantID, AppID: row.AppID, ClientID: row.ClientID, Name: row.GrantName, Permissions: perms,
		AllRepos: row.RepoSelection == RepoSelectionAll, RepoIDs: row.RepoIds, OwnerIDs: row.OwnerIds,
		Destructive: row.Destructive, GitAccess: row.GitAccess, ExpiresAt: row.GrantExpiresAt.Time}
	if !row.ExpiresAt.Time.After(s.now()) || row.SuspendedAt.Valid || !g.GitAccess || !g.Covers(row.RepoID, row.OwnerID) {
		return auth.Principal{}, errGitCredentialEnded
	}
	g.AllRepos, g.RepoIDs, g.OwnerIDs = false, []uuid.UUID{row.RepoID}, nil
	p := auth.Principal{UserID: row.UserID, Username: row.Username, Role: row.Role, Method: auth.MethodToken, TokenID: row.ID,
		Scopes: []string{auth.ScopeReadRepo}, Connector: g,
		GitCredential: &auth.GitCredential{ID: row.ID, RepoID: row.RepoID, Write: row.Write}}
	if err := contentsAllowed(p, row.Write); err != nil {
		return auth.Principal{}, errGitCredentialEnded //nolint:nilerr // the permission is gone: so is the credential
	}
	if row.Write {
		p.Scopes = []string{auth.ScopeWriteRepo}
	}
	if err := s.q.TouchGitCredential(ctx, row.ID); err != nil {
		return auth.Principal{}, fmt.Errorf("touch git credential: %w", err)
	}
	if err := s.q.TouchConnectorGrant(ctx, row.GrantID); err != nil {
		return auth.Principal{}, fmt.Errorf("touch connector grant: %w", err)
	}
	return p, nil
}

// GitPush is a push made with a temporary Git credential.
type GitPush struct {
	Repo string
	IP   string
	// Refs are the branches and tags it changed.
	Refs []string
	// Refused is the message of the hook that refused it, if any.
	Refused string
}

// RecordGitPush adds a push to the activity of its connection.
func RecordGitPush(ctx context.Context, q audit.Inserter, p auth.Principal, push GitPush) error {
	if p.Connector == nil || p.GitCredential == nil {
		return nil
	}
	data := map[string]any{"client_id": p.Connector.ClientID, "repo": push.Repo, "credential_id": p.GitCredential.ID.String(),
		"ref_count": len(push.Refs)}
	refs := make([]string, 0, min(len(push.Refs), auditedRefs))
	for _, r := range push.Refs[:min(len(push.Refs), auditedRefs)] {
		refs = append(refs, strings.TrimPrefix(strings.TrimPrefix(r, "refs/heads/"), "refs/"))
	}
	slices.Sort(refs)
	data["refs"] = refs
	switch {
	case push.Refused != "":
		data["outcome"], data["reason"] = "denied", clipReason(push.Refused)
	case len(push.Refs) == 0:
		data["outcome"] = "error"
	default:
		data["outcome"] = "ok"
	}
	if err := audit.Record(ctx, q, audit.Event{Actor: p.UserID, Action: ActionConnectorGitPush, TargetType: "connector_grant",
		TargetID: p.Connector.ID.String(), IP: push.IP, Data: data}); err != nil {
		return fmt.Errorf("record git push: %w", err)
	}
	return nil
}

func clipReason(s string) string {
	const limit = 500
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "..."
	}
	return s
}
