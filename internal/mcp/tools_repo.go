package mcp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

var repoListKeys = []string{"fullName", "description", "visibility", "defaultBranch", "permission", "starsCount",
	"updatedAt"}

// Repository tools, and those that change files and branches.
func repoTools() []*tool {
	return []*tool{
		{name: "list_repos", title: "List repositories", method: http.MethodGet, route: "/user/repos",
			desc:  "Repositories of the user, or of owner (a user or an organization) when given.",
			props: props(pageProps, map[string]any{"owner": pStr("User or organization; all of the user's if omitted")}),
			run:   listRepos},
		{name: "search_repos", title: "Search repositories", method: http.MethodGet, route: "/search/repos",
			desc:     "Find repositories by name.",
			props:    props(pageProps, map[string]any{"query": pStr("")}),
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
				v, err := c.result(r)
				return withURL(v, c.link(owner, name)), err
			}},
		{name: "create_repo", title: "Create a repository", method: http.MethodPost, route: "/user/repos",
			desc: "Create a repository for the user, or in organization owner.",
			props: map[string]any{"owner": pStr("Organization; the user if omitted"),
				"name": pStr(""), "description": pStr(""),
				"visibility":     pEnum("Default private", "private", "internal", "public"),
				"auto_init":      pBool("First commit with a README"),
				"default_branch": pStr(""), "gitignore_template": pStr("e.g. Go, Node"),
				"license_template": pStr("SPDX id")},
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
				return c.repoResult(r)
			}},
		{name: "update_repo", title: "Update a repository", method: http.MethodPatch, route: "/repos/{owner}/{name}",
			idempotent: true, desc: "Rename a repository or change its description.",
			props: props(repoProps, map[string]any{"new_name": pStr(""),
				"description": pStr("")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				return c.patchRepo(a, a.body("new_name=name", "description"))
			}},
		{name: "set_default_branch", title: "Set the default branch", method: http.MethodPatch,
			route: "/repos/{owner}/{name}", idempotent: true, desc: "Make an existing branch the default branch.",
			props: props(repoProps, map[string]any{"branch": pStr("")}), required: []string{"repo", "branch"},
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
			props: props(repoProps, map[string]any{"visibility": pEnum("", "private", "internal",
				"public")}),
			required: []string{"repo", "visibility"},
			run: func(c *call, a args) (any, error) {
				return c.patchRepo(a, a.body("visibility"))
			}},
		{name: "fork_repo", title: "Fork a repository", method: http.MethodPost, route: "/repos/{owner}/{name}/forks",
			desc: "Fork a repository into the user's account or an organization.",
			props: props(repoProps, map[string]any{"owner": pStr("Organization; the user if omitted"),
				"name": pStr("Same name if omitted")}),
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
				return c.repoResult(r)
			}},
		{name: "import_repo", title: "Import a repository", method: http.MethodPost, route: "/imports",
			desc: "Import a public repository from another Git host, in the background.",
			props: map[string]any{"url": pStr("Clone or web URL"),
				"owner": pStr("User or organization; the user if omitted"),
				"name":  pStr("Source name if omitted"), "description": pStr(""),
				"visibility": pEnum("", "private", "internal", "public"),
				"mode":       pEnum("new (default): a copy; fork: linked; upstream: follows the source", "new", "fork", "upstream"),
				"lfs":        pBool("")},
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
			props: props(repoProps, map[string]any{"new_owner": pStr("User or organization"),
				"new_name": pStr("If it changes")}),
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
				return c.repoResult(r)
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

		{name: "edit_files", title: "Edit files", method: http.MethodPost, route: "/repos/{owner}/{name}/commits",
			desc: "Change parts of files, or move them, in a single commit: nothing is written if one edit does not match. " +
				"Returns the new sha of each file.",
			props: props(repoProps, commitProps, map[string]any{
				"files": map[string]any{"type": "array", "description": "Up to 100 files",
					"items": map[string]any{"type": "object", "required": []string{"path"},
						"properties": map[string]any{
							"path":    pStr("Current path"),
							"move_to": pStr("New path of the file or directory"),
							"sha":     pStr("Blob sha read; refuses if the file changed since"),
							"edits": map[string]any{"type": "array", "description": "Applied in order",
								"items": map[string]any{"type": "object", "required": []string{"old_text", "new_text"},
									"properties": map[string]any{
										"old_text":    pStr("Exact text, unique in the file"),
										"new_text":    pStr(""),
										"replace_all": pBool("Every occurrence")}}}}}}}),
			required: []string{"repo", "message", "files"}, run: editFiles},
		{name: "write_files", title: "Write files", method: http.MethodPost, route: "/repos/{owner}/{name}/commits",
			desc: "Create or replace whole files in a single commit. Prefer edit_files to change existing ones. " +
				"Returns the new sha of each file.",
			props: props(repoProps, commitProps, map[string]any{
				"files": map[string]any{"type": "array", "description": "Up to 100 files",
					"items": map[string]any{"type": "object", "required": []string{"path", "content"},
						"properties": map[string]any{
							"path":     pStr(""),
							"content":  pStr("Whole content"),
							"encoding": pEnum("Of content (default utf-8)", "utf-8", "base64"),
							"sha":      pStr("Blob sha read; refuses if the file changed since")}}}}),
			required: []string{"repo", "message", "files"}, run: writeFiles},
		{name: "delete_files", title: "Delete files", method: http.MethodPost, route: "/repos/{owner}/{name}/commits",
			destructive: true,
			desc:        "Delete one or more files in a single commit. Confirm with the user first.",
			props:       props(repoProps, commitProps, map[string]any{"paths": pStrs("Up to 100 files")}),
			required:    []string{"repo", "message", "paths"},
			run: func(c *call, a args) (any, error) {
				paths, _ := a["paths"].([]any)
				var changes []map[string]any
				for _, p := range paths {
					if ps, _ := p.(string); ps != "" {
						changes = append(changes, map[string]any{"op": "delete", "path": strings.TrimPrefix(ps, "/")})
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
		{name: "create_ref", title: "Create a branch or tag", method: http.MethodPost, route: "/repos/{owner}/{name}/branches",
			desc: "Create a branch or a tag at a branch, tag or commit.",
			props: props(repoProps, map[string]any{"type": pEnum("", "branch", "tag"), "name": pStr(""),
				"from":    pStr("Branch, tag or SHA; default branch if omitted"),
				"message": pStr("Tags: makes an annotated tag")}),
			required: []string{"repo", "type", "name"}, run: createRef},
		{name: "delete_ref", title: "Delete a branch or tag", method: http.MethodDelete,
			route: "/repos/{owner}/{name}/branches/{branch}", destructive: true, idempotent: true,
			desc:     "Delete a branch or a tag. Confirm with the user first.",
			props:    props(repoProps, map[string]any{"type": pEnum("", "branch", "tag"), "name": pStr("")}),
			required: []string{"repo", "type", "name"}, run: deleteRef},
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
			route: "/repos/{owner}/{name}/branch-protections/{id}", idempotent: true, mayDestroy: true,
			desc: "Protect a branch pattern, or change its rule: settings left out keep their value. Weakening a rule needs " +
				"destructive actions.",
			props: props(repoProps, map[string]any{"pattern": pStr("e.g. main, release/*"),
				"requiredApprovals":       pInt("Reviews needed to merge"),
				"requiredStatusChecks":    pStrs(""),
				"strictStatusChecks":      pBool("Up to date with the base"),
				"requireLinearHistory":    pBool("Forbid merge commits"),
				"requireSignedCommits":    pBool(""),
				"requireCodeOwnerReviews": pBool(""),
				"dismissStaleReviews":     pBool("On new commits"),
				"allowForcePushes":        pBool(""), "allowDeletions": pBool(""),
				"restrictPushes": pBool("Only pushUsers and pushTeams may push"),
				"pushUsers":      pStrs(""), "pushTeams": pStrs(""),
				"adminsBypass": pBool("")}),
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
	return c.repoResult(r)
}

// commitProps are the arguments of every tool that commits.
var commitProps = map[string]any{
	"branch":     pStr("Commit here, or start new_branch here; default branch if omitted"),
	"new_branch": pStr("Commit on this new branch"), "message": pStr(""),
}

// repoResult is a repository with its web page.
func (c *call) repoResult(r *response) (any, error) {
	v, err := c.result(r, repoListKeys...)
	owner, name, _ := repoOfFullName(asMap(v))
	if err != nil || owner == "" {
		return v, err
	}
	return withURL(v, c.link(owner, name)), nil
}

func writeFiles(c *call, a args) (any, error) {
	changes, err := eachFile(a, writeChange)
	if err != nil {
		return nil, err
	}
	return c.commit(a, changes)
}

func editFiles(c *call, a args) (any, error) {
	changes, err := eachFile(a, editChange)
	if err != nil {
		return nil, err
	}
	return c.commit(a, changes)
}

// eachFile turns the files argument into changes for the commit endpoint.
func eachFile(a args, change func(f args, p string) (map[string]any, error)) ([]map[string]any, error) {
	files, _ := a["files"].([]any)
	out := make([]map[string]any, 0, len(files))
	for i, f := range files {
		fa := args(asMap(f))
		p := strings.TrimPrefix(fa.str("path"), "/")
		if p == "" {
			return nil, fmt.Errorf("files[%d].path is required", i)
		}
		ch, err := change(fa, p)
		if err != nil {
			return nil, fmt.Errorf("files[%d] %w", i, err)
		}
		if sha := fa.str("sha"); sha != "" {
			ch["sha"] = sha
		}
		out = append(out, ch)
	}
	return out, nil
}

// writeChange creates or replaces a whole file.
func writeChange(f args, p string) (map[string]any, error) {
	ch := map[string]any{"op": "write", "path": p, "content": f.raw("content")}
	if e := f.str("encoding"); e != "" {
		ch["encoding"] = e
	}
	return ch, nil
}

// editChange replaces pieces of a file, or moves it.
func editChange(f args, p string) (map[string]any, error) {
	ch := map[string]any{"op": "edit", "path": p}
	if to := strings.TrimPrefix(f.str("move_to"), "/"); to != "" {
		ch = map[string]any{"op": "move", "path": to, "from": p}
	}
	list, _ := f["edits"].([]any)
	if len(list) == 0 && ch["op"] == "edit" {
		return nil, errors.New("needs edits or move_to")
	}
	var edits []map[string]any
	for _, e := range list {
		ea := args(asMap(e))
		edits = append(edits, map[string]any{"oldText": ea.raw("old_text"), "newText": ea.raw("new_text"),
			"replaceAll": ea.str("replace_all") == "true"})
	}
	if edits != nil {
		ch["edits"] = edits
	}
	return ch, nil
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
	m := asMap(v)
	cm := asMap(commitSummary(m["commit"]))
	out := map[string]any{"branch": m["branch"], "commit": cm}
	if files, _ := m["files"].([]any); len(files) > 0 {
		list := make([]any, len(files))
		for i, f := range files {
			fm := asMap(f)
			list[i] = map[string]any{"path": fm["path"], "sha": fm["oid"]}
		}
		out["files"] = list
	}
	return withURL(out, c.link(owner, name, "commit", s(cm, "sha"))), nil
}

// refKind is the collection of the type argument.
func refKind(a args) (string, error) {
	switch a.str("type") {
	case "branch":
		return "branches", nil
	case "tag":
		return "tags", nil
	}
	return "", errors.New("argument type must be branch or tag")
}

func createRef(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	kind, err := refKind(a)
	if err != nil {
		return nil, err
	}
	body := a.body("name", "from")
	if kind == "tags" {
		body = a.body("name", "from=target", "message")
	} else if a.str("message") != "" {
		return nil, errors.New("only a tag has a message")
	}
	r, err := c.do(http.MethodPost, path("repos", owner, name, kind), nil, body)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	if err != nil {
		return nil, err
	}
	m := asMap(v)
	return map[string]any{"type": a.str("type"), "name": m["name"], "commit": pick(m["commit"], "sha", "summary")}, nil
}

func deleteRef(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	kind, err := refKind(a)
	if err != nil {
		return nil, err
	}
	if _, err := c.do(http.MethodDelete, path("repos", owner, name, kind, a.str("name")), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": a.str("name"), "type": a.str("type")}, nil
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
	var rules []map[string]any
	if err := c.get(base, nil, &rules); err != nil {
		return nil, err
	}
	body := map[string]any{}
	method, p := http.MethodPost, base
	for _, rule := range rules {
		if rule["pattern"] != pattern {
			continue
		}
		// The API replaces the whole rule: start from the current one.
		method, p = http.MethodPut, base+path(s(rule, "id"))
		for _, k := range append([]string{"requiredCheckApps"}, protectionFields...) {
			if v, ok := rule[k]; ok && v != nil {
				body[k] = v
			}
		}
	}
	for k, v := range a.body(protectionFields...) {
		body[k] = v
	}
	keepCheckApps(body)
	r, err := c.do(method, p, nil, body)
	if err != nil {
		return nil, err
	}
	return c.result(r)
}

// keepCheckApps drops the pinned apps of the checks that are not required
// any more, which the API refuses.
func keepCheckApps(body map[string]any) {
	apps, ok := body["requiredCheckApps"].(map[string]any)
	if !ok {
		return
	}
	checks, _ := body["requiredStatusChecks"].([]any)
	for k := range apps {
		if !slices.Contains(checks, any(k)) {
			delete(apps, k)
		}
	}
	if len(apps) == 0 {
		delete(body, "requiredCheckApps")
	}
}
