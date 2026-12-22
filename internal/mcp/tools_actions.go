package mcp

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
)

var runKeys = []string{"id", "runNumber", "attempt", "workflowName", "workflowPath", "title", "status", "conclusion",
	"event", "ref", "sha", "actor", "createdAt", "startedAt", "completedAt", "needsApproval", "wait", "error", "errorLine"}

// Actions and release tools.
func actionsTools() []*tool {
	runProps := props(repoProps, map[string]any{"run_id": pStr("From list_runs")})
	releaseProps := props(repoProps, map[string]any{"release_id": pStr("From list_releases")})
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
			props: props(repoProps, pageProps, map[string]any{"workflow": pStr(""),
				"branch": pStr(""), "event": pStr("push, pull_request, ..."),
				"status": pStr("queued, in_progress, completed, success, failure, ...")}),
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
			route: "/repos/{owner}/{name}/actions/runs/{id}",
			desc:  "A workflow run with its jobs, why they wait and, for the failed ones, the failed steps and their last error lines.",
			props: runProps, required: []string{"repo", "run_id"}, run: getRun},
		{name: "wait_run", title: "Wait for a workflow run", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/runs/{id}/wait",
			desc: "Wait until a run ends or one of its jobs fails, then return it like get_run. Call it again while done " +
				"is false, instead of polling get_run.",
			props: props(runProps, map[string]any{"timeout": pInt("Seconds to wait, up to 55 (default 50)"),
				"seen_failures": pStrs("seen_failures of the previous answer, to go on after a failure")}),
			required: []string{"repo", "run_id"}, run: waitRun},
		{name: "get_job_log", title: "Get a job log", method: http.MethodGet,
			route: "/repos/{owner}/{name}/actions/jobs/{id}/logs",
			desc: "Steps and log of a job: its end by default, a step, a range of lines or the lines that match grep. " +
				"With run_id, the failed steps of every failed job.",
			props: props(repoProps, map[string]any{"job_id": pStr("From get_run"),
				"run_id": pStr("Instead of job_id: the failed jobs of this run"), "step": pStr("Only this step (number or name)"),
				"failed_only": pBool("Only the failed step"), "grep": pStr("Regular expression, case-insensitive"),
				"context":   pInt("Lines around each grep match"),
				"from_line": pInt("First line, from 1"), "to_line": pInt("Last line"),
				"lines": pInt("Lines to return (default and maximum 2000)")}),
			required: []string{"repo"}, run: jobLog},
		{name: "dispatch_workflow", title: "Run a workflow", method: http.MethodPost,
			route: "/repos/{owner}/{name}/actions/workflows/{workflow}/dispatches",
			desc:  "Start a workflow that has a workflow_dispatch trigger.",
			props: props(repoProps, map[string]any{"workflow": pStr("File name (ci.yml) or path"),
				"ref":    pStr("Branch or tag; default branch if omitted"),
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
				return c.runResult(r)
			}},
		{name: "rerun", title: "Re-run a workflow run", method: http.MethodPost,
			route: "/repos/{owner}/{name}/actions/runs/{id}/rerun",
			desc: "Start a new attempt of a completed run: all its jobs, only the failed ones, or one job, each with the jobs " +
				"that need it.",
			props: props(runProps, map[string]any{"failed_only": pBool("Only the jobs that did not succeed"),
				"job_id": pStr("Only this job (from get_run)")}),
			required: []string{"repo", "run_id"}, run: rerun},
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
			props: props(repoProps, map[string]any{"secret": pStr("Letters, digits, _"),
				"value": pStr("")}),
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
			desc: "Delete an Actions secret of a repository.", props: props(repoProps, map[string]any{"secret": pStr("")}),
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
			props:    props(releaseProps, map[string]any{"tag": pStr("Instead of release_id")}),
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
					return c.release(a, list[0], true), nil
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
				return c.release(a, v, true), err
			}},
		{name: "create_release", title: "Create a release", method: http.MethodPost,
			route: "/repos/{owner}/{name}/releases",
			desc:  "Create a release; the tag is created from target when it does not exist.",
			props: props(repoProps, map[string]any{"tag": pStr(""),
				"target": pStr("For a new tag; default branch if omitted"),
				"name":   pStr(""), "body": pStr(""), "draft": pBool(""),
				"prerelease": pBool("")}),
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
				return c.release(a, v, false), err
			}},
		{name: "update_release", title: "Update a release", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/releases/{id}", idempotent: true,
			desc: "Edit a release: title, notes, tag, draft or pre-release state.",
			props: props(releaseProps, map[string]any{"tag": pStr(""), "target": pStr("For a new tag"),
				"name": pStr(""), "body": pStr(""), "draft": pBool(""),
				"prerelease": pBool("")}),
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
				return c.release(a, v, false), err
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

// rerun repeats a run, its failed jobs or one of its jobs.
func rerun(c *call, a args) (any, error) {
	id := a.str("job_id")
	switch {
	case id != "" && a.str("failed_only") == "true":
		return nil, errors.New("give failed_only or job_id, not both")
	case id != "":
		owner, name, err := a.repo()
		if err != nil {
			return nil, err
		}
		r, err := c.do(http.MethodPost, path("repos", owner, name, "actions", "jobs", id, "rerun"), nil, nil)
		if err != nil {
			return nil, err
		}
		return c.runResult(r)
	case a.str("failed_only") == "true":
		return runAction(c, a, "rerun-failed")
	}
	return runAction(c, a, "rerun")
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
	return c.runResult(r)
}

// runResult is a run with its web page.
func (c *call) runResult(r *response) (any, error) {
	var run any
	if err := r.decode(&run); err != nil {
		return nil, err
	}
	link := s(asMap(run), "url")
	return withURL(pick(prune(run), runKeys...), link), nil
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

// release is a release with its web page.
func (c *call) release(a args, v any, full bool) any {
	owner, name, err := a.repo()
	m, _ := v.(map[string]any)
	if err != nil || m == nil {
		return v
	}
	link := c.link(owner, name, "releases", "tag", s(m, "tag"))
	if m["draft"] == true {
		link = c.link(owner, name, "releases", s(m, "id"))
	}
	return withURL(releaseSummary(v, full), link)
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
