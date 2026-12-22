package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
)

// tool is one entry of the catalog.
type tool struct {
	name, title, desc string
	// method and route are the main REST call of the tool; route uses
	// {placeholders}. They decide, through auth.ConnectorNeed, the
	// permission the grant needs for the tool to be listed.
	method, route string
	// always lists the tool whatever the grant (it checks each request).
	always bool
	// also is a permission ("name:level") needed besides the one of route.
	also string
	// git tools need the Git switch of the connection.
	git bool
	// writes marks a tool that is not read-only although its route is.
	writes bool
	// destructive tools also need the grant's destructive flag.
	destructive bool
	// mayDestroy tools do something destructive with some arguments: the
	// API refuses those without the flag, and the hint follows it.
	mayDestroy bool
	idempotent bool
	props      map[string]any
	required   []string
	// fix adapts arguments of other tools before they are checked.
	fix func(a args)
	run func(c *call, a args) (any, error)
}

// allowed reports whether the grant of p lets it use t.
func (t *tool) allowed(p auth.Principal) bool {
	return (!t.git || p.Connector != nil && p.Connector.GitAccess) && t.missing(p) == nil
}

// missing is what the grant of p lacks to use t, apart from the Git switch;
// nil when nothing.
func (t *tool) missing(p auth.Principal) *auth.ConnectorDenied {
	if t.destructive && !p.AllowsDestructive() {
		return auth.DeniedDestructive("")
	}
	if t.always {
		return nil
	}
	need, ok := auth.ConnectorNeed(t.method, samplePath(t.route))
	if !ok {
		return &auth.ConnectorDenied{Status: http.StatusForbidden, Msg: "this operation is not available to connectors"}
	}
	if level := levelOf(t.method); need != "" && !p.ConnectorAllows(need, level) {
		return auth.DeniedPermission(need, level, "")
	}
	if name, level, ok := strings.Cut(t.also, ":"); ok && !p.ConnectorAllows(name, level) {
		return auth.DeniedPermission(name, level, "")
	}
	return nil
}

func levelOf(method string) string {
	if method == http.MethodGet || method == http.MethodHead {
		return authz.AppRead
	}
	return authz.AppWrite
}

// samplePath fills the placeholders of a route.
func samplePath(route string) string {
	var b strings.Builder
	in := false
	for _, r := range route {
		switch {
		case r == '{':
			in = true
			b.WriteString("x")
		case r == '}':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sdkTool is the entry of tools/list for a grant with or without the
// destructive flag. Hints equal to their default are left out.
func (t *tool) sdkTool(destructive bool) *sdk.Tool {
	hints := &sdk.ToolAnnotations{ReadOnlyHint: t.method != "" && !t.writes && levelOf(t.method) == authz.AppRead}
	if !hints.ReadOnlyHint {
		destroys, openWorld := t.destructive || t.mayDestroy && destructive, false
		hints.DestructiveHint, hints.OpenWorldHint, hints.IdempotentHint = &destroys, &openWorld, t.idempotent
	}
	// Unknown arguments are refused by parseArgs, which says more than
	// additionalProperties would.
	schema := map[string]any{"type": "object", "properties": t.props}
	if len(t.required) > 0 {
		schema["required"] = t.required
	}
	return &sdk.Tool{Name: t.name, Title: t.title, Description: t.desc, InputSchema: schema, Annotations: hints}
}

// args are the decoded arguments of a tool call.
type args map[string]any

func (a args) has(k string) bool { _, ok := a[k]; return ok && a[k] != nil }

// str returns argument k as a string ("" when absent).
func (a args) str(k string) string {
	switch v := a[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	}
	return ""
}

// raw returns argument k as a string without trimming (file contents).
func (a args) raw(k string) string {
	s, _ := a[k].(string)
	return s
}

// strs returns the non-empty strings of the list argument k.
func (a args) strs(k string) []string {
	list, _ := a[k].([]any)
	var out []string
	for _, v := range list {
		if s, _ := v.(string); strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

// need returns argument k, which must be a non-empty string.
func (a args) need(k string) (string, error) {
	if v := a.str(k); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("argument %s is required", k)
}

// int returns argument k as an integer, def when absent.
func (a args) int(k string, def int64) (int64, error) {
	v, ok := a[k]
	if !ok || v == nil {
		return def, nil
	}
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, nil
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
			return i, nil
		}
	}
	return 0, fmt.Errorf("argument %s must be an integer", k)
}

// body copies the arguments named in keys that are present into a JSON
// body, under the REST field name (the value of keys, or the same name).
func (a args) body(keys ...string) map[string]any {
	b := map[string]any{}
	for _, k := range keys {
		field := k
		if name, rest, ok := strings.Cut(k, "="); ok {
			k, field = name, rest
		}
		if a.has(k) {
			b[field] = a[k]
		}
	}
	return b
}

// repo returns the owner and name of the repo argument ("owner/name").
func (a args) repo() (string, string, error) {
	v, err := a.need("repo")
	if err != nil {
		return "", "", err
	}
	owner, name, ok := strings.Cut(strings.Trim(v, "/"), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", errors.New(`argument repo must be "owner/name"`)
	}
	return owner, strings.TrimSuffix(name, ".git"), nil
}

// Schema helpers.

func pType(typ, desc string) map[string]any {
	if desc == "" {
		return map[string]any{"type": typ} // the name says it all
	}
	return map[string]any{"type": typ, "description": desc}
}

func pStr(desc string) map[string]any { return pType("string", desc) }

func pEnum(desc string, values ...string) map[string]any {
	p := pType("string", desc)
	p["enum"] = values
	return p
}

func pInt(desc string) map[string]any { return pType("integer", desc) }

func pBool(desc string) map[string]any { return pType("boolean", desc) }

func pStrs(desc string) map[string]any {
	p := pType("array", desc)
	p["items"] = map[string]any{"type": "string"}
	return p
}

var (
	propRepo    = pStr("owner/name")
	propRef     = pStr("Branch, tag or SHA; default branch if omitted")
	propPage    = pInt("")
	propPerPage = pInt("Max 100, default 30")
	propNumber  = pInt("")
)

// props merges property maps.
func props(ms ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range ms {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

var (
	repoProps = map[string]any{"repo": propRepo}
	pageProps = map[string]any{"page": propPage, "per_page": propPerPage}
)
