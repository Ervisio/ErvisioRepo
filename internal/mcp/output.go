package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Page sizes. A page of code is 12-15 thousand tokens: larger answers cost
// more than a second call, and some clients cut or refuse them.
const (
	// pageBytes is a page of a file, a patch, a log or a search.
	pageBytes = 48 << 10
	// multiPageBytes is a page of read_files.
	multiPageBytes = 72 << 10
	// maxImageBytes is the largest image returned as image content.
	maxImageBytes = 2 << 20
)

// output is the answer of a tool that returns text as it is (code, patches,
// logs) or images. Raw text goes in its own block after a short header, so
// that nothing in it has to be unescaped. Data tools return plain values
// instead (see dataResult).
type output struct {
	content []sdk.Content
}

func (o *output) text(s string) {
	if s != "" {
		o.content = append(o.content, &sdk.TextContent{Text: s})
	}
}

func (o *output) image(data []byte, mime string) {
	o.content = append(o.content, &sdk.ImageContent{Data: data, MIMEType: mime})
}

// header is a block of "key: value" lines.
type header struct{ b strings.Builder }

// add writes a line, unless v is empty or zero.
func (h *header) add(key string, v any) *header {
	switch t := v.(type) {
	case nil:
		return h
	case string:
		if t == "" {
			return h
		}
	case int:
		if t == 0 {
			return h
		}
	}
	fmt.Fprintf(&h.b, "%s: %v\n", key, v)
	return h
}

// line writes a free line.
func (h *header) line(format string, a ...any) *header {
	fmt.Fprintf(&h.b, format+"\n", a...)
	return h
}

func (h *header) String() string { return strings.TrimSuffix(h.b.String(), "\n") }

// marshal encodes v without escaping <, > and &, which only cost tokens.
func marshal(v any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("encode the result: %w", err)
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// toolResult converts what a tool returned.
func toolResult(v any) *sdk.CallToolResult {
	if o, ok := v.(*output); ok {
		return &sdk.CallToolResult{Content: o.content}
	}
	return dataResult(v)
}

// dataResult returns data both as JSON text and as structured content, an
// object as every protocol version wants (a list goes under "items").
func dataResult(v any) *sdk.CallToolResult {
	text, err := marshal(v)
	if err != nil {
		return errorResult("cannot encode the result")
	}
	res := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, StructuredContent: v}
	switch v.(type) {
	case map[string]any:
	case []any:
		res.StructuredContent = map[string]any{"items": v}
	default:
		res.StructuredContent = nil
	}
	return res
}

func errorResult(msg string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: msg}}}
}
