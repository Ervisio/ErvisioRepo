package ghsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/extaccounts"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// Authors of imported repositories: the attribution lines of older
// imports become external accounts (AttributionArgs), and the commit
// authors of repositories from GitHub are resolved there once per address
// (CommitAuthorsArgs). Pages only read what these jobs stored; they never
// call a provider.

const (
	authorsTimeout = time.Hour
	// AuthorsScanInterval is how often the backfills look for work.
	AuthorsScanInterval = 24 * time.Hour
	attributionPage     = 200
	// commitAuthorScan bounds the newest commits whose authors are read.
	commitAuthorScan = 50000
	// commitAuthorRescan is the least time between two resolutions of a
	// repository that a sync asks for; shorter than the snooze of a run
	// that has more to ask, so the continuation is never skipped.
	commitAuthorRescan = 30 * time.Minute
	commitAuthorsWait  = time.Hour
	// Addresses asked per run: GraphQL takes graphQLCommits per request
	// with a credential; anonymous requests (60 an hour) go one by one.
	commitAuthorsAuthenticated = 1000
	commitAuthorsAnonymous     = 50
	graphQLCommits             = 50
	commitAuthorsDueBatch      = 20
)

// pendingStates keeps one job per arguments queued or running; a finished
// one does not stop the next.
var pendingStates = []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending,
	rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled}

// AttributionArgs moves the attribution lines of older imports ("_Originally
// by @login on GitHub._") of a repository to external accounts; the zero
// RepoID goes through every imported repository.
type AttributionArgs struct {
	RepoID uuid.UUID `json:"repo_id,omitempty"`
}

// Kind implements river.JobArgs.
func (AttributionArgs) Kind() string { return "ghsync_import_authors" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (AttributionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: pendingStates}}
}

// CommitAuthorsArgs resolves on GitHub the commit authors of a repository
// imported from or linked to it.
type CommitAuthorsArgs struct {
	RepoID uuid.UUID `json:"repo_id"`
	// Force runs even when the last resolution is recent.
	Force bool `json:"force,omitempty"`
}

// Kind implements river.JobArgs.
func (CommitAuthorsArgs) Kind() string { return "ghsync_commit_authors" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (CommitAuthorsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: pendingStates}}
}

// CommitAuthorsDueArgs schedules the resolution of the repositories from
// GitHub never resolved yet, a few at a time.
type CommitAuthorsDueArgs struct{}

// Kind implements river.JobArgs.
func (CommitAuthorsDueArgs) Kind() string { return "ghsync_commit_authors_due" }

type attributionWorker struct {
	river.WorkerDefaults[AttributionArgs]
	s *Service
}

func (w *attributionWorker) Timeout(*river.Job[AttributionArgs]) time.Duration { return authorsTimeout }

func (w *attributionWorker) Work(ctx context.Context, job *river.Job[AttributionArgs]) error {
	return w.s.backfillAttributions(ctx, job.Args.RepoID)
}

type commitAuthorsWorker struct {
	river.WorkerDefaults[CommitAuthorsArgs]
	s *Service
}

func (w *commitAuthorsWorker) Timeout(*river.Job[CommitAuthorsArgs]) time.Duration {
	return authorsTimeout
}

func (w *commitAuthorsWorker) Work(ctx context.Context, job *river.Job[CommitAuthorsArgs]) error {
	more, err := w.s.resolveCommitAuthors(ctx, job.Args.RepoID, job.Args.Force)
	if err != nil {
		return busy(err)
	}
	if more {
		return river.JobSnooze(commitAuthorsWait) // the anonymous rate limit
	}
	return nil
}

type commitAuthorsDueWorker struct {
	river.WorkerDefaults[CommitAuthorsDueArgs]
	s *Service
}

func (w *commitAuthorsDueWorker) Work(ctx context.Context, _ *river.Job[CommitAuthorsDueArgs]) error {
	ids, err := w.s.q.ListUnscannedGitHubRepos(ctx, commitAuthorsDueBatch)
	if err != nil {
		return fmt.Errorf("list repositories to resolve: %w", err)
	}
	for _, id := range ids {
		if err := w.s.enqueue(ctx, CommitAuthorsArgs{RepoID: id}); err != nil {
			return fmt.Errorf("enqueue commit authors: %w", err)
		}
	}
	return nil
}

// AfterImport schedules what follows an import of repoID, finished or
// failed: the attribution lines it may hold (an import that ran on an
// older version) become external accounts. A failure is only logged.
func (s *Service) AfterImport(ctx context.Context, repoID uuid.UUID) {
	if err := s.enqueue(ctx, AttributionArgs{RepoID: repoID}); err != nil {
		s.o.Log.WarnContext(ctx, "schedule the import authors", "repo", repoID, "error", err)
	}
}

// ResolveCommitAuthors schedules the resolution of the commit authors of
// repoID on GitHub, when it comes from there: force after the git data of
// an import, otherwise at most once per commitAuthorRescan (syncs). A
// failure is only logged.
func (s *Service) ResolveCommitAuthors(ctx context.Context, repoID uuid.UUID, force bool) {
	if err := s.enqueue(ctx, CommitAuthorsArgs{RepoID: repoID, Force: force}); err != nil {
		s.o.Log.WarnContext(ctx, "schedule the commit authors", "repo", repoID, "error", err)
	}
}

// ---- attribution lines ----

// attributed is a row of imported content that starts with an attribution
// line.
type attributed struct {
	id   uuid.UUID
	body string
}

type attributedTable struct {
	name string
	list func(ctx context.Context, repo, after uuid.UUID) ([]attributed, error)
	set  func(ctx context.Context, id, ext uuid.UUID, body string) error
	// comment bodies cannot be empty.
	comment bool
}

func (s *Service) attributedTables() []attributedTable {
	q := s.q
	nid := func(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
	return []attributedTable{
		{name: "issues",
			list: func(ctx context.Context, repo, after uuid.UUID) ([]attributed, error) {
				rows, err := q.ListAttributedIssues(ctx, dbgen.ListAttributedIssuesParams{RepoID: repo, After: after, Lim: attributionPage})
				out := make([]attributed, 0, len(rows))
				for _, r := range rows {
					out = append(out, attributed{r.ID, r.Body})
				}
				return out, err
			},
			set: func(ctx context.Context, id, ext uuid.UUID, body string) error {
				return q.SetIssueExternalAuthor(ctx, dbgen.SetIssueExternalAuthorParams{ID: id, ExternalAuthorID: nid(ext), Body: body})
			}},
		{name: "issue comments", comment: true,
			list: func(ctx context.Context, repo, after uuid.UUID) ([]attributed, error) {
				rows, err := q.ListAttributedIssueComments(ctx, dbgen.ListAttributedIssueCommentsParams{RepoID: repo, After: after, Lim: attributionPage})
				out := make([]attributed, 0, len(rows))
				for _, r := range rows {
					out = append(out, attributed{r.ID, r.Body})
				}
				return out, err
			},
			set: func(ctx context.Context, id, ext uuid.UUID, body string) error {
				return q.SetIssueCommentExternalAuthor(ctx, dbgen.SetIssueCommentExternalAuthorParams{ID: id, ExternalAuthorID: nid(ext), Body: body})
			}},
		{name: "reviews",
			list: func(ctx context.Context, repo, after uuid.UUID) ([]attributed, error) {
				rows, err := q.ListAttributedPullReviews(ctx, dbgen.ListAttributedPullReviewsParams{RepoID: repo, After: after, Lim: attributionPage})
				out := make([]attributed, 0, len(rows))
				for _, r := range rows {
					out = append(out, attributed{r.ID, r.Body})
				}
				return out, err
			},
			set: func(ctx context.Context, id, ext uuid.UUID, body string) error {
				return q.SetPullReviewExternalAuthor(ctx, dbgen.SetPullReviewExternalAuthorParams{ID: id, ExternalAuthorID: nid(ext), Body: body})
			}},
		{name: "review comments", comment: true,
			list: func(ctx context.Context, repo, after uuid.UUID) ([]attributed, error) {
				rows, err := q.ListAttributedPullReviewComments(ctx, dbgen.ListAttributedPullReviewCommentsParams{RepoID: repo, After: after, Lim: attributionPage})
				out := make([]attributed, 0, len(rows))
				for _, r := range rows {
					out = append(out, attributed{r.ID, r.Body})
				}
				return out, err
			},
			set: func(ctx context.Context, id, ext uuid.UUID, body string) error {
				return q.SetPullReviewCommentExternalAuthor(ctx, dbgen.SetPullReviewCommentExternalAuthorParams{ID: id, ExternalAuthorID: nid(ext), Body: body})
			}},
		{name: "releases",
			list: func(ctx context.Context, repo, after uuid.UUID) ([]attributed, error) {
				rows, err := q.ListAttributedReleases(ctx, dbgen.ListAttributedReleasesParams{RepoID: repo, After: after, Lim: attributionPage})
				out := make([]attributed, 0, len(rows))
				for _, r := range rows {
					out = append(out, attributed{r.ID, r.Body})
				}
				return out, err
			},
			set: func(ctx context.Context, id, ext uuid.UUID, body string) error {
				return q.SetReleaseExternalAuthor(ctx, dbgen.SetReleaseExternalAuthorParams{ID: id, ExternalAuthorID: nid(ext), Body: body})
			}},
	}
}

// backfillAttributions moves the attribution lines of repoID, or of every
// imported repository when repoID is zero. A repository that fails is
// logged and the others go on; the job is retried when one failed.
func (s *Service) backfillAttributions(ctx context.Context, repoID uuid.UUID) error {
	if repoID != uuid.Nil {
		return s.backfillRepoAttributions(ctx, repoID)
	}
	var failed error
	after := uuid.Nil
	for {
		ids, err := s.q.ListImportedRepos(ctx, dbgen.ListImportedReposParams{After: after, Lim: attributionPage})
		if err != nil {
			return fmt.Errorf("list imported repositories: %w", err)
		}
		for _, id := range ids {
			if err := s.backfillRepoAttributions(ctx, id); err != nil {
				if ctx.Err() != nil {
					return err
				}
				s.o.Log.WarnContext(ctx, "import authors", "repo", id, "error", err)
				failed = err
			}
		}
		if len(ids) < attributionPage {
			return failed
		}
		after = ids[len(ids)-1]
	}
}

// importProvider is the provider of the imports table that reads the
// accounts of provider (Forgejo and Codeberg come through Gitea).
func importProvider(provider string) string {
	switch provider {
	case extaccounts.SourceForgejo, extaccounts.SourceCodeberg:
		return extaccounts.SourceGitea
	}
	return provider
}

func (s *Service) backfillRepoAttributions(ctx context.Context, repoID uuid.UUID) error {
	sources, err := s.q.ListRepoImportSources(ctx, uuid.NullUUID{UUID: repoID, Valid: true})
	if err != nil {
		return fmt.Errorf("list import sources: %w", err)
	}
	bases := map[string]string{}
	for _, src := range sources {
		if u, err := remotes.ParseURL(src.Url); err == nil {
			bases[src.Provider] = u.WebBase()
		}
	}
	accounts := map[string]uuid.UUID{}
	account := func(login, source string) (uuid.UUID, error) {
		provider := extaccounts.ProviderOf(source)
		base := bases[importProvider(provider)]
		if base == "" {
			base = extaccounts.DefaultBase(provider)
		}
		key := provider + "\x00" + strings.ToLower(login)
		if id, ok := accounts[key]; ok {
			return id, nil
		}
		a, ok := extaccounts.New(provider, base, "", login, "", "", "")
		if !ok {
			accounts[key] = uuid.Nil
			return uuid.Nil, nil
		}
		id, err := extaccounts.Ensure(ctx, s.q, a)
		if err != nil {
			return uuid.Nil, err
		}
		accounts[key] = id
		return id, nil
	}
	moved := 0
	for _, t := range s.attributedTables() {
		after := uuid.Nil
		for {
			rows, err := t.list(ctx, repoID, after)
			if err != nil {
				return fmt.Errorf("list attributed %s: %w", t.name, err)
			}
			for _, r := range rows {
				after = r.id
				login, source, rest, ok := extaccounts.ParseAttribution(r.body)
				if !ok {
					continue
				}
				ext, err := account(login, source)
				if err != nil {
					return err
				}
				if ext == uuid.Nil {
					continue // no server to name the account on: the line stays
				}
				if t.comment && strings.TrimSpace(rest) == "" {
					rest = "_(empty comment)_"
				}
				if err := t.set(ctx, r.id, ext, rest); err != nil {
					return fmt.Errorf("set the external author of %s: %w", t.name, err)
				}
				moved++
			}
			if len(rows) < attributionPage {
				break
			}
		}
	}
	if moved > 0 {
		s.o.Log.InfoContext(ctx, "import authors moved to external accounts", "repo", repoID, "rows", moved)
	}
	return nil
}

// ---- commit authors ----

// githubSource is where a repository comes from on GitHub and what reads it.
type githubSource struct {
	base, owner, name string
	connection        uuid.UUID
	credential        uuid.UUID
	rawURL            string
}

func (s *Service) githubSource(ctx context.Context, repoID uuid.UUID) (githubSource, bool, error) {
	rows, err := s.q.ListRepoGitHubSources(ctx, uuid.NullUUID{UUID: repoID, Valid: true})
	if err != nil {
		return githubSource{}, false, fmt.Errorf("list GitHub sources: %w", err)
	}
	var best githubSource
	found := false
	for _, r := range rows {
		u, err := remotes.ParseURL(r.Url)
		if err != nil {
			continue
		}
		owner, name := u.OwnerName()
		if !remoteOwnerRe.MatchString(owner) || !remoteNameRe.MatchString(name) {
			continue
		}
		base := u.WebBase()
		if strings.EqualFold(u.Host, "github.com") {
			base = DefaultBaseURL
		}
		src := githubSource{base: base, owner: owner, name: name, connection: r.GithubConnectionID.UUID,
			credential: r.CredentialID.UUID, rawURL: r.Url}
		// A credential reads private repositories and lifts the rate limit.
		if !found || (best.connection == uuid.Nil && best.credential == uuid.Nil) {
			best, found = src, true
		}
	}
	return best, found, nil
}

// sourceAPI opens the GitHub API for src: its connection, its saved credential
// or anonymously.
func (s *Service) sourceAPI(ctx context.Context, src githubSource) (*API, error) {
	if src.connection != uuid.Nil {
		r, err := s.open(ctx, src.connection, src.owner, src.name)
		if err != nil {
			return nil, err
		}
		return r.api, nil
	}
	token := ""
	if rs := s.remotes.Load(); rs != nil && src.credential != uuid.Nil {
		r, err := rs.OpenURL(ctx, remotes.Ref{CredentialID: src.credential}, src.rawURL, remotes.ProviderGitHub)
		if err != nil {
			return nil, err
		}
		token = r.Token()
	}
	return &API{base: APIURL(src.base), token: token, http: s.apiClient()}, nil
}

// resolveCommitAuthors asks GitHub the account of the commit authors of
// repoID that are neither local users nor known no-reply addresses nor
// already asked; more reports that some are left for a later run (the
// anonymous rate limit).
func (s *Service) resolveCommitAuthors(ctx context.Context, repoID uuid.UUID, force bool) (more bool, err error) {
	if !force {
		last, err := s.q.GetCommitAuthorScan(ctx, repoID)
		switch {
		case err == nil && time.Since(last.Time) < commitAuthorRescan:
			return false, nil
		case err != nil && !noRows(err):
			return false, fmt.Errorf("get commit author scan: %w", err)
		}
	}
	src, ok, err := s.githubSource(ctx, repoID)
	if err != nil || !ok {
		return false, err
	}
	commits, err := s.authorCommits(ctx, repoID)
	if errors.Is(err, errSkip) {
		return false, nil // cold or gone: the next sync or import does it
	}
	if err != nil {
		return false, err
	}
	host := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(src.base, "https://"), "http://"))
	ask, err := s.unknownAuthors(ctx, host, commits)
	if err != nil {
		return false, err
	}
	api, err := s.sourceAPI(ctx, src)
	if err != nil {
		return false, err
	}
	budget := commitAuthorsAnonymous
	if api.Authenticated() {
		budget = commitAuthorsAuthenticated
	}
	if len(ask) > budget {
		ask, more = ask[:budget], true
	}
	r := commitResolver{s: s, api: api, src: src, host: host}
	if api.Authenticated() {
		err = r.graphQL(ctx, ask, commits)
	} else {
		err = r.rest(ctx, ask, commits)
	}
	if err != nil {
		return false, err
	}
	if r.recorded == 0 {
		more = false // nothing moves: do not come back for the rest
	}
	if err := s.q.MarkCommitAuthorScan(ctx, repoID); err != nil {
		return false, fmt.Errorf("mark commit author scan: %w", err)
	}
	s.o.Log.InfoContext(ctx, "commit authors resolved on GitHub", "repo", repoID, "asked", len(ask),
		"recorded", r.recorded, "more", more)
	return more, nil
}

// authorCommits returns a commit of every author address of the newest
// commits of the hot repository (the address in lower case, with and
// without the mailmap); errSkip when it is cold.
func (s *Service) authorCommits(ctx context.Context, repoID uuid.UUID) (map[string]string, error) {
	l, err := s.acquire(ctx, repoID, gitstore.Read)
	if err != nil {
		return nil, err
	}
	defer l.Release()
	out, err := git.Output(ctx, git.Cmd{RepoPath: l.Path, Timeout: 10 * time.Minute, Args: []string{
		"log", "--all", "--format=%H%x1f%ae%x1f%aE", "--max-count=" + strconv.Itoa(commitAuthorScan)}})
	if err != nil {
		return nil, fmt.Errorf("read commit authors: %w", err)
	}
	commits := map[string]string{}
	for line := range bytes.SplitSeq(out, []byte{'\n'}) {
		f := strings.Split(string(line), "\x1f")
		if len(f) != 3 || git.ValidateObjectID(f[0]) != nil {
			continue
		}
		for _, e := range f[1:] {
			e = strings.ToLower(strings.TrimSpace(e))
			if strings.Contains(e, "@") && len(e) <= 320 && commits[e] == "" {
				commits[e] = f[0]
			}
		}
	}
	return commits, nil
}

// unknownAuthors returns the addresses of commits to ask GitHub at host:
// not of a local user, not a no-reply address that names its account,
// not asked before.
func (s *Service) unknownAuthors(ctx context.Context, host string, commits map[string]string) ([]string, error) {
	var candidates []string
	for e := range commits {
		if _, ok := extaccounts.FromNoreply(e); !ok {
			candidates = append(candidates, e)
		}
	}
	skip := map[string]bool{}
	for start := 0; start < len(candidates); start += 1000 {
		chunk := candidates[start:min(start+1000, len(candidates))]
		users, err := s.q.ListUsersByVerifiedEmails(ctx, chunk)
		if err != nil {
			return nil, fmt.Errorf("list users by email: %w", err)
		}
		for _, u := range users {
			skip[strings.ToLower(u.Email)] = true
		}
		asked, err := s.q.CheckedExternalAccountEmails(ctx, dbgen.CheckedExternalAccountEmailsParams{Host: host, Emails: chunk})
		if err != nil {
			return nil, fmt.Errorf("list resolved addresses: %w", err)
		}
		for _, e := range asked {
			skip[e] = true
		}
	}
	var out []string
	for _, e := range candidates {
		if !skip[e] {
			out = append(out, e)
		}
	}
	return out, nil
}

// commitResolver asks GitHub the authors of commits and records them.
type commitResolver struct {
	s        *Service
	api      *API
	src      githubSource
	host     string
	recorded int
}

// githubAuthor is the GitHub account of a commit author, as REST and
// GraphQL give it.
type githubAuthor struct {
	ID        int64
	Login     string
	Name      string
	AvatarURL string
	URL       string
}

// record stores what GitHub said of the author of email's commit: its
// account, or none (a nil author: the address belongs to nobody there).
func (r *commitResolver) record(ctx context.Context, email string, a *githubAuthor) error {
	account := uuid.NullUUID{}
	if a != nil {
		id := ""
		if a.ID > 0 {
			id = strconv.FormatInt(a.ID, 10)
		}
		acc, ok := extaccounts.New(extaccounts.SourceGitHub, r.src.base, id, a.Login, a.Name, a.AvatarURL, a.URL)
		if ok {
			got, err := extaccounts.Ensure(ctx, r.s.q, acc)
			if err != nil {
				return err
			}
			account = uuid.NullUUID{UUID: got, Valid: true}
		}
	}
	if err := r.s.q.SetExternalAccountEmail(ctx, dbgen.SetExternalAccountEmailParams{Host: r.host, EmailLower: email,
		AccountID: account}); err != nil {
		return fmt.Errorf("record commit author: %w", err)
	}
	r.recorded++
	return nil
}

// graphQL asks the authors graphQLCommits commits per request.
func (r *commitResolver) graphQL(ctx context.Context, emails []string, commits map[string]string) error {
	for start := 0; start < len(emails); start += graphQLCommits {
		chunk := emails[start:min(start+graphQLCommits, len(emails))]
		var b strings.Builder
		b.WriteString("query($owner: String!, $name: String!) { repository(owner: $owner, name: $name) {")
		for i, e := range chunk {
			fmt.Fprintf(&b, " c%d: object(oid: %q) { ... on Commit { author { user { login databaseId avatarUrl url name } } } }", i, commits[e])
		}
		b.WriteString(" } }")
		var out struct {
			Repository map[string]*struct {
				Author *struct {
					User *struct {
						Login      string `json:"login"`
						DatabaseID int64  `json:"databaseId"`
						AvatarURL  string `json:"avatarUrl"`
						URL        string `json:"url"`
						Name       string `json:"name"`
					} `json:"user"`
				} `json:"author"`
			} `json:"repository"`
		}
		if err := r.api.GraphQL(ctx, b.String(), map[string]any{"owner": r.src.owner, "name": r.src.name}, &out); err != nil {
			return fmt.Errorf("ask GitHub the commit authors: %w", err)
		}
		if out.Repository == nil {
			return nil // the repository cannot be read any more
		}
		for i, e := range chunk {
			c := out.Repository["c"+strconv.Itoa(i)]
			if c == nil || c.Author == nil {
				continue // the commit is not on GitHub: ask again another time
			}
			var a *githubAuthor
			if u := c.Author.User; u != nil && u.Login != "" {
				a = &githubAuthor{ID: u.DatabaseID, Login: u.Login, Name: u.Name, AvatarURL: u.AvatarURL, URL: u.URL}
			}
			if err := r.record(ctx, e, a); err != nil {
				return err
			}
		}
	}
	return nil
}

// rest asks the authors one commit per request (the list endpoint, which
// carries no diff), for anonymous access where GraphQL is refused.
func (r *commitResolver) rest(ctx context.Context, emails []string, commits map[string]string) error {
	path := "/repos/" + url.PathEscape(r.src.owner) + "/" + url.PathEscape(r.src.name) + "/commits?per_page=1&sha="
	for _, e := range emails {
		sha := commits[e]
		var list []struct {
			SHA    string `json:"sha"`
			Author *struct {
				ID        int64  `json:"id"`
				Login     string `json:"login"`
				AvatarURL string `json:"avatar_url"`
				HTMLURL   string `json:"html_url"`
			} `json:"author"`
		}
		err := r.api.Do(ctx, http.MethodGet, path+sha, nil, &list)
		var ae *APIError
		switch {
		case errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusConflict ||
			ae.Status == http.StatusUnprocessableEntity):
			continue // not on GitHub (or an empty repository)
		case errors.As(err, &ae) && (ae.Status == http.StatusUnauthorized || ae.Status == http.StatusForbidden):
			return nil // no access or rate limited past the wait: the next run goes on
		case err != nil:
			return fmt.Errorf("ask GitHub a commit author: %w", err)
		}
		if len(list) == 0 || !strings.EqualFold(list[0].SHA, sha) {
			continue
		}
		var a *githubAuthor
		if u := list[0].Author; u != nil && u.Login != "" {
			a = &githubAuthor{ID: u.ID, Login: u.Login, AvatarURL: u.AvatarURL, URL: u.HTMLURL}
		}
		if err := r.record(ctx, e, a); err != nil {
			return err
		}
	}
	return nil
}
