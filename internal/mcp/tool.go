package mcp

import (
	"bytes"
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
	// destructive tools also need the grant's destructive flag.
	destructive bool
	idempotent  bool
	props       map[string]any
	required    []string
	run         func(c *call, a args) (any, error)
}

// allowed reports whether the grant of p lets it use t.
func (t *tool) allowed(p auth.Principal) bool {
	if t.destructive && !p.AllowsDestructive() {
		return false
	}
	if t.always {
		return true
	}
	need, ok := auth.ConnectorNeed(t.method, samplePath(t.route))
	if !ok {
		return false
	}
	return need == "" || p.ConnectorAllows(need, levelOf(t.method))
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

func (t *tool) sdkTool() *sdk.Tool {
	read := t.method != "" && levelOf(t.method) == authz.AppRead
	destructive := t.destructive
	openWorld := false
	schema := map[string]any{"type": "object", "properties": t.props, "additionalProperties": false}
	if len(t.required) > 0 {
		schema["required"] = t.required
	}
	return &sdk.Tool{Name: t.name, Title: t.title, Description: t.desc, InputSchema: schema,
		Annotations: &sdk.ToolAnnotations{Title: t.title, ReadOnlyHint: read, DestructiveHint: &destructive,
			IdempotentHint: t.idempotent || read, OpenWorldHint: &openWorld}}
}

// args are the decoded arguments of a tool call.
type args map[string]any

func parseArgs(raw []byte) (args, error) {
	a := args{}
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return a, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&a); err != nil {
		return nil, errors.New("the arguments must be a JSON object")
	}
	return a, nil
}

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

func textResult(v any) *sdk.CallToolResult {
	var text string
	switch t := v.(type) {
	case string:
		text = t
	case json.RawMessage:
		text = string(t)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return errorResult("cannot encode the result")
		}
		text = string(b)
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}
}

func errorResult(msg string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: msg}}}
}

// Schema helpers.

func pStr(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func pEnum(desc string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": values}
}

func pInt(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func pBool(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }

func pStrs(desc string) map[string]any {
	return map[string]any{"type": "array", "description": desc, "items": map[string]any{"type": "string"}}
}

var (
	propRepo    = pStr(`Repository as "owner/name"`)
	propRef     = pStr("Branch, tag or commit SHA; the default branch when omitted")
	propPage    = pInt("Page number, from 1 (default 1)")
	propPerPage = pInt("Items per page, 1-100 (default 30)")
	propNumber  = pInt("Issue or pull request number")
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
