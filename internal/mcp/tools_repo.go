package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var repoListKeys = []string{"fullName", "description", "visibility", "defaultBranch", "permission", "starsCount",
	"updatedAt"}

// Repository, code and branch tools.
func repoTools() []*tool {
	return []*tool{
		{name: "list_repos", title: "List repositories", method: http.MethodGet, route: "/user/repos",
			desc: "Repositories of the user, or of owner (a user or an organization) when given.",
			props: props(pageProps, map[string]any{"owner": pStr("User or organization; the user's own " +
				"repositories (owned, member or collaborator) when omitted")}),
			run: listRepos},
		{name: "search_repos", title: "Search repositories", method: http.MethodGet, route: "/search/repos",
			desc:     "Find repositories by name.",
			props:    props(pageProps, map[string]any{"query": pStr("Text to look for in repository names")}),
			required: []string{"query"},
			run: func(c *call, a args) (any, error) {
				q, err := a.need("query")
				if err != nil {
					return nil, err
				}
				return c.repoList(a, "/search/repos", url.Values{"q": {q}}, "items")
			}},
		{name: "get_repo", title: "Get a repository", method: http.MethodGet, route: "/repos/{owner}/{name}",
			desc:  "Details of a repository: description, visibility, default branch, counts and the user's permission.",
			props: repoProps, required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("repos", owner, name), nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "create_repo", title: "Create a repository", method: http.MethodPost, route: "/user/repos",
			desc: "Create a repository for the user, or in organization owner.",
			props: map[string]any{"owner": pStr("Organization to create it in; the user when omitted"),
				"name": pStr("Repository name"), "description": pStr("Short description"),
				"visibility":     pEnum("Visibility (default private)", "private", "internal", "public"),
				"auto_init":      pBool("Create a first commit with a README"),
				"default_branch": pStr("Name of the default branch"), "gitignore_template": pStr("A .gitignore template"),
				"license_template": pStr("A license template (SPDX id)")},
			required: []string{"name"},
			run: func(c *call, a args) (any, error) {
				p := "/user/repos"
				if owner := a.str("owner"); owner != "" && !strings.EqualFold(owner, c.p.Username) {
					p = path("orgs", owner, "repos")
				}
				body := a.body("name", "description", "visibility", "auto_init=autoInit", "default_branch=defaultBranch",
					"gitignore_template=gitignoreTemplate", "license_template=licenseTemplate")
				r, err := c.do(http.MethodPost, p, nil, body)
				if err != nil {
					return nil, err
				}
				return c.result(r, repoListKeys...)
			}},
		{name: "update_repo", title: "Update a repository", method: http.MethodPatch, route: "/repos/{owner}/{name}",
			idempotent: true, desc: "Rename a repository or change its description.",
			props: props(repoProps, map[string]any{"new_name": pStr("New repository name"),
				"description": pStr("New description")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				return c.patchRepo(a, a.body("new_name=name", "description"))
			}},
		{name: "set_default_branch", title: "Set the default branch", method: http.MethodPatch,
			route: "/repos/{owner}/{name}", idempotent: true, desc: "Make an existing branch the default branch.",
			props: props(repoProps, map[string]any{"branch": pStr("Existing branch")}), required: []string{"repo", "branch"},
			run: func(c *call, a args) (any, error) {
				b, err := a.need("branch")
				if err != nil {
					return nil, err
				}
				return c.patchRepo(a, map[string]any{"defaultBranch": b})
			}},
		{name: "set_repo_visibility", title: "Change repository visibility", method: http.MethodPatch,
			route: "/repos/{owner}/{name}", destructive: true, idempotent: true,
			desc: "Make a repository private, internal or public. Confirm with the user first.",
			props: props(repoProps, map[string]any{"visibility": pEnum("New visibility", "private", "internal",
				"public")}),
			required: []string{"repo", "visibility"},
			run: func(c *call, a args) (any, error) {
				return c.patchRepo(a, a.body("visibility"))
			}},
		{name: "fork_repo", title: "Fork a repository", method: http.MethodPost, route: "/repos/{owner}/{name}/forks",
			desc: "Fork a repository into the user's account or an organization.",
			props: props(repoProps, map[string]any{"owner": pStr("Organization to fork into; the user when omitted"),
				"name": pStr("Name of the fork; the same name when omitted")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("repos", owner, name, "forks"), nil, a.body("owner", "name"))
				if err != nil {
					return nil, err
				}
				return c.result(r, repoListKeys...)
			}},
		{name: "import_repo", title: "Import a repository", method: http.MethodPost, route: "/imports",
			desc: "Import a public repository from another Git host (GitHub, GitLab, Gitea, any Git URL). " +
				"The import runs in the background.",
			props: map[string]any{"url": pStr("Clone URL or web URL of the source repository"),
				"owner": pStr("User or organization receiving it; the user when omitted"),
				"name":  pStr("Repository name; the source name when omitted"), "description": pStr("Description"),
				"visibility": pEnum("Visibility", "private", "internal", "public"),
				"mode":       pEnum("new (default): a standalone copy; fork: keep the link; upstream: follow the source", "new", "fork", "upstream"),
				"lfs":        pBool("Also import Git LFS objects")},
			required: []string{"url"},
			run: func(c *call, a args) (any, error) {
				r, err := c.do(http.MethodPost, "/imports", nil,
					a.body("url", "owner", "name", "description", "visibility", "mode", "lfs"))
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "transfer_repo", title: "Transfer a repository", method: http.MethodPost,
			route: "/repos/{owner}/{name}/transfer", destructive: true,
			desc: "Move a repository to another user or organization. Confirm with the user first.",
			props: props(repoProps, map[string]any{"new_owner": pStr("User or organization receiving it"),
				"new_name": pStr("New name; unchanged when omitted")}),
			required: []string{"repo", "new_owner"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("repos", owner, name, "transfer"), nil,
					a.body("new_owner=newOwner", "new_name=newName"))
				if err != nil {
					return nil, err
				}
				return c.result(r, repoListKeys...)
			}},
		{name: "delete_repo", title: "Delete a repository", method: http.MethodDelete, route: "/repos/{owner}/{name}",
			destructive: true, idempotent: true,
			desc:  "Delete a repository with its issues, pull requests and releases. Confirm with the user first.",
			props: repoProps, required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				if _, err := c.do(http.MethodDelete, path("repos", owner, name), nil, nil); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": owner + "/" + name}, nil
			}},

		{name: "list_tree", title: "List files", method: http.MethodGet, route: "/repos/{owner}/{name}/tree",
			desc: "Files and directories of a directory of the repository.",
			props: props(repoProps, map[string]any{"ref": propRef,
				"path": pStr("Directory, relative to the root; the root when omitted")}),
			required: []string{"repo"}, run: listTree},
		{name: "read_file", title: "Read a file", method: http.MethodGet, route: "/repos/{owner}/{name}/blob",
			desc: "Content of a file (cut at 256 KiB; use start_line/end_line for parts of large files). " +
				"Returns its sha, needed to update it with write_files.",
			props: props(repoProps, map[string]any{"ref": propRef, "path": pStr("File path, relative to the root"),
				"start_line": pInt("First line to return (from 1)"), "end_line": pInt("Last line to return")}),
			required: []string{"repo", "path"}, run: readFile},
		{name: "search_code", title: "Search code", method: http.MethodGet, route: "/repos/{owner}/{name}/search/code",
			desc: "Search the files of a repository for a text or a regular expression.",
			props: props(repoProps, map[string]any{"query": pStr("Text to find"), "ref": propRef,
				"path": pStr("Only under this directory"), "regexp": pBool("query is a regular expression"),
				"ignore_case": pBool("Case-insensitive"), "limit": pInt("Maximum matches (default 100)")}),
			required: []string{"repo", "query"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				q := url.Values{"q": {a.str("query")}}
				if q.Get("q") == "" {
					return nil, errors.New("argument query is required")
				}
				setq(q, a, "ref", "path", "regexp", "ignore_case=ignoreCase", "limit")
				r, err := c.do(http.MethodGet, path("repos", owner, name, "search", "code"), q, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "list_commits", title: "List commits", method: http.MethodGet, route: "/repos/{owner}/{name}/commits",
			desc: "History of a branch, newest first, optionally only the commits touching path.",
			props: props(repoProps, pageProps, map[string]any{"ref": propRef,
				"path": pStr("Only commits that touch this path")}),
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
				setq(q, a, "ref", "path")
				var page struct {
					Commits []json.RawMessage `json:"commits"`
					HasMore bool              `json:"hasMore"`
				}
				r, err := c.do(http.MethodGet, path("repos", owner, name, "commits"), q, nil)
				if err != nil {
					return nil, err
				}
				if err := r.decode(&page); err != nil {
					return nil, err
				}
				list, err := items(r, "commits")
				if err != nil {
					return nil, err
				}
				return pg.list(commitSummaries(list), page.HasMore), nil
			}},
		{name: "get_commit", title: "Get a commit", method: http.MethodGet, route: "/repos/{owner}/{name}/commits/{sha}",
			desc:     "A commit with its message and diff.",
			props:    props(repoProps, map[string]any{"sha": pStr("Commit SHA, branch or tag")}),
			required: []string{"repo", "sha"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				sha, err := a.need("sha")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("repos", owner, name, "commits", sha), nil, nil)
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				if err != nil {
					return nil, err
				}
				m, _ := v.(map[string]any)
				return map[string]any{"commit": commitSummary(m["commit"], true), "diff": diffText(m["diff"])}, nil
			}},
		{name: "compare", title: "Compare refs", method: http.MethodGet, route: "/repos/{owner}/{name}/compare",
			desc:     "Commits and diff between base and head (branches, tags or SHAs).",
			props:    props(repoProps, map[string]any{"base": pStr("Base ref"), "head": pStr("Head ref")}),
			required: []string{"repo", "base", "head"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				q := url.Values{"base": {a.str("base")}, "head": {a.str("head")}}
				r, err := c.do(http.MethodGet, path("repos", owner, name, "compare"), q, nil)
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				if err != nil {
					return nil, err
				}
				m, _ := v.(map[string]any)
				commits, _ := m["commits"].([]any)
				return map[string]any{"ahead": m["ahead"], "behind": m["behind"], "mergeBase": m["mergeBase"],
					"commits": commitSummaries(commits), "commitsTruncated": m["commitsTruncated"],
					"diff": diffText(m["diff"])}, nil
			}},
		{name: "write_files", title: "Write files", method: http.MethodPost, route: "/repos/{owner}/{name}/commits",
			desc: "Create or replace one or more files in a single commit. Pass the sha from read_file to refuse " +
				"the change if the file changed meanwhile. Use new_branch to commit on a new branch.",
			props: props(repoProps, map[string]any{
				"branch":     pStr("Branch to commit on (or to start new_branch from); the default branch when omitted"),
				"new_branch": pStr("Create this branch for the commit"), "message": pStr("Commit message"),
				"files": map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "description": "Files to write",
					"items": map[string]any{"type": "object", "required": []string{"path", "content"},
						"additionalProperties": false, "properties": map[string]any{
							"path":     pStr("File path, relative to the root"),
							"content":  pStr("New content of the file"),
							"encoding": pEnum("Encoding of content (default utf-8)", "utf-8", "base64"),
							"sha":      pStr("Blob sha the change is based on (from read_file); omit for new files")}}}}),
			required: []string{"repo", "message", "files"},
			run: func(c *call, a args) (any, error) {
				files, _ := a["files"].([]any)
				var changes []map[string]any
				for i, f := range files {
					m, _ := f.(map[string]any)
					fa := args(m)
					if fa.str("path") == "" {
						return nil, fmt.Errorf("files[%d].path is required", i)
					}
					ch := map[string]any{"op": "write", "path": fa.str("path"), "content": fa.raw("content")}
					if e := fa.str("encoding"); e != "" {
						ch["encoding"] = e
					}
					if sha := fa.str("sha"); sha != "" {
						ch["sha"] = sha
					}
					changes = append(changes, ch)
				}
				return c.commit(a, changes)
			}},
		{name: "delete_files", title: "Delete files", method: http.MethodPost, route: "/repos/{owner}/{name}/commits",
			destructive: true,
			desc:        "Delete one or more files in a single commit. Confirm with the user first.",
			props: props(repoProps, map[string]any{"branch": pStr("Branch; the default branch when omitted"),
				"new_branch": pStr("Create this branch for the commit"), "message": pStr("Commit message"),
				"paths": map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "description": "Files to delete",
					"items": map[string]any{"type": "string"}}}),
			required: []string{"repo", "message", "paths"},
			run: func(c *call, a args) (any, error) {
				paths, _ := a["paths"].([]any)
				var changes []map[string]any
				for _, p := range paths {
					if ps, _ := p.(string); ps != "" {
						changes = append(changes, map[string]any{"op": "delete", "path": ps})
					}
				}
				return c.commit(a, changes)
			}},

		{name: "list_branches", title: "List branches", method: http.MethodGet, route: "/repos/{owner}/{name}/branches",
			desc: "Branches of a repository.", props: props(repoProps, pageProps), required: []string{"repo"},
			run: func(c *call, a args) (any, error) { return c.refPage(a, "branches") }},
		{name: "list_tags", title: "List tags", method: http.MethodGet, route: "/repos/{owner}/{name}/tags",
			desc: "Tags of a repository, newest first.", props: props(repoProps, pageProps), required: []string{"repo"},
			run: func(c *call, a args) (any, error) { return c.refPage(a, "tags") }},
		{name: "get_branch_protection", title: "Get branch protection", method: http.MethodGet,
			route: "/repos/{owner}/{name}/branch-protections", desc: "The branch protection rules of a repository.",
			props: repoProps, required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("repos", owner, name, "branch-protections"), nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "set_branch_protection", title: "Set branch protection", method: http.MethodPut,
			route: "/repos/{owner}/{name}/branch-protections/{id}", idempotent: true,
			desc: "Create the protection rule of a branch pattern, or replace the existing rule with that pattern.",
			props: props(repoProps, map[string]any{"pattern": pStr("Branch name or glob, e.g. main or release/*"),
				"requiredApprovals":       pInt("Approving reviews needed to merge"),
				"requiredStatusChecks":    pStrs("Status checks that must pass"),
				"strictStatusChecks":      pBool("Branches must be up to date before merging"),
				"requireLinearHistory":    pBool("Forbid merge commits"),
				"requireSignedCommits":    pBool("Require signed commits"),
				"requireCodeOwnerReviews": pBool("Require code owner reviews"),
				"dismissStaleReviews":     pBool("Dismiss approvals when new commits are pushed"),
				"allowForcePushes":        pBool("Allow force pushes"), "allowDeletions": pBool("Allow deleting the branch"),
				"restrictPushes": pBool("Only pushUsers and pushTeams may push"),
				"pushUsers":      pStrs("Users allowed to push"), "pushTeams": pStrs("Teams allowed to push"),
				"adminsBypass": pBool("Administrators may bypass the rule")}),
			required: []string{"repo", "pattern"}, run: setBranchProtection},
	}
}

// setq copies arguments into a query: "arg" or "arg=param".
func setq(q url.Values, a args, keys ...string) {
	for _, k := range keys {
		param := k
		if name, p, ok := strings.Cut(k, "="); ok {
			k, param = name, p
		}
		if v := a.str(k); v != "" {
			q.Set(param, v)
		}
	}
}

func listRepos(c *call, a args) (any, error) {
	owner := a.str("owner")
	if owner == "" {
		return c.repoList(a, "/user/repos", nil, "")
	}
	out, err := c.repoList(a, path("users", owner, "repos"), nil, "")
	if err != nil && strings.HasPrefix(err.Error(), "404") {
		return c.repoList(a, path("orgs", owner, "repos"), nil, "")
	}
	return out, err
}

// repoList serves a paginated list of repositories, filtered by coverage.
func (c *call) repoList(a args, p string, q url.Values, key string) (any, error) {
	pg, err := a.paging()
	if err != nil {
		return nil, err
	}
	r, err := c.do(http.MethodGet, p, pg.offsetQuery(q), nil)
	if err != nil {
		return nil, err
	}
	list, err := items(r, key)
	if err != nil {
		return nil, err
	}
	more := int64(len(list)) == pg.perPage
	list = c.coverFilter(list, repoOfFullName)
	return pg.list(pick(list, repoListKeys...).([]any), more), nil
}

func (c *call) patchRepo(a args, body map[string]any) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, errors.New("nothing to change")
	}
	r, err := c.do(http.MethodPatch, path("repos", owner, name), nil, body)
	if err != nil {
		return nil, err
	}
	return c.result(r, repoListKeys...)
}

func listTree(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	setq(q, a, "ref", "path")
	r, err := c.do(http.MethodGet, path("repos", owner, name, "tree"), q, nil)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	entries, _ := m["entries"].([]any)
	return map[string]any{"path": m["path"], "ref": refName(m["ref"]), "truncated": m["truncated"],
		"entries": pick(entries, "name", "path", "type", "size")}, nil
}

func refName(v any) any {
	if m, ok := v.(map[string]any); ok {
		return pick(m, "name", "commit")
	}
	return v
}

func readFile(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	p, err := a.need("path")
	if err != nil {
		return nil, err
	}
	q := url.Values{"path": {p}}
	setq(q, a, "ref")
	var f struct {
		Path      string          `json:"path"`
		Oid       string          `json:"oid"`
		Size      int64           `json:"size"`
		Binary    bool            `json:"binary"`
		Truncated bool            `json:"truncated"`
		Content   *string         `json:"content"`
		Lfs       json.RawMessage `json:"lfs"`
		Ref       struct {
			Name   string `json:"name"`
			Commit string `json:"commit"`
		} `json:"ref"`
	}
	if err := c.get(path("repos", owner, name, "blob"), q, &f); err != nil {
		return nil, err
	}
	out := map[string]any{"path": f.Path, "sha": f.Oid, "size": f.Size, "ref": f.Ref.Name, "commit": f.Ref.Commit}
	if f.Binary || f.Content == nil {
		out["binary"] = true
		if len(f.Lfs) > 0 && string(f.Lfs) != "null" {
			out["lfs"] = true
		}
		out["notice"] = "binary file: content not shown"
		return out, nil
	}
	text := *f.Content
	from, err := a.int("start_line", 0)
	if err != nil {
		return nil, err
	}
	to, err := a.int("end_line", 0)
	if err != nil {
		return nil, err
	}
	if from > 0 || to > 0 {
		lines := strings.SplitAfter(text, "\n")
		from = max(from, 1)
		if to <= 0 || to > int64(len(lines)) {
			to = int64(len(lines))
		}
		if from > to {
			text = ""
		} else {
			text = strings.Join(lines[from-1:to], "")
		}
		out["lines"] = strconv.FormatInt(from, 10) + "-" + strconv.FormatInt(to, 10)
	}
	text, cut := clip(text, maxFileBytes)
	out["content"] = text
	if cut || f.Truncated {
		out["notice"] = "content truncated at 256 KiB; read the rest with start_line/end_line"
	}
	return out, nil
}

// commitSummary keeps the useful fields of a GitCommit.
func commitSummary(v any, full bool) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{"sha": m["sha"], "summary": m["summary"]}
	if full {
		out["message"] = m["message"]
		out["parents"] = m["parents"]
	}
	if au, ok := m["author"].(map[string]any); ok {
		out["author"] = au["name"]
		out["date"] = au["date"]
		if u, ok := au["user"].(map[string]any); ok && u["username"] != nil {
			out["author_login"] = u["username"]
		}
	}
	return out
}

func commitSummaries(list []any) []any {
	out := make([]any, len(list))
	for i, e := range list {
		out[i] = commitSummary(e, false)
	}
	return out
}

// diffText renders a Diff as a unified diff, cut at maxOutput.
func diffText(v any) any {
	d, ok := v.(map[string]any)
	if !ok {
		return v
	}
	var b strings.Builder
	files, _ := d["files"].([]any)
	for _, f := range files {
		fm, _ := f.(map[string]any)
		if fm == nil {
			continue
		}
		fmt.Fprintf(&b, "--- a/%s\n+++ b/%s (%s", s(fm, "oldPath"), s(fm, "newPath"), s(fm, "status"))
		if bin, _ := fm["binary"].(bool); bin {
			b.WriteString(", binary")
		}
		b.WriteString(")\n")
		hunks, _ := fm["hunks"].([]any)
		for _, h := range hunks {
			hm, _ := h.(map[string]any)
			b.WriteString(s(hm, "header"))
			b.WriteByte('\n')
			lines, _ := hm["lines"].([]any)
			for _, l := range lines {
				lm, _ := l.(map[string]any)
				prefix := " "
				switch s(lm, "type") {
				case "add":
					prefix = "+"
				case "delete":
					prefix = "-"
				case "no-newline":
					prefix = "\\"
				}
				b.WriteString(prefix)
				b.WriteString(strings.TrimRight(s(lm, "text"), "\n"))
				b.WriteByte('\n')
			}
		}
		if t, _ := fm["truncated"].(bool); t {
			b.WriteString("(file diff truncated)\n")
		}
		if b.Len() > maxOutput {
			break
		}
	}
	text, cut := clip(b.String(), maxOutput)
	out := map[string]any{"additions": d["additions"], "deletions": d["deletions"], "files": len(files), "patch": text}
	if t, _ := d["truncated"].(bool); t || cut {
		out["notice"] = "diff truncated"
	}
	return out
}

// commit posts a multi-file change set for write_files and delete_files.
func (c *call) commit(a args, changes []map[string]any) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, errors.New("no files given")
	}
	body := a.body("branch", "new_branch=newBranch", "message")
	body["changes"] = changes
	r, err := c.do(http.MethodPost, path("repos", owner, name, "commits"), nil, body)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	return map[string]any{"branch": m["branch"], "commit": commitSummary(m["commit"], false)}, nil
}

// refPage lists branches or tags.
func (c *call) refPage(a args, kind string) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	pg, err := a.paging()
	if err != nil {
		return nil, err
	}
	r, err := c.do(http.MethodGet, path("repos", owner, name, kind), pg.offsetQuery(nil), nil)
	if err != nil {
		return nil, err
	}
	var page struct {
		HasMore bool `json:"hasMore"`
	}
	if err := r.decode(&page); err != nil {
		return nil, err
	}
	list, err := items(r, "items")
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			if cm, ok := m["commit"].(map[string]any); ok {
				m["commit"] = pick(cm, "sha", "summary")
			}
			delete(m, "tagger")
		}
	}
	return pg.list(list, page.HasMore), nil
}

var protectionFields = []string{"pattern", "requiredApprovals", "requiredStatusChecks", "strictStatusChecks",
	"requireLinearHistory", "requireSignedCommits", "requireCodeOwnerReviews", "dismissStaleReviews",
	"allowForcePushes", "allowDeletions", "restrictPushes", "pushUsers", "pushTeams", "adminsBypass"}

func setBranchProtection(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	pattern, err := a.need("pattern")
	if err != nil {
		return nil, err
	}
	base := path("repos", owner, name, "branch-protections")
	var rules []struct {
		ID      string `json:"id"`
		Pattern string `json:"pattern"`
	}
	if err := c.get(base, nil, &rules); err != nil {
		return nil, err
	}
	body := a.body(protectionFields...)
	method, p := http.MethodPost, base
	for _, rule := range rules {
		if rule.Pattern == pattern {
			method, p = http.MethodPut, base+path(rule.ID)
		}
	}
	r, err := c.do(method, p, nil, body)
	if err != nil {
		return nil, err
	}
	return c.result(r)
}
