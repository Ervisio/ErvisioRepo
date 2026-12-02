package remotes

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// knownHosts maps the public hosts of the providers.
var knownHosts = map[string]string{
	"github.com":      ProviderGitHub,
	"gitlab.com":      ProviderGitLab,
	"codeberg.org":    ProviderGitea,
	"gitea.com":       ProviderGitea,
	"sourceforge.net": ProviderSourceForge,
	"git.code.sf.net": ProviderSourceForge,
}

// providerOfHost recognizes a provider by its host alone.
func providerOfHost(host string) string {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if p, ok := knownHosts[host]; ok {
		return p
	}
	if strings.HasSuffix(host, ".sourceforge.net") || strings.HasSuffix(host, ".sf.net") {
		return ProviderSourceForge
	}
	return ""
}

const (
	probeTimeout = 5 * time.Second
	probeTTL     = time.Hour
)

type probed struct {
	provider string
	at       time.Time
}

var probeCache sync.Map // host -> probed

// Detect returns the provider of the remote u: hint when it names one,
// the provider of a known host, or else what the server answers on the
// version endpoints of the GitLab (/api/v4/version) and Gitea or Forgejo
// (/api/v1/version) APIs and on the GitHub Enterprise meta endpoint; plain
// "git" when none answers. The probes go through the address guard and
// their result is kept for an hour.
func (s *Service) Detect(ctx context.Context, u URL, hint string) string {
	for _, p := range Providers {
		if hint == p {
			return p
		}
	}
	if p := providerOfHost(u.Host); p != "" {
		return p
	}
	if v, ok := probeCache.Load(u.Host); ok && time.Since(v.(probed).at) < probeTTL {
		return v.(probed).provider
	}
	p := s.probe(ctx, u.WebBase())
	probeCache.Store(u.Host, probed{provider: p, at: time.Now()})
	return p
}

func (s *Service) probe(ctx context.Context, base string) string {
	c := s.guard.Client(probeTimeout, 0)
	get := func(path string) (int, map[string]any) {
		ctx, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err != nil {
			return 0, nil
		}
		req.Header.Set("Accept", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			return 0, nil
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if json.Unmarshal(data, &body) != nil {
			body = nil
		}
		return resp.StatusCode, body
	}
	if code, body := get("/api/v1/version"); code == http.StatusOK && body["version"] != nil {
		return ProviderGitea
	}
	if code, body := get("/api/v4/version"); body != nil && (code == http.StatusOK && body["version"] != nil ||
		code == http.StatusUnauthorized && body["message"] != nil) {
		return ProviderGitLab
	}
	if code, body := get("/api/v3/meta"); code == http.StatusOK && body != nil &&
		(body["installed_version"] != nil || body["verifiable_password_authentication"] != nil) {
		return ProviderGitHub
	}
	return ProviderGit
}
