package auth

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Cookie base names. On a secure origin they carry the __Host- prefix, which
// the browser accepts only with Secure, Path=/ and no Domain.
const (
	SessionCookie = "erepo_session"
	// DeviceCookie holds the tokens of the accounts that trust this browser.
	DeviceCookie = "erepo_device"
	CSRFCookie   = "erepo_csrf"
	// CSRFHeader carries the CSRF token on unsafe requests.
	CSRFHeader = "X-CSRF-Token"
	// SessionHeader says on every answer to a caller without an access token
	// whether it was signed in ("active") or not ("none").
	SessionHeader = "X-Session"
)

// Cookies sets and reads the authentication cookies.
type Cookies struct {
	Secure bool
}

// CookiesFor derives the cookie settings from the public URL: Secure (and
// the __Host- prefix) on https and on loopback hosts, where browsers allow
// secure cookies over plain http.
func CookiesFor(publicURL string) Cookies {
	u, err := url.Parse(publicURL)
	if err != nil {
		return Cookies{}
	}
	if u.Scheme == "https" {
		return Cookies{Secure: true}
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return Cookies{Secure: true}
	}
	ip := net.ParseIP(host)
	return Cookies{Secure: ip != nil && ip.IsLoopback()}
}

func (c Cookies) name(base string) string {
	if c.Secure {
		return "__Host-" + base
	}
	return base
}

// SessionName and CSRFName are the cookie names in use.
func (c Cookies) SessionName() string { return c.name(SessionCookie) }

// CSRFName is the name of the CSRF cookie.
func (c Cookies) CSRFName() string { return c.name(CSRFCookie) }

// SetSession sets the session cookie, which expires with the session. A zero
// expires leaves it until the browser closes.
func (c Cookies) SetSession(w http.ResponseWriter, token string, expires time.Time) {
	ck := &http.Cookie{ //nolint:gosec // Secure follows the public URL scheme (CookiesFor)
		Name: c.SessionName(), Value: token, Path: "/", Secure: c.Secure, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
	if !expires.IsZero() {
		ck.Expires, ck.MaxAge = expires, max(1, int(time.Until(expires).Seconds()))
	}
	http.SetCookie(w, ck)
}

// maxDeviceTokens bounds the accounts that can trust one browser.
const maxDeviceTokens = 5

// SetDevice adds the token of a trusted device to the ones r already sent:
// each account that trusts this browser has its own.
func (c Cookies) SetDevice(w http.ResponseWriter, token string, others []string, expires time.Time) {
	tokens := append([]string{token}, others...)
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure follows the public URL scheme (CookiesFor)
		Name: c.name(DeviceCookie), Value: strings.Join(tokens[:min(len(tokens), maxDeviceTokens)], "."), Path: "/",
		Expires: expires, MaxAge: max(1, int(time.Until(expires).Seconds())), Secure: c.Secure, HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// Devices returns the trusted device tokens of r.
func (c Cookies) Devices(r *http.Request) []string {
	var out []string
	for _, t := range strings.SplitN(cookieValue(r, c.name(DeviceCookie)), ".", maxDeviceTokens+1) {
		if len(out) < maxDeviceTokens && ValidTokenFormat(t) {
			out = append(out, t)
		}
	}
	return out
}

// SetCSRF sets the CSRF cookie. It is readable by scripts, so that the SPA
// can echo it in the X-CSRF-Token header.
func (c Cookies) SetCSRF(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // script-readable by design; Secure follows the public URL
		Name: c.CSRFName(), Value: token, Path: "/", Secure: c.Secure, SameSite: http.SameSiteLaxMode,
	})
}

// ClearSession expires the session cookie.
func (c Cookies) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure follows the public URL scheme (CookiesFor)
		Name: c.SessionName(), Value: "", Path: "/", MaxAge: -1, Secure: c.Secure, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

// Session returns the session token of r, if any.
func (c Cookies) Session(r *http.Request) string { return cookieValue(r, c.SessionName()) }

// CSRF returns the CSRF cookie of r, if any.
func (c Cookies) CSRF(r *http.Request) string { return cookieValue(r, c.CSRFName()) }

func cookieValue(r *http.Request, name string) string {
	ck, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return ck.Value
}
