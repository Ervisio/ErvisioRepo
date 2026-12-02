package imports

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// Importer imports the non-git data of a repository (labels, milestones,
// issues, pull or merge requests, releases...) from one provider, after
// its git data. It is the extension point of the imports: the importers
// of GitLab, Gitea/Forgejo and SourceForge replace the Unsupported
// placeholders registered by New (Registry.Register keeps one importer
// per provider).
//
// An Importer must be idempotent: a failed import job is retried and the
// importer runs again. It reads the provider through Context.API (or
// Context.Remote), writes through the services that own the data, never
// to the git repository (but refs/pull/<n>/head), runs under an
// events.Quiet context and must not emit events itself. The failure of
// one kind is a note (Context.Note) and the other kinds still run; a
// returned error fails the import, and its message is shown to the user
// and must carry no secret. ErrUnsupported (wrapped or not) does not fail
// it: the kinds are recorded as skipped.
type Importer interface {
	// Provider is the provider it reads (remotes.Provider*).
	Provider() string
	// Kinds are the kinds of data it imports (ghsync.ImportKinds names).
	Kinds() []string
	// Supported is false for a placeholder.
	Supported() bool
	// Import imports the kinds of c.Include.
	Import(ctx context.Context, c Context) error
}

// ErrUnsupported: the importer cannot import the data (yet).
var ErrUnsupported = errors.New("not supported yet")

// Context is what an Importer receives.
type Context struct {
	ImportID uuid.UUID
	// RepoID is the local repository.
	RepoID uuid.UUID
	// CreatedBy started the import: the author of imported data whose
	// author has no local account.
	CreatedBy uuid.UUID
	// Remote is the remote with its credential; API its provider API (nil
	// for a provider without one).
	Remote *remotes.Remote
	API    *remotes.API
	// GitHubConnectionID is set when a GitHub connection authenticates
	// the remote.
	GitHubConnectionID uuid.UUID
	// Include lists the kinds to import (never empty).
	Include []string
	Log     *slog.Logger
	// Note records a remark shown with the import (the same remark once).
	Note func(ctx context.Context, msg string)
	// Load reads into v what an earlier attempt of the import saved under
	// key with Save; false when nothing was. Importers keep there the
	// choices a retry must not change (the numbers given to merge
	// requests).
	Load func(ctx context.Context, key string, v any) (bool, error)
	Save func(ctx context.Context, key string, v any) error
}

// Registry holds one Importer per provider.
type Registry struct {
	mu  sync.RWMutex
	imp map[string]Importer
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{imp: map[string]Importer{}} }

// Register adds or replaces the importer of its provider.
func (r *Registry) Register(i Importer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.imp[i.Provider()] = i
}

// Get returns the importer of a provider, or nil.
func (r *Registry) Get(provider string) Importer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.imp[provider]
}

// KindFailed records the failure of one kind of data as a note of the
// import (the other kinds go on), and logs it.
func KindFailed(ctx context.Context, c Context, kind string, err error) {
	msg := remotes.SafeError(err)
	c.Log.WarnContext(ctx, "import of a kind failed", "import", c.ImportID, "repo", c.RepoID, "kind", kind, "error", msg)
	c.Note(ctx, fmt.Sprintf("%s could not be imported: %s", kind, msg))
}

// unsupported is the placeholder of a provider without an importer yet.
type unsupported struct {
	provider string
	kinds    []string
}

// Unsupported is the placeholder importer of a provider whose non-git
// data cannot be imported yet: an import from it brings the git data and
// notes the kinds it skipped.
func Unsupported(provider string, kinds ...string) Importer {
	return unsupported{provider: provider, kinds: kinds}
}

func (u unsupported) Provider() string { return u.provider }
func (u unsupported) Kinds() []string  { return slices.Clone(u.kinds) }
func (u unsupported) Supported() bool  { return false }
func (u unsupported) Import(context.Context, Context) error {
	return fmt.Errorf("importing data other than git from %s: %w", u.provider, ErrUnsupported)
}

// githubImporter runs the GitHub importers of ghsync (issues, pull
// requests, releases...) for an import of a GitHub URL.
type githubImporter struct{ gh *ghsync.Service }

func (githubImporter) Provider() string { return remotes.ProviderGitHub }
func (githubImporter) Kinds() []string  { return slices.Clone(ghsync.ImportKinds) }
func (githubImporter) Supported() bool  { return true }

func (g githubImporter) Import(ctx context.Context, c Context) error {
	u := c.Remote.URL
	owner, name := u.OwnerName()
	if strings.Contains(owner, "/") {
		return fmt.Errorf("%q is not a GitHub repository path", u.RepoPath())
	}
	base := u.WebBase()
	if strings.EqualFold(u.Host, "github.com") {
		base = ghsync.DefaultBaseURL
	}
	in := ghsync.MetadataImport{ImportID: c.ImportID, RepoID: c.RepoID, RemoteOwner: owner,
		RemoteName: strings.TrimSuffix(name, ".git"), BaseURL: base, ConnectionID: c.GitHubConnectionID,
		Include: c.Include, CreatedBy: c.CreatedBy,
		Failed: func(ctx context.Context, kind string, err error) { KindFailed(ctx, c, kind, err) }}
	if c.GitHubConnectionID == uuid.Nil {
		in.Token = c.Remote.Token()
	}
	return g.gh.ImportMetadata(ctx, in)
}
