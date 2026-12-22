package mcp

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
)

// ship_change: a new branch, one commit and its pull request.

func shipChangeTool() *tool {
	edit := map[string]any{"type": "object", "required": []string{"old_text", "new_text"},
		"properties": map[string]any{"old_text": pStr(""), "new_text": pStr(""), "replace_all": pBool("")}}
	return &tool{name: "ship_change", title: "Ship a change", method: http.MethodPost, route: "/repos/{owner}/{name}/commits",
		also: "pull_requests:write",
		desc: "Commit files on a new branch and open the pull request, in one call. files are those of edit_files, or path with " +
			"content for a whole file; nothing is written if one edit does not match.",
		props: props(repoProps, map[string]any{"title": pStr("Of the pull request"), "body": pStr(""),
			"message": pStr("Commit message (default: title)"), "branch": pStr("New branch (default: from the title)"),
			"base": pStr("Default branch if omitted"), "draft": pBool(""),
			"files": map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"path"},
				"properties": map[string]any{"path": pStr(""), "content": pStr("Whole file"), "move_to": pStr(""), "sha": pStr(""),
					"edits": map[string]any{"type": "array", "items": edit}}}}}),
		required: []string{"repo", "title", "files"}, run: shipChange}
}

func shipChange(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	changes, err := eachFile(a, func(f args, p string) (map[string]any, error) {
		if !f.has("content") {
			return editChange(f, p)
		}
		if f.has("edits") || f.has("move_to") {
			return nil, errors.New("takes content, or edits and move_to, not both")
		}
		return writeChange(f, p)
	})
	if err != nil {
		return nil, err
	}
	base := strings.TrimPrefix(a.str("base"), "refs/heads/")
	if base == "" {
		var repo struct {
			DefaultBranch string `json:"defaultBranch"`
		}
		if err := c.get(path("repos", owner, name), nil, &repo); err != nil {
			return nil, err
		}
		base = repo.DefaultBranch
	}
	branch := strings.TrimPrefix(a.str("branch"), "refs/heads/")
	if branch == "" {
		branch = branchFor(a.str("title"))
	}
	message := a.raw("message")
	if strings.TrimSpace(message) == "" {
		message = a.str("title")
	}
	v, err := c.commit(args{"repo": a["repo"], "branch": base, "new_branch": branch, "message": message}, changes)
	if err != nil {
		return nil, err
	}
	out := asMap(v)
	body := a.body("title", "body", "draft")
	body["head"], body["base"] = branch, base
	r, err := c.do(http.MethodPost, path("repos", owner, name, "pulls"), nil, body)
	if err == nil {
		var pull any
		if pull, err = c.result(r); err == nil {
			out["pull"] = c.pull(a, pull, false)
			return out, nil
		}
	}
	// The commit is there: say so, or the agent would write it again.
	out["error"] = "the pull request was not opened: " + c.explain(err.Error())
	out["notice"] = "the commit is on branch " + branch + ": open the pull request with create_pull, do not commit again"
	return out, nil
}

// branchFor makes a branch name out of a title.
func branchFor(title string) string {
	const limit = 50
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			dash = b.Len() > 0
			continue
		}
		if b.Len() >= limit {
			break
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "change"
	}
	return "agent/" + b.String()
}
