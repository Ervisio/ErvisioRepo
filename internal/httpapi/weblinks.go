package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/ghapi"
	"github.com/Ervisio/ErvisioRepo/internal/releases"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Addresses written like on GitHub that name a file, not a page: raw files,
// source archives, release downloads, the diff of a pull request. READMEs,
// scripts and the payloads this server sends (webhooks, GraphQL) use them.
// They redirect to the REST endpoint that serves the content, which checks
// the permission again. The GitHub addresses of pages (/blob, /tree, /pull,
// /compare) are routes of the SPA.
func mountWebLinks(r chi.Router, d Deps) {
	get := func(pattern string, h func(w http.ResponseWriter, req *http.Request, d Deps, api string)) {
		serve := func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Cache-Control", "private, no-cache")
			p, ok := streamPrincipal(w, req, "repo:read")
			if !ok {
				return
			}
			if to := movedLink(req, d, p); to != "" {
				http.Redirect(w, req, to, http.StatusFound) //nolint:gosec // a path on this host
				return
			}
			h(w, req, d, "/api/v1/repos/"+url.PathEscape(chi.URLParam(req, "owner"))+"/"+url.PathEscape(chi.URLParam(req, "name")))
		}
		// HEAD too: the SPA would answer it with the status of a page.
		r.With(d.Auth.LoadSession).Get("/{owner}/{name}"+pattern, serve)
		r.With(d.Auth.LoadSession).Head("/{owner}/{name}"+pattern, serve)
	}
	get("/raw/*", rawLink)
	get("/archive/*", archiveLink)
	get("/releases/download/*", releaseDownloadLink)
	get("/releases/latest/download/{file}", releaseDownloadLink)
	for _, kind := range []string{"/pull/", "/pulls/"} {
		get(kind+"{number:[0-9]+}.diff", pullTextLink)
		get(kind+"{number:[0-9]+}.patch", pullTextLink)
	}
}

// movedLink returns the same address under the new name of a repository that
// was renamed or transferred, "" for any other. The redirect of the REST API
// would lose the file.
func movedLink(req *http.Request, d Deps, p auth.Principal) string {
	if d.Repos == nil {
		return ""
	}
	_, err := d.Repos.Get(req.Context(), p, chi.URLParam(req, "owner"), chi.URLParam(req, "name"))
	var mv *repos.MovedError
	if !errors.As(err, &mv) {
		return ""
	}
	seg := strings.SplitN(req.URL.EscapedPath(), "/", 4) // "", owner, name, the rest
	return "/" + url.PathEscape(mv.Owner) + "/" + url.PathEscape(mv.Name) + "/" + seg[3]
}

// linkParam is a path parameter, decoded: chi matches the escaped path when
// it has escaped slashes.
func linkParam(req *http.Request, name string) string {
	v := chi.URLParam(req, name)
	if req.URL.RawPath == "" {
		return v
	}
	if s, err := url.PathUnescape(v); err == nil {
		return s
	}
	return v
}

// rawLink sends /raw/<ref>/<path> to the raw endpoint.
func rawLink(w http.ResponseWriter, req *http.Request, d Deps, api string) {
	repo, ok := browseStreamRepo(w, req, d, "")
	if !ok {
		return
	}
	rp, err := d.Browse.SplitRefPath(req.Context(), gitRepo(repo), linkParam(req, "*"))
	if err != nil {
		browseStreamFail(w, req, d, err, "")
		return
	}
	http.Redirect(w, req, api+"/raw?"+url.Values{"ref": {rp.Ref.Ref}, "path": {rp.Path}}.Encode(), http.StatusFound)
}

// archiveLink sends /archive/<ref>.zip and .tar.gz to the archive endpoint.
func archiveLink(w http.ResponseWriter, req *http.Request, _ Deps, api string) {
	ref := linkParam(req, "*")
	for ext, format := range map[string]string{".zip": "zip", ".tar.gz": "tar.gz", ".tgz": "tar.gz"} {
		if name, ok := strings.CutSuffix(ref, ext); ok && name != "" {
			http.Redirect(w, req, api+"/archive?"+url.Values{"ref": {name}, "format": {format}}.Encode(), http.StatusFound)
			return
		}
	}
	writeProblem(w, http.StatusNotFound, "archives end in .zip or .tar.gz")
}

// releaseDownloadLink sends /releases/download/<tag>/<file> and
// /releases/latest/download/<file> to the asset.
func releaseDownloadLink(w http.ResponseWriter, req *http.Request, d Deps, api string) {
	if d.Releases == nil {
		writeProblem(w, http.StatusServiceUnavailable, "releases are not available")
		return
	}
	p, _ := auth.PrincipalFrom(req.Context())
	owner, name := chi.URLParam(req, "owner"), chi.URLParam(req, "name")
	rel, file, err := linkedRelease(req, d, p, owner, name)
	if err != nil {
		streamFail(w, req, d, err)
		return
	}
	for _, a := range rel.Assets {
		if a.Name == file {
			http.Redirect(w, req, api+"/releases/"+rel.ID.String()+"/assets/"+a.ID.String()+"/download", http.StatusFound)
			return
		}
	}
	writeProblem(w, http.StatusNotFound, "the release has no such file")
}

func linkedRelease(req *http.Request, d Deps, p auth.Principal, owner, name string) (releases.Release, string, error) {
	if file := linkParam(req, "file"); file != "" {
		rel, err := d.Releases.Latest(req.Context(), p, owner, name)
		return rel, file, err
	}
	// A tag may contain slashes, a file name cannot.
	rest := linkParam(req, "*")
	i := strings.LastIndexByte(rest, '/')
	if i <= 0 {
		return releases.Release{}, "", releases.ErrNotFound
	}
	list, err := d.Releases.List(req.Context(), p, owner, name, rest[:i], 0, 1)
	if err == nil && len(list) == 0 {
		err = releases.ErrNotFound
	}
	if err != nil {
		return releases.Release{}, "", err
	}
	return list[0], rest[i+1:], nil
}

// pullTextLink answers /pull/<n>.diff and /pull/<n>.patch.
func pullTextLink(w http.ResponseWriter, req *http.Request, d Deps, _ string) {
	repo, ok := browseStreamRepo(w, req, d, "")
	if !ok {
		return
	}
	if d.Pulls == nil {
		writeProblem(w, http.StatusServiceUnavailable, "pull requests are not available")
		return
	}
	n, err := strconv.ParseInt(chi.URLParam(req, "number"), 10, 64)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "")
		return
	}
	p, _ := auth.PrincipalFrom(req.Context())
	body, err := pullText(req, d, p, repo, n)
	if errors.Is(err, ghapi.ErrDiffTooLarge) {
		writeProblem(w, http.StatusNotAcceptable, err.Error())
		return
	}
	if err != nil {
		resp, ferr := pullsFail(err, http.MethodGet, "")
		if pr, ok := resp.(problemResponse); ok && ferr == nil {
			writeProblem(w, pr.status, pr.detail)
			return
		}
		d.Log.ErrorContext(req.Context(), "pull request diff failed", "error", err)
		writeProblem(w, http.StatusInternalServerError, "")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(body)) //nolint:gosec // text/plain with nosniff (securityHeaders)
}

func pullText(req *http.Request, d Deps, p auth.Principal, repo repos.Repo, n int64) (string, error) {
	ctx := req.Context()
	if strings.HasSuffix(req.URL.Path, ".diff") {
		diff, err := d.Pulls.Diff(ctx, p, repo.Owner, repo.Name, n, nil)
		if err != nil {
			return "", err
		}
		if diff.Truncated {
			return "", ghapi.ErrDiffTooLarge
		}
		return ghapi.DiffText(diff), nil
	}
	commits, more, err := d.Pulls.ListCommits(ctx, p, repo.Owner, repo.Name, n, 0, ghapi.MaxPatchCommits)
	if err != nil {
		return "", err
	}
	if more {
		return "", ghapi.ErrDiffTooLarge
	}
	return ghapi.PatchText(ctx, d.Browse, gitRepo(repo), commits)
}
