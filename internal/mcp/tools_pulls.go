package mcp

import (
	"fmt"
	"net/http"
	"net/url"
)

// pullParts are the parts get_pull can add.
var pullParts = []string{"checks", "reviews", "threads", "commits", "files"}

// Pull request tools.
func pullTools() []*tool {
	numberProps := props(repoProps, map[string]any{"number": propNumber})
	return []*tool{
		{name: "list_pulls", title: "List pull requests", method: http.MethodGet, route: "/repos/{owner}/{name}/pulls",
			desc: "Pull requests of a repository, newest first.",
			props: props(repoProps, pageProps, map[string]any{
				"state": pEnum("Default open", "open", "closed", "merged", "all"),
				"base":  pStr("Target branch"), "head": pStr("Source branch"), "author": pStr(""),
				"query": pStr("")}),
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
			desc: "A pull request: branches, state, description and, with include, its checks, reviews, line comment " +
				"threads, commits or files. Conversation: get_issue; patch: get_pull_diff.",
			props: props(numberProps, map[string]any{"include": map[string]any{"type": "array",
				"items": map[string]any{"type": "string", "enum": pullParts}}}),
			required: []string{"repo", "number"}, run: getPull},
		{name: "get_pull_diff", title: "Get a pull request diff", method: http.MethodGet,
			route: "/repos/{owner}/{name}/pulls/{number}/diff",
			desc:  "The unified patch of a pull request, in pages.",
			props: props(numberProps, map[string]any{"paths": pStrs("Only these files or directories"),
				"stat_only": pBool("List the files with line counts only"),
				"cursor":    pStr("next_cursor of the previous page (same other arguments)")}),
			required: []string{"repo", "number"}, run: pullDiff},
		{name: "create_pull", title: "Create a pull request", method: http.MethodPost,
			route: "/repos/{owner}/{name}/pulls",
			desc:  "Open a pull request from head into base.",
			props: props(repoProps, map[string]any{"title": pStr(""), "head": pStr("Source branch"),
				"base": pStr("Target branch"), "body": pStr(""), "draft": pBool(""),
				"head_repo": pStr(`owner/name of the fork holding head`)}),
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
				return c.pull(a, v, false), err
			}},
		{name: "update_pull", title: "Update a pull request", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/pulls/{number}", idempotent: true, mayDestroy: true,
			desc: "Edit, close or reopen a pull request, change its base or draft state, or bring its head branch up to date.",
			props: props(numberProps, map[string]any{"title": pStr(""), "body": pStr(""),
				"state": pEnum("", "open", "closed"), "base": pStr("New target branch"),
				"draft": pBool(""), "update_branch": pEnum("Merge the base into the head branch, or rebase it "+
					"(rewrites it: needs destructive actions)", "merge", "rebase")}),
			required: []string{"repo", "number"}, run: updatePull},
		{name: "review_pull", title: "Review a pull request", method: http.MethodPost,
			route: "/repos/{owner}/{name}/pulls/{number}/reviews",
			desc:  "Submit a review with optional line comments. Threads: review_thread.",
			props: props(numberProps, map[string]any{
				"event": pEnum("", "approve", "request_changes", "comment"),
				"body":  pStr(""),
				"comments": map[string]any{"type": "array", "description": "Line comments",
					"items": map[string]any{"type": "object", "required": []string{"path", "line", "body"},
						"properties": map[string]any{"path": pStr(""),
							"line": pInt("Line in the new version of the file"), "body": pStr("Comment"),
							"startLine": pInt("First line of a range"),
							"side":      pEnum("LEFT: the old version", "RIGHT", "LEFT")}}}}),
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
		{name: "review_thread", title: "Answer a review thread", method: http.MethodPost,
			route: "/repos/{owner}/{name}/pulls/{number}/comments",
			desc:  "Reply to a line comment thread of a pull request, resolve it or reopen it.",
			props: props(numberProps, map[string]any{"comment_id": pStr("Any comment of the thread (from get_pull)"),
				"body": pStr(""), "resolved": pBool("New state of the thread")}),
			required: []string{"repo", "number", "comment_id"}, run: reviewThread},
		{name: "merge_pull", title: "Merge a pull request", method: http.MethodPut, mayDestroy: true,
			route: "/repos/{owner}/{name}/pulls/{number}/merge",
			desc:  "Merge a pull request into its base branch.",
			props: props(numberProps, map[string]any{
				"method": pEnum("Default merge", "merge", "squash", "rebase"),
				"title":  pStr(""), "message": pStr(""),
				"sha":           pStr("Expected head"),
				"delete_branch": pBool("Delete the head branch afterwards (needs destructive actions)")}),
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
				v, err := c.result(r)
				owner, name, _ := a.repo()
				return withURL(v, c.link(owner, name, "pulls", a.str("number"))), err
			}},
	}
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

// pull is the summary of a pull request with its web page.
func (c *call) pull(a args, v any, full bool) any {
	owner, name, err := a.repo()
	out := pullSummary(v, full)
	if m, ok := out.(map[string]any); ok && err == nil {
		withURL(out, c.link(owner, name, "pulls", fmt.Sprint(m["number"])))
	}
	return out
}

func getPull(c *call, a args) (any, error) {
	p, err := numbered(a, "pulls")
	if err != nil {
		return nil, err
	}
	r, err := c.do(http.MethodGet, p, nil, nil)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	if err != nil {
		return nil, err
	}
	out := asMap(c.pull(a, v, true))
	include, _ := a["include"].([]any)
	for _, part := range include {
		k := fmt.Sprint(part)
		val, err := c.pullPart(a, p, k, s(asMap(out["head"]), "sha"))
		if err != nil {
			// The others are still useful: a connection may lack one area.
			out[k] = map[string]any{"error": err.Error()}
			continue
		}
		out[k] = val
	}
	return out, nil
}

// pullPart reads one of pullParts of the pull request at p.
func (c *call) pullPart(a args, p, part, head string) (any, error) {
	list := func(sub, key string, keys ...string) ([]any, error) {
		r, err := c.do(http.MethodGet, p+sub, url.Values{"limit": {"100"}}, nil)
		if err != nil {
			return nil, err
		}
		l, err := items(r, key)
		if err != nil || len(keys) == 0 {
			return l, err
		}
		return pick(l, keys...).([]any), nil
	}
	switch part {
	case "checks":
		return c.pullChecks(a, p, head)
	case "reviews":
		return list("/reviews", "", "id", "reviewer", "state", "body", "commitSha", "submittedAt")
	case "commits":
		l, err := list("/commits", "items")
		return commitSummaries(l), err
	case "files":
		return list("/files", "")
	}
	l, err := list("/comments", "")
	return threads(l), err
}

// pullChecks joins the commit statuses and check runs of the head with what
// the protection of the base still asks for.
func (c *call) pullChecks(a args, p, head string) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	r, err := c.do(http.MethodGet, p+"/mergeability", nil, nil)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r, "canMerge", "mergeable", "requiredApprovals", "approvals", "missingChecks", "behind", "violations")
	if err != nil {
		return nil, err
	}
	out["merge"] = v
	base := path("repos", owner, name, "commits", head)
	if r, err = c.do(http.MethodGet, base+"/status", nil, nil); err != nil {
		return nil, err
	}
	if v, err = c.result(r); err != nil {
		return nil, err
	}
	m := asMap(v)
	out["state"] = m["state"]
	if list, _ := m["statuses"].([]any); len(list) > 0 {
		out["statuses"] = pick(list, "context", "state", "description")
	}
	if r, err = c.do(http.MethodGet, base+"/check-runs", url.Values{"limit": {"100"}}, nil); err != nil {
		return nil, err
	}
	if v, err = c.result(r); err != nil {
		return nil, err
	}
	for _, l := range asMap(v) {
		if list, ok := l.([]any); ok && len(list) > 0 {
			out["check_runs"] = pick(list, "name", "status", "conclusion", "title", "summary")
		}
	}
	return out, nil
}

// threads groups the line comments of a pull request by thread.
func threads(list []any) []any {
	out := []any{}
	byID := map[string]map[string]any{}
	for _, e := range list {
		m := asMap(e)
		comment := pick(m, "id", "author", "body", "createdAt")
		if t := byID[s(m, "inReplyTo")]; t != nil {
			t["comments"] = append(t["comments"].([]any), comment)
			continue
		}
		t := asMap(pick(m, "path", "side", "line", "startLine", "originalLine", "resolved", "outdated", "diffHunk"))
		t["comment_id"] = m["id"]
		t["comments"] = []any{comment}
		byID[s(m, "id")] = t
		out = append(out, t)
	}
	return out
}

func pullDiff(c *call, a args) (any, error) {
	p, err := numbered(a, "pulls")
	if err != nil {
		return nil, err
	}
	var cur patchCursor
	if v := a.str("cursor"); v != "" {
		if cur, err = parseCursor(v); err != nil {
			return nil, err
		}
	}
	return c.patch(&output{}, &header{}, a, p+"/patch", nil, cur)
}

func updatePull(c *call, a args) (any, error) {
	p, err := numbered(a, "pulls")
	if err != nil {
		return nil, err
	}
	body := a.body("title", "body", "state", "base", "draft")
	updated := ""
	if m := a.str("update_branch"); m != "" {
		r, err := c.do(http.MethodPut, p+"/update-branch", nil, map[string]any{"method": m})
		if err != nil {
			return nil, err
		}
		var res struct {
			Sha string `json:"sha"`
		}
		if err := r.decode(&res); err != nil {
			return nil, err
		}
		updated = res.Sha
	}
	var r *response
	if len(body) == 0 && updated != "" {
		r, err = c.do(http.MethodGet, p, nil, nil)
	} else {
		r, err = c.do(http.MethodPatch, p, nil, body)
	}
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	if err != nil {
		return nil, err
	}
	out := asMap(c.pull(a, v, false))
	if updated != "" {
		out["updated_head"] = updated
	}
	return out, nil
}

func reviewThread(c *call, a args) (any, error) {
	p, err := numbered(a, "pulls")
	if err != nil {
		return nil, err
	}
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	id := a.str("comment_id")
	out := map[string]any{"comment_id": id}
	if a.str("body") != "" {
		r, err := c.do(http.MethodPost, p+"/comments", nil, map[string]any{"body": a.raw("body"), "inReplyTo": id})
		if err != nil {
			return nil, err
		}
		if out["reply"], err = c.result(r, "id", "author", "createdAt"); err != nil {
			return nil, err
		}
	}
	if a.has("resolved") {
		method := http.MethodPut
		if a.str("resolved") == "false" {
			method = http.MethodDelete
		}
		if _, err := c.do(method, path("repos", owner, name, "pulls", "comments", id, "resolve"), nil, nil); err != nil {
			return nil, err
		}
		out["resolved"] = method == http.MethodPut
	}
	if len(out) == 1 {
		return nil, errMissing("body or resolved")
	}
	return withURL(out, c.link(owner, name, "pulls", a.str("number"))), nil
}
