package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// cspNoncePlaceholder is written into index.html by Vite (html.cspNonce in
// web/vite.config.ts) and replaced with a fresh nonce on every response.
const cspNoncePlaceholder = "__EREPO_CSP_NONCE__"

// assetsDir holds the files Vite names after their content.
const assetsDir = "assets/"

// spaContentSecurityPolicy is contentSecurityPolicy for index.html: style-src
// also accepts the response nonce, which the SPA hands to the libraries that
// inject <style> tags at runtime (Radix scroll lock and select viewport).
// Scripts stay limited to 'self', and inline style attributes in markup stay
// blocked; styles set through the CSSOM (React style props) are not subject
// to style-src.
func spaContentSecurityPolicy(nonce string) string {
	return strings.Replace(contentSecurityPolicy, "style-src 'self'", "style-src 'self' 'nonce-"+nonce+"'", 1)
}

func newNonce() (string, error) {
	var b [18]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b[:]), nil
}

const missingSPA = "ErvisioRepo: the web UI has not been built.\n\n" +
	"Run `make web` and rebuild the server, or use the Vite dev server (`make dev`).\n"

// spaHandler serves the embedded SPA: existing files as they are, and
// index.html, completed for the page (spaPages), for every other path, so
// that client-side routes work on reload. Page paths may end with anything
// that looks like a file name (a release tag, a repository called some.js):
// only a missing asset and a missing file at the root are not pages.
func spaHandler(d Deps) http.Handler {
	fsys := d.Web
	if !d.HasIndex {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(missingSPA))
		})
	}
	files := http.FileServerFS(fsys)
	index, indexErr := fs.ReadFile(fsys, "index.html")
	pages := newSPAPages(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if containsDotDot(r.URL.Path) {
			http.Error(w, "invalid URL path", http.StatusBadRequest)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" && !strings.HasPrefix(name, ".") {
			if st, err := fs.Stat(fsys, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, assetsDir) {
					// Vite puts content hashes in asset file names.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					if serveCompressed(w, r, fsys, name) {
						return
					}
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// User and organization names have no dot, so a file name at the
		// root (robots.txt, favicon.ico, .well-known) is not a profile.
		if strings.HasPrefix(name, assetsDir) || strings.HasPrefix(name, ".") || !strings.Contains(name, "/") && path.Ext(name) != "" && name != "index.html" {
			http.NotFound(w, r)
			return
		}
		if page, ok := cloneURLPage(name); ok {
			http.Redirect(w, r, page, http.StatusFound) //nolint:gosec // two validated names on this host
			return
		}
		if indexErr != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		serveIndex(w, r, index, pages.view(r))
	})
}

// serveCompressed sends the copy of an asset compressed at build time
// (precompress in web/vite.config.ts) that the client accepts, Brotli
// first. It reports false when there is none, or for a range.
func serveCompressed(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) bool {
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	if r.Header.Get("Range") != "" {
		return false
	}
	for _, enc := range []struct{ coding, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
		if !acceptsEncoding(r.Header.Get("Accept-Encoding"), enc.coding) {
			continue
		}
		f, err := fsys.Open(name + enc.ext)
		if err != nil {
			continue
		}
		defer func() { _ = f.Close() }()
		st, err := f.Stat()
		if err != nil {
			return false
		}
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		h.Set("Content-Type", ct)
		h.Set("Content-Encoding", enc.coding)
		h.Set("Content-Length", strconv.FormatInt(st.Size(), 10))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, f)
		}
		return true
	}
	return false
}

// acceptsEncoding reports whether an Accept-Encoding header names coding
// without refusing it (q=0).
func acceptsEncoding(header, coding string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), coding) {
			continue
		}
		q, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
		v, err := strconv.ParseFloat(q, 64)
		return !ok || err != nil || v > 0
	}
	return false
}

// serveIndex writes index.html with a per-response CSP nonce and what view
// adds to it.
func serveIndex(w http.ResponseWriter, r *http.Request, index []byte, view spaView) {
	h := w.Header()
	// Revalidate on every load; without validators that refetches the page
	// and so a fresh nonce. The page names what this visitor may open.
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Vary", "Cookie, Accept-Language")
	body := index
	if bytes.Contains(body, []byte(cspNoncePlaceholder)) {
		nonce, err := newNonce()
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		body = bytes.ReplaceAll(body, []byte(cspNoncePlaceholder), []byte(nonce))
		h.Set("Content-Security-Policy", spaContentSecurityPolicy(nonce))
	}
	// After the nonce: what view adds holds text written by users.
	body = view.apply(body)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	status := http.StatusOK
	if view.missing {
		status = http.StatusNotFound
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body) //nolint:gosec // view escapes what it adds
	}
}

// cloneURLPage returns the page of a repository whose clone URL
// (<owner>/<name>.git) was opened in a browser. Both names are validated, so
// that the redirect cannot leave this host ("/\\host/x").
func cloneURLPage(path string) (string, bool) {
	repo, ok := strings.CutSuffix(path, ".git")
	if !ok {
		return "", false
	}
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || git.ValidateRepoName(owner) != nil || git.ValidateRepoName(name) != nil {
		return "", false
	}
	return "/" + owner + "/" + name, true
}

// containsDotDot reports whether p has a ".." segment (as net/http does).
func containsDotDot(p string) bool {
	if !strings.Contains(p, "..") {
		return false
	}
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return true
		}
	}
	return false
}
