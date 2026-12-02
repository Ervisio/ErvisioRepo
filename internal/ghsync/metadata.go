package ghsync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/events"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
)

// MetadataImport runs the importers of the non-git data of a GitHub
// repository for an import of any URL (internal/imports), after its git
// data was written.
type MetadataImport struct {
	ImportID                uuid.UUID
	RepoID                  uuid.UUID
	RemoteOwner, RemoteName string
	// BaseURL is the web URL of the GitHub server (DefaultBaseURL when
	// empty).
	BaseURL string
	// ConnectionID authenticates the API and git; uuid.Nil uses Token, or
	// reads a public repository anonymously.
	ConnectionID uuid.UUID
	Token        string
	// Include lists the kinds to import (ImportKinds); empty imports them
	// all.
	Include   []string
	CreatedBy uuid.UUID
	// Failed, when set, receives the failure of one kind instead of
	// ending the import: the next kinds still run. A busy repository and
	// a cancelled context end it anyway.
	Failed func(ctx context.Context, kind string, err error)
}

// ImportMetadata runs the importers of in.Include, in ImportKinds order,
// under an events.Quiet context; the first failure ends it unless
// in.Failed takes it. Like the import job of this package it
// is idempotent: a retried import skips what was imported.
func (s *Service) ImportMetadata(ctx context.Context, in MetadataImport) error {
	if in.BaseURL == "" {
		in.BaseURL = DefaultBaseURL
	}
	if err := checkRemote(in.RemoteOwner, in.RemoteName); err != nil {
		return err
	}
	var run []Importer
	for _, im := range s.importers() {
		if len(in.Include) == 0 || slices.Contains(in.Include, im.Name()) {
			run = append(run, im)
		}
	}
	if len(run) == 0 {
		return nil
	}
	imp := dbgen.GithubImport{ID: in.ImportID, RepoID: in.RepoID, RemoteOwner: in.RemoteOwner, RemoteName: in.RemoteName,
		ConnectionID: uuid.NullUUID{UUID: in.ConnectionID, Valid: in.ConnectionID != uuid.Nil},
		Include:      in.Include, CreatedBy: nullUser(in.CreatedBy)}
	open := func(ctx context.Context) (remote, error) {
		if in.ConnectionID != uuid.Nil {
			return s.open(ctx, in.ConnectionID, in.RemoteOwner, in.RemoteName)
		}
		env := []string{"GIT_ALLOW_PROTOCOL=https"}
		if in.Token != "" {
			env = gitAuthEnv(in.Token)
		}
		return remote{api: &API{base: APIURL(in.BaseURL), token: in.Token, http: s.apiClient()},
			url: cloneURL(in.BaseURL, in.RemoteOwner, in.RemoteName), env: env, kind: kindToken, base: in.BaseURL}, nil
	}
	r, err := open(ctx)
	if err != nil {
		return err
	}
	st := &importState{s: s, imp: imp, issuers: issuersOf(r.base), users: map[int64]uuid.NullUUID{}, open: open}
	qctx := events.Quiet(ctx)
	tr := importprogress.From(ctx)
	for _, im := range run {
		tr.Phase(im.Name())
		if err := im.Import(qctx, ImportContext{ImportID: imp.ID, RepoID: imp.RepoID,
			RemoteOwner: imp.RemoteOwner, RemoteName: imp.RemoteName, API: r.api,
			CreatedBy: in.CreatedBy, BaseURL: r.base, Log: s.o.Log.With("importer", im.Name()),
			st: st}); err != nil {
			if errors.Is(err, gitstore.ErrBusy) {
				return err
			}
			if in.Failed != nil && ctx.Err() == nil {
				in.Failed(ctx, im.Name(), err)
				continue
			}
			return fmt.Errorf("import %s: %w", im.Name(), err)
		}
	}
	return nil
}

// apiClient is the HTTP client of the API calls made without a
// connection: through the address guard of the remotes when there is one
// (the host comes from a user URL).
func (s *Service) apiClient() *http.Client {
	if rs := s.remotes.Load(); rs != nil {
		return rs.Guard().Client(apiTimeout, 3)
	}
	return s.tokens.http
}

// UsableConnection checks that who may use the GitHub connection id for a
// repository of the namespace ownerID and returns its web URL
// (remotes.GitHubConnections).
func (s *Service) UsableConnection(ctx context.Context, who auth.Principal, id, ownerID uuid.UUID) (string, error) {
	c, err := s.usable(ctx, who, id, ownerID)
	if err != nil {
		return "", err
	}
	return c.BaseUrl, nil
}

// ConnectionToken returns a token of the GitHub connection id and its web
// URL (remotes.GitHubConnections).
func (s *Service) ConnectionToken(ctx context.Context, id uuid.UUID) (string, string, error) {
	row, err := s.q.GetGitHubConnection(ctx, id)
	if noRows(err) {
		return "", "", errors.New("the GitHub connection was deleted")
	}
	if err != nil {
		return "", "", fmt.Errorf("get GitHub connection: %w", err)
	}
	cred, err := s.credential(row.GithubConnection)
	if err != nil {
		return "", "", err
	}
	tok, err := s.tokens.token(ctx, cred)
	if err != nil {
		return "", "", err
	}
	return tok, cred.baseURL, nil
}
