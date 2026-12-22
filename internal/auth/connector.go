package auth

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/authz"
)

// MCP connectors (docs/MCP-PLAN.md M1-M2). A connector token is an erp_
// access token issued by the /oauth endpoints for the audience <base>/mcp.
// The token lookup refuses it everywhere (Tokens.Lookup, the /api/v1 and
// git middlewares); only RequireConnector accepts it, for the /mcp handler.
// That handler serves its tools through the /api/v1 router in-process with
// the connector Principal in the context: Authorize then applies
// ConnectorCheck to each operation, and the repository service bounds the
// repository permission (repos.Facts) and the destructive actions. A
// temporary Git credential of a connection carries the same grant, narrowed
// to one repository (GitCredential); what a ref update may do is checked by
// the hooks (internal/protection).

// ConnectorGrant is what a user allowed an MCP client.
type ConnectorGrant struct {
	ID       uuid.UUID
	AppID    uuid.UUID
	ClientID string
	// Name is the one the user gave the connection, "" for older ones.
	Name string
	// FamilyID is the sign-in the token descends from.
	FamilyID uuid.UUID
	// Permissions holds App repository permissions and the account areas
	// of authz (profile, notifications, todos, orgs, admin).
	Permissions authz.AppPermissions
	// AllRepos covers every repository the user can reach; otherwise
	// RepoIDs and the repositories of OwnerIDs (future ones included).
	AllRepos bool
	RepoIDs  []uuid.UUID
	OwnerIDs []uuid.UUID
	// Destructive allows deletions, transfers, visibility changes, history
	// rewrites and weaker protection rules.
	Destructive bool
	// GitAccess allows temporary Git credentials.
	GitAccess bool
	// ExpiresAt is when the connection stops working; zero for never.
	ExpiresAt time.Time
}

// Expired reports whether the connection ran out. It then covers and allows
// nothing until the user renews it.
func (g *ConnectorGrant) Expired() bool {
	return g != nil && !g.ExpiresAt.IsZero() && !time.Now().Before(g.ExpiresAt)
}

// Covers reports whether the grant reaches repository repoID owned by
// ownerID.
func (g *ConnectorGrant) Covers(repoID, ownerID uuid.UUID) bool {
	if g == nil || g.Expired() {
		return false
	}
	return g.AllRepos || slices.Contains(g.RepoIDs, repoID) || slices.Contains(g.OwnerIDs, ownerID)
}

// Allows reports whether the grant holds permission or area name at least
// at level ("read" or "write"). It does not check that the user is an
// instance admin for the admin area: Principal.ConnectorAllows does.
func (g *ConnectorGrant) Allows(name, level string) bool {
	return g != nil && !g.Expired() && g.Permissions.Has(name, level)
}

// ConnectorAllows reports whether a connector caller may use name at level;
// true for every other caller (their own checks apply). The admin area also
// needs an instance admin.
func (p Principal) ConnectorAllows(name, level string) bool {
	if p.Connector == nil {
		return true
	}
	if name == authz.ConnectorAdmin && !p.IsAdmin() {
		return false
	}
	return p.Connector.Allows(name, level)
}

// AllowsDestructive reports whether the caller may delete, transfer or
// change the visibility of things: always, except a connector token whose
// grant lacks the destructive flag.
func (p Principal) AllowsDestructive() bool {
	return p.Connector == nil || p.Connector.Destructive && !p.Connector.Expired()
}

// GitCredential is the temporary Git credential of a connection a caller
// used: it is valid for one repository, and only for Git over HTTPS and LFS.
type GitCredential struct {
	ID     uuid.UUID
	RepoID uuid.UUID
	// Write is whether it may push.
	Write bool
}

// For reports whether the caller may use repository id: always without a
// temporary credential.
func (c *GitCredential) For(id uuid.UUID) bool { return c == nil || c.RepoID == id }

// GitCredentialLookup resolves temporary Git credentials. Errors are
// ErrNoToken or one that wraps it.
type GitCredentialLookup interface {
	LookupGitCredential(ctx context.Context, token string) (Principal, error)
}

// ConnectorLookup resolves the grant behind a connector token. It returns
// ErrNoToken when the grant is gone.
type ConnectorLookup interface {
	ConnectorGrant(ctx context.Context, grantID uuid.UUID) (*ConnectorGrant, error)
}

// LookupConnector authenticates a connector access token for /mcp. Any
// other credential is ErrNoToken.
func (t *Tokens) LookupConnector(ctx context.Context, token string) (Principal, error) {
	return t.lookup(ctx, token, lookupConnector)
}

// ConnectorDenied is why ConnectorCheck refuses a request.
type ConnectorDenied struct {
	Status int
	Msg    string
	// Scope is the permission or area missing, for insufficient_scope.
	Scope string
}

func (e *ConnectorDenied) Error() string { return e.Msg }

// ScopeDestructive is the Scope of a refusal for lack of the destructive
// switch.
const ScopeDestructive = "destructive"

// The words of the refusals: internal/mcp reads them to offer the user what
// is missing.
const (
	msgNotDestructive = "the connection does not allow destructive actions"
	msgLacks          = "the connection lacks the permission "
)

// DeniedDestructive refuses a connection without the destructive switch.
// what, when not empty, says what it asked for.
func DeniedDestructive(what string) *ConnectorDenied {
	return &ConnectorDenied{Status: http.StatusForbidden, Msg: withReason(msgNotDestructive, what), Scope: ScopeDestructive}
}

// DeniedPermission refuses a connection without permission name at level.
func DeniedPermission(name, level, what string) *ConnectorDenied {
	return &ConnectorDenied{Status: http.StatusForbidden, Msg: withReason(msgLacks+name+":"+level, what), Scope: name}
}

func withReason(msg, what string) string {
	if what == "" {
		return msg
	}
	return msg + ": " + what
}

var lacksRE = regexp.MustCompile(regexp.QuoteMeta(msgLacks) + `([a-z_]+):(read|write)`)

// ConnectorLacks reads what a refusal says is missing: a permission with its
// level, or ScopeDestructive.
func ConnectorLacks(detail string) (name, level string, ok bool) {
	if strings.Contains(detail, msgNotDestructive) {
		return ScopeDestructive, "", true
	}
	if m := lacksRE.FindStringSubmatch(detail); m != nil {
		return m[1], m[2], true
	}
	return "", "", false
}

// ConnectorCheck reports whether connector caller p may call method on
// path, a /api/v1 path with or without its prefix; nil when allowed or when
// p is not a connector. Credential and account security routes are never
// reachable; DELETE needs the destructive flag (the handlers check it for
// what other methods destroy: see destructiveAllowed in httpapi); each route needs the
// permission or area it belongs to (read for GET/HEAD, write otherwise).
// Repository coverage is checked by the repository service.
func ConnectorCheck(p Principal, method, path string) error {
	if p.Connector == nil {
		return nil
	}
	if p.Connector.Expired() {
		return &ConnectorDenied{Status: http.StatusForbidden, Msg: "the connection has expired"}
	}
	need, ok := ConnectorNeed(method, path)
	if !ok {
		return &ConnectorDenied{Status: http.StatusForbidden, Msg: "this operation is not available to connectors"}
	}
	if method == http.MethodDelete && !p.Connector.Destructive && !reopensThread(path) {
		return DeniedDestructive("")
	}
	if need == "" {
		return nil
	}
	level := authz.AppWrite
	if method == http.MethodGet || method == http.MethodHead {
		level = authz.AppRead
	}
	if !p.ConnectorAllows(need, level) {
		return DeniedPermission(need, level, "")
	}
	return nil
}

// reopensThread reports whether path is the resolved state of a review
// thread: its DELETE deletes nothing.
func reopensThread(path string) bool {
	path, _ = strings.CutPrefix(path, "/api/v1")
	seg := strings.Split(strings.Trim(path, "/"), "/")
	return len(seg) == 7 && seg[0] == "repos" && seg[3] == "pulls" && seg[4] == "comments" && seg[6] == "resolve"
}

// connectorBlocked are /api/v1 prefixes a connector never reaches:
// credentials, account security, apps, connections and sign-in.
var connectorBlocked = []string{
	"/auth/", "/user/password", "/user/sessions", "/user/emails", "/user/security", "/user/oidc", "/user/tokens",
	"/user/ervisiocode", "/user/device", "/user/oauth", "/user/apps", "/user/app-installations", "/user/keys",
	"/user/connections", "/user/connector", "/oauth-apps", "/app-installations", "/remote-credentials",
	"/github/connections", "/actions/runner-devices",
}

// ConnectorNeed returns the permission or area a connector needs for
// method on path ("" for routes open to any connection); ok is false for
// routes connectors never reach.
func ConnectorNeed(method, path string) (need string, ok bool) {
	path, _ = strings.CutPrefix(path, "/api/v1")
	path = "/" + strings.Trim(path, "/")
	get := method == http.MethodGet || method == http.MethodHead
	for _, b := range connectorBlocked {
		if path == strings.TrimSuffix(b, "/") || strings.HasPrefix(path, b) {
			return "", false
		}
	}
	seg := strings.Split(strings.TrimPrefix(path, "/"), "/")
	switch seg[0] {
	case "repos":
		if len(seg) == 2 && seg[1] == "migrate" {
			return authz.AppAdministration, true
		}
		if len(seg) < 3 {
			return authz.AppMetadata, get
		}
		return repoNeed(method, seg[3:])
	case "admin":
		return authz.ConnectorAdmin, true
	case "notifications":
		return authz.ConnectorNotifications, true
	case "orgs":
		switch {
		case len(seg) >= 3 && seg[2] == "repos":
			if get {
				return authz.AppMetadata, true
			}
			return authz.AppAdministration, true
		case len(seg) >= 3 && seg[2] == "todo":
			return authz.ConnectorTodos, true
		case len(seg) >= 3 && (seg[2] == "oauth-apps" || seg[2] == "apps" || seg[2] == "app-installations"):
			return "", false
		case slices.Contains(seg, "registration-token"):
			return "", false
		}
		return authz.ConnectorOrgs, true
	case "imports", "github":
		return authz.AppAdministration, true
	case "meta", "search", "explore", "users", "webhooks", "app-catalog", "apps":
		return "", get
	case "user":
		if len(seg) == 1 {
			return authz.ConnectorProfile, true
		}
		switch seg[1] {
		case "repos":
			if get {
				return authz.AppMetadata, true
			}
			return authz.AppAdministration, true
		case "todos":
			return authz.ConnectorTodos, true
		case "issues":
			return authz.AppIssues, get
		case "actions":
			return authz.AppActions, get
		case "profile", "avatar", "pins", "preferences", "activity", "events":
			return authz.ConnectorProfile, true
		}
	}
	return "", false
}

// repoNeed maps the part of a repository route after /repos/{owner}/{name}.
func repoNeed(method string, rest []string) (string, bool) {
	get := method == http.MethodGet || method == http.MethodHead
	if len(rest) == 0 {
		if get {
			return authz.AppMetadata, true
		}
		return authz.AppAdministration, true
	}
	switch rest[0] {
	case "issues", "labels", "milestones":
		return authz.AppIssues, true
	case "pulls", "forks":
		if rest[0] == "forks" && !get {
			return authz.AppAdministration, true
		}
		return authz.AppPullRequests, true
	case "actions":
		if len(rest) > 1 {
			switch rest[1] {
			case "secrets":
				return authz.AppSecrets, true
			case "variables":
				return authz.AppVariables, true
			case "runners":
				return authz.AppAdministration, true
			}
		}
		return authz.AppActions, true
	case "statuses":
		return authz.AppStatuses, true
	case "check-runs", "check-suites":
		return authz.AppChecks, true
	case "todo":
		return authz.ConnectorTodos, true
	case "hooks", "collaborators", "teams", "transfer", "branch-protections", "tag-rules", "github", "upstream",
		"remote-link", "import", "prewarm", "avatar":
		return authz.AppAdministration, true
	case "subscription", "star", "stargazers", "presence", "refs-state", "languages", "contributors", "readme",
		"issue-templates":
		if get {
			return authz.AppMetadata, true
		}
		return authz.AppContents, true
	}
	return authz.AppContents, true
}

// RequireConnector authenticates the /mcp route: the request must carry a
// connector access token (Authorization: Bearer). Without one, or with an
// invalid one, it answers 401 with the RFC 9728 challenge that points the
// client to resourceMetadata (the URL of the protected resource metadata).
func (m *Middleware) RequireConnector(resourceMetadata string) func(http.Handler) http.Handler {
	challenge := `Bearer resource_metadata="` + resourceMetadata + `"`
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			ri := RequestInfo{IP: ClientIP(r, m.TrustedProxies), UserAgent: r.UserAgent()}
			bearer, ok := bearerToken(r)
			if !ok || bearer == "" {
				w.Header().Set("WWW-Authenticate", challenge)
				m.Problem(w, http.StatusUnauthorized, "access token required")
				return
			}
			var p Principal
			err := ErrNoToken
			if m.Tokens != nil {
				p, err = m.Tokens.LookupConnector(ctx, bearer)
			}
			switch {
			case err == nil:
				next.ServeHTTP(w, r.WithContext(WithRequestInfo(WithPrincipal(ctx, p), ri)))
			case errors.Is(err, ErrNoToken):
				w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
				m.Problem(w, http.StatusUnauthorized, "invalid or expired access token")
			default:
				m.Log.ErrorContext(ctx, "load connector token", "error", err)
				m.Problem(w, http.StatusServiceUnavailable, "")
			}
		})
	}
}
