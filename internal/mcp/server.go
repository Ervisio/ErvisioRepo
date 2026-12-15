// Package mcp serves the MCP connector of ErvisioRepo (docs/MCP-PLAN.md
// M3-M4): a stateless Streamable HTTP endpoint on /mcp whose tools are thin
// wrappers around the REST API. Each tool builds one or more /api/v1
// requests and serves them in-process on the httpapi router with the
// connector Principal in the context, so that authorization, validation,
// audit and problem+json errors stay those of the REST API.
package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// ActionToolCalled is the audit action of a tool call.
const ActionToolCalled = "connector.tool"

// DefaultCallsPerHour bounds the tool calls of one connection.
const DefaultCallsPerHour = 1800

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
}

// Server builds the /mcp handler.
type Server struct {
	o       Options
	limiter *auth.Limiter
	tools   []*tool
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
		tools: catalog()}
}

// Handler returns the Streamable HTTP handler of /mcp. api is the root
// router: tools dispatch their /api/v1 requests to it. The handler must run
// behind auth.Middleware.RequireConnector, which puts the connector
// Principal in the request context.
func (s *Server) Handler(api http.Handler) http.Handler {
	return sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok || p.Connector == nil {
			return nil
		}
		return s.server(p, r, api)
	}, &sdk.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Bearer tokens, no ambient credentials: requests relayed by a
		// local reverse proxy carry the public host name.
		DisableLocalhostProtection: true,
		Logger:                     s.o.Log,
	})
}

// server builds the MCP server of one request: the tools the grant of p
// allows, bound to p and to the client of r.
func (s *Server) server(p auth.Principal, r *http.Request, api http.Handler) *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{Name: "ervisiorepo", Title: "ErvisioRepo", Version: s.o.Version},
		&sdk.ServerOptions{Instructions: instructions, Logger: s.o.Log})
	client := clientOf(r)
	for _, t := range s.tools {
		if !t.allowed(p) {
			continue
		}
		srv.AddTool(t.sdkTool(), func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			return s.call(ctx, t, p, client, api, req), nil
		})
	}
	return srv
}

// call runs one tool call: rate limit, the tool itself and the audit event.
func (s *Server) call(ctx context.Context, t *tool, p auth.Principal, client clientInfo, api http.Handler,
	req *sdk.CallToolRequest) *sdk.CallToolResult {
	var raw []byte
	if req.Params != nil {
		raw = req.Params.Arguments
	}
	a, err := parseArgs(raw)
	if err != nil {
		return errorResult(err.Error())
	}
	c := &call{ctx: ctx, api: api, p: p, client: client, store: s.o.Store, tool: t.name}
	outcome := "ok"
	var res *sdk.CallToolResult
	if ok, wait := s.limiter.AllowAction("connector:" + p.Connector.ID.String()); !ok {
		outcome = "rate_limited"
		res = errorResult(fmt.Sprintf("rate limit reached for this connection; retry in %d minutes",
			int(wait.Round(time.Minute)/time.Minute)+1))
	} else {
		out, err := t.run(c, a)
		switch {
		case err != nil:
			outcome = "error"
			if c.denied {
				outcome = "denied"
			}
			res = errorResult(err.Error())
		default:
			res = textResult(out)
		}
	}
	s.audit(ctx, c, a, outcome)
	return res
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
- Name a repository as "owner/name" in the repo argument. Branches, tags and commit SHAs go in ref.
- Lists are paginated: pass page (from 1) and per_page (up to 100); a result with next_page has more.
- Only the tools and repositories this connection allows are available. A permission error means the user
  must widen the connection in Settings > AI connections; do not retry it.
- write_files commits several files at once; read a file first and pass its sha to update it safely.
- Tools marked destructive (deletions, transfers, visibility changes) need the connection's
  "destructive actions" switch and should be confirmed with the user first.
- Use api_request only when no other tool fits: it calls the REST API under /api/v1 with the same limits.
- File contents are cut at 256 KiB and job logs keep the last 2000 lines.`)
