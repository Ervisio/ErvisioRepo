// Package unlicense gates the private worker with a live ErvisioRepo session.
package unlicense

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

const (
	host         = "unlicense.ervisio.app"
	origin       = "https://" + host
	home         = "https://ervisio.app/"
	authorize    = "/-/unlicense/authorize"
	callback     = "/-/callback"
	proofCookie  = "__Host-unlicense-proof"
	accessCookie = "__Host-unlicense-access"
)

type gateway struct {
	repositories *repos.Service
	browse       *gitbrowse.Service
	q            *dbgen.Queries
	sessions     *auth.Sessions
	repo         *url.URL
	target       *url.URL
	secret       string
	aead         cipher.AEAD
}

// Wrap reserves the tool host even when no backend has been configured.
func Wrap(next http.Handler, q *dbgen.Queries, sessions *auth.Sessions, publicURL, upstream, secret string, master []byte, repositories *repos.Service, browse *gitbrowse.Service) (http.Handler, error) {
	repo, err := url.Parse(publicURL)
	if err != nil {
		return nil, fmt.Errorf("unlicense public URL: %w", err)
	}
	g := &gateway{q: q, sessions: sessions, repo: repo, secret: secret, repositories: repositories, browse: browse}
	if upstream != "" {
		u, e := url.Parse(upstream)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
			(u.Scheme != "https" && (u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "::1"))) ||
			repo.Scheme != "https" || repo.Host == host || len(secret) < 32 {
			return nil, errors.New("unlicense requires HTTPS public URL, private loopback or TLS backend and at least 32 bytes of proxy secret")
		}
		g.target = u
		if len(master) > 0 {
			key, e := hkdf.Key(sha256.New, master, nil, "ervisio-repo unlicense provider v1", 32)
			if e != nil {
				return nil, e
			}
			block, e := aes.NewCipher(key)
			if e != nil {
				return nil, e
			}
			g.aead, e = cipher.NewGCMWithRandomNonce(block)
			if e != nil {
				return nil, e
			}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := strings.TrimSuffix(strings.ToLower(r.Host), ":443")
		if h != host && (r.URL.Path != authorize || h != strings.TrimSuffix(strings.ToLower(repo.Host), ":443")) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		if g.target == nil {
			redirect(w, home)
			return
		}
		if h != host {
			g.issue(w, r)
			return
		}
		g.serve(w, r)
	}), nil
}

func redirect(w http.ResponseWriter, target string) {
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusSeeOther)
}

func cookie(w http.ResponseWriter, name, value string, seconds int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: seconds})
}

func readCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || !auth.ValidTokenFormat(c.Value) {
		return ""
	}
	return c.Value
}

// Only the repository host ever receives the primary cookie.
func (g *gateway) issue(w http.ResponseWriter, r *http.Request) {
	challenge := r.URL.Query().Get("challenge")
	if r.Method != http.MethodGet || !auth.ValidTokenFormat(challenge) {
		redirect(w, home)
		return
	}
	s, err := g.sessions.Lookup(r.Context(), auth.CookiesFor(g.repo.String()).Session(r))
	if err != nil {
		redirect(w, home)
		return
	}
	proof, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil {
		redirect(w, home)
		return
	}
	code, hash := auth.NewToken()
	n, err := g.q.StartUnlicense(r.Context(), dbgen.StartUnlicenseParams{SessionID: s.ID, ProofHash: proof, CodeHash: hash})
	if err != nil || n != 1 {
		redirect(w, home)
		return
	}
	redirect(w, origin+callback+"?code="+code)
}

func (g *gateway) redeem(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	proof := readCookie(r, proofCookie)
	cookie(w, proofCookie, "", -1)
	if r.Method != http.MethodGet || proof == "" || !auth.ValidTokenFormat(code) {
		redirect(w, home)
		return
	}
	token, hash := auth.NewToken()
	n, err := g.q.RedeemUnlicense(r.Context(), dbgen.RedeemUnlicenseParams{ProofHash: auth.HashToken(proof), CodeHash: auth.HashToken(code), AccessHash: hash})
	if err != nil || n != 1 {
		redirect(w, home)
		return
	}
	cookie(w, accessCookie, token, 0)
	redirect(w, origin+"/")
}

func (g *gateway) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == callback {
		g.redeem(w, r)
		return
	}
	token := readCookie(r, accessCookie)
	if token != "" {
		hash, err := g.q.UnlicenseSession(r.Context(), auth.HashToken(token))
		if err == nil {
			if s, e := g.sessions.LookupHash(r.Context(), hash); e == nil {
				g.forward(w, r, s)
				return
			}
		}
		cookie(w, accessCookie, "", -1)
	}
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		proof, hash := auth.NewToken()
		cookie(w, proofCookie, proof, 60)
		redirect(w, g.repo.Scheme+"://"+g.repo.Host+authorize+"?challenge="+base64.RawURLEncoding.EncodeToString(hash))
		return
	}
	redirect(w, home)
}

func (g *gateway) forward(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead &&
		(r.Method != http.MethodPost || r.Header.Get("Origin") != origin || r.Header.Get("X-Ervisio") != "1" || r.Header.Get("X-Ervisio-Account") != s.UserID.String()) {
		redirect(w, home)
		return
	}
	if r.URL.Path == "/api/ervisio/repositories" {
		if g.repositories == nil || r.Method != http.MethodGet {
			failure(w)
			return
		}
		g.listRepositories(w, r, s)
		return
	}
	if r.URL.Path == "/api/ervisio/archive" || r.URL.Path == "/api/ervisio/publish" {
		if r.Method != http.MethodPost || g.repositories == nil || g.browse == nil {
			failure(w)
			return
		}
		if r.URL.Path == "/api/ervisio/archive" {
			g.archive(w, r, s)
		} else {
			g.publish(w, r, s)
		}
		return
	}
	if r.URL.Path == "/api/theme" {
		g.theme(w, r, s)
		return
	}
	if r.URL.Path == "/api/account" {
		g.account(w, r, s)
		return
	}
	if r.URL.Path == "/api/credential" || r.URL.Path == "/api/claude/key" {
		g.credential(w, r, s)
		return
	}
	var credential string
	switch r.URL.Path {
	case "/api/claude/check", "/api/claude/models", "/api/models", "/api/analyze", "/api/queue", "/api/suggest":
		var err error
		credential, err = g.provider(r, s)
		if err != nil {
			failure(w)
			return
		}
	}
	proxy := httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(g.target)
		// Rebuild the header set. No browser cookie, forwarded identity, or PAT is passed through.
		p.Out.Header = make(http.Header)
		p.Out.Trailer = nil
		p.Out.Header.Set("Content-Type", p.In.Header.Get("Content-Type"))
		p.Out.Header.Set("X-Unlicense-Secret", g.secret)
		p.Out.Header.Set("X-Unlicense-User", s.UserID.String())
		if credential != "" {
			p.Out.Header.Set("X-Unlicense-Provider", credential)
		}
	}, ModifyResponse: func(resp *http.Response) error {
		resp.Header.Del("Set-Cookie")
		resp.Header.Set("Cache-Control", "private, no-store")
		if r.URL.Path == "/api/preferences" && resp.StatusCode == http.StatusOK && r.Method == http.MethodPost {
			return g.save(r, s, resp)
		}
		return nil
	}}
	proxy.ServeHTTP(w, r)
}
