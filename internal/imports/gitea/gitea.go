// Package gitea imports the non-git data of a Gitea, Forgejo or Codeberg
// repository (API v1): labels, milestones, issues with their comments and
// reactions, pull requests with their reviews, review comments and heads,
// releases with their attachments.
//
// Issues and pull requests share one sequence there as here: every
// number is kept as is.
package gitea

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/imports/kit"
	"github.com/Ervisio/ErvisioRepo/internal/issues"
	"github.com/Ervisio/ErvisioRepo/internal/pulls"
	"github.com/Ervisio/ErvisioRepo/internal/releases"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

const prefix = "gitea"

// Importer imports from Gitea, Forgejo and Codeberg.
type Importer struct{ s kit.Services }

// New returns the importer of Gitea and Forgejo.
func New(s kit.Services) *Importer { return &Importer{s: s} }

// Provider implements imports.Importer.
func (*Importer) Provider() string { return remotes.ProviderGitea }

// Kinds implements imports.Importer.
func (*Importer) Kinds() []string {
	return []string{ghsync.ImportLabels, ghsync.ImportMilestones, ghsync.ImportPulls, ghsync.ImportIssues, ghsync.ImportReleases}
}

// Supported implements imports.Importer.
func (*Importer) Supported() bool { return true }

// Import implements imports.Importer.
func (im *Importer) Import(ctx context.Context, c imports.Context) error {
	if c.API == nil {
		return errors.New("the Gitea API is not available for this remote")
	}
	owner, name := c.Remote.URL.OwnerName()
	if owner == "" || strings.Contains(owner, "/") {
		return fmt.Errorf("%q is not a Gitea repository path", c.Remote.URL.RepoPath())
	}
	src := sourceName(ctx, c)
	r := &run{s: im.s, c: c, api: c.API, src: src,
		repo: "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(strings.TrimSuffix(name, ".git")),
		ic:   im.s.ImportContext(c, src, prefix, c.Remote.URL.WebBase())}
	return kit.Run(ctx, c, src, []kit.Kind{
		{Name: ghsync.ImportLabels, Run: r.labels},
		{Name: ghsync.ImportMilestones, Run: r.milestones},
		{Name: ghsync.ImportIssues, Run: r.issues},
		{Name: ghsync.ImportPulls, Run: r.pulls},
		{Name: ghsync.ImportReleases, Run: r.releases},
	})
}

// sourceName names the server in attributions: Codeberg, Forgejo (whose
// version says "+gitea") or Gitea.
func sourceName(ctx context.Context, c imports.Context) string {
	if strings.EqualFold(c.Remote.URL.Host, "codeberg.org") {
		return "Codeberg"
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := c.API.Get(ctx, "/version", &v); err == nil && strings.Contains(v.Version, "+gitea") {
		return "Forgejo"
	}
	return "Gitea"
}

// ---- API shapes ----

type user struct {
	ID        int64  `json:"id"`
	Login     string `json:"login"`
	Username  string `json:"username"`
	FullName  string `json:"full_name"`
	AvatarURL string `json:"avatar_url"`
	HTMLURL   string `json:"html_url"`
}

func (u *user) gh() *ghsync.GitHubUser {
	if u == nil {
		return nil
	}
	login := u.Login
	if login == "" {
		login = u.Username
	}
	gu := kit.User(u.ID, login)
	if gu != nil {
		gu.Name, gu.AvatarURL, gu.HTMLURL = u.FullName, u.AvatarURL, u.HTMLURL
	}
	return gu
}

type milestone struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Description *string    `json:"description"`
	State       string     `json:"state"`
	DueOn       *time.Time `json:"due_on"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   *time.Time `json:"updated_at"`
	ClosedAt    *time.Time `json:"closed_at"`
}

func (m *milestone) gh() *issues.GitHubMilestone {
	if m == nil {
		return nil
	}
	out := &issues.GitHubMilestone{ID: m.ID, Title: m.Title, Description: m.Description, State: m.State,
		DueOn: m.DueOn, CreatedAt: m.CreatedAt, UpdatedAt: m.CreatedAt, ClosedAt: m.ClosedAt}
	if m.UpdatedAt != nil {
		out.UpdatedAt = *m.UpdatedAt
	}
	return out
}

type issue struct {
	ID        int64                `json:"id"`
	Number    int64                `json:"number"`
	Title     string               `json:"title"`
	Body      *string              `json:"body"`
	State     string               `json:"state"`
	User      *user                `json:"user"`
	Labels    []issues.GitHubLabel `json:"labels"`
	Assignees []user               `json:"assignees"`
	Milestone *milestone           `json:"milestone"`
	Locked    bool                 `json:"is_locked"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
	ClosedAt  *time.Time           `json:"closed_at"`
	// PullRequest is set on the issue rows of pull requests.
	PullRequest *struct{} `json:"pull_request"`
}

func (i issue) gh() issues.GitHubIssue {
	out := issues.GitHubIssue{ID: i.ID, Number: i.Number, Title: i.Title, Body: i.Body, State: i.State,
		User: i.User.gh(), Labels: i.Labels, Milestone: i.Milestone.gh(), Locked: i.Locked, CreatedAt: i.CreatedAt,
		UpdatedAt: i.UpdatedAt, ClosedAt: i.ClosedAt}
	if out.State != issues.StateClosed {
		out.State = issues.StateOpen
	}
	for _, a := range i.Assignees {
		if u := a.gh(); u != nil {
			out.Assignees = append(out.Assignees, *u)
		}
	}
	return out
}

type comment struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	User      *user     `json:"user"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type reaction struct {
	User      *user     `json:"user"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// ---- run ----

type run struct {
	s    kit.Services
	c    imports.Context
	ic   ghsync.ImportContext
	api  *remotes.API
	src  string
	repo string // API path of the repository
}

func (r *run) labels(ctx context.Context) error {
	return remotes.EachProgress(ctx, r.api, r.repo+"/labels", func(l issues.GitHubLabel) error {
		_, err := r.s.Issues.ImportLabel(ctx, r.ic, l)
		return err
	})
}

func (r *run) milestones(ctx context.Context) error {
	return remotes.EachProgress(ctx, r.api, r.repo+"/milestones?state=all", func(m milestone) error {
		_, err := r.s.Issues.ImportMilestone(ctx, r.ic, *m.gh())
		return err
	})
}

// reserve raises the issue counter past the highest number of the
// repository (the newest issue or pull request).
func (r *run) reserve(ctx context.Context) error {
	var top int64
	for _, kind := range []string{"issues", "pulls"} {
		var last []issue
		if err := r.api.Get(ctx, r.repo+"/issues?state=all&type="+kind+"&limit=1", &last); err != nil {
			return fmt.Errorf("latest %s: %w", kind, err)
		}
		for _, i := range last {
			top = max(top, i.Number)
		}
	}
	return r.s.Issues.ReserveNumbers(ctx, r.c.RepoID, top)
}

func (r *run) issues(ctx context.Context) error {
	if err := r.reserve(ctx); err != nil {
		return err
	}
	var skipped kit.Skipped
	err := remotes.EachProgress(ctx, r.api, r.repo+"/issues?state=all&type=issues", func(gi issue) error {
		if gi.PullRequest != nil {
			return nil
		}
		row, _, err := r.s.Issues.ImportIssue(ctx, r.ic, gi.gh())
		if errors.Is(err, issues.ErrNumberTaken) {
			skipped.Add("#" + strconv.FormatInt(gi.Number, 10) + ": the number is taken")
			return nil
		}
		if err != nil {
			return err
		}
		return r.conversation(ctx, gi.Number, row.ID)
	})
	if err != nil {
		return fmt.Errorf("import issues: %w", err)
	}
	skipped.Note(ctx, r.c, r.src+" issues were")
	return r.s.Issues.RecountComments(ctx, r.c.RepoID)
}

// conversation imports the comments and the reactions of the issue (or
// pull request) number n, imported as issueID.
func (r *run) conversation(ctx context.Context, n int64, issueID uuid.UUID) error {
	linked, err := r.ic.AnyLinkedUser(ctx)
	if err != nil {
		return err
	}
	num := strconv.FormatInt(n, 10)
	if linked {
		if err := r.reactions(ctx, "/issues/"+num+"/reactions", issueID, uuid.NullUUID{}); err != nil {
			return err
		}
	}
	return remotes.Each(ctx, r.api, r.repo+"/issues/"+num+"/comments", func(c comment) error {
		id, _, err := r.s.Issues.ImportComment(ctx, r.ic, issueID, issues.ImportedComment{ID: c.ID, User: c.User.gh(),
			Body: c.Body, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt})
		if err != nil || !linked {
			return err
		}
		return r.reactions(ctx, "/issues/comments/"+strconv.FormatInt(c.ID, 10)+"/reactions", issueID,
			uuid.NullUUID{UUID: id, Valid: true})
	})
}

// reactions imports the reactions at path of users with a local
// account. The reactions endpoints are not paginated.
func (r *run) reactions(ctx context.Context, path string, issueID uuid.UUID, commentID uuid.NullUUID) error {
	var list []reaction
	if err := r.api.Get(ctx, r.repo+path, &list); err != nil {
		if remotes.NotFound(err) {
			return nil
		}
		return fmt.Errorf("read reactions: %w", err)
	}
	for _, x := range list {
		content := kit.Reaction(x.Content)
		if content == "" {
			continue
		}
		if err := r.s.Issues.ImportReaction(ctx, r.ic, issueID, commentID, x.User.gh(), content, x.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

// ---- pull requests ----

type branch struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo *struct {
		ID int64 `json:"id"`
	} `json:"repo"`
}

type pull struct {
	issue
	Draft          bool       `json:"draft"`
	Merged         bool       `json:"merged"`
	MergedAt       *time.Time `json:"merged_at"`
	MergeCommitSHA *string    `json:"merge_commit_sha"`
	// MergeBase stands in for the base commit when the base branch is
	// gone (Gitea then sends an empty base sha).
	MergeBase string `json:"merge_base"`
	Head      branch `json:"head"`
	Base      branch `json:"base"`
}

type review struct {
	ID          int64      `json:"id"`
	User        *user      `json:"user"`
	Body        *string    `json:"body"`
	State       string     `json:"state"`
	CommitID    string     `json:"commit_id"`
	Dismissed   bool       `json:"dismissed"`
	SubmittedAt *time.Time `json:"submitted_at"`
}

type reviewComment struct {
	ID               int64     `json:"id"`
	Body             string    `json:"body"`
	User             *user     `json:"user"`
	Path             string    `json:"path"`
	CommitID         string    `json:"commit_id"`
	OriginalCommitID string    `json:"original_commit_id"`
	DiffHunk         string    `json:"diff_hunk"`
	Position         int32     `json:"position"`
	OriginalPosition int32     `json:"original_position"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// reviewState maps a review state of Gitea to the GitHub one; "" for a
// pending review or a review request.
func reviewState(rv review) string {
	if rv.Dismissed {
		return "DISMISSED"
	}
	switch strings.ToUpper(rv.State) {
	case "APPROVED":
		return "APPROVED"
	case "REQUEST_CHANGES":
		return "CHANGES_REQUESTED"
	case "COMMENT":
		return "COMMENTED"
	}
	return ""
}

func (r *run) pulls(ctx context.Context) error {
	if err := r.reserve(ctx); err != nil {
		return err
	}
	heads, err := r.s.FetchHeads(ctx, r.c, "refs/pull/*/head", kit.Number)
	if err != nil {
		return err
	}
	var skipped kit.Skipped
	err = remotes.EachProgress(ctx, r.api, r.repo+"/pulls?state=all&sort=oldest", func(gp pull) error {
		if err := r.pull(ctx, gp, heads); err != nil {
			if errors.Is(err, issues.ErrNumberTaken) || errors.Is(err, pulls.ErrBadPull) {
				skipped.Add("#" + strconv.FormatInt(gp.Number, 10) + ": " + err.Error())
				return nil
			}
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("import pull requests: %w", err)
	}
	skipped.Note(ctx, r.c, r.src+" pull requests were")
	return r.s.Issues.RecountComments(ctx, r.c.RepoID)
}

func (r *run) pull(ctx context.Context, gp pull, heads map[int64]string) error {
	in := pulls.GitHubPull{GitHubIssue: gp.gh(), Draft: gp.Draft,
		Head: pulls.GitHubBranch{Ref: gp.Head.Ref, SHA: gp.Head.SHA, Repo: gp.Head.Repo},
		Base: pulls.GitHubBranch{Ref: gp.Base.Ref, SHA: gp.Base.SHA, Repo: gp.Base.Repo}}
	if in.Base.SHA == "" {
		in.Base.SHA = gp.MergeBase
	}
	if gp.Merged {
		in.MergedAt, in.MergeCommitSHA = gp.MergedAt, gp.MergeCommitSHA
		if in.MergedAt == nil {
			in.MergedAt = gp.ClosedAt
		}
	}
	p, _, err := r.s.Pulls.ImportPull(ctx, r.ic, in, heads)
	if err != nil {
		return err
	}
	if err := r.reviews(ctx, p); err != nil {
		return err
	}
	// The conversation of a pull request is its issue comments.
	return r.conversation(ctx, gp.Number, p.IssueID)
}

// reviews imports the submitted reviews of p and their line comments.
// Gitea does not say which comment answers which: the comments of a
// review on the same line of the same file make one thread.
func (r *run) reviews(ctx context.Context, p dbgen.PullRequest) error {
	num := strconv.FormatInt(p.Number, 10)
	threads := map[string]int64{}
	return remotes.Each(ctx, r.api, r.repo+"/pulls/"+num+"/reviews", func(rv review) error {
		state := reviewState(rv)
		if state == "" {
			return nil
		}
		gr := pulls.GitHubReview{ID: rv.ID, User: rv.User.gh(), Body: rv.Body, State: state, CommitID: rv.CommitID,
			SubmittedAt: rv.SubmittedAt}
		if _, err := r.s.Pulls.ImportReview(ctx, r.ic, p, gr); err != nil {
			return err
		}
		var list []reviewComment
		path := r.repo + "/pulls/" + num + "/reviews/" + strconv.FormatInt(rv.ID, 10) + "/comments"
		if err := r.api.Get(ctx, path, &list); err != nil {
			if remotes.NotFound(err) {
				return nil
			}
			return fmt.Errorf("read the comments of review %d: %w", rv.ID, err)
		}
		for _, c := range list {
			side, line := "RIGHT", c.Position
			if line <= 0 {
				side, line = "LEFT", c.OriginalPosition
			}
			reviewID := rv.ID
			body := c.Body
			gc := pulls.GitHubReviewComment{ID: c.ID, ReviewID: &reviewID, Path: c.Path, DiffHunk: c.DiffHunk, Body: &body,
				User: c.User.gh(), CommitID: c.CommitID, OriginalCommitID: c.OriginalCommitID, Side: &side,
				CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
			if line > 0 {
				gc.Line, gc.OriginalLine = &line, &line
			}
			key := side + "\x00" + c.Path + "\x00" + strconv.Itoa(int(line))
			if root, ok := threads[key]; ok && line > 0 {
				gc.InReplyTo = &root
			} else {
				threads[key] = c.ID
			}
			if _, err := r.s.Pulls.ImportReviewComment(ctx, r.ic, p, gc); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- releases ----

type release struct {
	ID          int64      `json:"id"`
	TagName     string     `json:"tag_name"`
	Target      string     `json:"target_commitish"`
	Name        *string    `json:"name"`
	Body        *string    `json:"body"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
	Author      *user      `json:"author"`
	CreatedAt   time.Time  `json:"created_at"`
	PublishedAt *time.Time `json:"published_at"`
	Assets      []struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Size        int64  `json:"size"`
		DownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func (r *run) releases(ctx context.Context) error {
	var skipped kit.Skipped
	err := remotes.EachProgress(ctx, r.api, r.repo+"/releases", func(gr release) error {
		rel, _, err := r.s.Releases.ImportRelease(ctx, r.ic, releases.GitHubRelease{ID: gr.ID, TagName: gr.TagName,
			Target: gr.Target, Name: gr.Name, Body: gr.Body, Draft: gr.Draft, Prerelease: gr.Prerelease,
			Author: gr.Author.gh(), CreatedAt: gr.CreatedAt, UpdatedAt: gr.CreatedAt, PublishedAt: gr.PublishedAt})
		if err != nil {
			return err
		}
		if rel.ID == uuid.Nil {
			skipped.Add("release " + gr.TagName + ": its tag is missing or unusable")
			return nil
		}
		for _, a := range gr.Assets {
			ga := releases.GitHubAsset{ID: a.ID, Name: a.Name, Size: a.Size, Uploader: gr.Author.gh()}
			if _, err := r.s.Releases.ImportAsset(ctx, r.ic, rel, ga, kit.Download(r.api, a.DownloadURL)); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				skipped.Add(remotes.SafeError(err))
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("import releases: %w", err)
	}
	skipped.Note(ctx, r.c, r.src+" release files were")
	return nil
}
