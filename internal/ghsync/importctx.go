package ghsync

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/extaccounts"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
)

// Kinds of the github_import_map rows (GitHub id -> local id), which make
// the importers idempotent.
const (
	MapLabel         = "label"
	MapMilestone     = "milestone"
	MapIssue         = "issue" // GitHub issue ids
	MapPull          = "pull"  // GitHub pull request ids (their issue rows)
	MapComment       = "comment"
	MapReview        = "review"
	MapReviewComment = "review_comment"
	MapRelease       = "release"
	MapAsset         = "asset"
)

// GitHubUser is the user object of the GitHub API. Name, AvatarURL and
// HTMLURL are what a payload tells of the account, when it does (the REST
// user objects carry the avatar and the page; the name comes with GraphQL
// and from other providers).
type GitHubUser struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	HTMLURL   string `json:"html_url,omitempty"`
}

// Repo is the API path of the GitHub repository ("/repos/o/n").
func (ic ImportContext) Repo() string {
	return "/repos/" + url.PathEscape(ic.RemoteOwner) + "/" + url.PathEscape(ic.RemoteName)
}

// Includes reports whether the import covers the kind of data (one of
// ImportKinds), so an importer can take over what another one would do.
func (ic ImportContext) Includes(kind string) bool {
	if ic.st == nil || len(ic.st.imp.Include) == 0 {
		return true
	}
	return slices.Contains(ic.st.imp.Include, kind)
}

// mapKind is the import map kind of kind for the provider of the import:
// GitHub kinds are bare, those of other providers carry their prefix
// ("gitlab.issue"), so the ids of two providers never meet.
func (ic ImportContext) mapKind(kind string) string {
	if ic.st == nil || ic.st.prefix == "" {
		return kind
	}
	return ic.st.prefix + "." + kind
}

// Mapped returns the local id of the GitHub object id of kind (Map*)
// imported into the repository; ok is false when it was not imported yet.
func (ic ImportContext) Mapped(ctx context.Context, q *dbgen.Queries, kind string, id int64) (local uuid.UUID, ok bool, err error) {
	local, err = q.GetGitHubImportMap(ctx, dbgen.GetGitHubImportMapParams{RepoID: ic.RepoID, Kind: ic.mapKind(kind), GithubID: id})
	switch {
	case noRows(err):
		return uuid.Nil, false, nil
	case err != nil:
		return uuid.Nil, false, fmt.Errorf("get import map: %w", err)
	}
	return local, true, nil
}

// Remember records that the GitHub object id of kind was imported as
// local; it belongs in the transaction that creates local, which makes
// the import of the object happen once across retries.
func (ic ImportContext) Remember(ctx context.Context, q *dbgen.Queries, kind string, id int64, local uuid.UUID) error {
	if err := q.InsertGitHubImportMap(ctx, dbgen.InsertGitHubImportMapParams{
		RepoID: ic.RepoID, Kind: ic.mapKind(kind), GithubID: id, LocalID: local}); err != nil {
		return fmt.Errorf("record import map: %w", err)
	}
	return nil
}

// Count returns the number of elements of the list endpoint path of the
// GitHub API (one request), for the total of a phase of the progress;
// false when the import reports no progress or the count failed (the
// total stays unknown).
func (ic ImportContext) Count(ctx context.Context, path string) (int64, bool) {
	if importprogress.From(ctx) == nil || ic.API == nil {
		return 0, false
	}
	n, err := ic.API.Count(ctx, path)
	if err != nil {
		if ctx.Err() == nil {
			ic.Log.WarnContext(ctx, "count for the import progress", "repo", ic.RepoID, "error", safeError(err))
		}
		return 0, false
	}
	return n, true
}

// Time converts a GitHub timestamp; the zero time is NULL.
func Time(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

// Stamp converts a required GitHub timestamp; the zero time (absent from
// the response) becomes the current time.
func Stamp(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		t = time.Now()
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// TimePtr converts an optional GitHub timestamp.
func TimePtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return Time(*t)
}

// importState is shared by the importers of one import job.
type importState struct {
	s       *Service
	imp     dbgen.GithubImport
	issuers []string
	// open opens the GitHub repository for git (FetchPullHeads); nil for
	// another provider.
	open func(ctx context.Context) (remote, error)
	// source names the provider (external accounts); prefix namespaces its
	// import map kinds ("" for GitHub).
	source, prefix string

	mu     sync.Mutex
	users  map[int64]uuid.NullUUID
	linked *bool
	// external caches the external accounts by lower-case login.
	external map[string]uuid.UUID
}

// ExternalImport describes an import of the non-git data of a repository
// from a provider other than GitHub (GitLab, Gitea, SourceForge...). Its
// importers convert the records of the provider to the GitHub shapes the
// GitHub importers of issues, pulls and releases write, and pass them an
// ImportContext from NewImportContext: the same write paths, the same
// rules (numbers and dates kept, external accounts for the authors
// without a local user, idempotent retries).
type ExternalImport struct {
	ImportID, RepoID uuid.UUID
	// CreatedBy is the author of what was written by an account without a
	// local user.
	CreatedBy uuid.UUID
	// Source names the provider ("GitLab", "Forgejo"...): the provider of
	// the external accounts of the import (extaccounts.ProviderOf).
	Source string
	// Prefix namespaces the import map kinds of the provider ("gitlab").
	Prefix string
	// BaseURL is the web URL of the provider: a local user whose external
	// identity was issued there (OIDC issuer) is the author of what that
	// account wrote.
	BaseURL string
	// Include lists the kinds being imported (ImportKinds).
	Include []string
	Log     *slog.Logger
}

// NewImportContext returns the ImportContext of an import from another
// provider. It has no GitHub API and FetchPullHeads fails: the importer
// reads its provider itself.
func (s *Service) NewImportContext(in ExternalImport) ImportContext {
	if in.Log == nil {
		in.Log = s.o.Log
	}
	base := strings.TrimSuffix(in.BaseURL, "/")
	st := &importState{s: s, imp: dbgen.GithubImport{ID: in.ImportID, RepoID: in.RepoID, Include: in.Include,
		CreatedBy: nullUser(in.CreatedBy)}, issuers: []string{base, base + "/"}, source: in.Source,
		prefix: in.Prefix, users: map[int64]uuid.NullUUID{}}
	return ImportContext{ImportID: in.ImportID, RepoID: in.RepoID, CreatedBy: in.CreatedBy, BaseURL: base,
		Log: in.Log, st: st}
}

// Source names the provider of the import ("GitHub", "GitLab"...).
func (ic ImportContext) Source() string {
	if ic.st == nil || ic.st.source == "" {
		return "GitHub"
	}
	return ic.st.source
}

// issuersOf returns the issuers an external identity of the GitHub server
// at base can be recorded with.
func issuersOf(base string) []string {
	api := APIURL(base)
	return []string{base, base + "/", api, api + "/", base + "/login/oauth"}
}

// User returns the local user linked to the GitHub account u (an external
// identity of provider "github", or whose issuer is this GitHub server,
// with the numeric id of u as subject); not valid when there is none. It
// never matches on e-mail addresses.
func (ic ImportContext) User(ctx context.Context, u *GitHubUser) (uuid.NullUUID, error) {
	if u == nil || u.ID <= 0 || ic.st == nil {
		return uuid.NullUUID{}, nil
	}
	st := ic.st
	st.mu.Lock()
	id, ok := st.users[u.ID]
	st.mu.Unlock()
	if ok {
		return id, nil
	}
	var uid uuid.UUID
	var err error
	if st.prefix == "" {
		uid, err = st.s.q.FindLinkedGitHubUser(ctx, dbgen.FindLinkedGitHubUserParams{
			Subject: strconv.FormatInt(u.ID, 10), Issuers: st.issuers})
	} else {
		uid, err = st.s.q.FindLinkedRemoteUser(ctx, dbgen.FindLinkedRemoteUserParams{
			Subject: strconv.FormatInt(u.ID, 10), Issuers: st.issuers})
	}
	switch {
	case noRows(err):
	case err != nil:
		return uuid.NullUUID{}, fmt.Errorf("find linked user: %w", err)
	default:
		id = uuid.NullUUID{UUID: uid, Valid: true}
	}
	st.mu.Lock()
	st.users[u.ID] = id
	st.mu.Unlock()
	return id, nil
}

// AnyLinkedUser reports whether any local user has an external identity of
// the provider of the import. Without one, User never finds anybody, and
// an importer can skip what only linked users bring (reactions).
func (ic ImportContext) AnyLinkedUser(ctx context.Context) (bool, error) {
	if ic.st == nil {
		return false, nil
	}
	st := ic.st
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.linked == nil {
		ok, err := st.s.q.AnyLinkedImportUser(ctx, dbgen.AnyLinkedImportUserParams{Issuers: st.issuers, Github: st.prefix == ""})
		if err != nil {
			return false, fmt.Errorf("find linked users: %w", err)
		}
		st.linked = &ok
	}
	return *st.linked, nil
}

// Author returns the local author of something u wrote on the provider of
// the import, with body clipped to limit characters: the linked user (see
// User), or else the user who started the import, with ext naming u (its
// external account, see External).
func (ic ImportContext) Author(ctx context.Context, u *GitHubUser, body string, limit int) (author, ext uuid.NullUUID, out string, err error) {
	id, err := ic.User(ctx, u)
	if err != nil {
		return uuid.NullUUID{}, uuid.NullUUID{}, "", err
	}
	if id.Valid {
		return id, uuid.NullUUID{}, Clip(body, limit), nil
	}
	ext, err = ic.External(ctx, u)
	if err != nil {
		return uuid.NullUUID{}, uuid.NullUUID{}, "", err
	}
	return nullUser(ic.CreatedBy), ext, Clip(body, limit), nil
}

// External returns the external account of u on the provider of the
// import (recorded or brought up to date once per import), for content
// whose author has no local account; a deleted account (nil u) is the
// "ghost" of the provider. Not valid when u cannot be represented.
func (ic ImportContext) External(ctx context.Context, u *GitHubUser) (uuid.NullUUID, error) {
	if ic.st == nil {
		return uuid.NullUUID{}, nil
	}
	gu := GitHubUser{Login: "ghost"}
	if u != nil && u.Login != "" {
		gu = *u
	}
	id := ""
	if gu.ID > 0 {
		id = strconv.FormatInt(gu.ID, 10)
	}
	provider := extaccounts.ProviderOf(ic.Source())
	if provider == "" {
		provider = extaccounts.SourceOther
	}
	a, ok := extaccounts.New(provider, ic.BaseURL, id, gu.Login, gu.Name, gu.AvatarURL, gu.HTMLURL)
	if !ok {
		return uuid.NullUUID{}, nil
	}
	key := strings.ToLower(a.Login)
	st := ic.st
	st.mu.Lock()
	cached, hit := st.external[key]
	st.mu.Unlock()
	if hit {
		return uuid.NullUUID{UUID: cached, Valid: true}, nil
	}
	got, err := extaccounts.Ensure(ctx, st.s.q, a)
	if err != nil {
		return uuid.NullUUID{}, err
	}
	st.mu.Lock()
	if st.external == nil {
		st.external = map[string]uuid.UUID{}
	}
	st.external[key] = got
	st.mu.Unlock()
	return uuid.NullUUID{UUID: got, Valid: true}, nil
}

// Attribution is the line that older imports put before content of a
// GitHub author u without a local account (external_author_id names the
// author now; the line goes away with the backfill of the import).
func Attribution(u *GitHubUser) string { return attribution(u, "GitHub") }

func attribution(u *GitHubUser, source string) string {
	login := "ghost"
	if u != nil && u.Login != "" {
		login = u.Login
	}
	return "_Originally by @" + login + " on " + source + "._\n\n"
}

// Clip cuts s to at most limit characters (not bytes) without splitting
// a UTF-8 sequence; invalid sequences and NUL bytes (refused by
// PostgreSQL) are replaced.
func Clip(s string, limit int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, string(utf8.RuneError)), string(rune(0)), string(utf8.RuneError))
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}

// FetchPullHeads fetches refs/pull/<n>/head of every pull request of the
// GitHub repository into the local refs/pull/<n>/head (the head commits of
// closed pull requests whose branch is gone, and of fork pull requests,
// exist only there) and returns their commits by number. The write goes
// through a hook session (journal) with ImportProtocol, so it publishes
// no push.
func (ic ImportContext) FetchPullHeads(ctx context.Context) (map[int64]string, error) {
	if ic.st == nil || ic.st.open == nil {
		return nil, fmt.Errorf("fetch pull request heads: no GitHub import")
	}
	return ic.st.s.fetchPullHeads(ctx, ic.st)
}

func (s *Service) fetchPullHeads(ctx context.Context, st *importState) (map[int64]string, error) {
	imp := st.imp
	r, err := st.open(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.o.Tier.Acquire(ctx, imp.RepoID, gitstore.Write)
	if err != nil {
		return nil, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	if err := git.Exec(ctx, git.Cmd{RepoPath: l.Path, Env: r.env, Timeout: fetchTimeout, Args: []string{
		"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules",
		"--", r.url, "+" + pullsPrefix + "*/head:" + scratchPulls + "*"}}); err != nil {
		return nil, fmt.Errorf("fetch pull request heads from GitHub: %w", err)
	}
	scratch, err := listRefs(ctx, l.Path, scratchPulls)
	if err != nil {
		return nil, err
	}
	local, err := listRefs(ctx, l.Path, pullsPrefix)
	if err != nil {
		return nil, err
	}
	heads := make(map[int64]string, len(scratch))
	var edits []edit
	for _, ref := range sortedKeys(scratch) {
		n, err := strconv.ParseInt(strings.TrimPrefix(ref, scratchPulls), 10, 64)
		if err != nil || n <= 0 {
			continue
		}
		sha, target := scratch[ref], pullsPrefix+strconv.FormatInt(n, 10)+"/head"
		heads[n] = sha
		if local[target] != sha {
			edits = append(edits, edit{ref: target, newSHA: sha, oldSHA: local[target], verify: true})
		}
	}
	drop := cleanup(scratch).edits
	if len(edits) == 0 {
		return heads, updateRefsRaw(ctx, l.Path, drop)
	}
	if err := s.updateRefsAs(ctx, l, append(edits, drop...), ImportProtocol); err != nil {
		return nil, err
	}
	return heads, nil
}
