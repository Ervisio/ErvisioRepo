package auth

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"
)

// ParseTrustedProxies parses server.trusted_proxies.
func ParseTrustedProxies(cidrs []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("trusted proxy %q: %w", c, err)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// ClientIP returns the address of the client. X-Forwarded-For is honoured
// only while the hop that added it is a trusted proxy, walking from the
// right, so a client cannot spoof its address by sending the header.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap()
	if !isTrusted(addr, trusted) {
		return addr.String()
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		addr = hop.Unmap()
		if !isTrusted(addr, trusted) {
			break
		}
	}
	return addr.String()
}

// UntrustedProxy is a private peer that forwards client addresses without
// being listed in server.trusted_proxies: every visitor behind it looks like
// one address, so they share the sign-in limits.
type UntrustedProxy struct {
	Peer string
	// Suggested is the CIDR to add to server.trusted_proxies.
	Suggested string
	SeenAt    time.Time
}

// ProxyWatch remembers the last untrusted proxy seen, to warn the admins.
// The zero value is ready to use; a nil *ProxyWatch records nothing.
type ProxyWatch struct {
	last atomic.Pointer[UntrustedProxy]
}

// proxyWatchTTL is how long a sighting stays worth a warning.
const proxyWatchTTL = 24 * time.Hour

// Last returns the last untrusted proxy seen in the past day.
func (w *ProxyWatch) Last() (UntrustedProxy, bool) {
	if w == nil {
		return UntrustedProxy{}, false
	}
	p := w.last.Load()
	if p == nil || time.Since(p.SeenAt) > proxyWatchTTL {
		return UntrustedProxy{}, false
	}
	return *p, true
}

// See records the peer of r when it is private, forwards a client address
// and is not trusted. A public peer sending the header is just a client
// making it up.
func (w *ProxyWatch) See(r *http.Request, trusted []netip.Prefix) {
	if w == nil || r.Header.Get("X-Forwarded-For") == "" {
		return
	}
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return
	}
	a := ap.Addr().Unmap().WithZone("")
	if !a.IsPrivate() && !a.IsLoopback() || isTrusted(a, trusted) {
		return
	}
	if p := w.last.Load(); p != nil && p.Peer == a.String() && time.Since(p.SeenAt) < time.Minute {
		return
	}
	w.last.Store(&UntrustedProxy{Peer: a.String(), Suggested: suggestedProxy(a), SeenAt: time.Now()})
}

// suggestedProxy is the CIDR to trust for a peer: the address alone, except
// in the default Docker pool (172.16.0.0/12), where a container gets a new
// address of its /16 network at every start.
func suggestedProxy(a netip.Addr) string {
	bits := a.BitLen()
	if netip.PrefixFrom(netip.AddrFrom4([4]byte{172, 16, 0, 0}), 12).Contains(a) {
		bits = 16
	}
	return netip.PrefixFrom(a, bits).Masked().String()
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
