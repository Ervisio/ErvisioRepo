package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
)

// apiPrefix is where the REST API is mounted.
const apiPrefix = "/api/v1"

// maxResponse bounds the body an in-process request may return.
const maxResponse = 8 << 20

// maxRedirects bounds the redirects (renamed repositories) a request
// follows.
const maxRedirects = 2

// call is one tool call: the in-process REST requests it makes run as p.
type call struct {
	ctx    context.Context
	api    http.Handler
	p      auth.Principal
	client clientInfo
	store  Store
	tool   string
	// web is the public URL, for links.
	web    string
	access Access
	// denied is set when a request was refused for lack of permission,
	// widen when a wider connection would allow it, by need if known.
	denied, widen bool
	need          credentials.AccessNeed
	// covered caches the coverage of repositories by "owner/name".
	covered map[string]bool
	// movedFrom and movedTo are the paths of a repository that answered
	// with its new name.
	movedFrom, movedTo string
}

// response is the answer of an in-process request.
type response struct {
	status    int
	header    http.Header
	body      []byte
	truncated bool
}

func (r *response) ok() bool { return r.status >= 200 && r.status < 300 }

// decode unmarshals the JSON body into v.
func (r *response) decode(v any) error {
	if err := json.Unmarshal(r.body, v); err != nil {
		return fmt.Errorf("decode the %s answer: %w", http.StatusText(r.status), err)
	}
	return nil
}

// recorder is the ResponseWriter of an in-process request.
type recorder struct {
	h         http.Header
	status    int
	buf       bytes.Buffer
	truncated bool
	// sink receives the body of a successful answer instead of buf.
	sink io.Writer
}

func (w *recorder) Header() http.Header { return w.h }

func (w *recorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *recorder) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.sink != nil && w.status < 300 {
		return w.sink.Write(b)
	}
	n := len(b)
	if room := maxResponse - w.buf.Len(); room < len(b) {
		w.truncated = true
		b = b[:max(room, 0)]
	}
	w.buf.Write(b)
	return n, nil
}

// unescape undoes the escaping of a path segment.
func unescape(seg string) string {
	if s, err := url.PathUnescape(seg); err == nil {
		return s
	}
	return seg
}

// path joins escaped path segments: path("repos", owner, name, "issues").
func path(segs ...string) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(s))
	}
	return b.String()
}

// do serves method on the escaped /api/v1 path p in-process and returns the
// answer; a non-2xx answer is an error with the problem detail.
func (c *call) do(method, p string, q url.Values, body any) (*response, error) {
	r, err := c.send(method, p, q, body)
	if err != nil {
		return nil, err
	}
	if !r.ok() {
		return r, c.fail(p, r)
	}
	return r, nil
}

// get is do for a GET whose JSON answer is decoded into v.
func (c *call) get(p string, q url.Values, v any) error {
	r, err := c.do(http.MethodGet, p, q, nil)
	if err != nil {
		return err
	}
	return r.decode(v)
}

// send serves the request without interpreting the status.
func (c *call) send(method, p string, q url.Values, body any) (*response, error) {
	var data []byte
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("encode request body: %w", err)
		}
	}
	target := apiPrefix + p
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	for range maxRedirects + 1 {
		u, err := url.Parse(target)
		if err != nil || !strings.HasPrefix(u.Path, apiPrefix+"/") {
			return nil, errors.New("invalid API path")
		}
		var denied *auth.ConnectorDenied
		if err := auth.ConnectorCheck(c.p, method, u.Path); errors.As(err, &denied) {
			return nil, c.refused(denied)
		}
		r := c.serve(method, u, data, nil)
		loc := r.header.Get("Location")
		if (r.status == http.StatusMovedPermanently || r.status == http.StatusTemporaryRedirect ||
			r.status == http.StatusPermanentRedirect) && strings.HasPrefix(loc, apiPrefix+"/") {
			if r.status == http.StatusMovedPermanently && method != http.MethodGet && method != http.MethodHead {
				return r, nil
			}
			target = loc
			if u.RawQuery != "" && !strings.Contains(loc, "?") {
				target += "?" + u.RawQuery // not every endpoint repeats it
			}
			c.movedFrom, c.movedTo = repoRoot(u.EscapedPath()), repoRoot(loc)
			continue
		}
		return r, nil
	}
	return nil, errors.New("too many redirects")
}

// repoRoot is the "/api/v1/repos/{owner}/{name}" a path starts with, "" for
// the others.
func repoRoot(p string) string {
	p, _, _ = strings.Cut(p, "?")
	seg := strings.Split(p, "/")
	if len(seg) < 6 || seg[3] != "repos" {
		return ""
	}
	return strings.Join(seg[:6], "/")
}

// scan serves a GET whose answer is text and gives it to fn as it comes.
// An error answer is returned like do does.
func (c *call) scan(p string, fn func(io.Reader) error) error {
	p = apiPrefix + p
	if rest, ok := strings.CutPrefix(p, c.movedFrom+"/"); ok && c.movedFrom != "" {
		p = c.movedTo + "/" + rest // the streamed routes do not redirect
	}
	u, err := url.Parse(p)
	if err != nil {
		return errors.New("invalid API path")
	}
	var denied *auth.ConnectorDenied
	if err := auth.ConnectorCheck(c.p, http.MethodGet, u.Path); errors.As(err, &denied) {
		return c.refused(denied)
	}
	pr, pw := io.Pipe()
	done := make(chan *response, 1)
	go func() {
		r := c.serve(http.MethodGet, u, nil, pw)
		_ = pw.Close()
		done <- r
	}()
	err = fn(pr)
	_, _ = io.Copy(io.Discard, pr) // let the handler finish
	if r := <-done; !r.ok() {
		return c.problem(r)
	}
	return err
}

// serve runs the request on the root router. The body of a successful
// answer goes to sink when there is one.
func (c *call) serve(method string, u *url.URL, data []byte, sink io.Writer) *response {
	// A fresh chi routing context: the root router routes the request
	// from the start, as it would a new one.
	ctx := context.WithValue(c.ctx, chi.RouteCtxKey, (*chi.Context)(nil))
	ctx = auth.WithPrincipal(ctx, c.p)
	var rd io.Reader = http.NoBody
	if data != nil {
		rd = bytes.NewReader(data)
	}
	req, _ := http.NewRequestWithContext(ctx, method, u.String(), rd)
	req.URL, req.RequestURI = u, u.RequestURI()
	req.RemoteAddr, req.Host = c.client.remoteAddr, c.client.host
	for k, v := range c.client.forwarded {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", c.client.userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
		req.ContentLength = int64(len(data))
	}
	w := &recorder{h: http.Header{}, sink: sink}
	c.api.ServeHTTP(w, req)
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return &response{status: w.status, header: w.h, body: w.buf.Bytes(), truncated: w.truncated}
}

// problem turns an error answer into a tool error message.
func (c *call) problem(r *response) error {
	var p struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Code   string `json:"code"`
	}
	_ = json.Unmarshal(r.body, &p)
	msg := p.Detail
	if msg == "" {
		msg = p.Title
	}
	if msg == "" {
		msg = http.StatusText(r.status)
	}
	msg = fmt.Sprintf("%d %s: %s", r.status, http.StatusText(r.status), msg)
	if p.Code == auth.CodeTokenNotAccepted { // no permission of the connection would help
		c.denied = true
		return errors.New("403 Forbidden: this operation is only for the web pages, not for AI connections: do not retry")
	}
	if r.status == http.StatusForbidden && connectorRefusal(r, p.Detail) {
		return c.deniedError(msg)
	}
	return errors.New(msg)
}

// refused is the error of a request the connection does not allow at all.
func (c *call) refused(d *auth.ConnectorDenied) error {
	if d.Scope == "" { // no permission would help
		c.denied = true
		return errors.New(d.Msg + ": do not retry")
	}
	return c.deniedError(d.Msg)
}

// connectorRefusal reports whether a 403 comes from the connection's grant
// rather than the user's own role.
func connectorRefusal(r *response, detail string) bool {
	if strings.Contains(r.header.Get("WWW-Authenticate"), "insufficient_scope") {
		return true
	}
	d := strings.ToLower(detail)
	return strings.Contains(d, "connection") || strings.Contains(d, "connector") ||
		strings.Contains(d, "access token")
}
