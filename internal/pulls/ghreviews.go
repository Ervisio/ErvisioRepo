package pulls

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
)

// Reviews of a GitHub import read through the GraphQL API: one request
// brings a page of pull requests with their first reviews, where REST
// needs one request per pull request (26,000 pull requests: 260 requests
// instead of 26,000, against limits of 5,000 an hour). Each review is
// turned into the GitHubReview REST gives and written by ImportReview, so
// the rows are the same. A pull request whose reviews GraphQL cannot give
// as REST would (more than a page of them, a review without a commit, an
// author that is neither a user nor a bot, an id that does not parse)
// goes through REST, and so do the pull requests left when GraphQL fails.

const (
	// reviewPullPage pull requests per request, halved down to
	// minReviewPullPage when GitHub fails a page (a heavy page can time
	// out on its side).
	reviewPullPage    = 100
	minReviewPullPage = 12
)

const reviewsQuery = `query($owner: String!, $name: String!, $first: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(first: $first, after: $after, orderBy: {field: CREATED_AT, direction: ASC}) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number
        reviews(first: 25) {
          pageInfo { hasNextPage }
          nodes {
            url
            state
            body
            submittedAt
            commit { oid }
            author { __typename login avatarUrl url ... on User { databaseId name } ... on Bot { databaseId } }
          }
        }
      }
    }
  }
}`

type gqlReview struct {
	URL         string     `json:"url"`
	State       string     `json:"state"`
	Body        string     `json:"body"`
	SubmittedAt *time.Time `json:"submittedAt"`
	Commit      *struct {
		OID string `json:"oid"`
	} `json:"commit"`
	Author *struct {
		Typename   string `json:"__typename"`
		Login      string `json:"login"`
		DatabaseID int64  `json:"databaseId"`
		Name       string `json:"name"`
		AvatarURL  string `json:"avatarUrl"`
		URL        string `json:"url"`
	} `json:"author"`
}

type gqlPullPage struct {
	Repository *struct {
		PullRequests struct {
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []struct {
				Number  int64 `json:"number"`
				Reviews struct {
					PageInfo struct {
						HasNextPage bool `json:"hasNextPage"`
					} `json:"pageInfo"`
					Nodes []gqlReview `json:"nodes"`
				} `json:"reviews"`
			} `json:"nodes"`
		} `json:"pullRequests"`
	} `json:"repository"`
}

// restReview converts a GraphQL review to the review REST gives; false
// when it cannot tell all REST would.
func restReview(g gqlReview) (GitHubReview, bool) {
	_, idText, ok := strings.Cut(g.URL, "#pullrequestreview-")
	id, err := strconv.ParseInt(idText, 10, 64)
	if !ok || err != nil || id <= 0 || g.Commit == nil {
		return GitHubReview{}, false
	}
	gr := GitHubReview{ID: id, State: g.State, CommitID: g.Commit.OID, SubmittedAt: g.SubmittedAt}
	if g.Body != "" {
		body := g.Body
		gr.Body = &body
	}
	if a := g.Author; a != nil {
		switch a.Typename {
		case "User":
			gr.User = &ghsync.GitHubUser{ID: a.DatabaseID, Login: a.Login, Name: a.Name, AvatarURL: a.AvatarURL, HTMLURL: a.URL}
		case "Bot":
			// REST names bots with their [bot] suffix, GraphQL without.
			login := a.Login
			if !strings.HasSuffix(login, "[bot]") {
				login += "[bot]"
			}
			gr.User = &ghsync.GitHubUser{ID: a.DatabaseID, Login: login, AvatarURL: a.AvatarURL, HTMLURL: a.URL}
		default:
			return GitHubReview{}, false
		}
	}
	return gr, true
}

// importReviewsBatched imports the reviews of the imported pull requests
// numbers through GraphQL, with REST for the ones it cannot do.
func (s *Service) importReviewsBatched(ctx context.Context, ic ghsync.ImportContext, numbers map[int64]bool) (int, error) {
	tr := importprogress.From(ctx)
	tr.Phase(importprogress.Reviews)
	tr.Total(int64(len(numbers)))
	n := 0
	done := make(map[int64]bool, len(numbers))
	// one imports the reviews of pull request num: the converted ones, or
	// all of them through REST when they are nil.
	one := func(num int64, reviews []GitHubReview) error {
		if !numbers[num] || done[num] {
			return nil
		}
		done[num] = true
		defer tr.Add(1)
		p, err := s.q.GetPullRequest(ctx, dbgen.GetPullRequestParams{RepoID: ic.RepoID, Number: num})
		if err != nil {
			return fmt.Errorf("get pull request: %w", err)
		}
		if reviews == nil {
			k, err := s.importReviews(ctx, ic, p)
			n += k
			return err
		}
		for _, gr := range reviews {
			created, err := s.ImportReview(ctx, ic, p, gr)
			if err != nil {
				return err
			}
			if created {
				n++
			}
		}
		return nil
	}
	size := reviewPullPage
	var after any // null: the first page
	for {
		var page gqlPullPage
		err := ic.API.GraphQL(ctx, reviewsQuery, map[string]any{"owner": ic.RemoteOwner, "name": ic.RemoteName,
			"first": size, "after": after}, &page)
		if err != nil {
			if ctx.Err() != nil {
				return n, err
			}
			if size > minReviewPullPage {
				size /= 2
				continue
			}
			ic.Log.WarnContext(ctx, "github reviews through GraphQL failed, the rest goes through REST",
				"repo", ic.RepoID, "error", err.Error())
			break
		}
		if page.Repository == nil {
			break
		}
		prs := page.Repository.PullRequests
		for _, node := range prs.Nodes {
			reviews := []GitHubReview{}
			for _, g := range node.Reviews.Nodes {
				gr, ok := restReview(g)
				if !ok {
					reviews = nil
					break
				}
				reviews = append(reviews, gr)
			}
			if node.Reviews.PageInfo.HasNextPage {
				reviews = nil
			}
			if err := one(node.Number, reviews); err != nil {
				return n, err
			}
		}
		if !prs.PageInfo.HasNextPage || prs.PageInfo.EndCursor == "" {
			break
		}
		after = prs.PageInfo.EndCursor
	}
	// What GraphQL did not give: it failed, or the list moved meanwhile.
	for _, num := range slices.Sorted(maps.Keys(numbers)) {
		if err := one(num, nil); err != nil {
			return n, err
		}
	}
	return n, nil
}
