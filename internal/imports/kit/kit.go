// Package kit holds what the importers of the non-git data of GitLab,
// Gitea/Forgejo and SourceForge share (internal/imports/gitlab, gitea,
// sourceforge): the services they write through, the run of the kinds of
// data with a note for each failure, the fetch of the pull request heads,
// and small conversions to the GitHub shapes of the write paths.
//
// The write paths are those of the GitHub import (issues.ImportIssue,
// pulls.ImportPull, releases.ImportRelease...): an importer reads its
// provider, converts each record to the GitHub shape and writes it with
// the ImportContext of Services.ImportContext. The rules come with them:
// numbers and dates kept, authors without a local account recorded as
// external accounts (the user who started the import stays the local
// author, for permissions), no webhook or notification (the import runs under events.Quiet), and an
// import map row per record, so a retried import skips what was done.
package kit

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/issues"
	"github.com/Ervisio/ErvisioRepo/internal/pulls"
	"github.com/Ervisio/ErvisioRepo/internal/releases"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// Services are what the importers write through.
type Services struct {
	// GitHub builds the import contexts and writes the refs through a
	// hook session (journal, no push event).
	GitHub   *ghsync.Service
	Issues   *issues.Service
	Pulls    *pulls.Service
	Releases *releases.Service
	Tier     *gitstore.Tier
}

// ImportContext returns the context of the write paths for the import c
// from a provider named source (the provider of its external accounts),
// whose import map kinds carry prefix.
func (s Services) ImportContext(c imports.Context, source, prefix, baseURL string) ghsync.ImportContext {
	return s.GitHub.NewImportContext(ghsync.ExternalImport{ImportID: c.ImportID, RepoID: c.RepoID,
		CreatedBy: c.CreatedBy, Source: source, Prefix: prefix, BaseURL: baseURL, Include: c.Include, Log: c.Log})
}

// Kind is one kind of data an importer imports (a ghsync.ImportKinds
// name) and the function that does it.
type Kind struct {
	Name string
	Run  func(ctx context.Context) error
}

// Run runs the kinds that c.Include lists, in the order given. The
// failure of a kind is a note and the next kinds still run; a busy
// repository or a cancelled context end the run (the job is retried).
// The kinds of c.Include the importer does not know are noted as
// skipped.
func Run(ctx context.Context, c imports.Context, source string, kinds []Kind) error {
	for _, k := range kinds {
		if !slices.Contains(c.Include, k.Name) {
			continue
		}
		c.Log.InfoContext(ctx, "importing", "import", c.ImportID, "kind", k.Name)
		importprogress.From(ctx).Phase(k.Name)
		if err := k.Run(ctx); err != nil {
			if errors.Is(err, gitstore.ErrBusy) || ctx.Err() != nil {
				return err
			}
			imports.KindFailed(ctx, c, k.Name, err)
		}
	}
	for _, name := range c.Include {
		if !slices.ContainsFunc(kinds, func(k Kind) bool { return k.Name == name }) {
			c.Note(ctx, fmt.Sprintf("importing %s from %s is not supported", name, source))
		}
	}
	return nil
}

// scratchHeads receives the fetch of the pull request heads before they
// are written under refs/pull/.
const scratchHeads = "refs/sync/import-heads/"

// FetchHeads fetches the refs of the remote matching src, a pattern with
// one "*" (refs/merge-requests/*/head), and writes each one as
// refs/pull/<n>/head, n being number(what the "*" matched); refs whose
// number is not ok are left out. The write goes through a hook session
// with ghsync.ImportProtocol (journal, no push). It returns the head
// commits by local number. It runs as the phase pull_heads of the
// progress, then gives the phase back to pulls.
func (s Services) FetchHeads(ctx context.Context, c imports.Context, src string, number func(string) (int64, bool)) (map[int64]string, error) {
	if strings.Count(src, "*") != 1 || !strings.HasPrefix(src, "refs/") {
		return nil, errors.New("invalid head pattern")
	}
	tr := importprogress.From(ctx)
	tr.Phase(importprogress.PullHeads)
	defer tr.Phase(importprogress.Pulls)
	env, err := c.Remote.GitEnv(ctx)
	if err != nil {
		return nil, err
	}
	l, err := s.Tier.Acquire(ctx, c.RepoID, gitstore.Write)
	if err != nil {
		return nil, fmt.Errorf("acquire repository: %w", err)
	}
	defer l.Release()
	if err := git.Exec(ctx, git.Cmd{RepoPath: l.Path, Env: env, Timeout: time.Hour, Args: []string{
		"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules",
		"--", c.Remote.GitURL(), "+" + src + ":" + scratchHeads + "*"}}); err != nil {
		return nil, fmt.Errorf("fetch the pull request heads: %w", remotes.Classify(err))
	}
	scratch, err := ghsync.ListRefs(ctx, l.Path, scratchHeads)
	if err != nil {
		return nil, err
	}
	local, err := ghsync.ListRefs(ctx, l.Path, "refs/pull/")
	if err != nil {
		return nil, err
	}
	heads := map[int64]string{}
	var edits []ghsync.RefEdit
	drop := make([]string, 0, len(scratch))
	for ref, sha := range scratch {
		drop = append(drop, ref)
		n, ok := number(strings.TrimPrefix(ref, scratchHeads))
		if !ok || n <= 0 {
			continue
		}
		target := "refs/pull/" + strconv.FormatInt(n, 10) + "/head"
		heads[n] = sha
		if local[target] != sha {
			edits = append(edits, ghsync.RefEdit{Ref: target, New: sha, Old: local[target], Verify: true})
		}
	}
	slices.Sort(drop)
	if len(edits) == 0 {
		return heads, ghsync.DropRefs(ctx, l.Path, drop)
	}
	slices.SortFunc(edits, func(a, b ghsync.RefEdit) int { return strings.Compare(a.Ref, b.Ref) })
	for _, ref := range drop {
		edits = append(edits, ghsync.RefEdit{Ref: ref})
	}
	if err := s.GitHub.WriteRefs(ctx, l, edits, ghsync.ImportProtocol); err != nil {
		return nil, fmt.Errorf("write the pull request heads: %w", err)
	}
	return heads, nil
}

// Number parses a positive decimal number (the "*" of a head ref).
func Number(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// SyntheticID is a positive import map key for a record that has no
// numeric id on its provider (a GitLab release is known by its tag, an
// approval by its user): a hash of parts, stable across attempts.
func SyntheticID(parts ...string) int64 {
	h := fnv.New64a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	id := int64(h.Sum64() & (1<<63 - 1))
	if id == 0 {
		id = 1
	}
	return id
}

// emoji maps the emoji names of GitLab (and of the awards of other
// providers) to the reactions a repository keeps.
var emoji = map[string]string{
	"thumbsup": "+1", "thumbs_up": "+1", "thumbsdown": "-1", "thumbs_down": "-1",
	"laughing": "laugh", "smile": "laugh", "smiley": "laugh", "joy": "laugh",
	"confused": "confused", "heart": "heart", "tada": "hooray", "rocket": "rocket", "eyes": "eyes",
}

// Reaction returns the reaction of an emoji name ("" when it has none):
// a GitHub reaction name as is, or a known emoji.
func Reaction(name string) string {
	if issues.ValidReaction(name) {
		return name
	}
	return emoji[strings.ToLower(name)]
}

// User returns the user of the GitHub shape for an account of a provider;
// nil for an empty login.
func User(id int64, login string) *ghsync.GitHubUser {
	if login == "" && id == 0 {
		return nil
	}
	return &ghsync.GitHubUser{ID: id, Login: login}
}

// Download returns the download of rawURL through the API client (the
// credential goes only to the host of the API).
func Download(api *remotes.API, rawURL string) releases.Download {
	return func(ctx context.Context, fn func(body io.Reader, size int64) error) error {
		return api.Download(ctx, rawURL, fn)
	}
}

// Date parses a calendar date (YYYY-MM-DD) as midnight UTC; nil when s is
// empty or not a date.
func Date(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil
	}
	return &t
}

// Skipped counts the records an importer left out, with the first
// reason, for one note at the end of a kind.
type Skipped struct {
	N     int
	First string
}

// Add counts one record left out for why.
func (s *Skipped) Add(why string) {
	s.N++
	if s.First == "" {
		s.First = why
	}
}

// Note records the count as a note of c, if any were left out.
func (s *Skipped) Note(ctx context.Context, c imports.Context, what string) {
	if s.N == 0 {
		return
	}
	c.Note(ctx, fmt.Sprintf("%d %s not imported (first: %s)", s.N, what, s.First))
}
