// Package netguard keeps outgoing connections made on behalf of users
// (webhooks, imports, links to other Git servers) away from the private
// network of the server: loopback, private, link-local, CGNAT and the
// other special-purpose ranges are refused unless the admin allows them.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked is returned for a destination the guard does not permit.
var ErrBlocked = errors.New("destination address is not allowed")

// extraBlocked are special-purpose ranges that the netip predicates do not
// cover (RFC 6890 and friends): CGNAT, "this network", IETF protocol
// assignments, documentation, benchmarking, reserved, NAT64, discard-only,
// 6to4 and documentation IPv6.
var extraBlocked = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "255.255.255.255/32",
		"64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001:db8::/32", "2002::/16",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Guard decides which addresses outgoing connections may reach.
type Guard struct {
	allowPrivate bool
	allowed      []netip.Prefix
}

// New builds a guard. allowPrivate lets every address through; cidrs are
// non-public networks that stay reachable when it is off.
func New(allowPrivate bool, cidrs []string) (*Guard, error) {
	g := &Guard{allowPrivate: allowPrivate}
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("allowed_cidrs %q: %w", c, err)
		}
		g.allowed = append(g.allowed, p.Masked())
	}
	return g, nil
}

// AllowPrivate reports whether every address is permitted.
func (g *Guard) AllowPrivate() bool { return g.allowPrivate }

// CIDRs returns the non-public networks the guard lets through.
func (g *Guard) CIDRs() []string {
	out := make([]string, len(g.allowed))
	for i, p := range g.allowed {
		out[i] = p.String()
	}
	return out
}

// Public reports whether a is a global unicast address of the public
// Internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() || !a.IsGlobalUnicast() {
		return false
	}
	for _, p := range extraBlocked {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Permits reports whether a connection to a is allowed.
func (g *Guard) Permits(a netip.Addr) bool {
	a = a.Unmap()
	if g.allowPrivate || Public(a) {
		return true
	}
	for _, p := range g.allowed {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Control runs after DNS resolution, right before each connect (as
// net.Dialer.Control): checking the resolved address here, not the host
// name, defeats DNS rebinding.
func (g *Guard) Control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("dial %s: %w", address, err)
	}
	if !g.Permits(ap.Addr()) {
		return fmt.Errorf("dial %s: %w", ap.Addr(), ErrBlocked)
	}
	return nil
}

// CheckHost refuses early a host name that obviously points to the local
// host, or a literal address the guard does not permit. Names are checked
// again when they are resolved.
func (g *Guard) CheckHost(host string) error {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "" {
		return fmt.Errorf("empty host: %w", ErrBlocked)
	}
	if g.allowPrivate {
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("%s: %w", host, ErrBlocked)
	}
	if a, err := netip.ParseAddr(host); err == nil && !g.Permits(a) {
		return fmt.Errorf("%s: %w", a, ErrBlocked)
	}
	return nil
}

// Resolve returns the addresses of host, all of which the guard permits:
// one forbidden address refuses the host, so that a client resolving the
// name again cannot be steered to it.
func (g *Guard) Resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if err := g.CheckHost(host); err != nil {
		return nil, err
	}
	host = strings.Trim(host, "[]")
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap()}, nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve %s: %w", host, err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("resolve %s: no address", host)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		a = a.Unmap()
		if !g.Permits(a) {
			return nil, fmt.Errorf("%s resolves to %s: %w", host, a, ErrBlocked)
		}
		out = append(out, a)
	}
	return out, nil
}

// Dialer returns a dialer that applies the guard to every connection.
func (g *Guard) Dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, Control: g.Control}
}

// Client builds an HTTP client that applies the guard on every dial, uses
// no proxy (it would bypass the address check) and bounds the whole
// request with timeout. It follows at most redirects redirects; with 0 the
// redirect itself is the response.
func (g *Guard) Client(timeout time.Duration, redirects int) *http.Client {
	t := &http.Transport{
		Proxy:                 nil,
		DialContext:           g.Dialer(timeout).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          50,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{
		Transport: t,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > redirects {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}
