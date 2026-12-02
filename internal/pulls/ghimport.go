package pulls

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/issues"
)

// Import of the pull requests of a GitHub repository (ghsync.Importer):
// the issue part (with labels, assignees, milestone), head and base,
// merge state, reviews and inline review comments. The heads come from
// refs/pull/<n>/head of GitHub, fetched into the local refs/pull/<n>/head
// first, so closed pull requests whose branch is gone keep their commits.
// The test merge is not computed (mergeable state unknown); the next push
// to the head or the base recomputes it.
//
// The importers of other providers (internal/imports) convert their pull
// or merge requests, reviews and diff comments to the GitHub shapes below
// and write them with ImportPull, ImportReview and ImportReviewComment.

// GitHubBranch is the head or the base of a pull request.
type GitHubBranch struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo *struct {
		ID int64 `json:"id"`
	} `json:"repo"`
}

// GitHubPull is a pull request: its issue part, whose ID is the id of the
// pull request on the provider, and its branches. Head.Repo and Base.Repo
// carry the same id when the head branch lives in the repository itself.
type GitHubPull struct {
	issues.GitHubIssue
	Draft          bool         `json:"draft"`
	MergedAt       *time.Time   `json:"merged_at"`
	MergeCommitSHA *string      `json:"merge_commit_sha"`
	Head           GitHubBranch `json:"head"`
	Base           GitHubBranch `json:"base"`
}

// GitHubReview is a submitted review; State is a GitHub review state
// (APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED).
type GitHubReview struct {
	ID          int64              `json:"id"`
	User        *ghsync.GitHubUser `json:"user"`
	Body        *string            `json:"body"`
	State       string             `json:"state"`
	CommitID    string             `json:"commit_id"`
	SubmittedAt *time.Time         `json:"submitted_at"`
}

// GitHubReviewComment is an inline review comment. PullURL is only read
// by the GitHub importer; ReviewID and InReplyTo are ids on the provider.
type GitHubReviewComment struct {
	ID                int64              `json:"id"`
	ReviewID          *int64             `json:"pull_request_review_id"`
	InReplyTo         *int64             `json:"in_reply_to_id"`
	PullURL           string             `json:"pull_request_url"`
	Path              string             `json:"path"`
	DiffHunk          string             `json:"diff_hunk"`
	Body              *string            `json:"body"`
	User              *ghsync.GitHubUser `json:"user"`
	CommitID          string             `json:"commit_id"`
	OriginalCommitID  string             `json:"original_commit_id"`
	Line              *int32             `json:"line"`
	OriginalLine      *int32             `json:"original_line"`
	StartLine         *int32             `json:"start_line"`
	OriginalStartLine *int32             `json:"original_start_line"`
	Side              *string            `json:"side"`
	CreatedAt         time.Time          `json:"created_at"`
	UpdatedAt         time.Time          `json:"updated_at"`
}

var hexSHA = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

const (
	maxRefLen  = 255
	maxBodyLen = 65536
)

// GitHubImporter returns the importer of the pull requests of a GitHub
// repository. comments imports the conversation comments (issue comments
// on GitHub) when the import does not include issues, whose importer
// does it otherwise.
func (s *Service) GitHubImporter(comments func(context.Context, ghsync.ImportContext) (int, error)) ghsync.Importer {
	return pullImporter{s: s, comments: comments}
}

type pullImporter struct {
	s        *Service
	comments func(context.Context, ghsync.ImportContext) (int, error)
}

func (pullImporter) Name() string { return ghsync.ImportPulls }

func (im pullImporter) Import(ctx context.Context, ic ghsync.ImportContext) error {
	s := im.s
	tr := importprogress.From(ctx)
	if err := issues.ReserveGitHubNumbers(ctx, s.q, ic); err != nil {
		return err
	}
	tr.Phase(importprogress.PullHeads)
	heads, err := ic.FetchPullHeads(ctx)
	if err != nil {
		return err
	}
	tr.Phase(importprogress.Pulls)
	if total, ok := ic.Count(ctx, ic.Repo()+"/pulls?state=all"); ok {
		tr.Total(total)
	}
	// With a credential the reviews follow the pull requests through
	// GraphQL, a page of pull requests per request; an anonymous import
	// asks them pull request by pull request.
	batched := ic.API.Authenticated()
	imported := map[int64]bool{}
	n, r := 0, 0
	err = ghsync.Each(ctx, ic.API, ic.Repo()+"/pulls?state=all&sort=created&direction=asc", func(gp GitHubPull) error {
		defer tr.Add(1)
		p, created, err := s.ImportPull(ctx, ic, gp, heads)
		if errors.Is(err, issues.ErrNumberTaken) || errors.Is(err, ErrBadPull) {
			ic.Log.WarnContext(ctx, "github pull request skipped", "repo", ic.RepoID, "number", gp.Number, "err", err)
			return nil
		}
		if err != nil {
			return err
		}
		if created {
			n++
		}
		if batched {
			imported[p.Number] = true
			return nil
		}
		k, err := s.importReviews(ctx, ic, p)
		r += k
		return err
	})
	if err != nil {
		return fmt.Errorf("import pull requests: %w", err)
	}
	if batched {
		k, err := s.importReviewsBatched(ctx, ic, imported)
		r += k
		if err != nil {
			return fmt.Errorf("import reviews: %w", err)
		}
	}
	tr.Phase(importprogress.ReviewComments)
	if total, ok := ic.Count(ctx, ic.Repo()+"/pulls/comments"); ok {
		tr.Total(total)
	}
	c, err := s.importReviewComments(ctx, ic)
	if err != nil {
		return fmt.Errorf("import review comments: %w", err)
	}
	if !ic.Includes(ghsync.ImportIssues) && im.comments != nil {
		if _, err := im.comments(ctx, ic); err != nil {
			return fmt.Errorf("import pull request comments: %w", err)
		}
		if err := s.q.RecountIssueComments(ctx, ic.RepoID); err != nil {
			return fmt.Errorf("recount comments: %w", err)
		}
	}
	ic.Log.InfoContext(ctx, "github pull requests imported", "repo", ic.RepoID,
		"pulls", n, "reviews", r, "review_comments", c)
	return nil
}

// ErrBadPull is an imported pull request without a usable head or base.
var ErrBadPull = errors.New("unusable pull request data")

// ImportPull creates the issue and pull request rows of gp (of GitHub, or
// of another provider in its shape) in one transaction with its import
// map row; heads gives the head commit by number when gp has none (the
// refs/pull/<n>/head fetched first). created is false when an earlier
// attempt imported it. ErrBadPull and issues.ErrNumberTaken mean it was
// not imported.
func (s *Service) ImportPull(ctx context.Context, ic ghsync.ImportContext, gp GitHubPull, heads map[int64]string) (p dbgen.PullRequest, created bool, err error) {
	head := strings.ToLower(gp.Head.SHA)
	if !hexSHA.MatchString(head) {
		head = heads[gp.Number]
	}
	base := strings.ToLower(gp.Base.SHA)
	headRef := ghsync.Clip(gp.Head.Ref, maxRefLen)
	baseRef := ghsync.Clip(gp.Base.Ref, maxRefLen)
	if !hexSHA.MatchString(head) || !hexSHA.MatchString(base) || headRef == "" || baseRef == "" {
		return dbgen.PullRequest{}, false, fmt.Errorf("%w: head %q, base %q", ErrBadPull, headRef, baseRef)
	}
	headRepo := uuid.NullUUID{}
	if gp.Head.Repo != nil && gp.Base.Repo != nil && gp.Head.Repo.ID == gp.Base.Repo.ID {
		headRepo = nullID(ic.RepoID) // forks are not imported: their pull requests stay detached
	}
	mergeSHA := strings.ToLower(ptr(gp.MergeCommitSHA))
	if gp.MergedAt == nil || !hexSHA.MatchString(mergeSHA) {
		mergeSHA = ""
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		i, c, err := issues.ImportGitHubIssue(ctx, q, ic, gp.GitHubIssue, issues.KindPull)
		if err != nil {
			return err
		}
		created = c
		if err := q.ImportPullRequest(ctx, dbgen.ImportPullRequestParams{IssueID: i.ID, RepoID: ic.RepoID,
			Number: i.Number, HeadRepoID: headRepo, HeadRef: headRef, HeadSha: head, BaseRef: baseRef,
			BaseSha: base, Draft: gp.Draft, MergedAt: ghsync.TimePtr(gp.MergedAt), MergeCommitSha: mergeSHA,
			CreatedAt: ghsync.Stamp(gp.CreatedAt), UpdatedAt: ghsync.Stamp(gp.UpdatedAt)}); err != nil {
			return fmt.Errorf("import pull request: %w", err)
		}
		if p, err = q.GetPullRequestByID(ctx, i.ID); err != nil {
			return fmt.Errorf("get pull request: %w", err)
		}
		return nil
	})
	return p, created, err
}

func ptr[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func gitHubReviewState(s string) string {
	switch strings.ToUpper(s) {
	case "APPROVED":
		return "approved"
	case "CHANGES_REQUESTED":
		return "changes_requested"
	case "DISMISSED":
		return "dismissed"
	case "COMMENTED":
		return "commented"
	}
	return ""
}

// importReviews imports the submitted reviews of p. A review of a GitHub
// user without a local account has no reviewer and names the account as
// its external author; its approval or change request becomes a comment, so it cannot
// satisfy (or block) a branch protection rule here.
func (s *Service) importReviews(ctx context.Context, ic ghsync.ImportContext, p dbgen.PullRequest) (int, error) {
	n := 0
	path := ic.Repo() + "/pulls/" + strconv.FormatInt(p.Number, 10) + "/reviews"
	err := ghsync.Each(ctx, ic.API, path, func(gr GitHubReview) error {
		created, err := s.ImportReview(ctx, ic, p, gr)
		if created {
			n++
		}
		return err
	})
	return n, err
}

// ImportReview creates the submitted review gr of the imported pull
// request p (pending reviews are skipped), in one transaction with its
// import map row. A review of an account without a local user has no
// reviewer and names the account as its external author; its approval or change
// request becomes a comment, so it cannot satisfy (or block) a branch
// protection rule here.
func (s *Service) ImportReview(ctx context.Context, ic ghsync.ImportContext, p dbgen.PullRequest, gr GitHubReview) (created bool, err error) {
	state := gitHubReviewState(gr.State)
	if state == "" {
		return false, nil // pending: a draft only its author sees
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		if _, ok, err := ic.Mapped(ctx, q, ghsync.MapReview, gr.ID); err != nil || ok {
			return err
		}
		reviewer, err := ic.User(ctx, gr.User)
		if err != nil {
			return err
		}
		body := ptr(gr.Body)
		ext := uuid.NullUUID{}
		if !reviewer.Valid {
			switch state {
			case "approved":
				body = "_Approved on " + ic.Source() + "._\n\n" + body
				state = "commented"
			case "changes_requested":
				body = "_Requested changes on " + ic.Source() + "._\n\n" + body
				state = "commented"
			}
			if ext, err = ic.External(ctx, gr.User); err != nil {
				return err
			}
		}
		sha := strings.ToLower(gr.CommitID)
		if !hexSHA.MatchString(sha) {
			sha = p.HeadSha
		}
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("review id: %w", err)
		}
		submitted := ghsync.TimePtr(gr.SubmittedAt)
		at := ghsync.Stamp(ptr(gr.SubmittedAt))
		if err := q.ImportPullReview(ctx, dbgen.ImportPullReviewParams{ID: id, PullID: p.IssueID, RepoID: p.RepoID,
			ReviewerID: reviewer, ExternalAuthorID: ext, State: state, Body: ghsync.Clip(body, maxBodyLen), CommitSha: sha,
			SubmittedAt: submitted, CreatedAt: at, UpdatedAt: at}); err != nil {
			return fmt.Errorf("import review: %w", err)
		}
		created = true
		return ic.Remember(ctx, q, ghsync.MapReview, gr.ID, id)
	})
	return created, err
}

func posLine(p *int32) pgtype.Int4 {
	if p == nil || *p <= 0 {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *p, Valid: true}
}

// pullNumber returns the number at the end of the pull_request_url of a
// GitHub review comment.
func pullNumber(u string) int64 {
	n, err := strconv.ParseInt(u[strings.LastIndexByte(u, '/')+1:], 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// importReviewComments imports the inline review comments of every pull
// request of the repository (one paginated listing, oldest first, so a
// reply comes after the comment it answers).
func (s *Service) importReviewComments(ctx context.Context, ic ghsync.ImportContext) (int, error) {
	n := 0
	pulls := map[int64]*dbgen.PullRequest{}
	tr := importprogress.From(ctx)
	err := ghsync.Each(ctx, ic.API, ic.Repo()+"/pulls/comments?sort=created&direction=asc", func(gc GitHubReviewComment) error {
		defer tr.Add(1)
		num := pullNumber(gc.PullURL)
		if num == 0 {
			return nil
		}
		p, ok := pulls[num]
		if !ok {
			row, err := s.q.GetPullRequest(ctx, dbgen.GetPullRequestParams{RepoID: ic.RepoID, Number: num})
			switch {
			case errors.Is(err, pgx.ErrNoRows):
			case err != nil:
				return fmt.Errorf("get pull request: %w", err)
			default:
				p = &row
			}
			pulls[num] = p
		}
		if p == nil {
			return nil
		}
		created, err := s.ImportReviewComment(ctx, ic, *p, gc)
		if created {
			n++
		}
		return err
	})
	return n, err
}

// ImportReviewComment creates the inline review comment gc of the imported
// pull request p, in one transaction with its import map row. Its review
// and the comment it answers are found through the import map (imported
// before: reviews first, comments oldest first). A comment without a path
// is skipped.
func (s *Service) ImportReviewComment(ctx context.Context, ic ghsync.ImportContext, p dbgen.PullRequest, gc GitHubReviewComment) (created bool, err error) {
	path := ghsync.Clip(gc.Path, 4096)
	if path == "" {
		return false, nil
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		if _, ok, err := ic.Mapped(ctx, q, ghsync.MapReviewComment, gc.ID); err != nil || ok {
			return err
		}
		author, ext, body, err := ic.Author(ctx, gc.User, ptr(gc.Body), maxBodyLen)
		if err != nil {
			return err
		}
		if strings.TrimSpace(body) == "" {
			body = "_(empty comment)_"
		}
		review, reply := uuid.NullUUID{}, uuid.NullUUID{}
		if gc.ReviewID != nil {
			id, ok, err := ic.Mapped(ctx, q, ghsync.MapReview, *gc.ReviewID)
			if err != nil {
				return err
			}
			review = uuid.NullUUID{UUID: id, Valid: ok}
		}
		if gc.InReplyTo != nil {
			id, ok, err := ic.Mapped(ctx, q, ghsync.MapReviewComment, *gc.InReplyTo)
			if err != nil {
				return err
			}
			reply = uuid.NullUUID{UUID: id, Valid: ok}
		}
		commit := strings.ToLower(gc.CommitID)
		if !hexSHA.MatchString(commit) {
			commit = p.HeadSha
		}
		orig := strings.ToLower(gc.OriginalCommitID)
		if !hexSHA.MatchString(orig) {
			orig = commit
		}
		line := posLine(gc.Line)
		origLine := posLine(gc.OriginalLine)
		if !origLine.Valid {
			origLine = line
		}
		if !origLine.Valid {
			origLine = pgtype.Int4{Int32: 1, Valid: true} // file-level comment
		}
		side := "RIGHT"
		if strings.EqualFold(ptr(gc.Side), "LEFT") {
			side = "LEFT"
		}
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("review comment id: %w", err)
		}
		if err := q.ImportPullReviewComment(ctx, dbgen.ImportPullReviewCommentParams{ID: id, PullID: p.IssueID,
			RepoID: p.RepoID, ReviewID: review, AuthorID: author, ExternalAuthorID: ext, InReplyTo: reply, Path: path, Side: side,
			Line: line, StartLine: posLine(gc.StartLine), OriginalLine: origLine.Int32,
			OriginalStartLine: posLine(gc.OriginalStartLine), OriginalCommitSha: orig, CommitSha: commit,
			DiffHunk: ghsync.Clip(gc.DiffHunk, maxBodyLen), Body: body, Outdated: !line.Valid,
			CreatedAt: ghsync.Stamp(gc.CreatedAt), UpdatedAt: ghsync.Stamp(gc.UpdatedAt)}); err != nil {
			return fmt.Errorf("import review comment: %w", err)
		}
		created = true
		return ic.Remember(ctx, q, ghsync.MapReviewComment, gc.ID, id)
	})
	return created, err
}
