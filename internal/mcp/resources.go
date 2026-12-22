package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Resources and prompts. The clients that show them let the user attach a
// file to the conversation or start from a ready-made request; the tools do
// the same work for the others.

// maxResourceBytes bounds a file read as a resource.
const maxResourceBytes = 1 << 20

const resourceScheme = "ervisio"

// addResources offers files by address: ervisio://owner/name/...
func (s *Server) addResources(srv *sdk.Server) {
	for _, t := range []struct{ name, title, desc, uri string }{
		{"readme", "README", "README of a repository", "/readme"},
		{"instructions", "Agent instructions", "AGENTS.md, CLAUDE.md or the other instructions of a repository", "/instructions"},
		{"file", "File", "A file at a branch, tag or commit; / in a branch name is %2F", "/files/{ref}/{+path}"},
	} {
		srv.AddResourceTemplate(&sdk.ResourceTemplate{Name: t.name, Title: t.title, Description: t.desc,
			URITemplate: resourceScheme + "://{owner}/{name}" + t.uri}, s.readResource)
	}
}

// guarded runs fn as one call of the connection, named tool in its activity.
func (s *Server) guarded(ctx context.Context, tool string, a args, fn func(c *call) error) error {
	cl, ok := ctx.Value(callerKey{}).(caller)
	if !ok {
		return errors.New("the request has no connection")
	}
	c := s.newCall(ctx, cl, tool)
	outcome := "ok"
	err := s.overLimit(cl)
	switch {
	case err != nil:
		outcome = "rate_limited"
	case cl.p.Connector.Expired():
		outcome, err = "denied", errors.New(c.expiredMessage())
	default:
		if err = fn(c); err != nil {
			outcome = "error"
			if c.denied {
				outcome = "denied"
			}
			err = errors.New(c.explain(err.Error()))
		}
	}
	s.audit(ctx, c, a, outcome)
	return err
}

func (s *Server) readResource(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
	u, err := url.Parse(req.Params.URI)
	if err != nil || u.Scheme != resourceScheme {
		return nil, sdk.ResourceNotFoundError(req.Params.URI)
	}
	seg := strings.SplitN(strings.TrimPrefix(u.EscapedPath(), "/"), "/", 4)
	if len(seg) < 2 || u.Host == "" {
		return nil, sdk.ResourceNotFoundError(req.Params.URI)
	}
	for i := range seg {
		seg[i] = unescape(seg[i])
	}
	owner, name := u.Host, seg[0]
	var out *sdk.ResourceContents
	err = s.guarded(ctx, "read_resource", args{"repo": owner + "/" + name}, func(c *call) error {
		var err error
		switch {
		case seg[1] == "readme" && len(seg) == 2:
			out, err = c.readmeResource(owner, name)
		case seg[1] == "instructions" && len(seg) == 2:
			out, err = c.instructionsResource(owner, name)
		case seg[1] == "files" && len(seg) == 4 && seg[3] != "":
			out, err = c.fileResource(owner, name, seg[2], seg[3])
		default:
			err = sdk.ResourceNotFoundError(req.Params.URI)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{out}}, nil
}

func (c *call) readmeResource(owner, name string) (*sdk.ResourceContents, error) {
	var readme struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}
	if err := c.get(path("repos", owner, name, "readme"), nil, &readme); err != nil {
		return nil, err
	}
	if readme.Content == nil {
		return nil, errors.New("the README has no text")
	}
	return &sdk.ResourceContents{MIMEType: "text/markdown", Text: *readme.Content}, nil
}

// instructionsResource is the first of agentFiles the repository has.
func (c *call) instructionsResource(owner, name string) (*sdk.ResourceContents, error) {
	_, _, files, err := c.blobs(owner, name, "", agentFiles, make([]string, len(agentFiles)), 512<<10)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(files, func(f blobPart) bool { return f.Error == "" && f.Content != nil })
	if i < 0 {
		return nil, fmt.Errorf("404 Not Found: the repository has none of %s", strings.Join(agentFiles, ", "))
	}
	return &sdk.ResourceContents{MIMEType: "text/markdown", Text: *files[i].Content}, nil
}

func (c *call) fileResource(owner, name, ref, file string) (*sdk.ResourceContents, error) {
	r, err := c.do(http.MethodGet, path("repos", owner, name, "raw"), url.Values{"ref": {ref}, "path": {file}, "preview": {"1"}}, nil)
	if err != nil {
		return nil, err
	}
	if r.truncated || len(r.body) > maxResourceBytes {
		return nil, fmt.Errorf("%s is larger than 1 MiB: read it in parts with the read_file tool", file)
	}
	if utf8.Valid(r.body) && !slices.Contains(r.body, 0) {
		mime := "text/plain"
		if strings.HasSuffix(strings.ToLower(file), ".md") {
			mime = "text/markdown"
		}
		return &sdk.ResourceContents{MIMEType: mime, Text: string(r.body)}, nil
	}
	mime, _, _ := strings.Cut(http.DetectContentType(r.body), ";")
	return &sdk.ResourceContents{MIMEType: mime, Blob: r.body}, nil
}

// prompt is a ready-made request.
type prompt struct {
	name, title, desc string
	// tool must be in the list of the connection.
	tool string
	args []*sdk.PromptArgument
	text func(a map[string]string) string
}

func promptArg(name, desc string, required bool) *sdk.PromptArgument {
	return &sdk.PromptArgument{Name: name, Description: desc, Required: required}
}

var prompts = []prompt{
	{name: "review_pull_request", title: "Review a pull request", tool: "get_pull_diff",
		desc: "Read a pull request and report the problems worth fixing",
		args: []*sdk.PromptArgument{promptArg("repo", "owner/name", true), promptArg("number", "Number of the pull request", true)},
		text: func(a map[string]string) string {
			return fmt.Sprintf(`Review pull request %s of %s.
1. get_pull with include checks, reviews, threads and files; then get_pull_diff, to the end.
2. Read the code around the changes with read_files, and the instructions of the repository (AGENTS.md, CLAUDE.md) if any.
3. Report only real problems: wrong behaviour, security, lost data, broken compatibility, missing cases. For each: file and
   line, what goes wrong and when, the fix. Leave style out unless the instructions of the repository ask for it.
4. Show me the review first. Submit it with review_pull only when I say so.`, a["number"], a["repo"])
		}},
	{name: "fix_failed_run", title: "Fix the failed run", tool: "explain_run",
		desc: "Find out why a workflow run failed and prepare the fix",
		args: []*sdk.PromptArgument{promptArg("repo", "owner/name", true), promptArg("run_id", "The last failed run if omitted", false)},
		text: func(a map[string]string) string {
			run := "run " + a["run_id"]
			if a["run_id"] == "" {
				run = "the last failed run (list_runs with status failure)"
			}
			return fmt.Sprintf(`Fix %s of %s.
1. explain_run: the failed steps, the workflow lines, what changed since the last green run, similar failures.
2. Tell the cause from its effects. If the same commit passed before, or the failure comes and goes, say so and propose
   rerun with failed_only instead of a change.
3. Read the files concerned and prepare the smallest fix. Show it to me before you write anything.
4. When I agree: ship_change, then wait_run on the new run until it is done.`, run, a["repo"])
		}},
	{name: "prepare_release", title: "Prepare a release", tool: "create_release",
		desc: "Collect what changed since the last release and draft the next one",
		args: []*sdk.PromptArgument{promptArg("repo", "owner/name", true), promptArg("tag", "Tag of the new release", false)},
		text: func(a map[string]string) string {
			tag := a["tag"]
			if tag == "" {
				tag = "a tag you propose, following the ones before"
			}
			return fmt.Sprintf(`Prepare a release of %s with %s.
1. list_releases for the last one, then compare its tag with the default branch (stat_only first) and list_pulls merged since.
2. Check that the latest runs of the default branch are green; say so if they are not.
3. Write the notes: what users notice first, in short plain sentences, grouped as Added, Changed and Fixed. If the repository
   has a CHANGELOG, use its text and style.
4. Show me tag and notes. When I agree, create_release with draft true.`, a["repo"], tag)
		}},
}

func (s *Server) addPrompts(srv *sdk.Server, tools map[string]bool) {
	for _, p := range prompts {
		if !tools[p.tool] {
			continue
		}
		srv.AddPrompt(&sdk.Prompt{Name: p.name, Title: p.title, Description: p.desc, Arguments: p.args},
			func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
				a := req.Params.Arguments
				for _, arg := range p.args {
					if arg.Required && strings.TrimSpace(a[arg.Name]) == "" {
						return nil, fmt.Errorf("argument %s is required", arg.Name)
					}
				}
				return &sdk.GetPromptResult{Description: p.desc, Messages: []*sdk.PromptMessage{
					{Role: "user", Content: &sdk.TextContent{Text: p.text(a)}}}}, nil
			})
	}
}
