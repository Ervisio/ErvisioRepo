package webhooks

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/netguard"
)

// guard decides which addresses hooks may reach (internal/netguard).
type guard struct{ *netguard.Guard }

func newGuard(allowPrivate bool, cidrs []string) (*guard, error) {
	g, err := netguard.New(allowPrivate, cidrs)
	if err != nil {
		return nil, fmt.Errorf("webhooks.%w", err)
	}
	return &guard{g}, nil
}

// checkURL validates a hook URL. A literal address or a local host name is
// rejected early; names are checked again on every connection.
func (g *guard) checkURL(raw string) error {
	if len(raw) > 2048 {
		return invalid("url is longer than 2048 characters")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return invalid("url must be an absolute http or https URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return invalid("url must use http or https")
	}
	if u.User != nil {
		return invalid("url must not contain credentials")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return invalid("url must not contain a fragment")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return invalid("url has no host")
	}
	if g.AllowPrivate() {
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return invalid("url must not point to the local host")
	}
	if a, err := netip.ParseAddr(host); err == nil && !g.Permits(a) {
		return invalid("url points to a non-public address (see webhooks.allow_private and webhooks.allowed_cidrs)")
	}
	return nil
}

// newClient builds the HTTP client of the deliveries: no proxy, no
// redirects, the guard on every dial and the configured timeout on the
// whole attempt.
func newClient(g *guard, timeout time.Duration) *http.Client {
	return g.Client(timeout, 0)
}
