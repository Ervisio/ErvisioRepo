package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Pages of the SPA. index.html is the same for every address: without help
// the browser learns which script and which data a page needs one round
// trip after the other. The server knows the address already, so it writes
// into the page
//   - modulepreload links for the scripts of the route and of the language,
//   - preload links for the first API calls of the page, with the very same
//     URLs the client asks for (a different URL would load the data twice),
//   - title, description and Open Graph tags of public repositories,
//     releases and profiles (spameta.go).
//
// Nothing here may tell a visitor more than the API does: what belongs to a
// repository is written only after the repository service let this visitor
// read it. A private repository and one that does not exist give the same
// page, with the same status.

// pageTimeout bounds the lookups of one page; past it the page is served
// without its extras.
const pageTimeout = 800 * time.Millisecond

// spaScripts is where the page scripts are, as named by the Vite manifest.
const spaScripts = "src/pages/"

// wide is the media query of data only wide screens show (the file tree
// needs 900 px beside the reduced sidebar of 60).
const wide = "(min-width: 961px)"

// spaPage is a route of web/src/router.tsx.
type spaPage struct {
	// scripts are the page modules, relative to web/src/pages.
	scripts []string
	// data adds the first API calls of the page; nil for none.
	data func(c *pageCall)
}

// spaRoutes are the pages by chi pattern, in step with router.tsx: a route
// missing here works, only without its preloads.
var spaRoutes = map[string]spaPage{
	"/": {scripts: []string{"Home.tsx"}, data: func(c *pageCall) {
		if c.signedIn {
			c.fetch("/user/pins", "")
			c.fetch("/user/repos?limit=100", "")
		}
	}},
	"/code":                           {scripts: []string{"CodeHub.tsx"}},
	"/login":                          {scripts: []string{"auth/Login.tsx"}},
	"/login/2fa":                      {scripts: []string{"auth/TwoFactor.tsx"}},
	"/login/device":                   {scripts: []string{"auth/DeviceLogin.tsx"}},
	"/login/oauth/authorize":          {scripts: []string{"auth/OAuthAuthorize.tsx"}},
	"/runner/approve":                 {scripts: []string{"auth/RunnerApprove.tsx"}},
	"/oauth/consent":                  {scripts: []string{"oauth/ConnectorConsent.tsx"}},
	"/oauth/access/{id}":              {scripts: []string{"oauth/ConnectorAccess.tsx"}},
	"/register":                       {scripts: []string{"auth/Register.tsx"}},
	"/verify-email":                   {scripts: []string{"auth/VerifyEmail.tsx"}},
	"/forgot-password":                {scripts: []string{"auth/PasswordReset.tsx"}},
	"/reset-password":                 {scripts: []string{"auth/PasswordReset.tsx"}},
	"/admin":                          {scripts: []string{"admin/AdminFrame.tsx", "AdminOverview.tsx"}},
	"/admin/storage":                  {scripts: []string{"admin/AdminFrame.tsx", "AdminStorage.tsx"}},
	"/admin/audit":                    {scripts: []string{"admin/AdminFrame.tsx", "AdminAudit.tsx"}},
	"/admin/users":                    {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminUsers.tsx"}},
	"/admin/users/{login}":            {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminUserDetail.tsx"}},
	"/admin/invites":                  {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminInvites.tsx"}},
	"/admin/settings":                 {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminSettings.tsx"}},
	"/admin/settings/{section}":       {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminSettings.tsx"}},
	"/admin/runners":                  {scripts: []string{"admin/AdminFrame.tsx", "AdminRunners.tsx"}},
	"/admin/connectors":               {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminConnectors.tsx"}},
	"/admin/updates":                  {scripts: []string{"admin/AdminFrame.tsx", "admin/AdminUpdates.tsx"}},
	"/settings":                       {scripts: []string{"account/Account.tsx"}},
	"/settings/{section}":             {scripts: []string{"account/Account.tsx"}},
	"/settings/installations/{id}":    {scripts: []string{"account/Account.tsx"}},
	"/org-invite":                     {scripts: []string{"OrgInvite.tsx"}},
	"/orgs":                           {scripts: []string{"OrgsPage.tsx"}},
	"/orgs/{org}":                     {scripts: []string{"Org.tsx"}, data: orgPage},
	"/apps/{slug}":                    {scripts: []string{"apps/InstallApp.tsx"}},
	"/apps/{slug}/installations/new":  {scripts: []string{"apps/InstallApp.tsx"}},
	"/new/import":                     {scripts: []string{"imports/ImportPage.tsx"}},
	"/explore":                        {scripts: []string{"repos/ExplorePage.tsx"}},
	"/repos":                          {scripts: []string{"repos/MyReposPage.tsx"}},
	"/notifications":                  {scripts: []string{"notifications/NotificationsPage.tsx"}},
	"/todo":                           {scripts: []string{"todo/MyTodoPage.tsx"}},
	"/_ui":                            {scripts: []string{"Catalog.tsx"}},
	"/{owner}":                        {scripts: []string{"repos/ProfilePage.tsx"}, data: profilePage},
	"/{owner}/{name}":                 {scripts: []string{"code/TreePage.tsx"}, data: treePage},
	"/{owner}/{name}/blob":            {scripts: []string{"code/BlobPage.tsx"}, data: blobPage},
	"/{owner}/{name}/blob/*":          {scripts: []string{"code/GitHubLinks.tsx", "code/BlobPage.tsx"}, data: refPathPage},
	"/{owner}/{name}/tree/*":          {scripts: []string{"code/GitHubLinks.tsx", "code/TreePage.tsx"}, data: refPathPage},
	"/{owner}/{name}/blame/*":         {scripts: []string{"code/GitHubLinks.tsx", "code/BlobPage.tsx"}, data: refPathPage},
	"/{owner}/{name}/edit":            {scripts: []string{"code/EditPage.tsx"}},
	"/{owner}/{name}/edit/*":          {scripts: []string{"code/GitHubLinks.tsx", "code/EditPage.tsx"}, data: refPathPage},
	"/{owner}/{name}/new":             {scripts: []string{"code/EditPage.tsx"}},
	"/{owner}/{name}/commits":         {scripts: []string{"code/HistoryPages.tsx"}, data: commitsPage},
	"/{owner}/{name}/commits/*":       {scripts: []string{"code/GitHubLinks.tsx", "code/HistoryPages.tsx"}, data: refPathPage},
	"/{owner}/{name}/commit/{sha}":    {scripts: []string{"code/HistoryPages.tsx"}, data: func(c *pageCall) { c.repoFetch("/commits/"+jsEscape(c.param("sha")), "") }},
	"/{owner}/{name}/branches":        {scripts: []string{"code/HistoryPages.tsx"}},
	"/{owner}/{name}/tags":            {scripts: []string{"code/HistoryPages.tsx"}},
	"/{owner}/{name}/compare":         {scripts: []string{"code/ComparePage.tsx"}},
	"/{owner}/{name}/compare/*":       {scripts: []string{"code/ComparePage.tsx"}},
	"/{owner}/{name}/search":          {scripts: []string{"code/SearchPage.tsx"}},
	"/{owner}/{name}/issues":          {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/issues/new":      {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/issues/{number}": {scripts: []string{"issues/IssuesPages.tsx"}, data: issuePage},
	"/{owner}/{name}/pulls":           {scripts: []string{"pulls/PullsPages.tsx"}},
	"/{owner}/{name}/pulls/{number}":  {scripts: []string{"pulls/PullsPages.tsx"}, data: pullPage},
	"/{owner}/{name}/pull/{number}":   {scripts: []string{"pulls/PullsPages.tsx"}, data: pullPage},
	"/{owner}/{name}/pull/{number}/*": {scripts: []string{"pulls/PullsPages.tsx"}},
	"/{owner}/{name}/labels":          {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/labels/{label}":  {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/milestones":      {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/milestones/{id}": {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/milestone/{id}":  {scripts: []string{"issues/IssuesPages.tsx"}},
	"/{owner}/{name}/todo":            {scripts: []string{"todo/TodoPage.tsx"}},
	"/{owner}/{name}/settings":        {scripts: []string{"repos/RepoSettings.tsx"}},
	"/{owner}/{name}/releases": {scripts: []string{"releases/ReleasesPages.tsx"}, data: func(c *pageCall) {
		if c.query.Get("page") == "" {
			c.repoFetch("/releases?offset=0&limit=30", "")
		}
	}},
	"/{owner}/{name}/releases/new":             {scripts: []string{"releases/ReleasesPages.tsx"}},
	"/{owner}/{name}/releases/latest":          {scripts: []string{"code/GitHubLinks.tsx", "releases/ReleasesPages.tsx"}},
	"/{owner}/{name}/releases/{id}":            {scripts: []string{"releases/ReleasesPages.tsx"}, data: releasePage},
	"/{owner}/{name}/releases/{id}/edit":       {scripts: []string{"releases/ReleasesPages.tsx"}},
	"/{owner}/{name}/releases/tag/*":           {scripts: []string{"releases/ReleasesPages.tsx"}, data: releasePage},
	"/{owner}/{name}/actions":                  {scripts: []string{"actions/RunsPage.tsx"}},
	"/{owner}/{name}/actions/caches":           {scripts: []string{"actions/Caches.tsx"}},
	"/{owner}/{name}/actions/workflows/{file}": {scripts: []string{"actions/RunsPage.tsx"}},
	"/{owner}/{name}/actions/runs/{runId}": {scripts: []string{"actions/RunPage.tsx"}, data: func(c *pageCall) {
		run := "/actions/runs/" + jsEscape(c.param("runId"))
		c.repoFetch(run, "")
		if c.query.Get("attempt") == "" { // an earlier attempt asks for its own jobs
			c.repoFetch(run+"/jobs", "")
		}
	}},
	"/{owner}/{name}/actions/runs/{runId}/jobs/{jobId}": {scripts: []string{"actions/RunPage.tsx"}},
}

func treePage(c *pageCall) {
	ref, dir := c.ref(), c.search("path")
	if dir == "" {
		c.repoFetch("/tree"+jsQuery("ref", ref), "")
		c.repoFetch("/readme"+jsQuery("ref", ref), "")
	} else {
		c.repoFetch("/tree/levels"+jsQuery("ref", ref, "path", dir), "")
	}
	c.repoFetch("/tree"+jsQuery("ref", ref, "path", dir, "lastCommits", "true"), "")
}

func blobPage(c *pageCall) {
	ref, file := c.ref(), c.search("path")
	if file == "" {
		return
	}
	c.repoFetch("/blob"+jsQuery("ref", ref, "path", file), "")
	c.repoFetch("/tree/levels"+jsQuery("ref", ref, "path", file), wide)
	c.repoFetch("/commits"+jsQuery("ref", ref, "path", file, "offset", "0", "limit", "30"), "")
}

func commitsPage(c *pageCall) {
	c.repoFetch("/commits"+jsQuery("ref", c.ref(), "path", c.search("path"), "offset", "0", "limit", "30"), "")
}

func refPathPage(c *pageCall) {
	c.repoFetch("/refs/split"+jsQuery("value", c.param("*")), "")
}

func issuePage(c *pageCall) {
	n := jsEscape(c.param("number"))
	c.repoFetch("/issues/"+n, "")
	c.repoFetch("/issues/"+n+"/timeline?limit=250", "")
}

func pullPage(c *pageCall) {
	n := jsEscape(c.param("number"))
	c.repoFetch("/pulls/"+n, "")
	switch c.search("tab") {
	case "files":
		c.repoFetch("/pulls/"+n+"/diff", "")
	case "":
		c.repoFetch("/issues/"+n+"/timeline?limit=250", "")
	}
}

// spaPages completes index.html for the page a visitor asked for.
type spaPages struct {
	d      Deps
	routes chi.Router
	// scripts are the head links of each module of the manifest with its
	// imports, without the ones index.html has already.
	scripts map[string][]string
	// sections are the fixed first segments of the routes, and the third
	// ones of the repository pages as "*/actions".
	sections map[string]bool
}

type manifestChunk struct {
	File    string   `json:"file"`
	Imports []string `json:"imports"`
	CSS     []string `json:"css"`
}

func newSPAPages(d Deps) *spaPages {
	p := &spaPages{d: d, routes: chi.NewRouter(), scripts: map[string][]string{}, sections: map[string]bool{}}
	for pattern := range spaRoutes {
		seg := strings.Split(strings.Trim(pattern, "/"), "/")
		switch {
		case !strings.HasPrefix(seg[0], "{"):
			p.sections[seg[0]] = seg[0] != ""
		case len(seg) > 2:
			p.sections["*/"+seg[2]] = true
		}
		p.routes.Get(pattern, func(http.ResponseWriter, *http.Request) {})
	}
	raw, err := fs.ReadFile(d.Web, ".vite/manifest.json")
	if err != nil {
		return p // an SPA built without a manifest: no preloads
	}
	var chunks map[string]manifestChunk
	if err := json.Unmarshal(raw, &chunks); err != nil {
		d.Log.Warn("web manifest is not readable, pages load without preloads", "error", err)
		return p
	}
	have := map[string]bool{}
	for _, l := range links(chunks, "index.html", map[string]bool{}) {
		have[l] = true
	}
	add := func(key string) {
		if _, done := p.scripts[key]; done {
			return
		}
		if _, ok := chunks[key]; !ok {
			d.Log.Warn("web page script not in the manifest", "script", key)
			return
		}
		var out []string
		for _, l := range links(chunks, key, map[string]bool{}) {
			if !have[l] {
				out = append(out, l)
			}
		}
		p.scripts[key] = out
	}
	for _, lang := range []string{"en", "it"} {
		add("src/i18n/" + lang + ".ts")
	}
	for _, page := range spaRoutes {
		for _, s := range page.scripts {
			add(spaScripts + s)
		}
	}
	return p
}

// section reports whether path is below a page of the app (/admin/...,
// /{owner}/{name}/actions/...): a deeper address may be a route that
// spaRoutes does not list yet, so it is not called missing.
func (p *spaPages) section(path string) bool {
	seg := strings.Split(strings.Trim(path, "/"), "/")
	return p.sections[seg[0]] || len(seg) > 2 && p.sections["*/"+seg[2]]
}

// links lists the head links that load chunk key and everything it imports.
func links(chunks map[string]manifestChunk, key string, seen map[string]bool) []string {
	c, ok := chunks[key]
	if !ok || seen[key] {
		return nil
	}
	seen[key] = true
	out := []string{`<link rel="modulepreload" crossorigin href="/` + html.EscapeString(c.File) + `">`}
	for _, i := range c.Imports {
		out = append(out, links(chunks, i, seen)...)
	}
	for _, css := range c.CSS {
		out = append(out, `<link rel="stylesheet" crossorigin href="/`+html.EscapeString(css)+`">`)
	}
	return out
}

// pageCall is one page being served.
type pageCall struct {
	ctx      context.Context
	d        Deps
	who      auth.Principal
	signedIn bool
	route    *chi.Context
	query    url.Values
	repo     repos.Repo
	// base is /repos/{owner}/{name} as the client spells it.
	base string
	out  spaView
}

// param returns a decoded path parameter ("*" is the rest of the path).
func (c *pageCall) param(name string) string {
	v := c.route.URLParam(name)
	if s, err := url.PathUnescape(v); err == nil {
		return s
	}
	return v
}

// search returns a search parameter as the client router reads it: a text
// that would parse as something else ("12", "true") is sent in quotes.
func (c *pageCall) search(name string) string {
	v := c.query.Get(name)
	if strings.HasPrefix(v, `"`) {
		var s string
		if json.Unmarshal([]byte(v), &s) == nil {
			return s
		}
	}
	return v
}

// ref is the ref the code pages open: ?ref= or the default branch.
func (c *pageCall) ref() string {
	if r := c.search("ref"); r != "" {
		return r
	}
	return c.repo.DefaultBranch
}

// fetch preloads GET /api/v1<path>, when media matches ("" always).
func (c *pageCall) fetch(path, media string) {
	l := `<link rel="preload" as="fetch" crossorigin="anonymous" href="/api/v1` + html.EscapeString(path) + `"`
	if media != "" {
		l += ` media="` + html.EscapeString(media) + `"`
	}
	c.out.head = append(c.out.head, l+">")
}

func (c *pageCall) repoFetch(path, media string) { c.fetch(c.base+path, media) }

// view looks at the address and at who asks.
func (p *spaPages) view(r *http.Request) spaView {
	ctx, cancel := context.WithTimeout(r.Context(), pageTimeout)
	defer cancel()
	lang := pageLang(r.Header.Get("Accept-Language"))
	c := &pageCall{ctx: ctx, d: p.d, query: r.URL.Query(), route: chi.NewRouteContext()}
	c.out.lang = lang
	path := strings.TrimRight(r.URL.EscapedPath(), "/")
	if path == "" {
		path = "/"
	}
	pattern := p.routes.Find(c.route, http.MethodGet, path)
	page, known := spaRoutes[pattern]
	if first, _, _ := strings.Cut(path[1:], "/"); strings.HasPrefix(pattern, "/{owner}") && p.sections[first] {
		// /login/x is not the repository x of login: the name is reserved.
		page, known = spaPage{}, false
	}
	c.out.missing = !known && !p.section(path)
	c.out.head = append(c.out.head, p.scripts["src/i18n/"+lang+".ts"]...)
	for _, s := range page.scripts {
		c.out.head = append(c.out.head, p.scripts[spaScripts+s]...)
	}
	c.who, c.signedIn = p.d.Auth.PagePrincipal(r.WithContext(ctx))
	if c.signedIn {
		for _, u := range []string{"/user", "/user/preferences", "/notifications/count"} {
			c.fetch(u, "")
		}
	}
	if !known {
		return c.out.dedupe()
	}
	if owner, name := c.param("owner"), c.param("name"); owner != "" && name != "" {
		if !c.openRepo(owner, name) {
			return c.out.dedupe()
		}
	}
	if page.data != nil {
		page.data(c)
	}
	return c.out.dedupe()
}

// openRepo loads the repository of the page if the visitor may read it.
func (c *pageCall) openRepo(owner, name string) bool {
	if c.d.Repos == nil {
		return false
	}
	r, err := c.d.Repos.Get(c.ctx, c.who, owner, name)
	var moved *repos.MovedError
	switch {
	case err == nil:
	case errors.As(err, &moved): // the API redirects, the page follows
		return false
	case errors.Is(err, repos.ErrNotFound), isInvalidRepo(err):
		c.out.missing = true
		return false
	default:
		if !errors.Is(err, context.Canceled) {
			c.d.Log.LogAttrs(c.ctx, slog.LevelWarn, "page lookup", slog.Any("error", err))
		}
		return false
	}
	c.repo = r
	// The first request spells the names as in the address, the others as
	// the repository does.
	c.fetch("/repos/"+jsEscape(owner)+"/"+jsEscape(name), "")
	c.base = "/repos/" + jsEscape(r.Owner) + "/" + jsEscape(r.Name)
	if r.Visibility == authz.Public {
		c.repoMeta(r)
	}
	return true
}

func isInvalidRepo(err error) bool {
	var ve *repos.ValidationError
	return errors.As(err, &ve)
}

// spaView is what a page adds to index.html.
type spaView struct {
	lang  string
	title string
	head  []string
	// meta are the tags of a public page (spameta.go).
	meta    []string
	missing bool // nothing at this address, or nothing for this visitor
}

func (v spaView) dedupe() spaView {
	seen := make(map[string]bool, len(v.head))
	out := v.head[:0]
	for _, l := range v.head {
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	v.head = append(out, v.meta...)
	return v
}

func (v spaView) apply(index []byte) []byte {
	if v.lang != "" {
		index = bytes.Replace(index, []byte(`<html lang="en">`), []byte(`<html lang="`+v.lang+`">`), 1)
	}
	if v.title != "" {
		index = bytes.Replace(index, []byte("<title>ErvisioRepo</title>"), []byte("<title>"+html.EscapeString(v.title)+"</title>"), 1)
	}
	if len(v.head) == 0 {
		return index
	}
	i := bytes.Index(index, []byte("</head>"))
	if i < 0 {
		return index
	}
	out := make([]byte, 0, len(index)+128*len(v.head))
	out = append(out, index[:i]...)
	for _, l := range v.head {
		out = append(out, "  "+l+"\n"...)
	}
	return append(out, index[i:]...)
}

// pageLang picks the language of the UI like resolveLocale in
// web/src/i18n/locale.ts: the first supported one, in the order sent.
func pageLang(header string) string {
	for tag := range strings.SplitSeq(header, ",") {
		tag, _, _ = strings.Cut(strings.TrimSpace(tag), ";")
		switch primary, _, _ := strings.Cut(strings.ToLower(tag), "-"); primary {
		case "en", "it":
			return primary
		}
	}
	return "en"
}

// jsEscape escapes a path segment like encodeURIComponent.
func jsEscape(s string) string {
	return strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(url.QueryEscape(s))
}

// jsQuery builds "?k=v&..." like URLSearchParams, leaving out empty values
// (qs in web/src/api/code.ts).
func jsQuery(kv ...string) string {
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString(kv[i] + "=" + strings.NewReplacer("%2A", "*", "~", "%7E").Replace(url.QueryEscape(kv[i+1])))
	}
	return b.String()
}
