package mcp

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Issue tools.
func issueTools() []*tool {
	numberProps := props(repoProps, map[string]any{"number": propNumber})
	return []*tool{
		{name: "list_issues", title: "List issues", method: http.MethodGet, route: "/repos/{owner}/{name}/issues",
			desc: "Issues of a repository, newest first.",
			props: props(repoProps, pageProps, map[string]any{
				"state":  pEnum("Default open", "open", "closed", "all"),
				"labels": pStr("Comma-separated, all required"), "assignee": pStr(""),
				"author": pStr(""), "query": pStr("In titles and bodies")}),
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
			props:    props(numberProps, map[string]any{"comments_page": pInt("50 per page")}),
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
				out := asMap(c.issue(a, issue))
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
			props: props(repoProps, map[string]any{"title": pStr(""), "body": pStr(""),
				"labels": pStrs(""), "assignees": pStrs(""),
				"milestone_id": pStr("From list_milestones")}),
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
				return c.issue(a, v), err
			}},
		{name: "update_issue", title: "Update an issue", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/issues/{number}", idempotent: true,
			desc: "Edit, close or reopen an issue; labels and assignees replace the current ones.",
			props: props(numberProps, map[string]any{"title": pStr(""), "body": pStr(""),
				"state":        pEnum("", "open", "closed"),
				"state_reason": pStr("completed or not_planned"),
				"labels":       pStrs(""), "assignees": pStrs(""),
				"milestone_id": pStr("Empty removes it")}),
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
				return c.issue(a, v), err
			}},
		{name: "comment_issue", title: "Comment", method: http.MethodPost,
			route: "/repos/{owner}/{name}/issues/{number}/comments",
			desc:  "Add a comment to an issue or a pull request.",
			props: props(numberProps, map[string]any{"body": pStr("")}), required: []string{"repo", "number", "body"},
			run: func(c *call, a args) (any, error) {
				p, err := numbered(a, "issues")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, p+"/comments", nil, a.body("body"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r, "id", "author", "createdAt")
				owner, name, _ := a.repo()
				return withURL(v, c.link(owner, name, "issues", a.str("number"))), err
			}},
		{name: "list_labels", title: "List labels", method: http.MethodGet, route: "/repos/{owner}/{name}/labels",
			desc: "Labels of a repository.", props: props(repoProps, pageProps), required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				return c.repoPage(a, "labels", nil, "name", "description", "color")
			}},
		{name: "list_milestones", title: "List milestones", method: http.MethodGet,
			route: "/repos/{owner}/{name}/milestones", desc: "Milestones of a repository.",
			props: props(repoProps, pageProps, map[string]any{"state": pEnum("Default open",
				"open", "closed", "all")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				q := url.Values{}
				setq(q, a, "state")
				return c.repoPage(a, "milestones", q, "id", "title", "state", "dueOn", "openIssues", "closedIssues")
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

// issue is the summary of an issue with its web page.
func (c *call) issue(a args, v any) any {
	owner, name, err := a.repo()
	m, _ := v.(map[string]any)
	if err != nil || m == nil {
		return issueSummary(v)
	}
	return withURL(issueSummary(v), c.link(owner, name, "issues", fmt.Sprint(m["number"])))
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

// asMap returns v as an object, empty when it is not one.
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
