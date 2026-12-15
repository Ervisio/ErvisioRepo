package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
)

// apiRequestTool is the generic fallback on /api/v1.
func apiRequestTool() *tool {
	return &tool{name: "api_request", title: "Call the REST API", always: true,
		desc: "Call the ErvisioRepo REST API (/api/v1) for what no other tool covers, e.g. " +
			"GET /repos/{owner}/{name}/pulls/{number}/files. Same permissions as the other tools; credentials, " +
			"account security and secret values are never reachable, and DELETE needs destructive actions.",
		props: map[string]any{
			"method": pEnum("HTTP method", "GET", "POST", "PUT", "PATCH", "DELETE"),
			"path":   pStr("Path under /api/v1, e.g. /repos/alice/site/labels"),
			"query":  map[string]any{"type": "object", "description": "Query parameters", "additionalProperties": map[string]any{"type": "string"}},
			"body":   map[string]any{"description": "JSON body (POST, PUT, PATCH)"},
		},
		required: []string{"method", "path"}, run: apiRequest}
}

func apiRequest(c *call, a args) (any, error) {
	method := strings.ToUpper(a.str("method"))
	if !slices.Contains([]string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete},
		method) {
		return nil, errors.New("method must be GET, POST, PUT, PATCH or DELETE")
	}
	raw, err := a.need("path")
	if err != nil {
		return nil, err
	}
	raw, rawQuery, _ := strings.Cut(raw, "?")
	raw = "/" + strings.TrimPrefix(raw, "/")
	if rest, ok := strings.CutPrefix(raw, apiPrefix); ok && (rest == "" || rest[0] == '/') {
		raw = "/" + strings.TrimPrefix(rest, "/")
	}
	clean, err := url.PathUnescape(raw)
	if err != nil || !cleanPath(clean) {
		return nil, errors.New("path must be a plain path under /api/v1 (no .., // or control characters)")
	}
	if err := apiRequestAllowed(method, clean); err != nil {
		c.denied = true
		return nil, err
	}
	var denied *auth.ConnectorDenied
	if err := auth.ConnectorCheck(c.p, method, clean); errors.As(err, &denied) {
		return nil, c.deniedError(denied.Msg + ".")
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, errors.New("invalid query string in path")
	}
	if m, ok := a["query"].(map[string]any); ok {
		for k, v := range m {
			q.Set(k, fmt.Sprint(v))
		}
	}
	var body any
	if a.has("body") && method != http.MethodGet && method != http.MethodDelete {
		body = a["body"]
	}
	escaped := (&url.URL{Path: clean}).EscapedPath()
	r, err := c.send(method, escaped, q, body)
	if err != nil {
		return nil, err
	}
	if !r.ok() {
		return nil, c.problem(r)
	}
	out := map[string]any{"status": r.status}
	if len(r.body) == 0 {
		return out, nil
	}
	if v, err := compact(r.body); err == nil {
		b, _ := json.Marshal(v)
		if len(b) <= maxOutput {
			out["body"] = json.RawMessage(b)
			return out, nil
		}
		text, _ := clip(string(b), maxOutput)
		out["body_text"] = text
	} else {
		text, _ := clip(string(r.body), maxOutput)
		out["body_text"] = text
	}
	out["notice"] = "the answer was cut at 256 KiB; ask for a smaller page"
	return out, nil
}

// cleanPath refuses dot segments, empty segments and control characters.
func cleanPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "//") {
		return false
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return !strings.ContainsFunc(p, unicode.IsControl)
}

// errNotInAPIRequest refuses a route api_request does not open.
var errNotInAPIRequest = errors.New("this route is not available through api_request: credentials, account " +
	"security, secret values, webhooks, downloads and streams are never reachable, and user-wide lists are " +
	"only served by the dedicated tools, which filter them by the repositories this connection covers")

// apiRequestAllowed is the fixed allowlist of api_request (docs/MCP-PLAN.md
// M4). Repository routes are bounded by the repository service (coverage
// and permissions); user-wide lists are left to the curated tools, which
// filter them by coverage; credentials, account security, secret values,
// webhooks (their secrets and payloads), binary downloads and streams are
// never reachable. auth.ConnectorCheck applies on top.
func apiRequestAllowed(method, p string) error {
	seg := strings.Split(strings.Trim(p, "/"), "/")
	get := method == http.MethodGet
	for _, s := range seg {
		switch s {
		case "raw", "archive", "stream", "download", "hydration", "presence", "registration-token", "hooks",
			"secrets", "attachments", "2fa", "tokens", "keys", "oauth-apps", "apps", "app-installations",
			"connections", "credentials", "remote-credentials":
			return errNotInAPIRequest
		}
	}
	switch seg[0] {
	case "meta", "webhooks":
		if get {
			return nil
		}
	case "user":
		switch {
		case len(seg) == 1 && get:
			return nil
		case len(seg) >= 2 && (seg[1] == "profile" || seg[1] == "preferences"):
			return nil
		}
	case "users":
		if len(seg) == 2 && get {
			return nil
		}
	case "repos":
		switch {
		case len(seg) < 3 || seg[1] == "migrate":
		case len(seg) >= 4 && (seg[3] == "github" || seg[3] == "remote-link"):
		default:
			return nil
		}
	case "orgs":
		switch {
		case len(seg) < 2:
		case len(seg) >= 3 && (seg[2] == "invites" || seg[2] == "audit"):
		case len(seg) == 3 && seg[2] == "repos" && get:
		default:
			return nil
		}
	case "notifications":
		switch {
		case len(seg) >= 2 && seg[1] == "settings":
			return nil
		case len(seg) >= 2 && seg[1] == "threads" && !get:
			return nil
		case len(seg) == 1 && method == http.MethodPut:
			return nil
		}
	case "imports":
		if len(seg) > 1 || !get {
			return nil
		}
	case "admin":
		switch {
		case len(seg) == 2 && seg[1] == "overview" && get:
			return nil
		case len(seg) >= 2 && seg[1] == "users":
			return nil
		case len(seg) >= 3 && seg[1] == "actions" && seg[2] == "runners":
			return nil
		}
	}
	return errNotInAPIRequest
}
