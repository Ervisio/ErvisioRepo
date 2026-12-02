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
	"strings"
	"time"
)

const (
	apiTimeout = 30 * time.Second
	maxAPIBody = 32 << 20
)

// API is a small client of the REST API of a provider (GitHub, GitLab,
// Gitea and Forgejo), authenticated with the credential of the remote when
// it has one. The importers of non-git data of these providers (issues,
// merge requests, releases...) read the provider through it: Get and
// GetPage take paths relative to the API root.
type API struct {
	Provider string
	// Root is the API root (https://api.github.com, <host>/api/v4,
	// <host>/api/v1).
	Root string

	http *http.Client
	auth func(*http.Request)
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
	}
	return "", false
}

// API returns the API client of the remote; false for a provider without
// a supported API (plain Git, SourceForge).
func (r *Remote) API() (*API, bool) {
	root, ok := apiRoot(r.Provider, r.URL)
	if !ok {
		return nil, false
	}
	a := &API{Provider: r.Provider, Root: root, http: r.s.guard.Client(apiTimeout, 3)}
	kind, user, secret := r.Kind, r.username, r.secret
	switch {
	case kind == KindBasic:
		a.auth = func(req *http.Request) { req.SetBasicAuth(user, secret) }
	case kind == KindToken && r.Provider == ProviderGitea:
		a.auth = func(req *http.Request) { req.Header.Set("Authorization", "token "+secret) }
	case kind == KindToken:
		a.auth = func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+secret) }
	}
	return a, true
}

// Get reads path (relative to Root, with its query) into out.
func (a *API) Get(ctx context.Context, path string, out any) error {
	_, err := a.GetPage(ctx, path, out)
	return err
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// GetPage reads one page of a list into out and returns the path of the
// next page ("" on the last one), from the Link header the three
// providers send.
func (a *API) GetPage(ctx context.Context, path string, out any) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Root+path, nil)
	if err != nil {
		return "", fmt.Errorf("remote API request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if a.Provider == ProviderGitHub {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	if a.auth != nil {
		a.auth(req)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL may be long; the host is known to the caller
		}
		return "", fmt.Errorf("remote API: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBody))
	if err != nil {
		return "", fmt.Errorf("remote API: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var body struct {
			Message any `json:"message"`
		}
		_ = json.Unmarshal(data, &body)
		msg, _ := body.Message.(string)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return "", &APIError{Status: resp.StatusCode, Message: msg}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return "", fmt.Errorf("remote API response: %w", err)
		}
	}
	m := nextLink.FindStringSubmatch(resp.Header.Get("Link"))
	if m == nil {
		return "", nil
	}
	next, ok := strings.CutPrefix(m[1], a.Root)
	if !ok {
		return "", errors.New("remote API: the next page is on another server")
	}
	return next, nil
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
