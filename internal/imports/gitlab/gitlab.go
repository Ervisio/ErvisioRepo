// Package gitlab imports the non-git data of a GitLab project (gitlab.com
// or self-hosted, API v4): labels, milestones, issues with their notes
// and award emoji, merge requests with their discussions, approvals and
// heads, releases with their links and uploads.
//
// Numbers: issues and merge requests of GitLab have two sequences (#n and
// !n), a repository here has one. Issues keep their number; merge
// request !n becomes #(offset+n), offset being the highest issue number
// of the project when the import first ran. The offset is saved with the
// import, so a retry keeps it, and the mapping is written in the notes of
// the import. References !n in the imported text are rewritten to the new
// number of the merge request.
package gitlab

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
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

const (
	source = "GitLab"
	prefix = "gitlab"
	// numbersKey keeps the number mapping in the state of the import.
	numbersKey = "gitlab.numbers"
)

// Importer imports from GitLab.
type Importer struct{ s kit.Services }

// New returns the importer of GitLab.
func New(s kit.Services) *Importer { return &Importer{s: s} }

// Provider implements imports.Importer.
func (*Importer) Provider() string { return remotes.ProviderGitLab }

// Kinds implements imports.Importer.
func (*Importer) Kinds() []string {
	return []string{ghsync.ImportLabels, ghsync.ImportMilestones, ghsync.ImportPulls, ghsync.ImportIssues, ghsync.ImportReleases}
}

// Supported implements imports.Importer.
func (*Importer) Supported() bool { return true }

// Import implements imports.Importer.
func (im *Importer) Import(ctx context.Context, c imports.Context) error {
	if c.API == nil {
		return errors.New("the GitLab API is not available for this remote")
	}
	var p project
	if err := c.API.Get(ctx, "/projects/"+url.PathEscape(c.Remote.URL.RepoPath()), &p); err != nil {
		imports.KindFailed(ctx, c, strings.Join(c.Include, ", "), fmt.Errorf("the GitLab project cannot be read: %w", err))
		return nil
	}
	r := &run{s: im.s, c: c, api: c.API, p: p, base: "/projects/" + strconv.FormatInt(p.ID, 10),
		ic: im.s.ImportContext(c, source, prefix, c.Remote.URL.WebBase())}
	err := kit.Run(ctx, c, source, []kit.Kind{
		{Name: ghsync.ImportLabels, Run: r.labels},
		{Name: ghsync.ImportMilestones, Run: r.milestones},
		{Name: ghsync.ImportIssues, Run: r.issues},
		{Name: ghsync.ImportPulls, Run: r.mergeRequests},
		{Name: ghsync.ImportReleases, Run: r.releases},
	})
	if r.notesDenied != nil {
		c.Note(ctx, fmt.Sprintf("the comments of GitLab issues and merge requests were not imported: "+
			"the GitLab API refused them without a credential (%v)", r.notesDenied))
	}
	return err
}

// ---- API shapes ----

type project struct {
	ID     int64  `json:"id"`
	WebURL string `json:"web_url"`
}

type user struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
	WebURL    string `json:"web_url"`
}

func (u *user) gh() *ghsync.GitHubUser {
	if u == nil {
		return nil
	}
	gu := kit.User(u.ID, u.Username)
	if gu != nil {
		gu.Name, gu.AvatarURL, gu.HTMLURL = u.Name, u.AvatarURL, u.WebURL
	}
	return gu
}

type label struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Color       string  `json:"color"`
	Description *string `json:"description"`
}

type milestone struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Description *string   `json:"description"`
	State       string    `json:"state"`
	DueDate     string    `json:"due_date"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (m *milestone) gh() *issues.GitHubMilestone {
	if m == nil {
		return nil
	}
	state := issues.StateOpen
	if m.State == "closed" {
		state = issues.StateClosed
	}
	return &issues.GitHubMilestone{ID: m.ID, Title: m.Title, Description: m.Description, State: state,
		DueOn: kit.Date(m.DueDate), CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
}

// iid is the number of an issue or a merge request, all a listing for
// numbers needs (its labels are plain names there).
type iid struct {
	IID int64 `json:"iid"`
}

// issue is the part an issue and a merge request share, as listed with
// with_labels_details=true.
type issue struct {
	ID               int64      `json:"id"`
	IID              int64      `json:"iid"`
	Title            string     `json:"title"`
	Description      *string    `json:"description"`
	State            string     `json:"state"`
	Author           *user      `json:"author"`
	Assignees        []user     `json:"assignees"`
	Labels           []label    `json:"labels"`
	Milestone        *milestone `json:"milestone"`
	DiscussionLocked *bool      `json:"discussion_locked"`
	Confidential     bool       `json:"confidential"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	ClosedAt         *time.Time `json:"closed_at"`
	ClosedBy         *user      `json:"closed_by"`
}

type mergeRequest struct {
	issue
	Draft           bool       `json:"draft"`
	WIP             bool       `json:"work_in_progress"`
	SourceBranch    string     `json:"source_branch"`
	TargetBranch    string     `json:"target_branch"`
	SourceProjectID int64      `json:"source_project_id"`
	TargetProjectID int64      `json:"target_project_id"`
	SHA             string     `json:"sha"`
	MergeCommitSHA  *string    `json:"merge_commit_sha"`
	SquashCommitSHA *string    `json:"squash_commit_sha"`
	MergedAt        *time.Time `json:"merged_at"`
	MergedBy        *user      `json:"merged_by"`
	DiffRefs        *diffRefs  `json:"diff_refs"`
}

type diffRefs struct {
	BaseSHA  string `json:"base_sha"`
	HeadSHA  string `json:"head_sha"`
	StartSHA string `json:"start_sha"`
}

type note struct {
	ID           int64     `json:"id"`
	Type         *string   `json:"type"`
	Body         string    `json:"body"`
	Author       *user     `json:"author"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	System       bool      `json:"system"`
	Internal     bool      `json:"internal"`
	Confidential bool      `json:"confidential"`
	Position     *position `json:"position"`
}

type position struct {
	HeadSHA      string `json:"head_sha"`
	PositionType string `json:"position_type"`
	NewPath      string `json:"new_path"`
	OldPath      string `json:"old_path"`
	NewLine      *int32 `json:"new_line"`
	OldLine      *int32 `json:"old_line"`
}

type award struct {
	Name      string    `json:"name"`
	User      *user     `json:"user"`
	CreatedAt time.Time `json:"created_at"`
}

// ---- run ----

type run struct {
	s    kit.Services
	c    imports.Context
	ic   ghsync.ImportContext
	api  *remotes.API
	p    project
	base string // API path of the project

	nb *numbers
	// notesDenied is the refusal of the notes endpoints (gitlab.com asks
	// for a token even on public projects): the issues and merge requests
	// are then imported without their comments.
	notesDenied error
}

// denied reports whether err is a refusal of the API for lack of access.
func denied(err error) bool {
	var ae *remotes.APIError
	return errors.As(err, &ae) && (ae.Status == http.StatusUnauthorized || ae.Status == http.StatusForbidden)
}

// numbers is the number mapping of the merge requests.
type numbers struct {
	// Offset is added to the number of a merge request.
	Offset int64 `json:"offset"`
	// MaxMR is the highest merge request number seen then: references
	// above it are left alone.
	MaxMR int64 `json:"maxMr"`
}

// numbering returns the number mapping of the import, choosing it on the
// first attempt: the offset is the highest issue number of the project,
// so no merge request takes the number of an issue.
func (r *run) numbering(ctx context.Context) (*numbers, error) {
	if r.nb != nil {
		return r.nb, nil
	}
	var nb numbers
	ok, err := r.c.Load(ctx, numbersKey, &nb)
	if err != nil {
		return nil, err
	}
	if !ok {
		err := remotes.Each(ctx, r.api, r.base+"/issues?scope=all", func(i iid) error {
			nb.Offset = max(nb.Offset, i.IID)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("list the issues: %w", err)
		}
		var last []iid
		if err := r.api.Get(ctx, r.base+"/merge_requests?scope=all&state=all&order_by=created_at&sort=desc&per_page=100", &last); err != nil {
			return nil, fmt.Errorf("list the merge requests: %w", err)
		}
		for _, m := range last {
			nb.MaxMR = max(nb.MaxMR, m.IID)
		}
		if err := r.c.Save(ctx, numbersKey, nb); err != nil {
			return nil, err
		}
	}
	if err := r.s.Issues.ReserveNumbers(ctx, r.c.RepoID, nb.Offset+nb.MaxMR); err != nil {
		return nil, err
	}
	r.c.Note(ctx, fmt.Sprintf("GitLab issues keep their numbers; merge request !N is #(N+%d) here (!1 is #%d)",
		nb.Offset, nb.Offset+1))
	r.nb = &nb
	return r.nb, nil
}

var uploadLink = regexp.MustCompile(`\]\((/uploads/[0-9a-f]{32}/[^)\s]+)\)`)

// text prepares a Markdown text of GitLab: links to uploads point to the
// project on GitLab, and references to imported merge requests take
// their new number.
func (r *run) text(ctx context.Context, s string) (string, error) {
	if r.p.WebURL != "" {
		s = uploadLink.ReplaceAllString(s, "]("+r.p.WebURL+"$1)")
	}
	if !strings.Contains(s, "!") || !r.includes(ghsync.ImportPulls) {
		return s, nil
	}
	nb, err := r.numbering(ctx)
	if err != nil {
		return "", err
	}
	return kit.RewriteRefs(s, "!", func(n int64) (string, bool) {
		if n > nb.MaxMR {
			return "", false
		}
		return "#" + strconv.FormatInt(nb.Offset+n, 10), true
	}), nil
}

func (r *run) includes(kind string) bool {
	for _, k := range r.c.Include {
		if k == kind {
			return true
		}
	}
	return false
}

func (r *run) linked(ctx context.Context) (bool, error) { return r.ic.AnyLinkedUser(ctx) }

// ---- labels and milestones ----

func (r *run) labels(ctx context.Context) error {
	return remotes.EachProgress(ctx, r.api, r.base+"/labels?include_ancestor_groups=true", func(l label) error {
		_, err := r.s.Issues.ImportLabel(ctx, r.ic, issues.GitHubLabel{ID: l.ID, Name: l.Name, Color: l.Color,
			Description: l.Description})
		return err
	})
}

func (r *run) milestones(ctx context.Context) error {
	return remotes.EachProgress(ctx, r.api, r.base+"/milestones", func(m milestone) error {
		_, err := r.s.Issues.ImportMilestone(ctx, r.ic, *m.gh())
		return err
	})
}

// ---- issues ----

// gh converts the issue part, numbered n here, with its prepared body.
func (i issue) gh(n int64, body string) issues.GitHubIssue {
	state := issues.StateOpen
	if i.State == "closed" || i.State == "merged" {
		state = issues.StateClosed
	}
	out := issues.GitHubIssue{ID: i.ID, Number: n, Title: i.Title, Body: &body, State: state, User: i.Author.gh(),
		Milestone: i.Milestone.gh(), Locked: i.DiscussionLocked != nil && *i.DiscussionLocked,
		CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt, ClosedAt: i.ClosedAt, ClosedBy: i.ClosedBy.gh()}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, issues.GitHubLabel{ID: l.ID, Name: l.Name, Color: l.Color, Description: l.Description})
	}
	for _, a := range i.Assignees {
		if u := a.gh(); u != nil {
			out.Assignees = append(out.Assignees, *u)
		}
	}
	return out
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (r *run) issues(ctx context.Context) error {
	if !r.includes(ghsync.ImportPulls) {
		// The latest issues give the highest number: no local issue opened
		// meanwhile takes it.
		var last []iid
		if err := r.api.Get(ctx, r.base+"/issues?scope=all&order_by=created_at&sort=desc&per_page=100", &last); err != nil {
			return fmt.Errorf("list the issues: %w", err)
		}
		var top int64
		for _, i := range last {
			top = max(top, i.IID)
		}
		if err := r.s.Issues.ReserveNumbers(ctx, r.c.RepoID, top); err != nil {
			return err
		}
	}
	var skipped, confidential kit.Skipped
	err := remotes.EachProgress(ctx, r.api, r.base+"/issues?scope=all&order_by=created_at&sort=asc&with_labels_details=true", func(gi issue) error {
		if gi.Confidential {
			confidential.Add("#" + strconv.FormatInt(gi.IID, 10))
			return nil
		}
		body, err := r.text(ctx, str(gi.Description))
		if err != nil {
			return err
		}
		row, _, err := r.s.Issues.ImportIssue(ctx, r.ic, gi.gh(gi.IID, body))
		if errors.Is(err, issues.ErrNumberTaken) {
			skipped.Add("#" + strconv.FormatInt(gi.IID, 10) + ": the number is taken")
			return nil
		}
		if err != nil {
			return err
		}
		iid := strconv.FormatInt(gi.IID, 10)
		if err := r.notes(ctx, "/issues/"+iid, row.ID); err != nil {
			return err
		}
		return r.awards(ctx, "/issues/"+iid, row.ID, uuid.NullUUID{})
	})
	if err != nil {
		return fmt.Errorf("import issues: %w", err)
	}
	confidential.Note(ctx, r.c, "confidential GitLab issues were")
	skipped.Note(ctx, r.c, "GitLab issues were")
	return r.s.Issues.RecountComments(ctx, r.c.RepoID)
}

// notes imports the notes of an issue (or a merge request) at path as
// comments of the local issue issueID; system notes (label and state
// changes...) and internal notes are left out.
func (r *run) notes(ctx context.Context, path string, issueID uuid.UUID) error {
	if r.notesDenied != nil {
		return nil
	}
	linked, err := r.linked(ctx)
	if err != nil {
		return err
	}
	err = remotes.Each(ctx, r.api, r.base+path+"/notes?sort=asc&order_by=created_at", func(n note) error {
		if n.System || n.Internal || n.Confidential {
			return nil
		}
		return r.comment(ctx, path, issueID, n, "", linked)
	})
	if denied(err) {
		r.notesDenied = err
		return nil
	}
	return err
}

// comment imports one note as a comment, its text after lead.
func (r *run) comment(ctx context.Context, path string, issueID uuid.UUID, n note, lead string, linked bool) error {
	body, err := r.text(ctx, n.Body)
	if err != nil {
		return err
	}
	id, _, err := r.s.Issues.ImportComment(ctx, r.ic, issueID, issues.ImportedComment{ID: n.ID, User: n.Author.gh(),
		Body: lead + body, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt})
	if err != nil || !linked {
		return err
	}
	return r.awards(ctx, path+"/notes/"+strconv.FormatInt(n.ID, 10), issueID, uuid.NullUUID{UUID: id, Valid: true})
}

// awards imports the award emoji at path (of an issue, a merge request or
// a note) as reactions of users with a local account; nothing is read
// when no local user is linked to this GitLab.
func (r *run) awards(ctx context.Context, path string, issueID uuid.UUID, commentID uuid.NullUUID) error {
	if ok, err := r.linked(ctx); err != nil || !ok {
		return err
	}
	return remotes.Each(ctx, r.api, r.base+path+"/award_emoji", func(a award) error {
		content := kit.Reaction(a.Name)
		if content == "" {
			return nil
		}
		return r.s.Issues.ImportReaction(ctx, r.ic, issueID, commentID, a.User.gh(), content, a.CreatedAt)
	})
}

// ---- merge requests ----

func (r *run) mergeRequests(ctx context.Context) error {
	nb, err := r.numbering(ctx)
	if err != nil {
		return err
	}
	heads, err := r.s.FetchHeads(ctx, r.c, "refs/merge-requests/*/head", func(s string) (int64, bool) {
		n, ok := kit.Number(s)
		return nb.Offset + n, ok
	})
	if err != nil {
		return err
	}
	var skipped kit.Skipped
	err = remotes.EachProgress(ctx, r.api, r.base+"/merge_requests?scope=all&state=all&order_by=created_at&sort=asc&with_labels_details=true", func(m mergeRequest) error {
		if err := r.mergeRequest(ctx, nb, m, heads); err != nil {
			if errors.Is(err, issues.ErrNumberTaken) || errors.Is(err, pulls.ErrBadPull) {
				skipped.Add("!" + strconv.FormatInt(m.IID, 10) + ": " + err.Error())
				return nil
			}
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("import merge requests: %w", err)
	}
	skipped.Note(ctx, r.c, "GitLab merge requests were")
	return r.s.Issues.RecountComments(ctx, r.c.RepoID)
}

func (r *run) mergeRequest(ctx context.Context, nb *numbers, m mergeRequest, heads map[int64]string) error {
	iid := strconv.FormatInt(m.IID, 10)
	path := "/merge_requests/" + iid
	// The list has no diff_refs: the base commit comes with the merge
	// request itself (whose labels are plain names, hence the shape).
	var full struct {
		DiffRefs *diffRefs `json:"diff_refs"`
	}
	if err := r.api.Get(ctx, r.base+path, &full); err != nil {
		return fmt.Errorf("read merge request !%s: %w", iid, err)
	}
	if full.DiffRefs != nil {
		m.DiffRefs = full.DiffRefs
	}
	number := nb.Offset + m.IID
	body, err := r.text(ctx, str(m.Description))
	if err != nil {
		return err
	}
	gp := pulls.GitHubPull{GitHubIssue: m.gh(number, body), Draft: m.Draft || m.WIP, MergedAt: m.MergedAt,
		Head: pulls.GitHubBranch{Ref: m.SourceBranch, SHA: m.SHA}, Base: pulls.GitHubBranch{Ref: m.TargetBranch}}
	if m.MergedAt != nil {
		gp.MergeCommitSHA = m.MergeCommitSHA
		if str(gp.MergeCommitSHA) == "" {
			gp.MergeCommitSHA = m.SquashCommitSHA
		}
	}
	if m.State == "merged" && gp.MergedAt == nil {
		gp.MergedAt = m.ClosedAt
		if gp.MergedAt == nil {
			gp.MergedAt = &m.UpdatedAt
		}
	}
	if gp.MergedAt != nil && gp.ClosedAt == nil {
		gp.ClosedAt, gp.ClosedBy = gp.MergedAt, m.MergedBy.gh()
	}
	if m.DiffRefs != nil {
		gp.Base.SHA = m.DiffRefs.BaseSHA
		if gp.Head.SHA == "" {
			gp.Head.SHA = m.DiffRefs.HeadSHA
		}
	}
	if m.SourceProjectID == m.TargetProjectID {
		same := &struct {
			ID int64 `json:"id"`
		}{ID: m.TargetProjectID}
		gp.Head.Repo, gp.Base.Repo = same, same
	}
	p, _, err := r.s.Pulls.ImportPull(ctx, r.ic, gp, heads)
	if err != nil {
		return err
	}
	if err := r.approvals(ctx, path, m, p); err != nil {
		return err
	}
	if err := r.discussions(ctx, path, p); err != nil {
		return err
	}
	return r.awards(ctx, path, p.IssueID, uuid.NullUUID{})
}

// approvals imports who approved the merge request as approving reviews
// (comments naming the account for those without a local user). A
// GitLab without the approvals endpoint is no error.
func (r *run) approvals(ctx context.Context, path string, m mergeRequest, p dbgen.PullRequest) error {
	var a struct {
		ApprovedBy []struct {
			User       *user      `json:"user"`
			ApprovedAt *time.Time `json:"approved_at"`
		} `json:"approved_by"`
	}
	if err := r.api.Get(ctx, r.base+path+"/approvals", &a); err != nil {
		var ae *remotes.APIError
		if errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusForbidden) {
			return nil
		}
		return fmt.Errorf("read the approvals of !%d: %w", m.IID, err)
	}
	for _, ap := range a.ApprovedBy {
		if ap.User == nil {
			continue
		}
		at := ap.ApprovedAt
		if at == nil {
			at = &m.UpdatedAt
		}
		rv := pulls.GitHubReview{ID: kit.SyntheticID("approval", strconv.FormatInt(m.ID, 10), strconv.FormatInt(ap.User.ID, 10)),
			User: ap.User.gh(), State: "APPROVED", CommitID: p.HeadSha, SubmittedAt: at}
		if _, err := r.s.Pulls.ImportReview(ctx, r.ic, p, rv); err != nil {
			return err
		}
	}
	return nil
}

// discussions imports the threads of a merge request: a thread on a line
// of the diff becomes review comments (the first one and its replies),
// any other note a comment of the conversation.
func (r *run) discussions(ctx context.Context, path string, p dbgen.PullRequest) error {
	if r.notesDenied != nil {
		return nil
	}
	linked, err := r.linked(ctx)
	if err != nil {
		return err
	}
	type discussion struct {
		Notes []note `json:"notes"`
	}
	err = remotes.Each(ctx, r.api, r.base+path+"/discussions", func(d discussion) error {
		var root *note
		for i := range d.Notes {
			n := d.Notes[i]
			if n.System || n.Internal || n.Confidential {
				continue
			}
			if root == nil && onLine(n.Position) {
				root = &d.Notes[i]
			}
			if root == nil {
				lead := ""
				if n.Position != nil && n.Position.NewPath != "" {
					lead = "_On `" + n.Position.NewPath + "`:_\n\n"
				}
				if err := r.comment(ctx, path, p.IssueID, n, lead, linked); err != nil {
					return err
				}
				continue
			}
			if err := r.reviewComment(ctx, p, *root, n); err != nil {
				return err
			}
		}
		return nil
	})
	if denied(err) {
		r.notesDenied = err
		return nil
	}
	return err
}

// onLine reports whether a note sits on a line of a text diff.
func onLine(pos *position) bool {
	return pos != nil && (pos.PositionType == "" || pos.PositionType == "text") &&
		(pos.NewLine != nil && *pos.NewLine > 0 || pos.OldLine != nil && *pos.OldLine > 0)
}

// reviewComment imports n, a note of the thread started by root on a
// line of the diff.
func (r *run) reviewComment(ctx context.Context, p dbgen.PullRequest, root, n note) error {
	body, err := r.text(ctx, n.Body)
	if err != nil {
		return err
	}
	pos := root.Position
	side, file, line := "RIGHT", pos.NewPath, pos.NewLine
	if line == nil || *line <= 0 {
		side, file, line = "LEFT", pos.OldPath, pos.OldLine
	}
	if file == "" {
		file = pos.NewPath
	}
	commit := strings.ToLower(pos.HeadSHA)
	current := line
	if commit != "" && commit != p.HeadSha {
		current = nil // on a commit the merge request has moved past
	}
	rc := pulls.GitHubReviewComment{ID: n.ID, Path: file, Body: &body, User: n.Author.gh(), CommitID: commit,
		OriginalCommitID: commit, Line: current, OriginalLine: line, Side: &side, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
	if n.ID != root.ID {
		rc.InReplyTo = &root.ID
	}
	_, err = r.s.Pulls.ImportReviewComment(ctx, r.ic, p, rc)
	return err
}

// ---- releases ----

type release struct {
	TagName     string     `json:"tag_name"`
	Name        *string    `json:"name"`
	Description *string    `json:"description"`
	CreatedAt   time.Time  `json:"created_at"`
	ReleasedAt  *time.Time `json:"released_at"`
	Author      *user      `json:"author"`
	Assets      struct {
		Links []struct {
			ID             int64  `json:"id"`
			Name           string `json:"name"`
			URL            string `json:"url"`
			DirectAssetURL string `json:"direct_asset_url"`
		} `json:"links"`
	} `json:"assets"`
}

func (r *run) releases(ctx context.Context) error {
	var skipped kit.Skipped
	err := remotes.EachProgress(ctx, r.api, r.base+"/releases", func(gr release) error {
		desc := str(gr.Description)
		body, err := r.text(ctx, desc)
		if err != nil {
			return err
		}
		rel, _, err := r.s.Releases.ImportRelease(ctx, r.ic, releases.GitHubRelease{
			ID: kit.SyntheticID("release", gr.TagName), TagName: gr.TagName, Name: gr.Name, Body: &body,
			Author: gr.Author.gh(), CreatedAt: gr.CreatedAt, UpdatedAt: gr.CreatedAt, PublishedAt: gr.ReleasedAt})
		if err != nil {
			return err
		}
		if rel.ID == uuid.Nil {
			skipped.Add("release " + gr.TagName + ": its tag is missing or unusable")
			return nil
		}
		for _, l := range gr.Assets.Links {
			link := l.DirectAssetURL
			if link == "" {
				link = l.URL
			}
			name := fileName(link)
			if releases.ValidateAssetName(name) != nil {
				name = l.Name
			}
			ga := releases.GitHubAsset{ID: l.ID, Name: name, Label: l.Name, Size: -1, Uploader: gr.Author.gh()}
			r.asset(ctx, rel, ga, kit.Download(r.api, link), &skipped)
		}
		for _, m := range uploadLink.FindAllStringSubmatch(desc, -1) {
			up := m[1]
			ga := releases.GitHubAsset{ID: kit.SyntheticID("upload", up), Name: fileName(up), Size: -1,
				Uploader: gr.Author.gh()}
			r.asset(ctx, rel, ga, r.upload(up), &skipped)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("import releases: %w", err)
	}
	skipped.Note(ctx, r.c, "GitLab release files were")
	return nil
}

// asset imports one file of a release; a file that cannot be had is
// counted, not an error of the kind.
func (r *run) asset(ctx context.Context, rel dbgen.Release, ga releases.GitHubAsset, dl releases.Download, skipped *kit.Skipped) {
	_, err := r.s.Releases.ImportAsset(ctx, r.ic, rel, ga, dl)
	if err != nil && ctx.Err() == nil {
		skipped.Add(remotes.SafeError(err))
	}
}

// upload downloads an upload of the project (/uploads/<secret>/<file>):
// through the uploads API (GitLab 17.4 and later), else from its page.
func (r *run) upload(up string) releases.Download {
	parts := strings.SplitN(strings.TrimPrefix(up, "/uploads/"), "/", 2)
	return func(ctx context.Context, fn func(io.Reader, int64) error) error {
		if len(parts) == 2 {
			err := r.api.Download(ctx, r.api.Root+r.base+"/uploads/"+parts[0]+"/"+parts[1], fn)
			var ae *remotes.APIError
			if !errors.As(err, &ae) || ae.Status != http.StatusNotFound {
				return err
			}
		}
		return r.api.Download(ctx, r.p.WebURL+up, fn)
	}
}

// fileName is the last segment of the path of a URL, unescaped.
func fileName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return path.Base(u.Path)
}
