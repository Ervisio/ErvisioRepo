// Package mcp serves the MCP connector of ErvisioRepo (docs/MCP-PLAN.md
// M3-M4): a stateless Streamable HTTP endpoint on /mcp whose tools are thin
// wrappers around the REST API. Each tool builds one or more /api/v1
// requests and serves them in-process on the httpapi router with the
// connector Principal in the context, so that authorization, validation,
// audit and problem+json errors stay those of the REST API.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// ActionToolCalled is the audit action of a tool call.
const ActionToolCalled = "connector.tool"

// DefaultCallsPerHour bounds the tool calls of one connection when
// Options.CallsPerHour is not set (mcp.calls_per_hour): several agents
// working at once stay below it.
const DefaultCallsPerHour = 10_000

const (
	// catalogTTL is how long a client may keep the tool list: it changes
	// with the permissions of the connection and with releases.
	catalogTTL = 5 * time.Minute
	// maxServers bounds the prebuilt servers, one per tool list.
	maxServers = 128
	// maxBody bounds a request: files are written through it.
	maxBody = 16 << 20
)

// Store is the database access of the MCP server: audit events and the
// repository lookups of the coverage filter.
type Store interface {
	audit.Inserter
	GetRepoByPath(ctx context.Context, arg dbgen.GetRepoByPathParams) (dbgen.GetRepoByPathRow, error)
}

// Options configure the MCP server.
type Options struct {
	Store   Store
	Log     *slog.Logger
	Version string
	// CallsPerHour bounds the tool calls per connection; 0 uses
	// DefaultCallsPerHour.
	CallsPerHour int
	// PublicURL is the base of the web links in the results.
	PublicURL string
	// Access records the requests for more access and issues Git
	// credentials; nil offers neither.
	Access Access
}

// Server builds the /mcp handler.
type Server struct {
	o       Options
	limiter *auth.Limiter
	tools   []*tool

	mu sync.Mutex
	// servers holds the MCP server of each set of tools (see signature).
	servers map[string]*sdk.Server
}

// New returns a Server.
func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.CallsPerHour <= 0 {
		o.CallsPerHour = DefaultCallsPerHour
	}
	return &Server{o: o, limiter: auth.NewLimiter(auth.LimiterConfig{ActionsPerHour: o.CallsPerHour}, nil),
		tools: catalog(), servers: map[string]*sdk.Server{}}
}

// caller is who makes the request and how its tools reach the REST API. The
// prebuilt servers are shared, so the tools read it from the context.
type caller struct {
	p      auth.Principal
	client clientInfo
	api    http.Handler
}

type callerKey struct{}

// Handler returns the Streamable HTTP handler of /mcp. api is the root
// router: tools dispatch their /api/v1 requests to it. The handler must run
// behind auth.Middleware.RequireConnector, which puts the connector
// Principal in the request context.
func (s *Server) Handler(api http.Handler) http.Handler {
	h := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		cl, ok := r.Context().Value(callerKey{}).(caller)
		if !ok {
			return nil
		}
		return s.server(cl.p)
	}, &sdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Bearer tokens, no ambient credentials: requests relayed by a
		// local reverse proxy carry the public host name.
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        maxBody,
		Logger:                     s.o.Log,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if p, ok := auth.PrincipalFrom(ctx); ok && p.Connector != nil {
			ctx = context.WithValue(ctx, callerKey{}, caller{p: p, client: clientOf(r), api: api})
		}
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// server returns the MCP server with the tools the grant of p allows. It is
// built once for each set of tools.
func (s *Server) server(p auth.Principal) *sdk.Server {
	if p.Connector.Expired() {
		// The tools stay in the list, and each call says how to renew.
		g := *p.Connector
		g.ExpiresAt = time.Time{}
		p.Connector = &g
	}
	destructive := p.AllowsDestructive()
	allowed := make([]*tool, 0, len(s.tools))
	sig := make([]byte, 0, len(s.tools)+1)
	for _, t := range s.tools {
		if t.allowed(p) {
			allowed = append(allowed, t)
			sig = append(sig, '1')
		} else {
			sig = append(sig, '0')
		}
	}
	if destructive {
		sig = append(sig, 'd')
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if srv := s.servers[string(sig)]; srv != nil {
		return srv
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: "ervisiorepo", Title: "ErvisioRepo", Version: s.o.Version},
		&sdk.ServerOptions{Instructions: instructions, Logger: s.o.Log,
			// Each request stands alone: nothing can be pushed to the client.
			Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}, Prompts: &sdk.PromptCapabilities{},
				Resources: &sdk.ResourceCapabilities{}},
			SetCacheable: func(_ context.Context, req sdk.Request, c *sdk.Cacheable) {
				c.CacheScope = "private"
				if _, ok := req.(*sdk.ReadResourceRequest); !ok {
					c.TTLMs = int(catalogTTL.Milliseconds())
				}
			}})
	names := map[string]bool{}
	for _, t := range allowed {
		names[t.name] = true
		srv.AddTool(t.sdkTool(destructive), func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return s.call(ctx, t, req)
		})
	}
	s.addPrompts(srv, names)
	if names["read_file"] {
		s.addResources(srv)
	}
	srv.AddReceivingMiddleware(s.explainUnlisted(names))
	if len(s.servers) >= maxServers {
		clear(s.servers)
	}
	s.servers[string(sig)] = srv
	return srv
}

// explainUnlisted answers the calls of tools that exist but that the
// connection does not have with what is missing, instead of "unknown tool".
func (s *Server) explainUnlisted(listed map[string]bool) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			r, ok := req.(*sdk.CallToolRequest)
			if !ok || r.Params == nil || listed[r.Params.Name] {
				return next(ctx, method, req)
			}
			i := slices.IndexFunc(s.tools, func(t *tool) bool { return t.name == r.Params.Name })
			cl, ok := ctx.Value(callerKey{}).(caller)
			if i < 0 || !ok {
				return next(ctx, method, req)
			}
			return s.refuse(ctx, cl, s.tools[i], r), nil
		}
	}
}

// newCall is one call made by cl, named tool in the activity.
func (s *Server) newCall(ctx context.Context, cl caller, tool string) *call {
	return &call{ctx: ctx, api: cl.api, p: cl.p, client: cl.client, store: s.o.Store, access: s.o.Access, tool: tool,
		web: strings.TrimRight(s.o.PublicURL, "/")}
}

// overLimit counts a call against the hourly limit of the connection and
// returns the answer when there is no room for it.
func (s *Server) overLimit(cl caller) error {
	ok, wait := s.limiter.AllowAction("connector:" + cl.p.Connector.ID.String())
	if ok {
		return nil
	}
	return fmt.Errorf("this connection reached its limit of %d calls per hour; retry in %d minutes",
		s.o.CallsPerHour, int((wait+time.Minute-1)/time.Minute))
}

func rawArgs(req *sdk.CallToolRequest) []byte {
	if req.Params == nil {
		return nil
	}
	return req.Params.Arguments
}

// call runs one tool call: rate limit, arguments, the tool itself and the
// audit event.
func (s *Server) call(ctx context.Context, t *tool, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
	cl, ok := ctx.Value(callerKey{}).(caller)
	if !ok {
		return nil, errors.New("the request has no connection")
	}
	if !t.allowed(cl.p) || cl.p.Connector.Expired() {
		return s.refuse(ctx, cl, t, req), nil
	}
	c := s.newCall(ctx, cl, t.name)
	a, err := t.parseArgs(rawArgs(req))
	if limit := s.overLimit(cl); limit != nil {
		s.audit(ctx, c, a, "rate_limited")
		return errorResult(limit.Error()), nil
	}
	var out any
	if err == nil {
		out, err = t.run(c, a)
	}
	if err != nil {
		outcome := "error"
		if c.denied {
			outcome = "denied"
		}
		s.audit(ctx, c, a, outcome)
		return errorResult(c.explain(err.Error())), nil
	}
	s.audit(ctx, c, a, "ok")
	return toolResult(out), nil
}

// audit records the tool call: tool, repository and outcome, never the
// arguments or the content.
func (s *Server) audit(ctx context.Context, c *call, a args, outcome string) {
	data := map[string]any{"tool": c.tool, "outcome": outcome, "client_id": c.p.Connector.ClientID}
	if repo := a.str("repo"); repo != "" && len(repo) <= 200 {
		data["repo"] = repo
	}
	if s.o.Store == nil {
		return
	}
	err := audit.Record(context.WithoutCancel(ctx), s.o.Store, audit.Event{Actor: c.p.UserID, Action: ActionToolCalled,
		TargetType: "connector_grant", TargetID: c.p.Connector.ID.String(), IP: c.client.ip, Data: data})
	if err != nil {
		s.o.Log.WarnContext(ctx, "record connector tool call", "tool", c.tool, "error", err)
	}
}

// clientInfo is what the in-process requests copy from the /mcp request.
type clientInfo struct {
	remoteAddr, host, userAgent, ip string
	forwarded                       http.Header
}

func clientOf(r *http.Request) clientInfo {
	c := clientInfo{remoteAddr: r.RemoteAddr, host: r.Host, userAgent: r.UserAgent(),
		ip: auth.RequestInfoFrom(r.Context()).IP, forwarded: http.Header{}}
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Real-Ip", "Forwarded"} {
		if v := r.Header.Values(h); len(v) > 0 {
			c.forwarded[h] = v
		}
	}
	return c
}

// instructions is the short guide the server gives the model.
var instructions = strings.TrimSpace(`
ErvisioRepo is a self-hosted Git forge (repositories, code, issues, pull requests, Actions, releases).
- repo is "owner/name". ref is a branch, tag or commit SHA.
- Start with repo_overview. Read code with list_tree (recursive, glob), search_code (context lines; every repository when
  repo is omitted) and read_files (up to 20 paths or line ranges in one call): one call with many paths is much faster
  than many calls.
- Long answers come in pages: the header or a next_* field gives the exact argument of the next page.
- Change files with edit_files (old_text/new_text), or write_files for new ones; both commit all files at once and
  return the new sha of each file. ship_change commits on a new branch and opens the pull request in one call.
- After a push or dispatch_workflow, wait_run waits for the run and reports the failed steps with their last lines;
  explain_run adds the workflow lines, what changed since the last green run and similar failures.
- Only the tools and repositories this connection allows are available. A refused call gives a link where the user adds
  what is missing: pass it on and do not retry before. request_access asks in advance, also for git clone and push.
- Deletions, transfers, visibility changes, history rewrites and weaker protection rules need the "destructive
  actions" switch of the connection. Confirm them with the user first.
- api_request reaches the rest of the REST API (/api/v1) with the same limits.`)
