// Package imports imports repositories from any Git server: a URL (https
// or ssh) with an optional saved credential or GitHub connection, into a
// new repository (or an existing empty one), in one of three modes:
//
//   - new: an independent repository;
//   - fork: a fork of a local repository (same fork network, pull
//     requests between them, pooled objects for a public parent), which
//     must be readable and share history with the remote;
//   - upstream: a repository that follows the remote as its external
//     upstream: refs/upstream/* keep a copy of the remote, Sync
//     fast-forwards the local branches, Compare counts ahead and behind,
//     and ImportUpstream imports the original and makes the repository a
//     local fork of it.
//
// After the git data an import can leave a mirror, backup or sync link
// (internal/ghsync) and import the non-git data through the Importer of
// the provider (see Registry). The import runs as a River job; every step
// is idempotent, so a retried job resumes where it stopped.
package imports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Modes of an import.
const (
	ModeNew      = "new"
	ModeFork     = "fork"
	ModeUpstream = "upstream"
)

// Links an import can leave (LinkNone: one-shot).
const (
	LinkNone   = "none"
	LinkMirror = ghsync.ModeMirror
	LinkBackup = ghsync.ModeBackup
	LinkSync   = ghsync.ModeSync
)

// Entry points an import was started from.
const (
	SourceAPI    = "api"
	SourceGitea  = "gitea"  // POST /api/v1/repos/migrate
	SourceGitHub = "github" // /api/v3 Source Imports
)

// Statuses of an import.
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusDone      = "done"
	StatusError     = "error"
	StatusCancelled = "cancelled"
)

// Steps of a running import.
const (
	StepGit      = "git"
	StepFork     = "fork"
	StepUpstream = "upstream"
	StepLink     = "link"
	StepMetadata = "metadata"
	StepReparent = "reparent"
	StepLFS      = "lfs"
)

// Errors returned by the service; their messages are safe to show.
var (
	ErrNotFound    = errors.New("not found")
	ErrForbidden   = errors.New("you do not have permission to do this")
	ErrNotEmpty    = errors.New("the repository is not empty")
	ErrInProgress  = errors.New("an import into this repository is in progress")
	ErrNotUpstream = errors.New("the repository has no upstream")
	ErrFinished    = errors.New("the import is finished")
)

// ValidationError is an invalid input; its message is safe to show.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalidf(format string, a ...any) error { return &ValidationError{Msg: fmt.Sprintf(format, a...)} }

// Repos is the part of the repository service the package needs.
type Repos interface {
	Create(ctx context.Context, who auth.Principal, in repos.CreateInput, c identity.Client) (repos.Repo, error)
	Get(ctx context.Context, who auth.Principal, owner, name string) (repos.Repo, error)
	GetByID(ctx context.Context, who auth.Principal, id uuid.UUID) (repos.Repo, error)
	Authorize(ctx context.Context, who auth.Principal, owner, name string, action authz.Action) (repos.Repo, error)
	Delete(ctx context.Context, who auth.Principal, owner, name string, c identity.Client) error
}

// Forks attaches an imported repository to the fork network of a local
// parent (*pulls.Service).
type Forks interface {
	AttachFork(ctx context.Context, parentID, forkID uuid.UUID) error
}

// Enqueuer inserts jobs (jobs.Runner).
type Enqueuer interface {
	Enqueue(ctx context.Context, args river.JobArgs) error
}

// Options configure New.
type Options struct {
	Pool    *pgxpool.Pool
	Tier    *gitstore.Tier
	Remotes *remotes.Service
	// GitHub runs the links and the GitHub importers, and writes the refs
	// through the hook sessions.
	GitHub *ghsync.Service
	Log    *slog.Logger
}

// Service imports repositories and follows external upstreams.
type Service struct {
	o     Options
	q     *dbgen.Queries
	reg   *Registry
	repos atomic.Value // Repos
	forks atomic.Value // Forks
	jobs  atomic.Value // Enqueuer
	lfs   atomic.Value // LFSStore
}

// New builds the service, with the importers of the non-git data of
// GitHub (through ghsync) and the placeholders of the other providers.
func New(o Options) (*Service, error) {
	if o.Pool == nil || o.Tier == nil || o.Remotes == nil || o.GitHub == nil {
		return nil, errors.New("imports: pool, tier, remotes and GitHub are required")
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	s := &Service{o: o, q: dbgen.New(o.Pool), reg: NewRegistry()}
	s.reg.Register(githubImporter{gh: o.GitHub})
	for _, p := range []string{remotes.ProviderGitLab, remotes.ProviderGitea} {
		s.reg.Register(Unsupported(p, ghsync.ImportKinds...))
	}
	s.reg.Register(Unsupported(remotes.ProviderSourceForge))
	s.reg.Register(Unsupported(remotes.ProviderGit))
	return s, nil
}

// Registry returns the importers of the non-git data, to register more.
func (s *Service) Registry() *Registry { return s.reg }

// SetRepos sets the repository service (built after the job runner).
func (s *Service) SetRepos(r Repos) { s.repos.Store(r) }

// SetForks sets the fork network service.
func (s *Service) SetForks(f Forks) { s.forks.Store(f) }

// SetEnqueuer sets the job runner.
func (s *Service) SetEnqueuer(e Enqueuer) { s.jobs.Store(e) }

// SetLFS sets the LFS store the LFS objects of the imports go to (none:
// only the pointer files are imported).
func (s *Service) SetLFS(l LFSStore) { s.lfs.Store(l) }

func (s *Service) repoSvc() (Repos, error) {
	r, _ := s.repos.Load().(Repos)
	if r == nil {
		return nil, errors.New("imports: repository service not set")
	}
	return r, nil
}

func (s *Service) enqueue(ctx context.Context, args river.JobArgs) error {
	e, _ := s.jobs.Load().(Enqueuer)
	if e == nil {
		return errors.New("imports: job runner not set")
	}
	return e.Enqueue(ctx, args)
}

func noRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

func nullID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func ts(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

// Import is the state of an import.
type Import struct {
	ID       uuid.UUID
	RepoID   uuid.UUID // uuid.Nil once the repository was deleted
	RepoFull string    // owner/name at the start
	URL      string
	Provider string
	// CredentialID or GitHubConnectionID authenticate the remote.
	CredentialID, GitHubConnectionID uuid.UUID
	Mode                             string
	ParentRepoID, ReparentRepoID     uuid.UUID
	Link                             string
	Include                          []string
	LFS                              bool
	Source                           string
	Status, Step, LastError          string
	// Notes are remarks for the user: kinds of data that were skipped.
	Notes []string
	// Progress is the live progress of the running step (empty until the
	// job reports one).
	Progress              importprogress.State
	CreatedBy             uuid.UUID
	CreatedAt             time.Time
	StartedAt, FinishedAt *time.Time
}

func toImport(r dbgen.Import) Import {
	include, notes := r.Include, r.Notes
	if include == nil {
		include = []string{}
	}
	if notes == nil {
		notes = []string{}
	}
	return Import{ID: r.ID, RepoID: r.RepoID.UUID, RepoFull: r.RepoOwner + "/" + r.RepoName, URL: r.Url,
		Provider: r.Provider, CredentialID: r.CredentialID.UUID, GitHubConnectionID: r.GithubConnectionID.UUID,
		Mode: r.Mode, ParentRepoID: r.ParentRepoID.UUID, ReparentRepoID: r.ReparentRepoID.UUID, Link: r.Link,
		Include: include, LFS: r.Lfs, Source: r.Source, Status: r.Status, Step: r.Step, LastError: r.LastError,
		Notes: notes, Progress: importprogress.Decode(r.Progress), CreatedBy: r.CreatedBy.UUID,
		CreatedAt: r.CreatedAt.Time, StartedAt: ts(r.StartedAt), FinishedAt: ts(r.FinishedAt)}
}

// ---- preview ----

// PreviewInput describes a remote to import.
type PreviewInput struct {
	URL string
	// Provider is a hint; it is detected when empty.
	Provider string
	// CredentialID or GitHubConnectionID authenticate the remote (neither:
	// anonymous).
	CredentialID, GitHubConnectionID uuid.UUID
	// Owner is the namespace the repository would go to (the caller when
	// empty): the credential must be usable there.
	Owner string
}

// LocalRepo is a local repository related to a remote.
type LocalRepo struct {
	ID       uuid.UUID
	FullName string
	// Via says how it relates: imported, linked or upstream.
	Via string
}

// Preview is what an import of a remote would find.
type Preview struct {
	URL           string
	Provider      string
	RepoPath      string
	SuggestedName string
	Description   string
	DefaultBranch string
	Private       bool
	Archived      bool
	Branches      int
	Tags          int
	// NeedsCredential: the remote asked for credentials or refused the
	// given ones.
	NeedsCredential bool
	// Fork and ParentURL: the remote is a fork on its provider.
	Fork      bool
	ParentURL string
	// ForkOf lists the local repositories that came from, or follow, the
	// parent of the remote: the import can be a fork of one of them.
	ForkOf []LocalRepo
	// Kinds are the kinds of non-git data an import could include;
	// Supported is false when the provider has no importer yet.
	Kinds     []string
	Supported bool
}

// namespace resolves the owner namespace of a new repository.
func (s *Service) namespace(ctx context.Context, who auth.Principal, owner string) (dbgen.GetNamespaceByNameRow, error) {
	if owner == "" {
		owner = who.Username
	}
	ns, err := s.q.GetNamespaceByName(ctx, owner)
	if noRows(err) {
		return ns, ErrNotFound
	}
	if err != nil {
		return ns, fmt.Errorf("get namespace: %w", err)
	}
	return ns, nil
}

// Preview looks at a remote before an import: its refs (git ls-remote),
// what its provider says about it, whether it needs a credential, and
// the local repositories its parent maps to when it is a fork.
func (s *Service) Preview(ctx context.Context, who auth.Principal, in PreviewInput) (Preview, error) {
	if who.UserID == uuid.Nil {
		return Preview{}, ErrForbidden
	}
	u, err := remotes.ParseURL(in.URL)
	if err != nil {
		return Preview{}, err
	}
	ns, err := s.namespace(ctx, who, in.Owner)
	if err != nil {
		return Preview{}, err
	}
	ref := remotes.Ref{CredentialID: in.CredentialID, GitHubConnectionID: in.GitHubConnectionID}
	credProvider, err := s.o.Remotes.Authorize(ctx, who, ref, ns.ID, u)
	if err != nil {
		return Preview{}, err
	}
	hint := in.Provider
	if hint == "" {
		hint = credProvider
	}
	r, err := s.o.Remotes.Open(ctx, ref, u, s.o.Remotes.Detect(ctx, u, hint))
	if err != nil {
		return Preview{}, err
	}
	p := Preview{URL: u.String(), Provider: r.Provider, RepoPath: u.RepoPath(), SuggestedName: defaultName(u)}
	refs, err := r.LsRemote(ctx)
	switch {
	case errors.Is(err, remotes.ErrAuth):
		p.NeedsCredential = true
	case errors.Is(err, remotes.ErrBlocked):
		return Preview{}, err
	case err != nil:
		return Preview{}, invalidf("the remote cannot be read: %s", remotes.SafeError(err))
	default:
		p.DefaultBranch, p.Branches, p.Tags = refs.Head, refs.Branches(), refs.Tags()
	}
	if info, err := r.Repo(ctx); err == nil {
		p.Description, p.Private, p.Archived, p.Fork, p.ParentURL = info.Description, info.Private, info.Archived, info.Fork, info.ParentURL
		if p.DefaultBranch == "" {
			p.DefaultBranch = info.DefaultBranch
		}
	}
	if p.ParentURL != "" {
		if p.ForkOf, err = s.localRepos(ctx, who, p.ParentURL); err != nil {
			return Preview{}, err
		}
	}
	imp := s.reg.Get(r.Provider)
	p.Supported = imp != nil && imp.Supported()
	if imp != nil {
		p.Kinds = imp.Kinds()
	}
	if r.Provider == remotes.ProviderGitHub && !r.HasCredential() {
		p.Kinds = []string{ghsync.ImportReleases} // anonymous: public data within the anonymous rate limit
	}
	if p.Kinds == nil {
		p.Kinds = []string{}
	}
	return p, nil
}

// repoName turns the last path segment of a remote into a repository
// name.
// defaultName is the name of a repository imported from u when the
// caller gives none: the last segment of the path, but the project for
// SourceForge, whose Git URLs end with the mount point of the tool
// (/p/<project>/code): "<project>", or "<project>-<mount>" for another
// mount.
func defaultName(u remotes.URL) string {
	owner, name := u.OwnerName()
	host := strings.ToLower(u.Host)
	if host == "sf.net" || host == "sourceforge.net" || strings.HasSuffix(host, ".sf.net") || strings.HasSuffix(host, ".sourceforge.net") {
		if project, ok := strings.CutPrefix(owner, "p/"); ok && project != "" && !strings.Contains(project, "/") {
			if name == "code" || name == "git" {
				name = project
			} else {
				name = project + "-" + name
			}
		}
	}
	return repoName(name)
}

func repoName(s string) string {
	s = strings.TrimSuffix(s, ".git")
	var b strings.Builder
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
			b.WriteRune(c)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), ".-")
}

// localRepos finds the local repositories that came from, or follow, the
// remote at rawURL and that who can read.
func (s *Service) localRepos(ctx context.Context, who auth.Principal, rawURL string) ([]LocalRepo, error) {
	u, err := remotes.ParseURL(rawURL)
	if err != nil {
		return nil, nil //nolint:nilerr // a parent URL the provider reports that does not parse matches nothing
	}
	rows, err := s.q.FindReposByURLKey(ctx, u.Key())
	if err != nil {
		return nil, fmt.Errorf("find repositories by URL: %w", err)
	}
	type found struct {
		id  uuid.UUID
		via string
	}
	var all []found
	for _, r := range rows {
		all = append(all, found{r.RepoID, r.Via})
	}
	if s.o.Remotes.Detect(ctx, u, "") == remotes.ProviderGitHub {
		// Imports and links made with a GitHub connection.
		owner, name := u.OwnerName()
		base := u.WebBase()
		gh, err := s.q.FindGitHubRepos(ctx, dbgen.FindGitHubReposParams{BaseUrl: base, RemoteOwner: owner,
			RemoteName: strings.TrimSuffix(name, ".git")})
		if err != nil {
			return nil, fmt.Errorf("find GitHub repositories: %w", err)
		}
		for _, r := range gh {
			all = append(all, found{r.RepoID, r.Via})
		}
	}
	rs, err := s.repoSvc()
	if err != nil {
		return nil, err
	}
	out := []LocalRepo{}
	seen := map[uuid.UUID]bool{}
	for _, f := range all {
		if seen[f.id] {
			continue
		}
		seen[f.id] = true
		repo, err := rs.GetByID(ctx, who, f.id)
		if err != nil {
			continue // not readable, or gone
		}
		out = append(out, LocalRepo{ID: repo.ID, FullName: repo.FullName(), Via: f.via})
	}
	return out, nil
}

// ---- start ----

// StartInput starts an import.
type StartInput struct {
	URL, Provider                    string
	CredentialID, GitHubConnectionID uuid.UUID
	// Owner, Name, Description and Visibility describe the new repository;
	// Name defaults to the last segment of the URL, Visibility to private.
	Owner, Name, Description, Visibility string
	// Mode is new (default), fork or upstream.
	Mode string
	// Parent is the local repository ("owner/name") a fork import forks.
	Parent string
	// Link is none (default), mirror, backup or sync.
	Link string
	// Include lists the kinds of non-git data (ghsync.ImportKinds); nil
	// imports all the provider supports, an empty slice none.
	Include []string
	LFS     bool
	// Upstream mode: automatic sync and its period.
	AutoSync        bool
	IntervalMinutes int
	// Source is the entry point (SourceAPI when empty).
	Source string
	// Secret is a credential given with the request instead of a saved
	// one (the compatibility endpoints): Start saves it as a credential of
	// the caller first, since every credential is saved.
	Secret *Secret

	// into imports into this existing empty repository instead of a new
	// one (the GitHub Source Imports API); reparent makes the repository
	// a fork of the new one (ImportUpstream).
	into     *repos.Repo
	reparent uuid.UUID
}

// Secret is a token, or a user name and a password, for a remote.
type Secret struct {
	Username, Password, Token string
}

func (sec *Secret) empty() bool { return sec == nil || sec.Password == "" && sec.Token == "" }

// Start checks an import, creates its repository and schedules its job.
// The repository is created with the same rules and quotas as any other;
// the import runs in the background (GetImport follows it).
func (s *Service) Start(ctx context.Context, who auth.Principal, in StartInput, c identity.Client) (Import, error) {
	if in.Secret.empty() {
		return s.start(ctx, who, in, c)
	}
	if in.CredentialID != uuid.Nil || in.GitHubConnectionID != uuid.Nil {
		return Import{}, invalidf("give a saved credential or a secret, not both")
	}
	id, err := s.saveSecret(ctx, who, in.URL, in.Provider, *in.Secret)
	if err != nil {
		return Import{}, err
	}
	in.CredentialID, in.Secret = id, nil
	imp, err := s.start(ctx, who, in, c)
	if err != nil {
		if derr := s.o.Remotes.DeleteCredential(ctx, who, id); derr != nil {
			s.o.Log.WarnContext(ctx, "drop the credential of a failed import", "credential", id, "error", derr)
		}
	}
	return imp, err
}

// saveSecret saves sec as a credential of who for the host of rawURL: a
// token (a password without a user name is one too) or a user name and a
// password.
func (s *Service) saveSecret(ctx context.Context, who auth.Principal, rawURL, provider string, sec Secret) (uuid.UUID, error) {
	u, err := remotes.ParseURL(rawURL)
	if err != nil {
		return uuid.Nil, err
	}
	in := remotes.CredentialInput{URL: rawURL, Provider: provider, Username: sec.Username}
	switch {
	case sec.Token != "":
		in.Kind, in.Secret = remotes.KindToken, sec.Token
	case sec.Username == "":
		in.Kind, in.Secret = remotes.KindToken, sec.Password
	default:
		in.Kind, in.Secret = remotes.KindBasic, sec.Password
	}
	key := []rune(u.Key())
	if len(key) > 80 {
		key = key[:80]
	}
	in.Name = fmt.Sprintf("import %s %s", string(key), uuid.NewString()[:8])
	c, err := s.o.Remotes.CreateCredential(ctx, who, in)
	if err != nil {
		return uuid.Nil, err
	}
	return c.ID, nil
}

func (s *Service) start(ctx context.Context, who auth.Principal, in StartInput, c identity.Client) (Import, error) {
	if who.UserID == uuid.Nil {
		return Import{}, ErrForbidden
	}
	rs, err := s.repoSvc()
	if err != nil {
		return Import{}, err
	}
	u, err := remotes.ParseURL(in.URL)
	if err != nil {
		return Import{}, err
	}
	if in.Mode == "" {
		in.Mode = ModeNew
	}
	if in.Link == "" {
		in.Link = LinkNone
	}
	if in.Source == "" {
		in.Source = SourceAPI
	}
	switch in.Mode {
	case ModeNew, ModeFork, ModeUpstream:
	default:
		return Import{}, invalidf("mode must be new, fork or upstream")
	}
	switch in.Link {
	case LinkNone, LinkMirror, LinkBackup, LinkSync:
	default:
		return Import{}, invalidf("link must be none, mirror, backup or sync")
	}
	if in.Mode == ModeUpstream && in.Link != LinkNone {
		return Import{}, invalidf("an import that follows its upstream cannot also be linked to it")
	}
	owner := in.Owner
	if in.into != nil {
		owner = in.into.Owner
	}
	ns, err := s.namespace(ctx, who, owner)
	if err != nil {
		return Import{}, err
	}
	ref := remotes.Ref{CredentialID: in.CredentialID, GitHubConnectionID: in.GitHubConnectionID}
	credProvider, err := s.o.Remotes.Authorize(ctx, who, ref, ns.ID, u)
	if err != nil {
		return Import{}, err
	}
	if in.Link == LinkBackup || in.Link == LinkSync {
		if ref.None() {
			return Import{}, invalidf("a backup or sync link pushes to the remote: it needs a credential")
		}
	}
	hint := in.Provider
	if hint == "" {
		hint = credProvider
	}
	provider := s.o.Remotes.Detect(ctx, u, hint)
	var parent repos.Repo
	if in.Mode == ModeFork {
		po, pn, ok := strings.Cut(in.Parent, "/")
		if !ok || po == "" || pn == "" {
			return Import{}, invalidf("parent must be owner/name of a local repository")
		}
		if parent, err = rs.Get(ctx, who, po, pn); err != nil {
			return Import{}, err
		}
	} else if in.Parent != "" {
		return Import{}, invalidf("parent applies to fork imports only")
	}
	include, err := s.checkInclude(provider, ref, in.Include)
	if err != nil {
		return Import{}, err
	}
	r, err := s.o.Remotes.Open(ctx, ref, u, provider)
	if err != nil {
		return Import{}, err
	}
	refs, err := r.LsRemote(ctx)
	switch {
	case errors.Is(err, remotes.ErrAuth):
		return Import{}, invalidf("%s", remotes.ErrAuth.Error())
	case errors.Is(err, remotes.ErrBlocked):
		return Import{}, err
	case err != nil:
		return Import{}, invalidf("the remote cannot be read: %s", remotes.SafeError(err))
	}
	if in.Mode == ModeUpstream && in.IntervalMinutes != 0 && (in.IntervalMinutes < minUpstreamMinutes || in.IntervalMinutes > maxUpstreamMinutes) {
		return Import{}, invalidf("intervalMinutes must be between %d and %d", minUpstreamMinutes, maxUpstreamMinutes)
	}
	var repo repos.Repo
	if in.into != nil {
		repo = *in.into
		if err := s.q.DetachRepoImports(ctx, nullID(repo.ID)); err != nil {
			return Import{}, fmt.Errorf("detach finished imports: %w", err)
		}
	} else {
		name := in.Name
		if name == "" {
			name = defaultName(u)
		}
		branch := refs.Head
		if branch == "" {
			branch = "main"
		}
		repo, err = rs.Create(ctx, who, repos.CreateInput{Owner: ns.Name, Name: name, Description: in.Description,
			Visibility: in.Visibility, DefaultBranch: branch}, c)
		if err != nil {
			return Import{}, err
		}
	}
	row, err := s.q.InsertImport(ctx, dbgen.InsertImportParams{ID: uuid.New(), RepoID: nullID(repo.ID),
		RepoOwner: repo.Owner, RepoName: repo.Name, Url: u.String(), UrlKey: u.Key(), Provider: provider,
		CredentialID: ref.CredentialNull(), GithubConnectionID: ref.ConnectionNull(), Mode: in.Mode,
		ParentRepoID: nullID(parent.ID), ReparentRepoID: nullID(in.reparent), Link: in.Link, Include: include,
		Lfs: in.LFS, Source: in.Source, CreatedBy: nullID(who.UserID)})
	if err != nil && in.into == nil {
		// Do not leave behind an empty repository nothing imports into.
		if derr := rs.Delete(context.WithoutCancel(ctx), who, repo.Owner, repo.Name, c); derr != nil {
			s.o.Log.ErrorContext(ctx, "delete the repository of a failed import", "repo", repo.ID, "error", derr)
		}
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return Import{}, ErrInProgress // another import of the same repository
	}
	if err != nil {
		return Import{}, fmt.Errorf("insert import: %w", err)
	}
	if in.Mode == ModeUpstream {
		if err := s.saveUpstream(ctx, repo.ID, who.UserID, u, provider, ref, in.AutoSync, in.IntervalMinutes); err != nil {
			return Import{}, err
		}
	}
	if err := s.enqueue(ctx, RunArgs{ImportID: row.ID}); err != nil {
		return Import{}, fmt.Errorf("enqueue import: %w", err)
	}
	s.o.Log.InfoContext(ctx, "import scheduled", "import", row.ID, "repo", repo.ID, "host", u.Host, "mode", in.Mode,
		"provider", provider)
	return toImport(row), nil
}

// checkInclude validates the kinds of non-git data of an import: nil
// means everything the importer of the provider supports. Without a
// credential GitHub gives its releases only: the anonymous API limit is
// too low for issues and pull requests.
func (s *Service) checkInclude(provider string, ref remotes.Ref, kinds []string) ([]string, error) {
	anonymousGitHub := provider == remotes.ProviderGitHub && ref.None()
	for _, k := range kinds {
		if !slices.Contains(ghsync.ImportKinds, k) {
			return nil, invalidf("include: unknown kind %q", k)
		}
		if anonymousGitHub && k != ghsync.ImportReleases {
			return nil, invalidf("include: without a credential only the releases of a GitHub repository can be imported")
		}
	}
	if kinds != nil {
		// slices.Sorted gives nil for no kinds: the column is NOT NULL.
		return append([]string{}, slices.Compact(slices.Sorted(slices.Values(kinds)))...), nil
	}
	imp := s.reg.Get(provider)
	if imp == nil || !imp.Supported() {
		return []string{}, nil
	}
	if anonymousGitHub {
		return []string{ghsync.ImportReleases}, nil
	}
	return imp.Kinds(), nil
}

// StartInto imports into an existing empty repository who administers
// (the GitHub Source Imports API).
func (s *Service) StartInto(ctx context.Context, who auth.Principal, repo repos.Repo, in StartInput, c identity.Client) (Import, error) {
	if !authz.Allowed(repo.Permission, authz.ActSettings) {
		return Import{}, ErrForbidden
	}
	if cur, err := s.q.GetImportByRepo(ctx, nullID(repo.ID)); err == nil && (cur.Status == StatusPending || cur.Status == StatusRunning) {
		return Import{}, ErrInProgress
	} else if err != nil && !noRows(err) {
		return Import{}, fmt.Errorf("get import: %w", err)
	}
	empty, err := s.empty(ctx, repo.ID)
	if err != nil {
		return Import{}, err
	}
	if !empty {
		return Import{}, ErrNotEmpty
	}
	in.into = &repo
	in.Mode, in.Link = ModeNew, LinkNone
	return s.Start(ctx, who, in, c)
}

// empty reports whether a repository has no branch and no tag.
func (s *Service) empty(ctx context.Context, repoID uuid.UUID) (bool, error) {
	l, err := s.o.Tier.Acquire(ctx, repoID, gitstore.Read)
	if err != nil {
		return false, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	refs, err := ghsync.ListRefs(ctx, l.Path, "refs/heads/", "refs/tags/")
	if err != nil {
		return false, err
	}
	return len(refs) == 0, nil
}

// ---- read ----

// GetImport returns an import who started, or one of a repository who
// can read.
func (s *Service) GetImport(ctx context.Context, who auth.Principal, id uuid.UUID) (Import, error) {
	row, err := s.q.GetImport(ctx, id)
	if noRows(err) {
		return Import{}, ErrNotFound
	}
	if err != nil {
		return Import{}, fmt.Errorf("get import: %w", err)
	}
	if err := s.canSee(ctx, who, row); err != nil {
		return Import{}, err
	}
	return toImport(row), nil
}

func (s *Service) canSee(ctx context.Context, who auth.Principal, row dbgen.Import) error {
	if who.UserID != uuid.Nil && (row.CreatedBy.UUID == who.UserID || who.IsAdmin()) {
		return nil
	}
	if !row.RepoID.Valid {
		return ErrNotFound
	}
	rs, err := s.repoSvc()
	if err != nil {
		return err
	}
	if _, err := rs.GetByID(ctx, who, row.RepoID.UUID); err != nil {
		return ErrNotFound
	}
	return nil
}

// GetRepoImport returns the import of a repository (readers of the
// repository).
func (s *Service) GetRepoImport(ctx context.Context, who auth.Principal, owner, name string) (Import, error) {
	rs, err := s.repoSvc()
	if err != nil {
		return Import{}, err
	}
	repo, err := rs.Authorize(ctx, who, owner, name, authz.ActRead)
	if err != nil {
		return Import{}, err
	}
	row, err := s.q.GetImportByRepo(ctx, nullID(repo.ID))
	if noRows(err) {
		return Import{}, ErrNotFound
	}
	if err != nil {
		return Import{}, fmt.Errorf("get import: %w", err)
	}
	return toImport(row), nil
}

// ListImports returns a page of the imports who started, the most recent
// first, and whether more follow.
func (s *Service) ListImports(ctx context.Context, who auth.Principal, offset, limit int) ([]Import, bool, error) {
	if who.UserID == uuid.Nil {
		return nil, false, ErrForbidden
	}
	if limit <= 0 {
		limit = 30
	}
	limit = min(limit, 100)
	offset = min(max(offset, 0), math.MaxInt32)
	rows, err := s.q.ListImportsByCreator(ctx, dbgen.ListImportsByCreatorParams{CreatedBy: nullID(who.UserID),
		Off: int32(offset), Lim: int32(limit + 1)}) //nolint:gosec // bounded above
	if err != nil {
		return nil, false, fmt.Errorf("list imports: %w", err)
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]Import, 0, len(rows))
	for _, r := range rows {
		out = append(out, toImport(r))
	}
	return out, more, nil
}

// CancelImport stops an import who started (or of a repository who
// administers): the job stops at its next step; what it wrote stays.
func (s *Service) CancelImport(ctx context.Context, who auth.Principal, id uuid.UUID) error {
	if who.UserID == uuid.Nil {
		return ErrForbidden
	}
	row, err := s.q.GetImport(ctx, id)
	if noRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("get import: %w", err)
	}
	if err := s.canSee(ctx, who, row); err != nil {
		return err
	}
	if row.CreatedBy.UUID != who.UserID && !who.IsAdmin() {
		rs, err := s.repoSvc()
		if err != nil {
			return err
		}
		repo, err := rs.GetByID(ctx, who, row.RepoID.UUID)
		if err != nil || !authz.Allowed(repo.Permission, authz.ActSettings) {
			return ErrForbidden
		}
	}
	n, err := s.q.CancelImport(ctx, id)
	if err != nil {
		return fmt.Errorf("cancel import: %w", err)
	}
	if n == 0 {
		return ErrFinished
	}
	return nil
}

// CancelRepoImport cancels the running import of a repository (the GitHub
// Source Imports API).
func (s *Service) CancelRepoImport(ctx context.Context, who auth.Principal, owner, name string) error {
	imp, err := s.GetRepoImport(ctx, who, owner, name)
	if err != nil {
		return err
	}
	return s.CancelImport(ctx, who, imp.ID)
}

// AuthFailed reports whether the import failed because the remote asked
// for credentials or refused them.
func (i Import) AuthFailed() bool {
	return i.Status == StatusError && strings.Contains(i.LastError, remotes.ErrAuth.Error())
}
