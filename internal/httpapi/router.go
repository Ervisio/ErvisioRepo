// Package httpapi wires the HTTP surface of the server: operational
// endpoints, the REST API generated from api/openapi.yaml and the SPA.
package httpapi

import (
	"context"
	"github.com/Ervisio/ErvisioRepo/internal/apps"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/auth/mfa"
	"github.com/Ervisio/ErvisioRepo/internal/avatars"
	"github.com/Ervisio/ErvisioRepo/internal/codeshare"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/dashboard"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghapi"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/lfs"
	"github.com/Ervisio/ErvisioRepo/internal/mcp"
	"github.com/Ervisio/ErvisioRepo/internal/monitor"
	"github.com/Ervisio/ErvisioRepo/internal/notify"
	"github.com/Ervisio/ErvisioRepo/internal/refevents"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
	"github.com/Ervisio/ErvisioRepo/internal/runnerinstall"
	"github.com/Ervisio/ErvisioRepo/internal/sso"
	"github.com/Ervisio/ErvisioRepo/internal/updates"
	"github.com/Ervisio/ErvisioRepo/internal/webhooks"
)

// RequestTimeout bounds every non-streaming request.
const RequestTimeout = 60 * time.Second

// Pinger checks database connectivity (satisfied by *pgxpool.Pool).
type Pinger interface {
	Ping(ctx context.Context) error
}

// JobsStatus reports whether the job queue is running (satisfied by *jobs.Runner).
type JobsStatus interface {
	Running() bool
}

// Meta is the static instance information returned by GET /api/v1/meta.
type Meta struct {
	Version      string
	Commit       string
	InstanceID   uuid.UUID
	PublicURL    string
	Registration string
	// AppRegistration is who may register apps (security.app_registration).
	AppRegistration string
}

// Deps are the collaborators of the router.
type Deps struct {
	Log      *slog.Logger
	DB       Pinger
	Jobs     JobsStatus
	Meta     Meta
	Web      fs.FS // built SPA, see package web
	HasIndex bool
	Registry *prometheus.Registry // nil creates one with Go and process collectors
	Storage  Storage              // nil makes the storage admin endpoints answer 503
	// StorageCfg serves /admin/storage/config, targets, policies and the
	// draft test; nil answers 503.
	StorageCfg StorageConfig
	// Identity serves the account endpoints; nil makes them answer 503.
	Identity Identity
	// MFA runs the two-step login and /user/security; nil disables it.
	MFA *mfa.Service
	// Orgs serves /orgs; nil makes those endpoints answer 503.
	Orgs Orgs
	// Repos serves /repos, /user/repos and the owner listings; nil answers 503.
	Repos Repos
	// Audit reads the instance audit log for /admin/audit; nil answers 503.
	Audit audit.Lister
	// Credentials serves /user/tokens and /user/keys; nil answers 503.
	Credentials *credentials.Service
	// SSO runs the OIDC sign-in and linking; nil means no providers.
	SSO *sso.Manager
	// Tiering serves the admin pin/unpin/evict endpoints; nil answers 503.
	Tiering Tiering
	// Releases serves the release endpoints and asset transfers; nil answers 503.
	Releases Releases
	// Browse serves the code browsing endpoints, raw files and archives;
	// nil answers 503.
	Browse *gitbrowse.Service
	// LFS resolves pointers for file previews; nil leaves raw pointers available.
	LFS *lfs.Server
	// Protection serves the branch protection and tag rule endpoints; nil
	// answers 503.
	Protection Protection
	// Issues serves the issue, label and milestone endpoints and issue
	// attachments; nil answers 503.
	Issues Issues
	// Hydration streams the hydration progress; nil answers 503.
	Hydration Hydration
	// Git serves the Smart HTTP transport (internal/githttp) on
	// /<owner>/<repo>.git; nil leaves those paths to the SPA.
	Git http.Handler
	// Auth loads sessions and enforces CSRF and authorization on /api/v1.
	// Nil uses cookies derived from Meta.PublicURL and no sessions, so
	// every caller is anonymous.
	Auth *auth.Middleware
	// GitHub serves the GitHub sync endpoints and webhook; nil answers 503.
	GitHub *ghsync.Service
	// Webhooks serves the outgoing webhook endpoints; nil answers 503.
	Webhooks *webhooks.Service
	// Apps serves the Apps (registration, installations, App auth); nil answers 503.
	Apps *apps.Service
	// Notify serves the notification endpoints; nil answers 503.
	Notify *notify.Service
	// Dashboard serves the home feeds and the user preferences; nil answers 503.
	Dashboard *dashboard.Service
	// Settings serves /admin/settings; nil answers 503.
	Settings InstanceSettings
	// Avatars stores and serves uploaded avatars (/user/avatar, /avatars/,
	// /admin/storage/avatars); nil answers 503.
	Avatars *avatars.Service

	// Pulls serves the pull request, review and fork endpoints; nil answers 503.
	Pulls Pulls
	// Statuses serves the commit status and checks endpoints; nil answers 503.
	Statuses Statuses
	// ActionsRunner serves the Ervisio Actions runner protocol under
	// /api/actions/runner (long polls, outside the request timeout); nil
	// leaves it unmounted.
	ActionsRunner http.Handler
	// ActionsLegacyJobAPI reports whether a job token belongs to a runner
	// that still sends its job-token calls to /api/v1 (see jobAPIAlias);
	// nil never aliases.
	ActionsLegacyJobAPI func(ctx context.Context, token string) bool
	// ActionsResults serves the actions/cache and artifact services
	// (/twirp, /api/actions/results, /api/actions/cache; long uploads,
	// outside the request timeout); nil leaves it unmounted.
	ActionsResults http.Handler
	// Actions serves the workflow run, log, secret and runner endpoints;
	// nil answers 503.
	Actions Actions
	// ActionsArtifacts lists and serves workflow artifacts in /api/v3; nil
	// answers empty lists.
	ActionsArtifacts ghapi.Artifacts
	// ActionsCaches lists and deletes the Actions build cache entries in
	// /api/v1 and /api/v3; nil answers 503 in /api/v1 and empty lists in
	// /api/v3.
	ActionsCaches ghapi.Caches
	// Monitor counts requests and keeps the disk samples of the admin
	// overview; nil leaves its charts empty.
	Monitor *monitor.Monitor
	// MailHost is the SMTP relay shown in the admin overview; empty when
	// mail is off.
	MailHost string
	// Presence serves the presence and file lock endpoints and their
	// event stream; nil answers 503.
	Presence Presence
	// Updates serves /admin/updates; nil answers 503.
	Updates *updates.Service
	// RefEvents feeds the /user/events stream; nil answers 503.
	RefEvents *refevents.Hub
	// Prewarm starts the hydrations of POST /repos/{owner}/{name}/prewarm;
	// nil answers with the storage state and nothing started.
	Prewarm Prewarm
	// Imports serves the imports, the upstreams and the Gitea-compatible
	// migration, and the Source Imports of /api/v3; nil answers 503.
	Imports *imports.Service
	// Remotes serves the saved credentials of the Git remotes; nil answers
	// 503.
	Remotes *remotes.Service
	// MCP builds the handler of the MCP connector endpoint (/mcp) from the
	// root router, which its tools call in-process; nil leaves /mcp
	// unmounted.
	MCP func(api http.Handler) http.Handler
	// MCPTest tries what an AI connection can do, through the root router
	// too (mcp.Server.Test); nil answers 503.
	MCPTest func(ctx context.Context, api http.Handler, who auth.Principal) mcp.TestResult

	// root is the router NewRouter builds.
	root http.Handler
}

// NewRouter builds the root handler.
func NewRouter(d Deps) http.Handler {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Registry == nil {
		d.Registry = prometheus.NewRegistry()
		d.Registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	}
	metrics := newHTTPMetrics(d.Registry)
	if d.Auth == nil {
		d.Auth = &auth.Middleware{Cookies: auth.CookiesFor(d.Meta.PublicURL)}
	}
	if d.Auth.Problem == nil {
		d.Auth.Problem, d.Auth.ProblemCode = writeProblem, writeProblemCode
	}
	if d.Auth.Log == nil {
		d.Auth.Log = d.Log
	}

	r := chi.NewRouter()
	root := r
	d.root = root
	r.Use(middleware.RequestID, accessLog(d.Log), recoverer(d.Log), securityHeaders, metrics.middleware, jobAPIAlias(d.ActionsLegacyJobAPI))
	if d.Monitor != nil {
		r.Use(countRequests(d.Monitor))
	}

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	r.With(loopbackOnly).Handle("/metrics", promhttp.HandlerFor(d.Registry, promhttp.HandlerOpts{}))

	// Streaming routes (SSE under /api/events, git transports) will be
	// mounted outside this group so that they are not cut by the timeout.
	mountHydration(r, d)
	mountReleases(r, d)
	mountIssues(r, d)
	mountGitHubWebhook(r, d)
	mountBrowse(r, d)
	mountGit(r, d)
	mountGitHubAPI(r, d)
	mountActions(r, d)
	mountPresence(r, d)
	mountUserEvents(r, d)
	mountAvatars(r, d)
	r.Get(runnerinstall.ShellPath, runnerinstall.Shell(d.Meta.Version, d.Meta.PublicURL))
	r.Get(runnerinstall.PowerShellPath, runnerinstall.PowerShell(d.Meta.Version, d.Meta.PublicURL))
	if d.ActionsRunner != nil {
		// The client IP (behind trusted proxies) rate-limits the anonymous
		// device registration calls.
		r.Handle("/api/actions/runner/*", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := auth.WithRequestInfo(req.Context(), auth.RequestInfo{IP: auth.ClientIP(req, d.Auth.TrustedProxies),
				UserAgent: req.UserAgent()})
			d.ActionsRunner.ServeHTTP(w, req.WithContext(ctx))
		}))
	}
	if d.ActionsResults != nil {
		for _, p := range []string{"/twirp/*", "/api/actions/results/*", "/api/actions/cache/*"} {
			r.Handle(p, d.ActionsResults)
		}
	}
	r.Group(func(r chi.Router) {
		r.Use(middleware.Timeout(RequestTimeout))
		r.Get("/readyz", readyz(d))
		r.Route("/api", func(api chi.Router) {
			api.NotFound(problemHandler(http.StatusNotFound))
			api.MethodNotAllowed(problemHandler(http.StatusMethodNotAllowed))
			api.Route("/v1", func(v1 chi.Router) { mountV1(v1, d) })
		})
		mountOIDC(r, d)
		mountDeviceFlow(r, d)
		mountConnectorOAuth(r, d)
		mountMCP(r, d, root)
		mountWebLinks(r, d)
		r.Handle("/*", spaHandler(d))
	})
	return r
}

// mountGitHubAPI mounts the GitHub REST compatible subset at /api/v3. It
// applies the request timeout itself, outside the asset transfers.
func mountGitHubAPI(r chi.Router, d Deps) {
	db, _ := d.DB.(dbgen.DBTX)
	g := ghapi.Deps{Log: d.Log, DB: db, PublicURL: d.Meta.PublicURL, Version: d.Meta.Version, Auth: d.Auth,
		Browse: d.Browse, Timeout: RequestTimeout}
	// Assigned one by one: a nil service must stay a nil interface.
	if d.Repos != nil {
		g.Repos = d.Repos
	}
	if d.Orgs != nil {
		g.Orgs = d.Orgs
	}
	if d.Identity != nil {
		g.Identity = d.Identity
	}
	if d.Issues != nil {
		g.Issues = d.Issues
	}
	if d.Pulls != nil {
		g.Pulls = d.Pulls
	}
	if d.Releases != nil {
		g.Releases = d.Releases
	}
	if d.Statuses != nil {
		g.Statuses = d.Statuses
	}
	if d.Actions != nil {
		g.Actions = d.Actions
	}
	g.Artifacts = d.ActionsArtifacts
	g.Caches = d.ActionsCaches
	if d.Credentials != nil {
		g.OAuthApps = d.Credentials
	}
	g.Apps = d.Apps
	if d.Imports != nil {
		g.Imports = d.Imports
	}
	ghapi.Mount(r, g)
}

func readyz(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.DB == nil || d.Jobs == nil {
			writeProblem(w, http.StatusServiceUnavailable, "server is starting")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.DB.Ping(ctx); err != nil {
			d.Log.WarnContext(r.Context(), "readiness: database unreachable", "error", err)
			writeProblem(w, http.StatusServiceUnavailable, "database unreachable")
			return
		}
		if !d.Jobs.Running() {
			writeProblem(w, http.StatusServiceUnavailable, "job queue not running")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	}
}

// jobAPIAlias sends /api/v1 requests made with a job token to the
// GitHub-compatible API when legacy says the token belongs to a runner
// whose bundled act hardcodes GITHUB_API_URL to <server>/api/v1. Newer
// runners use /api/v3 themselves, so their job-token calls reach the native
// v1 API untouched.
func jobAPIAlias(legacy func(ctx context.Context, token string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/"); ok && legacy != nil {
				if tok := jobToken(r); tok != "" && legacy(r.Context(), tok) {
					r.URL.Path = ghapi.Prefix + "/" + rest
					r.URL.RawPath = ""
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// jobToken returns the job token of the request, in the "Bearer" or
// "token" scheme the GitHub clients use, or "" when there is none.
func jobToken(r *http.Request) string {
	scheme, cred, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") && !strings.EqualFold(scheme, "token") {
		return ""
	}
	cred = strings.TrimSpace(cred)
	if !strings.HasPrefix(cred, auth.JobTokenPrefix) {
		return ""
	}
	return cred
}

// loopbackOnly admits only direct connections from the local host. A request
// relayed by a local reverse proxy (Caddy) also arrives from loopback, so any
// forwarding header means the real client is remote.
func loopbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !directLoopback(r) {
			writeProblem(w, http.StatusForbidden, "metrics are only available from localhost")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// directLoopback reports whether r comes from the local host without a proxy.
func directLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	forwarded := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" ||
		r.Header.Get("X-Real-Ip") != ""
	return err == nil && ip != nil && ip.IsLoopback() && !forwarded
}

// mountV1 mounts the REST API. Requests load the applicable credential and pass
// the CSRF check; each operation then enforces its OpenAPI security
// requirement (public, signed-in user or instance admin). The admin prefix
// is also guarded as a whole, so that a misdeclared operation cannot leak.
func mountV1(r chi.Router, d Deps) {
	r.Use(remoteRequestHeaders(d.Meta.PublicURL), hubSessionAuth(d.Auth, d.Meta.PublicURL), adminOnly(d.Auth), storageBodyLimit, mfaCookie(d.Auth.Cookies))
	srv := &v1Server{log: d.Log, meta: d.Meta, storage: d.Storage, identity: d.Identity, cookies: d.Auth.Cookies, mfa: d.MFA, orgs: d.Orgs, repos: d.Repos, audit: d.Audit,
		creds: d.Credentials, sso: d.SSO, tiering: d.Tiering, releases: d.Releases, browse: d.Browse,
		protection: d.Protection, github: d.GitHub, issues: d.Issues}
	srv.webhooks, srv.notify = d.Webhooks, d.Notify
	srv.pulls = d.Pulls
	srv.statuses = d.Statuses
	srv.actions = d.Actions
	srv.caches = d.ActionsCaches
	srv.artifacts = d.ActionsArtifacts
	srv.dashboard = d.Dashboard
	srv.settings = d.Settings
	srv.storageCfg = d.StorageCfg
	srv.avatars = d.Avatars
	srv.apps = d.Apps
	srv.presence = d.Presence
	srv.updates = d.Updates
	srv.prewarm = d.Prewarm
	srv.imports, srv.remotes = d.Imports, d.Remotes
	srv.db, _ = d.DB.(dbgen.DBTX)
	if srv.db != nil {
		srv.shares = codeshare.New(srv.db)
	}
	srv.sessions, srv.proxies = d.Auth.Sessions, d.Auth.Proxies
	srv.monitor, srv.mailHost = d.Monitor, d.MailHost
	if d.Jobs != nil {
		srv.jobs = d.Jobs
	}
	if d.MCPTest != nil {
		srv.testConnection = func(ctx context.Context, who auth.Principal) mcp.TestResult { return d.MCPTest(ctx, d.root, who) }
	}
	strict := v1gen.NewStrictHandlerWithOptions(srv, []v1gen.StrictMiddlewareFunc{interactiveBrowse, srv.requireConfirmation}, v1gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeProblem(w, http.StatusBadRequest, err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			d.Log.ErrorContext(r.Context(), "api handler failed",
				"request_id", middleware.GetReqID(r.Context()), "error", err)
			writeProblem(w, http.StatusInternalServerError, "")
		},
	})
	v1gen.HandlerWithOptions(strict, v1gen.ChiServerOptions{
		BaseRouter:  r,
		Middlewares: []v1gen.MiddlewareFunc{remoteRequestBody, boundTodoRequest, authorizeHubSession(d.Auth.Authorize(operationScopes, operationTokenScopes))},
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeProblem(w, http.StatusBadRequest, err.Error())
		},
	})
}

// operationScopes returns the scopes the generated router stored for the
// operation; ok is false for public operations (security: []).
func operationScopes(ctx context.Context) ([]string, bool) {
	s, ok := ctx.Value(v1gen.SessionScopes).([]string)
	return s, ok
}

// operationTokenScopes returns the scopes an access token needs for the
// operation; ok is false when the operation does not accept tokens.
func operationTokenScopes(ctx context.Context) ([]string, bool) {
	s, ok := ctx.Value(v1gen.TokenScopes).([]string)
	return s, ok
}

// adminOnly requires an instance admin on the whole admin prefix.
func adminOnly(m *auth.Middleware) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		admin := m.RequireAdmin(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, adminPrefix) {
				admin.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// mountGit mounts the Smart HTTP endpoints outside the request timeout: a
// clone or push can stream for hours (bounded by [git] limits instead).
func mountGit(r chi.Router, d Deps) {
	if d.Git == nil {
		return
	}
	r.Get("/{owner}/{repo}/info/refs", d.Git.ServeHTTP)
	r.Head("/{owner}/{repo}/info/refs", d.Git.ServeHTTP)
	r.Post("/{owner}/{repo}/git-upload-pack", d.Git.ServeHTTP)
	r.Post("/{owner}/{repo}/git-receive-pack", d.Git.ServeHTTP)
	// Git LFS batch, basic transfer and locks API (PLAN §4.4).
	r.Get("/{owner}/{repo}/info/lfs/*", d.Git.ServeHTTP)
	r.Put("/{owner}/{repo}/info/lfs/*", d.Git.ServeHTTP)
	r.Post("/{owner}/{repo}/info/lfs/*", d.Git.ServeHTTP)
}
