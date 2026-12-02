// Package remotes knows the other Git servers that repositories are
// imported from and linked to. It parses and checks their URLs (no
// private address unless the admin allows it), recognizes the provider
// (GitHub, GitLab, Gitea/Forgejo/Codeberg, SourceForge or plain Git),
// keeps the saved credentials (sealed with the master key, owned by a
// user or an organization, reusable) and opens a remote for git and for
// the provider API.
//
// Credentials never appear in a URL or in argv: for HTTPS git receives
// them in its environment (GIT_CONFIG_*), for SSH git runs the server
// binary itself as GIT_SSH ("ervisio-repo ssh-remote", see SSHMain), which
// takes the key from its environment, pins the host key recorded at the
// first connection and applies the same address guard.
//
// GitHub connections (internal/ghsync) stay where they are; a Ref can
// point to one, and Open then uses its token.
package remotes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/netguard"
)

// Providers.
const (
	ProviderGit         = "git"
	ProviderGitHub      = "github"
	ProviderGitLab      = "gitlab"
	ProviderGitea       = "gitea" // Gitea, Forgejo and Codeberg
	ProviderSourceForge = "sourceforge"
)

// Providers lists the known providers.
var Providers = []string{ProviderGit, ProviderGitHub, ProviderGitLab, ProviderGitea, ProviderSourceForge}

// Credential kinds.
const (
	KindToken = "token"
	KindBasic = "basic"
	KindSSH   = "ssh"
)

// Errors returned by the service; their messages are safe to show.
var (
	ErrNotFound    = errors.New("credential not found")
	ErrForbidden   = errors.New("you do not have permission to do this")
	ErrInUse       = errors.New("the credential is used by a link or an upstream")
	ErrNameTaken   = errors.New("a credential with this name already exists")
	ErrNoMasterKey = errors.New("saved credentials need security.master_key_file")
	ErrSealed      = errors.New("cannot open the credential (master key missing or changed)")
	// ErrBlocked: the remote resolves to an address the server may not
	// reach (see [imports] allow_private and allowed_cidrs).
	ErrBlocked = errors.New("the remote points to a non-public address, which this server may not reach (see imports.allow_private)")
	// ErrNoSSH: SSH remotes need the server binary as GIT_SSH.
	ErrNoSSH = errors.New("SSH remotes are not available on this server")
)

// ValidationError is an invalid input; its message is safe to show.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalidf(format string, a ...any) error { return &ValidationError{Msg: fmt.Sprintf(format, a...)} }

// GitHubConnections is the part of the GitHub sync service (ghsync) that
// lets a GitHub connection act as the credential of a remote.
type GitHubConnections interface {
	// UsableConnection checks that who may use the connection for a
	// repository of the namespace ownerID and returns its web URL.
	UsableConnection(ctx context.Context, who auth.Principal, id, ownerID uuid.UUID) (baseURL string, err error)
	// ConnectionToken returns a token of the connection for git and the
	// API, and its web URL.
	ConnectionToken(ctx context.Context, id uuid.UUID) (token, baseURL string, err error)
}

// Options configure New.
type Options struct {
	Pool *pgxpool.Pool
	// MasterKey seals the credentials; without it none can be saved.
	MasterKey []byte
	// Guard limits the addresses remotes may resolve to; nil allows only
	// public addresses.
	Guard *netguard.Guard
	// Executable is the server binary git runs as GIT_SSH for SSH remotes;
	// empty disables SSH remotes.
	Executable string
	Log        *slog.Logger
}

// Service manages the remote credentials and opens remotes.
type Service struct {
	o      Options
	q      *dbgen.Queries
	seal   *Sealer
	guard  *netguard.Guard
	github atomic.Value // GitHubConnections
}

// sealInfo binds the sealed secrets to this use of the master key.
const sealInfo = "ervisio-repo remote credentials v1"

// New builds the service.
func New(o Options) (*Service, error) {
	if o.Pool == nil {
		return nil, errors.New("remotes: pool is required")
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Guard == nil {
		g, err := netguard.New(false, nil)
		if err != nil {
			return nil, err
		}
		o.Guard = g
	}
	seal, err := NewSealer(o.MasterKey, sealInfo)
	if err != nil {
		return nil, err
	}
	return &Service{o: o, q: dbgen.New(o.Pool), seal: seal, guard: o.Guard}, nil
}

// SetGitHub sets the GitHub connections (built after the service).
func (s *Service) SetGitHub(g GitHubConnections) { s.github.Store(g) }

func (s *Service) gh() GitHubConnections {
	g, _ := s.github.Load().(GitHubConnections)
	return g
}

// Guard returns the address guard of the remotes.
func (s *Service) Guard() *netguard.Guard { return s.guard }

func noRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func nullUser(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func ts(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// canManage reports whether who manages the credentials of the namespace
// ownerID: the user itself, the owners and admins of an organization, or
// an instance admin.
func (s *Service) canManage(ctx context.Context, who auth.Principal, ownerID uuid.UUID, ownerKind string) (bool, error) {
	if who.UserID == uuid.Nil {
		return false, nil
	}
	if who.IsAdmin() {
		return true, nil
	}
	if ownerKind == "user" {
		return ownerID == who.UserID, nil
	}
	role, err := s.q.GetOrgMemberRole(ctx, dbgen.GetOrgMemberRoleParams{OrgID: ownerID, UserID: who.UserID})
	if noRows(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("org role: %w", err)
	}
	return authz.OrgRole(role).Manager(), nil
}

// SafeError is the message of err that can be stored and shown: git and
// API errors carry no secret, credentials travel only in the environment.
func SafeError(err error) string {
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	return msg
}
