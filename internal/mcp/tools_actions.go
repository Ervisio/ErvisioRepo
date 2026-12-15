package mcp

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var runKeys = []string{"id", "runNumber", "attempt", "workflowName", "workflowPath", "title", "status", "conclusion",
	"event", "ref", "sha", "actor", "createdAt", "startedAt", "completedAt", "needsApproval"}

// Actions and release tools.
func actionsTools() []*tool {
	runProps := props(repoProps, map[string]any{"run_id": pStr("Run id (from list_runs)")})
	releaseProps := props(repoProps, map[string]any{"release_id": pStr("Release id (from list_releases)")})
	return []*tool{
		{name: "list_workflows", title: "List workflows", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/workflows", desc: "Workflows of a repository.",
			props: repoProps, required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("repos", owner, name, "actions", "workflows"), nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "list_runs", title: "List workflow runs", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/runs", desc: "Workflow runs of a repository, newest first.",
			props: props(repoProps, pageProps, map[string]any{"workflow": pStr("Workflow file name or path"),
				"branch": pStr("Branch"), "event": pStr("Triggering event (push, pull_request, ...)"),
				"status": pStr("Status (queued, in_progress, completed) or conclusion (success, failure, ...)")}),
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
				q := url.Values{"page": {strconv.FormatInt(pg.page, 10)}, "perPage": {strconv.FormatInt(pg.perPage, 10)}}
				setq(q, a, "workflow", "branch", "event", "status")
				r, err := c.do(http.MethodGet, path("repos", owner, name, "actions", "runs"), q, nil)
				if err != nil {
					return nil, err
				}
				list, err := items(r, "runs")
				if err != nil {
					return nil, err
				}
				return pg.list(pick(list, runKeys...).([]any), int64(len(list)) == pg.perPage), nil
			}},
		{name: "get_run", title: "Get a workflow run", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/runs/{id}", desc: "A workflow run with its jobs.",
			props: runProps, required: []string{"repo", "run_id"},
			run: func(c *call, a args) (any, error) {
				base, err := runPath(a)
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, base, nil, nil)
				if err != nil {
					return nil, err
				}
				run, err := c.result(r, runKeys...)
				if err != nil {
					return nil, err
				}
				r, err = c.do(http.MethodGet, base+"/jobs", nil, nil)
				if err != nil {
					return nil, err
				}
				jobs, err := items(r, "")
				if err != nil {
					return nil, err
				}
				out := asMap(run)
				out["jobs"] = pick(jobs, "id", "name", "status", "conclusion", "runsOn", "runner", "startedAt",
					"completedAt", "logLength")
				return out, nil
			}},
		{name: "get_job_log", title: "Get a job log", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/jobs/{id}/logs",
			desc:  "The last lines of the log of a job (at most 2000).",
			props: props(repoProps, map[string]any{"job_id": pStr("Job id (from get_run)"),
				"lines": pInt("Lines from the end (default and maximum 2000)")}),
			required: []string{"repo", "job_id"}, run: jobLog},
		{name: "dispatch_workflow", title: "Run a workflow", method: http.MethodPost,
			route: "/repos/{owner}/{name}/actions/workflows/{workflow}/dispatches",
			desc:  "Start a workflow that has a workflow_dispatch trigger.",
			props: props(repoProps, map[string]any{"workflow": pStr("Workflow file name (ci.yml) or path"),
				"ref":    pStr("Branch or tag to run on; the default branch when omitted"),
				"inputs": map[string]any{"type": "object", "description": "Workflow inputs"}}),
			required: []string{"repo", "workflow"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				wf, err := a.need("workflow")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("repos", owner, name, "actions", "workflows", wf, "dispatches"), nil,
					a.body("ref", "inputs"))
				if err != nil {
					return nil, err
				}
				if len(r.body) == 0 {
					return map[string]any{"dispatched": wf}, nil
				}
				return c.result(r, runKeys...)
			}},
		{name: "rerun", title: "Re-run a workflow run", method: http.MethodPost,
			route: "/repos/{owner}/{name}/actions/runs/{id}/rerun", desc: "Start a new attempt of a completed run.",
			props: runProps, required: []string{"repo", "run_id"},
			run: func(c *call, a args) (any, error) { return runAction(c, a, "rerun") }},
		{name: "cancel_run", title: "Cancel a workflow run", method: http.MethodPost,
			route: "/repos/{owner}/{name}/actions/runs/{id}/cancel", idempotent: true, desc: "Cancel a queued or running run.",
			props: runProps, required: []string{"repo", "run_id"},
			run: func(c *call, a args) (any, error) { return runAction(c, a, "cancel") }},
		{name: "list_secrets", title: "List secrets", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/secrets", desc: "Names of the Actions secrets of a repository (never their values).",
			props: repoProps, required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("repos", owner, name, "actions", "secrets"), nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r, "name", "environment", "updatedAt")
			}},
		{name: "set_secret", title: "Set a secret", method: http.MethodPut,
			route: "/repos/{owner}/{name}/actions/secrets/{secret}", idempotent: true,
			desc: "Create or replace an Actions secret of a repository.",
			props: props(repoProps, map[string]any{"secret": pStr("Secret name (letters, digits, _)"),
				"value": pStr("Secret value")}),
			required: []string{"repo", "secret", "value"},
			run: func(c *call, a args) (any, error) {
				p, err := secretPath(a)
				if err != nil {
					return nil, err
				}
				if _, err := c.do(http.MethodPut, p, nil, map[string]any{"value": a.raw("value")}); err != nil {
					return nil, err
				}
				return map[string]any{"set": a.str("secret")}, nil
			}},
		{name: "delete_secret", title: "Delete a secret", method: http.MethodDelete,
			route: "/repos/{owner}/{name}/actions/secrets/{secret}", destructive: true, idempotent: true,
			desc: "Delete an Actions secret of a repository.", props: props(repoProps, map[string]any{"secret": pStr("Secret name")}),
			required: []string{"repo", "secret"},
			run: func(c *call, a args) (any, error) {
				p, err := secretPath(a)
				if err != nil {
					return nil, err
				}
				if _, err := c.do(http.MethodDelete, p, nil, nil); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": a.str("secret")}, nil
			}},

		{name: "list_releases", title: "List releases", method: http.MethodGet, route: "/repos/{owner}/{name}/releases",
			desc: "Releases of a repository, newest first.", props: props(repoProps, pageProps), required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				v, err := c.repoPage(a, "releases", nil)
				if err != nil {
					return nil, err
				}
				m := v.(map[string]any)
				list, _ := m["items"].([]any)
				for i, e := range list {
					list[i] = releaseSummary(e, false)
				}
				return m, nil
			}},
		{name: "get_release", title: "Get a release", method: http.MethodGet,
			route: "/repos/{owner}/{name}/releases/{id}", desc: "A release with its notes and assets, by id or by tag.",
			props:    props(releaseProps, map[string]any{"tag": pStr("Tag of the release, instead of release_id")}),
			required: []string{"repo"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				if tag := a.str("tag"); tag != "" && a.str("release_id") == "" {
					r, err := c.do(http.MethodGet, path("repos", owner, name, "releases"), url.Values{"tag": {tag}}, nil)
					if err != nil {
						return nil, err
					}
					list, err := items(r, "")
					if err != nil {
						return nil, err
					}
					if len(list) == 0 {
						return nil, errors.New("404 Not Found: no release with tag " + tag)
					}
					return releaseSummary(list[0], true), nil
				}
				p, err := releasePath(a)
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, p, nil, nil)
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return releaseSummary(v, true), err
			}},
		{name: "create_release", title: "Create a release", method: http.MethodPost,
			route: "/repos/{owner}/{name}/releases",
			desc:  "Create a release; the tag is created from target when it does not exist.",
			props: props(repoProps, map[string]any{"tag": pStr("Tag name"),
				"target": pStr("Branch or commit for a new tag; the default branch when omitted"),
				"name":   pStr("Title"), "body": pStr("Release notes (Markdown)"), "draft": pBool("Save as draft"),
				"prerelease": pBool("Mark as pre-release")}),
			required: []string{"repo", "tag"},
			run: func(c *call, a args) (any, error) {
				owner, name, err := a.repo()
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("repos", owner, name, "releases"), nil,
					a.body("tag", "target", "name", "body", "draft", "prerelease"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return releaseSummary(v, false), err
			}},
		{name: "update_release", title: "Update a release", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/releases/{id}", idempotent: true,
			desc: "Edit a release: title, notes, tag, draft or pre-release state.",
			props: props(releaseProps, map[string]any{"tag": pStr("New tag"), "target": pStr("Target of a new tag"),
				"name": pStr("Title"), "body": pStr("Release notes (Markdown)"), "draft": pBool("Draft state"),
				"prerelease": pBool("Pre-release state")}),
			required: []string{"repo", "release_id"},
			run: func(c *call, a args) (any, error) {
				p, err := releasePath(a)
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPatch, p, nil, a.body("tag", "target", "name", "body", "draft", "prerelease"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return releaseSummary(v, false), err
			}},
		{name: "delete_release", title: "Delete a release", method: http.MethodDelete,
			route: "/repos/{owner}/{name}/releases/{id}", destructive: true, idempotent: true,
			desc: "Delete a release and its assets (the tag stays).", props: releaseProps,
			required: []string{"repo", "release_id"},
			run: func(c *call, a args) (any, error) {
				p, err := releasePath(a)
				if err != nil {
					return nil, err
				}
				if _, err := c.do(http.MethodDelete, p, nil, nil); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": a.str("release_id")}, nil
			}},
	}
}

func runPath(a args) (string, error) {
	owner, name, err := a.repo()
	if err != nil {
		return "", err
	}
	id, err := a.need("run_id")
	if err != nil {
		return "", err
	}
	return path("repos", owner, name, "actions", "runs", id), nil
}

func runAction(c *call, a args, action string) (any, error) {
	p, err := runPath(a)
	if err != nil {
		return nil, err
	}
	r, err := c.do(http.MethodPost, p+"/"+action, nil, nil)
	if err != nil {
		return nil, err
	}
	if len(r.body) == 0 {
		return map[string]any{action: a.str("run_id")}, nil
	}
	return c.result(r, runKeys...)
}

func secretPath(a args) (string, error) {
	owner, name, err := a.repo()
	if err != nil {
		return "", err
	}
	secret, err := a.need("secret")
	if err != nil {
		return "", err
	}
	return path("repos", owner, name, "actions", "secrets", secret), nil
}

func releasePath(a args) (string, error) {
	owner, name, err := a.repo()
	if err != nil {
		return "", err
	}
	id, err := a.need("release_id")
	if err != nil {
		return "", err
	}
	return path("repos", owner, name, "releases", id), nil
}

func releaseSummary(v any, full bool) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := pick(m, "id", "tag", "name", "target", "commit", "draft", "prerelease", "latest", "author",
		"createdAt", "publishedAt").(map[string]any)
	assets, _ := m["assets"].([]any)
	if full {
		out["body"] = m["body"]
		out["assets"] = pick(assets, "id", "name", "size", "contentType", "downloadCount", "sha256")
	} else {
		out["assetCount"] = len(assets)
	}
	return out
}

// jobLog returns the last lines of a job log: the job's logLength tells
// where they start.
func jobLog(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	id, err := a.need("job_id")
	if err != nil {
		return nil, err
	}
	want, err := a.int("lines", maxLogLines)
	if err != nil {
		return nil, err
	}
	want = min(max(want, 1), maxLogLines)
	base := path("repos", owner, name, "actions", "jobs", id)
	var job struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		LogLength  int64  `json:"logLength"`
		LogExpired bool   `json:"logExpired"`
	}
	if err := c.get(base, nil, &job); err != nil {
		return nil, err
	}
	out := map[string]any{"job": job.Name, "status": job.Status, "conclusion": job.Conclusion}
	if job.LogExpired {
		out["notice"] = "the log has expired"
		return out, nil
	}
	from := max(job.LogLength-want, 0)
	var lines []string
	complete := false
	for len(lines) < int(want) {
		var page struct {
			Complete bool `json:"complete"`
			Lines    []struct {
				Content string `json:"content"`
			} `json:"lines"`
			Next int64 `json:"next"`
		}
		q := url.Values{"from": {strconv.FormatInt(from, 10)}, "limit": {"1000"}}
		if err := c.get(base+"/logs", q, &page); err != nil {
			return nil, err
		}
		for _, l := range page.Lines {
			lines = append(lines, l.Content)
		}
		complete = page.Complete
		if len(page.Lines) == 0 || page.Next <= from {
			break
		}
		from = page.Next
	}
	if len(lines) > int(want) {
		lines = lines[len(lines)-int(want):]
	}
	text, cut := clipTail(strings.Join(lines, "\n"), maxOutput)
	out["first_line"] = max(job.LogLength-int64(len(lines)), 0) + 1
	out["log"] = text
	out["complete"] = complete
	if cut || job.LogLength > int64(len(lines)) {
		out["notice"] = "only the end of the log is shown"
	}
	return out, nil
}
