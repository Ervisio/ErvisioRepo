package remotes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
)

const (
	apiTimeout = 30 * time.Second
	maxAPIBody = 32 << 20
	// A rate-limited or unavailable API is waited for at most maxRateWait
	// at a time and apiRetries times per request.
	maxRateWait = 15 * time.Minute
	apiRetries  = 6
	// sourceForgeAPI is the REST API (Allura) of SourceForge.
	sourceForgeAPI = "https://sourceforge.net/rest"
)

// API is a small client of the REST API of a provider (GitHub, GitLab,
// Gitea and Forgejo, SourceForge), authenticated with the credential of
// the remote when it has one. The importers of non-git data of these
// providers (issues, merge requests, releases...) read the provider
// through it: Get and GetPage take paths relative to the API root. Rate
// limits (429, Retry-After, the RateLimit headers of GitLab and GitHub)
// are waited for, and the request sent again.
type API struct {
	Provider string
	// Root is the API root (https://api.github.com, <host>/api/v4,
	// <host>/api/v1, https://sourceforge.net/rest).
	Root string

	http *http.Client
	auth func(*http.Request)
	// guard builds the download client.
	newClient func(timeout time.Duration, redirects int) *http.Client
	sleep     func(ctx context.Context, d time.Duration) error
}

// APIError is a non-2xx answer of a provider API.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("remote API: HTTP %d", e.Status)
	}
	return fmt.Sprintf("remote API: HTTP %d: %s", e.Status, e.Message)
}

// NotFound reports whether err is a 404 of a provider API.
func NotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// apiRoot is the REST root of a provider on the host of u.
func apiRoot(provider string, u URL) (string, bool) {
	base := u.WebBase()
	switch provider {
	case ProviderGitHub:
		if strings.EqualFold(u.Host, "github.com") {
			return "https://api.github.com", true
		}
		return base + "/api/v3", true
	case ProviderGitLab:
		return base + "/api/v4", true
	case ProviderGitea:
		return base + "/api/v1", true
	case ProviderSourceForge:
		return sourceForgeAPI, true
	}
	return "", false
}

// API returns the API client of the remote; false for a provider without
// a supported API (plain Git).
func (r *Remote) API() (*API, bool) {
	root, ok := apiRoot(r.Provider, r.URL)
	if !ok {
		return nil, false
	}
	a := &API{Provider: r.Provider, Root: root, newClient: r.s.client, sleep: sleep}
	a.http = a.newClient(apiTimeout, 3)
	kind, user, secret := r.Kind, r.username, r.secret
	if r.Provider == ProviderSourceForge && kind != KindToken {
		// The SourceForge API takes OAuth bearer tokens only; public
		// projects are read anonymously.
		kind = ""
	}
	switch {
	case kind == KindBasic && r.Provider == ProviderGitLab:
		// The GitLab API takes no password: the "password" of a basic
		// credential is an access token.
		a.auth = func(req *http.Request) { req.Header.Set("PRIVATE-TOKEN", secret) }
	case kind == KindBasic:
		a.auth = func(req *http.Request) { req.SetBasicAuth(user, secret) }
	case kind == KindToken && r.Provider == ProviderGitea:
		a.auth = func(req *http.Request) { req.Header.Set("Authorization", "token "+secret) }
	case kind == KindToken:
		// Personal, project and group access tokens of GitLab, OAuth
		// tokens and the tokens of GitHub all work as bearer tokens.
		a.auth = func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+secret) }
	}
	return a, true
}

// client is the HTTP client of the requests to remotes: the address
// guard on every connection, redirects included, and no credential
// header past a redirect to another host (net/http drops Authorization
// itself, not PRIVATE-TOKEN).
func (s *Service) client(timeout time.Duration, redirects int) *http.Client {
	c := s.guard.Client(timeout, redirects)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > redirects {
			return http.ErrUseLastResponse
		}
		if !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			req.Header.Del("Authorization")
			req.Header.Del("PRIVATE-TOKEN")
		}
		return nil
	}
	return c
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Get reads path (relative to Root, with its query) into out.
func (a *API) Get(ctx context.Context, path string, out any) error {
	_, err := a.GetPage(ctx, path, out)
	return err
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// GetPage reads one page of a list into out and returns the path of the
// next page ("" on the last one), from the Link header GitHub, GitLab and
// Gitea send.
func (a *API) GetPage(ctx context.Context, path string, out any) (string, error) {
	next, _, err := a.getPage(ctx, path, out)
	return next, err
}

// getPage is GetPage that also returns the headers of the answer.
func (a *API) getPage(ctx context.Context, path string, out any) (string, http.Header, error) {
	data, hdr, err := a.get(ctx, path)
	if err != nil {
		return "", nil, err
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return "", nil, fmt.Errorf("remote API response: %w", err)
		}
	}
	m := nextLink.FindStringSubmatch(hdr.Get("Link"))
	if m == nil {
		return "", hdr, nil
	}
	next, ok := strings.CutPrefix(m[1], a.Root)
	if !ok {
		return "", nil, errors.New("remote API: the next page is on another server")
	}
	return next, hdr, nil
}

// get sends a GET of path and returns the body of the 2xx answer and its
// headers. A rate limit or a passing failure of the server (502, 503,
// 504) is waited for and the request sent again.
func (a *API) get(ctx context.Context, path string) ([]byte, http.Header, error) {
	for attempt := 0; ; attempt++ {
		data, hdr, status, err := a.once(ctx, path)
		if err != nil {
			return nil, nil, err
		}
		if status >= 200 && status <= 299 {
			return data, hdr, nil
		}
		msg := apiMessage(data)
		wait, again := retryAfter(status, hdr, msg, attempt)
		if !again || attempt+1 >= apiRetries {
			return nil, nil, &APIError{Status: status, Message: msg}
		}
		if wait > maxRateWait {
			return nil, nil, &APIError{Status: status, Message: "rate limit exceeded until " +
				time.Now().Add(wait).UTC().Format(time.RFC3339)}
		}
		if err := waitFor(ctx, a.sleep, a.Provider, status, wait); err != nil {
			return nil, nil, fmt.Errorf("remote API: %w", err)
		}
	}
}

// waitFor sleeps d before a request is sent again; a wait for a rate
// limit (429, 403) is shown in the progress of the import that waits.
func waitFor(ctx context.Context, sleep func(context.Context, time.Duration) error, provider string, status int, d time.Duration) error {
	if status == http.StatusTooManyRequests || status == http.StatusForbidden {
		defer importprogress.From(ctx).Wait(provider, time.Now().Add(d))()
	}
	return sleep(ctx, d)
}

// once sends one GET of path.
func (a *API) once(ctx context.Context, path string) ([]byte, http.Header, int, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Root+path, nil)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("remote API request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ErvisioRepo")
	if a.Provider == ProviderGitHub {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	if a.auth != nil {
		a.auth(req)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("remote API: %w", urlError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBody))
	if err != nil {
		return nil, nil, 0, fmt.Errorf("remote API: %w", err)
	}
	return data, resp.Header, resp.StatusCode, nil
}

// urlError drops the URL of a transport error: it may be long, and the
// host is known to the caller.
func urlError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func apiMessage(data []byte) string {
	var body struct {
		Message any `json:"message"`
		Error   any `json:"error"`
	}
	_ = json.Unmarshal(data, &body)
	msg, _ := body.Message.(string)
	if msg == "" {
		msg, _ = body.Error.(string)
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

// retryAfter reports whether an answer is worth waiting for and how long:
// a rate limit (429, or 403 with no request left) until Retry-After or the
// reset time of the RateLimit headers (GitLab) or X-RateLimit headers
// (GitHub, Gitea), a passing failure of the server with a growing pause.
func retryAfter(status int, hdr http.Header, msg string, attempt int) (time.Duration, bool) {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		if d, ok := retryHeader(hdr); ok {
			return d, true
		}
		return time.Duration(2<<attempt) * time.Second, true
	case http.StatusTooManyRequests, http.StatusForbidden:
	default:
		return 0, false
	}
	if d, ok := retryHeader(hdr); ok {
		return d, true
	}
	for _, p := range []string{"RateLimit-", "X-RateLimit-"} {
		if hdr.Get(p+"Remaining") != "0" {
			continue
		}
		if n, err := strconv.ParseInt(hdr.Get(p+"Reset"), 10, 64); err == nil && n > 0 {
			return max(time.Until(time.Unix(n, 0))+time.Second, time.Second), true
		}
		return time.Minute, true
	}
	if status == http.StatusTooManyRequests || strings.Contains(strings.ToLower(msg), "rate limit") {
		return time.Minute, true
	}
	return 0, false
}

// retryHeader reads Retry-After: seconds or an HTTP date.
func retryHeader(hdr http.Header) (time.Duration, bool) {
	v := strings.TrimSpace(hdr.Get("Retry-After"))
	if v == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return time.Duration(n)*time.Second + time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t)+time.Second, time.Second), true
	}
	return 0, false
}

// Each GETs path, a list endpoint, and every following page (Link
// rel="next"), and calls fn on each element in order. The page size of
// the provider is added when path sets none (per_page for GitHub and
// GitLab, limit for Gitea).
func Each[T any](ctx context.Context, a *API, path string, fn func(T) error) error {
	return each(ctx, a, path, nil, fn)
}

// EachProgress is Each for the main list of a phase of an import: the
// count the provider announces with the first page (X-Total on GitLab,
// X-Total-Count on Gitea) is the total of the phase, and every element
// counts as done once fn returned.
func EachProgress[T any](ctx context.Context, a *API, path string, fn func(T) error) error {
	tr := importprogress.From(ctx)
	first := true
	return each(ctx, a, path, func(hdr http.Header) {
		if !first {
			return
		}
		first = false
		for _, h := range []string{"X-Total", "X-Total-Count"} {
			if n, err := strconv.ParseInt(hdr.Get(h), 10, 64); err == nil && n >= 0 {
				tr.Total(n)
				return
			}
		}
	}, func(v T) error {
		defer tr.Add(1)
		return fn(v)
	})
}

// each runs Each, with page called on the headers of every page.
func each[T any](ctx context.Context, a *API, path string, page func(http.Header), fn func(T) error) error {
	next := path
	param := "per_page=100"
	if a.Provider == ProviderGitea {
		param = "limit=50"
	}
	if name, _, _ := strings.Cut(param, "="); !strings.Contains(path, name+"=") {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		next = path + sep + param
	}
	for next != "" {
		var items []T
		var hdr http.Header
		var err error
		if next, hdr, err = a.getPage(ctx, next, &items); err != nil {
			return err
		}
		if page != nil {
			page(hdr)
		}
		for _, v := range items {
			if err := fn(v); err != nil {
				return err
			}
		}
	}
	return nil
}

// Download streams the file at rawURL (an absolute http or https URL: a
// release asset, an upload) to fn with its size (-1 when the server does
// not announce it). The credential of the API goes only to the host of
// the API root; other hosts (object storage, a CDN) get none, and neither
// does a redirect to another host. The address guard applies to every
// connection. The transfer has no overall timeout besides ctx.
func (a *API) Download(ctx context.Context, rawURL string, fn func(body io.Reader, size int64) error) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		return errors.New("remote API: invalid download URL")
	}
	root, err := url.Parse(a.Root)
	if err != nil {
		return fmt.Errorf("remote API root: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("remote download request: %w", err)
	}
	req.Header.Set("User-Agent", "ErvisioRepo")
	if a.auth != nil && u.Scheme == "https" && strings.EqualFold(u.Host, root.Host) {
		a.auth(req)
	}
	c := a.newClient(time.Minute, 5)
	c.Timeout = 0
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("remote download: %w", urlError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{Status: resp.StatusCode}
	}
	return fn(resp.Body, resp.ContentLength)
}

// CheckAuth checks that the API accepts the credential (the current user
// endpoint of the provider).
func (a *API) CheckAuth(ctx context.Context) error {
	return a.Get(ctx, "/user", nil)
}

// RepoInfo is what the provider says about a repository.
type RepoInfo struct {
	FullName      string
	Description   string
	DefaultBranch string
	WebURL        string
	Private       bool
	Archived      bool
	Fork          bool
	// ParentURL is the clone URL (https) of the repository it was forked
	// from, for forks whose parent the provider names.
	ParentURL string
	// ParentFullName is the path of that repository on the provider.
	ParentFullName string
}

// Repo reads the repository of the remote from the provider API: its
// description, visibility, default branch and the parent of a fork.
func (r *Remote) Repo(ctx context.Context) (RepoInfo, error) {
	a, ok := r.API()
	if !ok {
		return RepoInfo{}, errors.ErrUnsupported
	}
	path := r.URL.RepoPath()
	switch r.Provider {
	case ProviderSourceForge:
		return RepoInfo{}, errors.ErrUnsupported
	case ProviderGitLab:
		var p struct {
			PathWithNamespace string `json:"path_with_namespace"`
			Description       string `json:"description"`
			DefaultBranch     string `json:"default_branch"`
			WebURL            string `json:"web_url"`
			Visibility        string `json:"visibility"`
			Archived          bool   `json:"archived"`
			ForkedFrom        *struct {
				PathWithNamespace string `json:"path_with_namespace"`
				HTTPURL           string `json:"http_url_to_repo"`
			} `json:"forked_from_project"`
		}
		if err := a.Get(ctx, "/projects/"+url.PathEscape(path), &p); err != nil {
			return RepoInfo{}, err
		}
		info := RepoInfo{FullName: p.PathWithNamespace, Description: p.Description, DefaultBranch: p.DefaultBranch,
			WebURL: p.WebURL, Private: p.Visibility != "public", Archived: p.Archived, Fork: p.ForkedFrom != nil}
		if p.ForkedFrom != nil {
			info.ParentURL, info.ParentFullName = p.ForkedFrom.HTTPURL, p.ForkedFrom.PathWithNamespace
		}
		return info, nil
	default: // GitHub, Gitea and Forgejo share the shape
		owner, name := r.URL.OwnerName()
		var p struct {
			FullName      string `json:"full_name"`
			Description   string `json:"description"`
			DefaultBranch string `json:"default_branch"`
			HTMLURL       string `json:"html_url"`
			Private       bool   `json:"private"`
			Internal      bool   `json:"internal"`
			Visibility    string `json:"visibility"`
			Archived      bool   `json:"archived"`
			Fork          bool   `json:"fork"`
			Parent        *struct {
				FullName string `json:"full_name"`
				CloneURL string `json:"clone_url"`
			} `json:"parent"`
		}
		if err := a.Get(ctx, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(strings.TrimSuffix(name, ".git")), &p); err != nil {
			return RepoInfo{}, err
		}
		info := RepoInfo{FullName: p.FullName, Description: p.Description, DefaultBranch: p.DefaultBranch,
			WebURL: p.HTMLURL, Private: p.Private || p.Internal || p.Visibility == "internal", Archived: p.Archived, Fork: p.Fork}
		if p.Parent != nil {
			info.ParentURL, info.ParentFullName = p.Parent.CloneURL, p.Parent.FullName
		}
		return info, nil
	}
}
