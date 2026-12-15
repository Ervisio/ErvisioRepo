package mcp

import (
	"net/http"
	"net/url"
	"strconv"
)

// Issue and pull request tools.
func issueTools() []*tool {
	numberProps := props(repoProps, map[string]any{"number": propNumber})
	return []*tool{
		{name: "list_issues", title: "List issues", method: http.MethodGet, route: "/repos/{owner}/{name}/issues",
			desc: "Issues of a repository, newest first.",
			props: props(repoProps, pageProps, map[string]any{
				"state":  pEnum("open (default), closed or all", "open", "closed", "all"),
				"labels": pStr("Comma-separated label names, all required"), "assignee": pStr("Assignee login"),
				"author": pStr("Author login"), "query": pStr("Text to look for in titles and bodies")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				pg, err := a.paging()
				if err != nil {
					return nil, err
				}
				q := pg.offsetQuery(nil)
				setq(q, a, "state", "labels", "assignee", "author", "query=q")
				r, err := c.do(http.MethodGet, path("repos", owner, name, "issues"), q, nil)
				if err != nil {
					return nil, err
				}
				list, err := items(r, "")
				if err != nil {
					return nil, err
				}
				for i, e := range list {
					list[i] = issueSummary(e)
				}
				return pg.list(list, int64(len(list)) == pg.perPage), nil
			}},
		{name: "get_issue", title: "Get an issue", method: http.MethodGet, route: "/repos/{owner}/{name}/issues/{number}",
			desc:     "An issue (or the conversation of a pull request) with a page of its comments, oldest first.",
			props:    props(numberProps, map[string]any{"comments_page": pInt("Page of comments, 50 per page (default 1)")}),
			required: []string{"repo", "number"},
			run: func(c *call, a args) (any, error) {
				base, err := numbered(a, "issues")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, base, nil, nil)
				if err != nil {
					return nil, err
				}
				issue, err := c.result(r)
				if err != nil {
					return nil, err
				}
				page, err := a.int("comments_page", 1)
				if err != nil {
					return nil, err
				}
				pg := paging{page: max(page, 1), perPage: 50}
				r, err = c.do(http.MethodGet, base+"/comments", pg.offsetQuery(nil), nil)
				if err != nil {
					return nil, err
				}
				comments, err := items(r, "")
				if err != nil {
					return nil, err
				}
				out := asMap(issueSummary(issue))
				if m, ok := issue.(map[string]any); ok {
					out["body"] = m["body"]
				}
				out["comments"] = pick(comments, "id", "author", "body", "createdAt", "updatedAt")
				if len(comments) == 50 {
					out["comments_next_page"] = pg.page + 1
				}
				return out, nil
			}},
		{name: "create_issue", title: "Create an issue", method: http.MethodPost, route: "/repos/{owner}/{name}/issues",
			desc: "Open an issue.",
			props: props(repoProps, map[string]any{"title": pStr("Title"), "body": pStr("Description (Markdown)"),
				"labels": pStrs("Label names"), "assignees": pStrs("Assignee logins"),
				"milestone_id": pStr("Milestone id (from list_milestones)")}),
			required: []string{"repo", "title"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("repos", owner, name, "issues"), nil,
					a.body("title", "body", "labels", "assignees", "milestone_id=milestoneId"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return issueSummary(v), err
			}},
		{name: "update_issue", title: "Update an issue", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/issues/{number}", idempotent: true,
			desc: "Edit, close or reopen an issue; labels and assignees replace the current ones.",
			props: props(numberProps, map[string]any{"title": pStr("New title"), "body": pStr("New description"),
				"state":        pEnum("New state", "open", "closed"),
				"state_reason": pStr("Why it was closed: completed or not_planned"),
				"labels":       pStrs("Label names (replace)"), "assignees": pStrs("Assignee logins (replace)"),
				"milestone_id": pStr("Milestone id; empty removes it")}),
			required: []string{"repo", "number"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "issues")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPatch, p, nil, a.body("title", "body", "state", "state_reason=stateReason",
					"labels", "assignees", "milestone_id=milestoneId"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return issueSummary(v), err
			}},
		{name: "comment_issue", title: "Comment", method: http.MethodPost,
			route: "/repos/{owner}/{name}/issues/{number}/comments",
			desc:  "Add a comment to an issue or a pull request.",
			props: props(numberProps, map[string]any{"body": pStr("Comment (Markdown)")}), required: []string{"repo", "number", "body"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "issues")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, p+"/comments", nil, a.body("body"))
				if err != nil {
					return nil, err
				}
				return c.result(r, "id", "author", "createdAt")
			}},
		{name: "list_labels", title: "List labels", method: http.MethodGet, route: "/repos/{owner}/{name}/labels",
			desc: "Labels of a repository.", props: props(repoProps, pageProps), required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				return c.repoPage(a, "labels", nil, "name", "description", "color")
			}},
		{name: "list_milestones", title: "List milestones", method: http.MethodGet,
			route: "/repos/{owner}/{name}/milestones", desc: "Milestones of a repository.",
			props: props(repoProps, pageProps, map[string]any{"state": pEnum("open (default), closed or all",
				"open", "closed", "all")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				q := url.Values{}
				setq(q, a, "state")
				return c.repoPage(a, "milestones", q, "id", "title", "state", "dueOn", "openIssues", "closedIssues")
			}},

		{name: "list_pulls", title: "List pull requests", method: http.MethodGet, route: "/repos/{owner}/{name}/pulls",
			desc: "Pull requests of a repository, newest first.",
			props: props(repoProps, pageProps, map[string]any{
				"state": pEnum("open (default), closed, merged or all", "open", "closed", "merged", "all"),
				"base":  pStr("Target branch"), "head": pStr("Source branch"), "author": pStr("Author login"),
				"query": pStr("Text to look for")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				pg, err := a.paging()
				if err != nil {
					return nil, err
				}
				q := pg.offsetQuery(nil)
				setq(q, a, "state", "base", "head", "author", "query=q")
				r, err := c.do(http.MethodGet, path("repos", owner, name, "pulls"), q, nil)
				if err != nil {
					return nil, err
				}
				list, err := items(r, "")
				if err != nil {
					return nil, err
				}
				for i, e := range list {
					list[i] = pullSummary(e, false)
				}
				return pg.list(list, int64(len(list)) == pg.perPage), nil
			}},
		{name: "get_pull", title: "Get a pull request", method: http.MethodGet,
			route: "/repos/{owner}/{name}/pulls/{number}",
			desc:  "A pull request: branches, state, mergeability and description. Comments: get_issue; diff: get_pull_diff.",
			props: numberProps, required: []string{"repo", "number"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "pulls")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, p, nil, nil)
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return pullSummary(v, true), err
			}},
		{name: "get_pull_diff", title: "Get a pull request diff", method: http.MethodGet,
			route: "/repos/{owner}/{name}/pulls/{number}/diff",
			desc:  "The diff of a pull request as a unified patch (cut at 256 KiB).",
			props: numberProps, required: []string{"repo", "number"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "pulls")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, p+"/diff", nil, nil)
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				if err != nil {
					return nil, err
				}
				return diffText(v), nil
			}},
		{name: "create_pull", title: "Create a pull request", method: http.MethodPost,
			route: "/repos/{owner}/{name}/pulls",
			desc:  "Open a pull request from head into base.",
			props: props(repoProps, map[string]any{"title": pStr("Title"), "head": pStr("Source branch"),
				"base": pStr("Target branch"), "body": pStr("Description (Markdown)"), "draft": pBool("Open as draft"),
				"head_repo": pStr(`Fork holding head, as "owner/name"; this repository when omitted`)}),
			required: []string{"repo", "title", "head", "base"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("repos", owner, name, "pulls"), nil,
					a.body("title", "head", "base", "body", "draft", "head_repo=headRepo"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return pullSummary(v, false), err
			}},
		{name: "update_pull", title: "Update a pull request", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/pulls/{number}", idempotent: true,
			desc: "Edit, close or reopen a pull request, change its base or draft state.",
			props: props(numberProps, map[string]any{"title": pStr("New title"), "body": pStr("New description"),
				"state": pEnum("New state", "open", "closed"), "base": pStr("New target branch"),
				"draft": pBool("Draft state")}),
			required: []string{"repo", "number"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "pulls")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPatch, p, nil, a.body("title", "body", "state", "base", "draft"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return pullSummary(v, false), err
			}},
		{name: "review_pull", title: "Review a pull request", method: http.MethodPost,
			route: "/repos/{owner}/{name}/pulls/{number}/reviews",
			desc:  "Submit a review: approve, request changes or comment, with optional line comments.",
			props: props(numberProps, map[string]any{
				"event": pEnum("Review verdict", "approve", "request_changes", "comment"),
				"body":  pStr("Review summary (Markdown)"),
				"comments": map[string]any{"type": "array", "description": "Line comments",
					"items": map[string]any{"type": "object", "required": []string{"path", "line", "body"},
						"properties": map[string]any{"path": pStr("File path"),
							"line": pInt("Line in the new version of the file"), "body": pStr("Comment")}}}}),
			required: []string{"repo", "number", "event"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "pulls")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, p+"/reviews", nil, a.body("event", "body", "comments"))
				if err != nil {
					return nil, err
				}
				return c.result(r, "id", "state", "author", "submittedAt")
			}},
		{name: "merge_pull", title: "Merge a pull request", method: http.MethodPut,
			route: "/repos/{owner}/{name}/pulls/{number}/merge",
			desc:  "Merge a pull request into its base branch.",
			props: props(numberProps, map[string]any{
				"method": pEnum("merge (default), squash or rebase", "merge", "squash", "rebase"),
				"title":  pStr("Commit title"), "message": pStr("Commit message"),
				"sha":           pStr("Merge only if the head is still at this SHA"),
				"delete_branch": pBool("Delete the head branch afterwards")}),
			required: []string{"repo", "number"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "pulls")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPut, p+"/merge", nil,
					a.body("method", "title", "message", "sha", "delete_branch=deleteBranch"))
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
	}
}

// numbered is the escaped path of issue or pull request a["number"].
func numbered(a args, kind string) (string, error) {
	owner, name, err := a.repo()
	if err != nil {
		return "", err
	}
	n, err := a.int("number", 0)
	if err != nil {
		return "", err
	}
	if n <= 0 {
		return "", errMissing("number")
	}
	return path("repos", owner, name, kind, strconv.FormatInt(n, 10)), nil
}

// repoPage lists a paginated collection of a repository.
func (c *call) repoPage(a args, kind string, q url.Values, keys ...string) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	pg, err := a.paging()
	if err != nil {
		return nil, err
	}
	r, err := c.do(http.MethodGet, path("repos", owner, name, kind), pg.offsetQuery(q), nil)
	if err != nil {
		return nil, err
	}
	list, err := items(r, "")
	if err != nil {
		return nil, err
	}
	more := int64(len(list)) == pg.perPage
	if len(keys) > 0 {
		list = pick(list, keys...).([]any)
	}
	return pg.list(list, more), nil
}

// issueSummary keeps the useful fields of an Issue.
func issueSummary(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := pick(m, "number", "title", "state", "stateReason", "author", "assignees", "commentCount", "locked",
		"createdAt", "updatedAt", "closedAt", "closedBy").(map[string]any)
	if labels, ok := m["labels"].([]any); ok {
		names := make([]any, 0, len(labels))
		for _, l := range labels {
			if lm, ok := l.(map[string]any); ok {
				names = append(names, lm["name"])
			}
		}
		out["labels"] = names
	}
	if ms, ok := m["milestone"].(map[string]any); ok {
		out["milestone"] = ms["title"]
	}
	return out
}

// pullSummary flattens a PullRequest.
func pullSummary(v any, full bool) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := asMap(issueSummary(m["issue"]))
	if full {
		if im, ok := m["issue"].(map[string]any); ok {
			out["body"] = im["body"]
		}
		for _, k := range []string{"mergeable", "conflictFiles", "requestedReviewers", "mergeCommit", "mergeBase",
			"autoMerge"} {
			if val, ok := m[k]; ok {
				out[k] = val
			}
		}
	}
	for _, k := range []string{"state", "draft", "base", "head", "mergedAt", "mergedBy"} {
		if val, ok := m[k]; ok {
			out[k] = val
		}
	}
	return out
}

// asMap returns v as an object, empty when it is not one.
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
