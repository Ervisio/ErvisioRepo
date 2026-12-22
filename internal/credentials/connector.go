package credentials

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// MCP connectors (docs/MCP-PLAN.md M1-M2): the OAuth 2.1 authorization
// server AI clients (Claude, ChatGPT) use. Clients register themselves
// (RFC 7591) as public oauth_apps of kind connector. /oauth/authorize sends
// the browser to the SPA consent page, where the user picks permissions,
// repositories and the destructive flag (DecideConnector). A user may have
// several connections with a client, each with a name. The code it
// returns is traded at /oauth/token for a one-hour access token bound to
// <base>/mcp and a refresh token that rotates on every use. The tokens that
// descend from one code are a family: a rotated refresh token that comes
// back after the grace window revokes its family, never the grant.

// Lifetimes and limits of the connectors.
const (
	ConnectorAccessTTL  = time.Hour
	ConnectorRefreshTTL = 90 * 24 * time.Hour
	// ConnectorRefreshGrace is how long a rotated refresh token still
	// works: parallel sessions of a client refresh together, and an answer
	// can be lost on the way.
	ConnectorRefreshGrace = time.Minute
	// ConnectorStaleAfter is how long a registered client that was never
	// used survives.
	ConnectorStaleAfter = 30 * 24 * time.Hour
	// RefreshTokenPrefix starts every connector refresh token.
	RefreshTokenPrefix = "erpr_"

	connectorRegistrationsPerHour = 20
	maxConnectorRedirects         = 10
	maxConnectorRepos             = 1000
	maxConnectorOwners            = 100
	maxConnectionsPerApp          = 50
	maxConnectionName             = 60
	defaultConnectorName          = "MCP client"
)

// OAuth kinds of oauth_apps.
const (
	OAuthKindApp       = "app"
	OAuthKindConnector = "connector"
)

// Repository selections of a connector grant.
const (
	RepoSelectionAll      = "all"
	RepoSelectionSelected = "selected"
)

// Audit actions of the connectors.
const (
	ActionConnectorClientRegistered = "connector.client_registered"
	ActionConnectorClientDeleted    = "connector.client_deleted"
	ActionConnectorGrantCreated     = "connector.grant_created"
	ActionConnectorGrantUpdated     = "connector.grant_updated"
	ActionConnectorGrantRevoked     = "connector.grant_revoked"
	ActionConnectorRefreshReuse     = "connector.refresh_reuse"
)

// Codes of the errors the web interface translates.
const (
	CodeConnectionNameTaken = "connection_name_taken"
	CodeConnectionExpired   = "connection_expired"
	CodeAccessRequestClosed = "access_request_closed"
)

// Errors of the connectors.
var (
	ErrConnectorsDisabled   = errors.New("connectors are disabled on this instance")
	ErrRegistrationDisabled = errors.New("dynamic client registration is disabled on this instance")
)

// OAuthError is an RFC 6749 error of the /oauth endpoints.
type OAuthError struct {
	Status      int
	Code        string
	Description string
	// RetryAfter is set for a rate-limited request.
	RetryAfter time.Duration
}

func (e *OAuthError) Error() string { return e.Code + ": " + e.Description }

func oauthErr(status int, code, desc string) *OAuthError {
	return &OAuthError{Status: status, Code: code, Description: desc}
}

var (
	errInvalidClient = oauthErr(http.StatusUnauthorized, "invalid_client", "Unknown client_id.")
	errInvalidGrant  = oauthErr(http.StatusBadRequest, "invalid_grant", "The code or refresh token is invalid, expired or already used.")
)

// ConnectorsEnabled reports whether the connector endpoints are on.
func (s *Service) ConnectorsEnabled() bool { return s.mcpEnabled }

// DynamicRegistration reports whether clients may register themselves.
func (s *Service) DynamicRegistration() bool { return s.mcpEnabled && s.dynamicRegistration }

// Issuer is the OAuth issuer of the connectors: the public URL.
func (s *Service) Issuer() string { return s.issuer }

// MCPResource is the protected resource the connector tokens are bound to.
func (s *Service) MCPResource() string { return s.issuer + "/mcp" }

// ConnectorClient is a registered MCP client.
type ConnectorClient struct {
	ID           uuid.UUID
	ClientID     string
	Name         string
	ClientURI    string
	LogoURI      string
	RedirectURIs []string
	CreatedAt    time.Time
	LastUsedAt   *time.Time
	// Users and Connections count who connected it (filled by
	// ListConnectorClients).
	Users, Connections int
}

// RedirectHosts are the hosts of the redirect URIs, shown on the consent
// page because the client name is not verified.
func (c ConnectorClient) RedirectHosts() []string {
	var out []string
	for _, r := range c.RedirectURIs {
		if u, err := url.Parse(r); err == nil && !slices.Contains(out, u.Host) {
			out = append(out, u.Host)
		}
	}
	return out
}

func clientOfApp(a OAuthApp) ConnectorClient {
	return ConnectorClient{ID: a.ID, ClientID: a.ClientID, Name: a.Name, ClientURI: a.HomepageURL, LogoURI: a.LogoURL,
		RedirectURIs: a.CallbackURLs, CreatedAt: a.CreatedAt}
}

// ---- Dynamic client registration (RFC 7591) ----

// ClientRegistration is the body of POST /oauth/register.
type ClientRegistration struct {
	RedirectURIs            []string `json:"redirect_uris"`
	ClientName              string   `json:"client_name"`
	ClientURI               string   `json:"client_uri"`
	LogoURI                 string   `json:"logo_uri"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	Scope                   string   `json:"scope"`
}

// RegisteredClient is the RFC 7591 answer of a registration.
type RegisteredClient struct {
	ClientID                string   `json:"client_id"`
	ClientIDIssuedAt        int64    `json:"client_id_issued_at"`
	ClientName              string   `json:"client_name"`
	ClientURI               string   `json:"client_uri,omitempty"`
	LogoURI                 string   `json:"logo_uri,omitempty"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	ResponseTypes           []string `json:"response_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	Scope                   string   `json:"scope,omitempty"`
}

// connectorRedirect reports whether s may be the redirect URI of a
// connector: https with a host, or http on a loopback host.
func connectorRedirect(s string) bool {
	if len(s) > maxURLLen || strings.ContainsFunc(s, isControl) || strings.Contains(s, "#") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return true
	case "http":
		return isLoopback(u.Hostname())
	}
	return false
}

// connectorRedirectRegistered reports whether redirect is one of the
// registered URIs. They must be equal, except the port of a loopback
// address, which native clients pick at each run (RFC 8252 §7.3).
func connectorRedirectRegistered(redirect string, registered []string) bool {
	if slices.Contains(registered, redirect) {
		return true
	}
	if !connectorRedirect(redirect) {
		return false
	}
	r, err := url.Parse(redirect)
	if err != nil || !isLoopback(r.Hostname()) {
		return false
	}
	for _, reg := range registered {
		u, err := url.Parse(reg)
		if err == nil && strings.EqualFold(u.Scheme, r.Scheme) && strings.EqualFold(u.Hostname(), r.Hostname()) &&
			u.EscapedPath() == r.EscapedPath() && u.RawQuery == r.RawQuery {
			return true
		}
	}
	return false
}

// httpsURL returns s when it is an https URL, "" otherwise.
func httpsURL(s string) string {
	s = strings.TrimSpace(s)
	if webURL(s) && strings.HasPrefix(strings.ToLower(s), "https://") {
		return s
	}
	return ""
}

// RegisterConnectorClient registers a public MCP client. Unsupported
// metadata is replaced with what this server does (RFC 7591 §3.2.1): every
// client is public (token_endpoint_auth_method none) and uses the code and
// refresh token grants.
func (s *Service) RegisterConnectorClient(ctx context.Context, in ClientRegistration, ip string) (RegisteredClient, error) {
	if !s.DynamicRegistration() {
		return RegisteredClient{}, ErrRegistrationDisabled
	}
	if ok, wait := s.register.AllowAction(auth.IPKey("connector-register:" + ip)); !ok {
		e := oauthErr(http.StatusTooManyRequests, "slow_down", "Too many client registrations from this address.")
		e.RetryAfter = wait
		return RegisteredClient{}, e
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > maxConnectorRedirects {
		return RegisteredClient{}, oauthErr(http.StatusBadRequest, "invalid_redirect_uri",
			fmt.Sprintf("Give 1 to %d redirect_uris.", maxConnectorRedirects))
	}
	var redirects []string
	for _, r := range in.RedirectURIs {
		if !connectorRedirect(r) {
			return RegisteredClient{}, oauthErr(http.StatusBadRequest, "invalid_redirect_uri",
				"Each redirect_uri must be an https URL, or http on a loopback address, without fragment.")
		}
		if !slices.Contains(redirects, r) {
			redirects = append(redirects, r)
		}
	}
	for _, g := range in.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			return RegisteredClient{}, oauthErr(http.StatusBadRequest, "invalid_client_metadata", "Unsupported grant_type "+g+".")
		}
	}
	for _, rt := range in.ResponseTypes {
		if rt != "code" {
			return RegisteredClient{}, oauthErr(http.StatusBadRequest, "invalid_client_metadata", "Unsupported response_type "+rt+".")
		}
	}
	name := strings.TrimSpace(in.ClientName)
	if !utf8.ValidString(name) || strings.ContainsFunc(name, isControl) {
		name = ""
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	if name == "" {
		name = defaultConnectorName
	}
	id, err := newID()
	if err != nil {
		return RegisteredClient{}, err
	}
	out := RegisteredClient{ClientID: newClientID(), ClientIDIssuedAt: s.now().Unix(), ClientName: name,
		ClientURI: httpsURL(in.ClientURI), LogoURI: httpsURL(in.LogoURI), RedirectURIs: redirects,
		GrantTypes: []string{"authorization_code", "refresh_token"}, ResponseTypes: []string{"code"},
		TokenEndpointAuthMethod: "none", Scope: strings.Join(parseConnectorScopes(in.Scope), " ")}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		if err := q.InsertConnectorClient(ctx, dbgen.InsertConnectorClientParams{ID: id, ClientID: out.ClientID, Name: name,
			HomepageUrl: out.ClientURI, LogoUrl: out.LogoURI, CallbackUrls: redirects}); err != nil {
			return fmt.Errorf("insert connector client: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Action: ActionConnectorClientRegistered, TargetType: "oauth_app",
			TargetID: id.String(), IP: ip, Data: map[string]any{"client_id": out.ClientID, "name": name,
				"redirect_hosts": clientOfApp(OAuthApp{CallbackURLs: redirects}).RedirectHosts()}})
	})
	if err != nil {
		return RegisteredClient{}, err
	}
	s.log.InfoContext(ctx, "connector client registered", "client_id", out.ClientID)
	return out, nil
}

// ---- Authorization request ----

// ConnectorAuthorizeRequest holds the parameters of GET /oauth/authorize,
// passed on to the consent page.
type ConnectorAuthorizeRequest struct {
	ClientID            string
	RedirectURI         string
	ResponseType        string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
	Resource            string
}

// ConnectorAuthorizeError is an invalid authorization request whose
// redirect URI is valid: the browser goes back to the client with the
// error (RFC 6749 §4.1.2.1).
type ConnectorAuthorizeError struct {
	Code        string
	Description string
	redirect    string
	state       string
	issuer      string
}

func (e *ConnectorAuthorizeError) Error() string { return e.Code + ": " + e.Description }

// URL is where the browser goes with the error.
func (e *ConnectorAuthorizeError) URL() string {
	return withQuery(e.redirect, map[string]string{"error": e.Code, "error_description": e.Description,
		"state": e.state, "iss": e.issuer})
}

// withQuery adds the non-empty values to the query of raw.
func withQuery(raw string, values map[string]string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for k, v := range values {
		if v != "" {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// connectorRequest is a validated authorization request.
type connectorRequest struct {
	app      OAuthApp
	redirect string
	scopes   []string
}

// parseConnectorScopes keeps the known scopes of a space-separated list;
// none means repo:read and user:read.
func parseConnectorScopes(scope string) []string {
	var out []string
	for _, sc := range strings.Fields(scope) {
		if slices.Contains(authz.ConnectorScopes, sc) && !slices.Contains(out, sc) {
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		out = []string{authz.ConnectorScopeRepoRead, authz.ConnectorScopeUserRead}
	}
	return out
}

// sameResource compares resource indicators, ignoring a trailing slash.
func sameResource(a, b string) bool {
	return strings.TrimRight(a, "/") == strings.TrimRight(b, "/")
}

// CheckConnectorAuthorize validates an authorization request. Errors are
// *AuthorizeError when the browser cannot be sent back (unknown client,
// bad redirect_uri), *ConnectorAuthorizeError when it can, or
// ErrConnectorsDisabled.
func (s *Service) CheckConnectorAuthorize(ctx context.Context, req ConnectorAuthorizeRequest) error {
	_, err := s.checkConnector(ctx, s.q, req)
	return err
}

func (s *Service) checkConnector(ctx context.Context, q *dbgen.Queries, req ConnectorAuthorizeRequest) (connectorRequest, error) {
	if !s.mcpEnabled {
		return connectorRequest{}, ErrConnectorsDisabled
	}
	app, err := lookupApp(ctx, q, req.ClientID)
	if errors.Is(err, ErrNotFound) || err == nil && !app.Connector() {
		return connectorRequest{}, &AuthorizeError{NotFound: true, Msg: "unknown client_id"}
	}
	if err != nil {
		return connectorRequest{}, err
	}
	redirect := req.RedirectURI
	switch {
	case redirect == "" && len(app.CallbackURLs) == 1:
		redirect = app.CallbackURLs[0]
	case redirect == "" || !connectorRedirectRegistered(redirect, app.CallbackURLs):
		return connectorRequest{}, &AuthorizeError{Msg: "the redirect_uri is not registered for this client"}
	}
	fail := func(code, desc string) (connectorRequest, error) {
		return connectorRequest{}, &ConnectorAuthorizeError{Code: code, Description: desc, redirect: redirect,
			state: req.State, issuer: s.issuer}
	}
	switch {
	case len(req.State) > 2000:
		return fail("invalid_request", "state is too long")
	case req.ResponseType != "code":
		return fail("unsupported_response_type", "response_type must be code")
	case req.CodeChallengeMethod != "S256" || !validChallenge(req.CodeChallenge):
		return fail("invalid_request", "PKCE is required: code_challenge with code_challenge_method S256")
	case req.Resource != "" && !sameResource(req.Resource, s.MCPResource()):
		// Older clients send no resource: /mcp is the only one there is.
		return fail("invalid_target", "unknown resource; use "+s.MCPResource())
	}
	return connectorRequest{app: app, redirect: redirect, scopes: parseConnectorScopes(req.Scope)}, nil
}

// ConnectorConsent describes a valid request for the consent page.
type ConnectorConsent struct {
	Client      ConnectorClient
	RedirectURI string
	Resource    string
	// RequestedScopes are the known scopes asked for (repo:read and
	// user:read when none).
	RequestedScopes []string
	// Permissions are those the page starts from: the current grant of
	// the user, or the defaults of the scopes.
	Permissions authz.AppPermissions
	// Existing is the user's connection with the client that was used last,
	// if any, and Profiles are all of them.
	Existing *Connection
	Profiles []Connection
	// LastChoice is the connection of the user, with any client, that was
	// made or changed last: a new one may start from it.
	LastChoice *Connection
	// AdminAvailable is whether the user may grant the admin area.
	AdminAvailable bool
}

// ConnectorConsent checks a request for the consent page of p.
func (s *Service) ConnectorConsent(ctx context.Context, p auth.Principal, req ConnectorAuthorizeRequest) (ConnectorConsent, error) {
	cr, err := s.checkConnector(ctx, s.q, req)
	if err != nil {
		return ConnectorConsent{}, err
	}
	c := ConnectorConsent{Client: clientOfApp(cr.app), RedirectURI: cr.redirect, Resource: s.MCPResource(),
		RequestedScopes: cr.scopes, Permissions: authz.ConnectorDefaults(cr.scopes, p.IsAdmin()), AdminAvailable: p.IsAdmin()}
	all, err := s.ListConnections(ctx, p.UserID)
	if err != nil {
		return ConnectorConsent{}, err
	}
	for i := range all {
		conn := &all[i]
		if conn.Client.ID == cr.app.ID {
			c.Profiles = append(c.Profiles, *conn)
		}
		if c.LastChoice == nil || conn.UpdatedAt.After(c.LastChoice.UpdatedAt) {
			c.LastChoice = conn
		}
	}
	if len(c.Profiles) > 0 { // the first is the one used last
		c.Existing, c.Permissions = &c.Profiles[0], c.Profiles[0].Permissions
	}
	return c, nil
}

// ConnectorDecision is what the user chose on the consent page.
type ConnectorDecision struct {
	Approve bool
	// ConnectionID is the connection to update. Without it Name makes a new
	// one; without both the one used last is updated, or made.
	ConnectionID uuid.UUID
	Name         string
	// Permissions nil means the defaults of the requested scopes.
	Permissions   authz.AppPermissions
	RepoSelection string
	RepoIDs       []uuid.UUID
	OwnerIDs      []uuid.UUID
	Destructive   bool
	// GitAccess and Lifetime keep the current values when nil and "".
	GitAccess *bool
	Lifetime  string
}

// Lifetimes of a connection.
const (
	LifetimeHour  = "1h"
	LifetimeDay   = "1d"
	LifetimeMonth = "30d"
	LifetimeNone  = "none"
)

// grantSpec is a validated connector grant.
type grantSpec struct {
	name        string
	perms       authz.AppPermissions
	selection   string
	repoIDs     []uuid.UUID
	ownerIDs    []uuid.UUID
	destructive bool
	gitAccess   bool
	expiresAt   *time.Time
}

// expiry is when a connection given lifetime now ends; cur is what "" keeps.
func (s *Service) expiry(lifetime string, cur *time.Time) (*time.Time, error) {
	var d time.Duration
	switch lifetime {
	case "":
		return cur, nil
	case LifetimeNone:
		return nil, nil
	case LifetimeHour:
		d = time.Hour
	case LifetimeDay:
		d = 24 * time.Hour
	case LifetimeMonth:
		d = 30 * 24 * time.Hour
	default:
		return nil, inputErr("expiresIn must be 1h, 1d, 30d or none")
	}
	t := s.now().Add(d)
	return &t, nil
}

// connectionName checks a name chosen by the user.
func connectionName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxConnectionName || !utf8.ValidString(name) ||
		strings.ContainsFunc(name, isControl) {
		return "", inputErr("the name must be 1 to %d characters", maxConnectionName)
	}
	return name, nil
}

// grantInput validates the grant fields chosen by p: known permissions
// (the admin area for instance admins only), a selection and the
// repositories and owners that exist.
func (s *Service) grantInput(ctx context.Context, p auth.Principal, perms authz.AppPermissions, selection string,
	repoIDs, ownerIDs []uuid.UUID, destructive bool) (grantSpec, error) {
	norm, err := authz.NormalizeConnectorPermissions(perms, p.IsAdmin())
	if err != nil {
		return grantSpec{}, inputErr("%s", err.Error())
	}
	g := grantSpec{perms: norm, selection: selection, destructive: destructive, repoIDs: []uuid.UUID{}, ownerIDs: []uuid.UUID{}}
	switch selection {
	case RepoSelectionAll:
		return g, nil
	case RepoSelectionSelected, "":
		g.selection = RepoSelectionSelected
	default:
		return grantSpec{}, inputErr("repoSelection must be all or selected")
	}
	if len(repoIDs) > maxConnectorRepos || len(ownerIDs) > maxConnectorOwners {
		return grantSpec{}, inputErr("select at most %d repositories and %d owners", maxConnectorRepos, maxConnectorOwners)
	}
	if len(repoIDs) > 0 {
		rows, err := s.q.ListRepoNamesByIDs(ctx, repoIDs)
		if err != nil {
			return grantSpec{}, fmt.Errorf("list repos: %w", err)
		}
		for _, r := range rows {
			g.repoIDs = append(g.repoIDs, r.ID)
		}
	}
	if len(ownerIDs) > 0 {
		rows, err := s.q.ListNamespacesByIDs(ctx, ownerIDs)
		if err != nil {
			return grantSpec{}, fmt.Errorf("list owners: %w", err)
		}
		for _, r := range rows {
			g.ownerIDs = append(g.ownerIDs, r.ID)
		}
	}
	return g, nil
}

// DecideConnector records the decision of p on a connector authorization
// request and returns the URL the browser goes to: the redirect URI with a
// code, or with an error. Approving creates or updates a grant of p for the
// client.
func (s *Service) DecideConnector(ctx context.Context, p auth.Principal, req ConnectorAuthorizeRequest, d ConnectorDecision, ip string) (string, error) {
	cr, err := s.checkConnector(ctx, s.q, req)
	var ae *ConnectorAuthorizeError
	if errors.As(err, &ae) {
		return ae.URL(), nil
	}
	if err != nil {
		return "", err
	}
	if !d.Approve {
		return withQuery(cr.redirect, map[string]string{"error": "access_denied",
			"error_description": "The user denied the request.", "state": req.State, "iss": s.issuer}), nil
	}
	perms := d.Permissions
	if perms == nil {
		perms = authz.ConnectorDefaults(cr.scopes, p.IsAdmin())
	}
	spec, err := s.grantInput(ctx, p, perms, d.RepoSelection, d.RepoIDs, d.OwnerIDs, d.Destructive)
	if err != nil {
		return "", err
	}
	if d.Name != "" {
		if spec.name, err = connectionName(d.Name); err != nil {
			return "", err
		}
	}
	raw, codeHash := newClientSecret()
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		grantID, err := s.saveGrant(ctx, q, p.UserID, cr.app, d, spec, ip)
		if err != nil {
			return err
		}
		if err := q.InsertConnectorCode(ctx, dbgen.InsertConnectorCodeParams{CodeHash: codeHash, AppID: cr.app.ID,
			UserID: p.UserID, RedirectUri: cr.redirect, Scopes: cr.scopes, CodeChallenge: req.CodeChallenge,
			ExpiresAt: pgTime(s.now().Add(OAuthCodeTTL)), Resource: s.MCPResource(),
			ConnectorGrantID: uuid.NullUUID{UUID: grantID, Valid: true}}); err != nil {
			return fmt.Errorf("insert connector code: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return withQuery(cr.redirect, map[string]string{"code": raw, "state": req.State, "iss": s.issuer}), nil
}

// grantData is the audit data of a grant.
func grantData(clientID string, g grantSpec) map[string]any {
	out := map[string]any{"client_id": clientID, "name": g.name, "permissions": g.perms, "repo_selection": g.selection,
		"repos": len(g.repoIDs), "owners": len(g.ownerIDs), "destructive": g.destructive, "git_access": g.gitAccess}
	if g.expiresAt != nil {
		out["expires_at"] = g.expiresAt.UTC().Format(time.RFC3339)
	}
	return out
}

// saveGrant creates the connection of userID with app that d describes, or
// updates the one it names. g holds the validated choices.
func (s *Service) saveGrant(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, app OAuthApp, d ConnectorDecision, g grantSpec, ip string) (uuid.UUID, error) {
	id := d.ConnectionID
	if id == uuid.Nil && d.Name == "" {
		last, err := q.LastConnectorGrantOfApp(ctx, dbgen.LastConnectorGrantOfAppParams{AppID: app.ID, UserID: userID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, fmt.Errorf("get last connector grant: %w", err)
		}
		id = last
	}
	if id != uuid.Nil {
		cur, err := q.GetConnectorGrantForUpdate(ctx, dbgen.GetConnectorGrantForUpdateParams{GrantID: id, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && cur.AppID != app.ID {
			return uuid.Nil, ErrNotFound
		}
		if err != nil {
			return uuid.Nil, fmt.Errorf("get connector grant: %w", err)
		}
		if g.name == "" {
			g.name = cur.Name
		}
		g.gitAccess = cur.GitAccess
		if d.GitAccess != nil {
			g.gitAccess = *d.GitAccess
		}
		if g.expiresAt, err = s.expiry(d.Lifetime, ts(cur.ExpiresAt)); err != nil {
			return uuid.Nil, err
		}
		if g.expiresAt != nil && !g.expiresAt.After(s.now()) {
			return uuid.Nil, &AppInputError{Msg: "this connection has expired: choose how long it works from now on",
				Code: CodeConnectionExpired}
		}
		return id, updateGrant(ctx, q, cur, app.ClientID, g, ip)
	}
	var err error
	if g.expiresAt, err = s.expiry(d.Lifetime, nil); err != nil {
		return uuid.Nil, err
	}
	g.gitAccess = d.GitAccess != nil && *d.GitAccess
	if n, err := q.CountConnectorGrantsOfApp(ctx, dbgen.CountConnectorGrantsOfAppParams{AppID: app.ID, UserID: userID}); err != nil {
		return uuid.Nil, fmt.Errorf("count connector grants: %w", err)
	} else if n >= maxConnectionsPerApp {
		return uuid.Nil, inputErr("at most %d connections with the same app: remove one in Settings > AI connections", maxConnectionsPerApp)
	}
	if id, err = newID(); err != nil {
		return uuid.Nil, err
	}
	perms, err := json.Marshal(g.perms)
	if err != nil {
		return uuid.Nil, fmt.Errorf("encode permissions: %w", err)
	}
	err = q.InsertConnectorGrant(ctx, dbgen.InsertConnectorGrantParams{ID: id, UserID: userID, AppID: app.ID, Name: g.name,
		Permissions: perms, RepoSelection: g.selection, RepoIds: g.repoIDs, OwnerIds: g.ownerIDs, Destructive: g.destructive,
		GitAccess: g.gitAccess, ExpiresAt: pgTimeOf(g.expiresAt)})
	if isUniqueViolation(err) {
		return uuid.Nil, errNameTaken(g.name)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert connector grant: %w", err)
	}
	return id, audit.Record(ctx, q, audit.Event{Actor: userID, Action: ActionConnectorGrantCreated, TargetType: "connector_grant",
		TargetID: id.String(), IP: ip, Data: grantData(app.ClientID, g)})
}

func errNameTaken(name string) error {
	return &AppInputError{Msg: fmt.Sprintf("this app already has a connection called %q: choose another name", name),
		Code: CodeConnectionNameTaken}
}

// updateGrant writes g over cur, which the caller has locked. The Git
// credentials end when what the connection may do changes.
func updateGrant(ctx context.Context, q *dbgen.Queries, cur dbgen.ConnectorGrant, clientID string, g grantSpec, ip string) error {
	perms, err := json.Marshal(g.perms)
	if err != nil {
		return fmt.Errorf("encode permissions: %w", err)
	}
	n, err := q.UpdateConnectorGrant(ctx, dbgen.UpdateConnectorGrantParams{Name: g.name, Permissions: perms,
		RepoSelection: g.selection, RepoIds: g.repoIDs, OwnerIds: g.ownerIDs, Destructive: g.destructive,
		GitAccess: g.gitAccess, ExpiresAt: pgTimeOf(g.expiresAt), UserID: cur.UserID, GrantID: cur.ID})
	if isUniqueViolation(err) {
		return errNameTaken(g.name)
	}
	if err != nil {
		return fmt.Errorf("update connector grant: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	old := authz.AppPermissions{}
	if err := json.Unmarshal(cur.Permissions, &old); err != nil {
		return fmt.Errorf("decode connector permissions: %w", err)
	}
	if !old.Equal(g.perms) || cur.RepoSelection != g.selection || cur.Destructive != g.destructive || cur.GitAccess != g.gitAccess ||
		!sameIDs(cur.RepoIds, g.repoIDs) || !sameIDs(cur.OwnerIds, g.ownerIDs) {
		if err := q.DeleteGitCredentialsOfGrant(ctx, cur.ID); err != nil {
			return fmt.Errorf("delete git credentials: %w", err)
		}
	}
	return audit.Record(ctx, q, audit.Event{Actor: cur.UserID, Action: ActionConnectorGrantUpdated, TargetType: "connector_grant",
		TargetID: cur.ID.String(), IP: ip, Data: grantData(clientID, g)})
}

func sameIDs(a, b []uuid.UUID) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(id uuid.UUID) bool { return !slices.Contains(b, id) })
}

// ---- Token endpoint ----

// ConnectorTokenRequest is a request of POST /oauth/token.
type ConnectorTokenRequest struct {
	GrantType    string
	ClientID     string
	Code         string
	RedirectURI  string
	CodeVerifier string
	RefreshToken string
	Resource     string
}

// ConnectorTokens is a successful answer of the token endpoint.
type ConnectorTokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	Scope        string
}

// ConnectorToken serves the token endpoint. Errors are *OAuthError values
// for the OAuth error codes, others are internal failures.
func (s *Service) ConnectorToken(ctx context.Context, req ConnectorTokenRequest, ip string) (ConnectorTokens, error) {
	if !s.mcpEnabled {
		return ConnectorTokens{}, ErrConnectorsDisabled
	}
	if req.Resource != "" && !sameResource(req.Resource, s.MCPResource()) {
		return ConnectorTokens{}, oauthErr(http.StatusBadRequest, "invalid_target", "unknown resource; use "+s.MCPResource())
	}
	var out ConnectorTokens
	var result *OAuthError
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		app, err := lookupApp(ctx, q, req.ClientID)
		if errors.Is(err, ErrNotFound) || err == nil && !app.Connector() {
			result = errInvalidClient
			return nil
		}
		if err != nil {
			return err
		}
		switch req.GrantType {
		case "authorization_code":
			out, result, err = s.exchangeConnectorCode(ctx, q, app, req, ip)
		case "refresh_token":
			out, result, err = s.refreshConnector(ctx, q, app, req, ip)
		default:
			result = oauthErr(http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
		}
		return err
	})
	if err != nil {
		return ConnectorTokens{}, err
	}
	if result != nil {
		return ConnectorTokens{}, result
	}
	return out, nil
}

func (s *Service) exchangeConnectorCode(ctx context.Context, q *dbgen.Queries, app OAuthApp, req ConnectorTokenRequest, ip string) (ConnectorTokens, *OAuthError, error) {
	if req.Code == "" || len(req.Code) > 200 {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	row, err := q.GetOAuthCodeForUpdate(ctx, auth.HashToken(req.Code))
	if errors.Is(err, pgx.ErrNoRows) {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	if err != nil {
		return ConnectorTokens{}, nil, fmt.Errorf("get oauth code: %w", err)
	}
	if row.AppID != app.ID || row.UsedAt.Valid || !row.ExpiresAt.Time.After(s.now()) || !row.ConnectorGrantID.Valid {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	if req.RedirectURI != row.RedirectUri {
		return ConnectorTokens{}, oauthErr(http.StatusBadRequest, "invalid_grant", "redirect_uri does not match the authorization request"), nil
	}
	sum := sha256.Sum256([]byte(req.CodeVerifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	if req.CodeVerifier == "" || subtle.ConstantTimeCompare([]byte(got), []byte(row.CodeChallenge)) != 1 {
		return ConnectorTokens{}, oauthErr(http.StatusBadRequest, "invalid_grant", "code_verifier does not match the code_challenge"), nil
	}
	if req.Resource != "" && !sameResource(req.Resource, row.Resource) {
		return ConnectorTokens{}, oauthErr(http.StatusBadRequest, "invalid_target", "resource does not match the authorization request"), nil
	}
	if err := q.UseOAuthCode(ctx, row.CodeHash); err != nil {
		return ConnectorTokens{}, nil, fmt.Errorf("use oauth code: %w", err)
	}
	family, err := newID()
	if err != nil {
		return ConnectorTokens{}, nil, err
	}
	out, err := s.issueConnectorTokens(ctx, q, app, tokenFamily{userID: row.UserID, grantID: row.ConnectorGrantID.UUID, id: family},
		ip, "authorization_code")
	return out, nil, err
}

func (s *Service) refreshConnector(ctx context.Context, q *dbgen.Queries, app OAuthApp, req ConnectorTokenRequest, ip string) (ConnectorTokens, *OAuthError, error) {
	if !validRefreshToken(req.RefreshToken) {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	row, err := lockRefreshToken(ctx, q, req.RefreshToken)
	if errors.Is(err, pgx.ErrNoRows) {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	if err != nil {
		return ConnectorTokens{}, nil, err
	}
	if row.AppID != app.ID {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	family := tokenFamily{userID: row.UserID, grantID: row.GrantID, id: row.FamilyID}
	reused := row.UsedAt.Valid
	if reused && s.now().Sub(row.UsedAt.Time) > ConnectorRefreshGrace {
		// A token rotated long ago came back: it leaked, or the client is
		// confused. Its sign-in ends (RFC 9700 §4.14.2); the grant stays,
		// so that connecting again starts from the chosen permissions.
		if err := revokeFamily(ctx, q, family); err != nil {
			return ConnectorTokens{}, nil, err
		}
		if err := audit.Record(ctx, q, audit.Event{Actor: row.UserID, Action: ActionConnectorRefreshReuse,
			TargetType: "connector_grant", TargetID: row.GrantID.String(), IP: ip,
			Data: map[string]any{"client_id": app.ClientID}}); err != nil {
			return ConnectorTokens{}, nil, err
		}
		s.log.WarnContext(ctx, "connector refresh token reused; sign-in revoked", "user_id", row.UserID,
			"client_id", app.ClientID, "grant_id", row.GrantID)
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	if !row.ExpiresAt.Time.After(s.now()) || row.SuspendedAt.Valid {
		return ConnectorTokens{}, errInvalidGrant, nil
	}
	if !reused {
		if err := q.UseRefreshToken(ctx, row.TokenHash); err != nil {
			return ConnectorTokens{}, nil, fmt.Errorf("use refresh token: %w", err)
		}
	}
	out, err := s.issueConnectorTokens(ctx, q, app, family, ip, "refresh_token")
	return out, nil, err
}

// lockRefreshToken returns the row of a refresh token. The rotations and
// revocations of a connection run one at a time: the lock is on its grant,
// taken first. pgx.ErrNoRows when the token is unknown.
func lockRefreshToken(ctx context.Context, q *dbgen.Queries, token string) (dbgen.GetRefreshTokenForUpdateRow, error) {
	hash := auth.HashToken(token)
	if err := q.LockConnectorGrantOfToken(ctx, hash); err != nil {
		return dbgen.GetRefreshTokenForUpdateRow{}, fmt.Errorf("lock connector grant: %w", err)
	}
	row, err := q.GetRefreshTokenForUpdate(ctx, hash)
	if err != nil {
		return row, fmt.Errorf("get refresh token: %w", err)
	}
	return row, nil
}

// tokenFamily is one sign-in of a client: the tokens that descend from the
// same authorization code.
type tokenFamily struct {
	userID, grantID, id uuid.UUID
}

// revokeFamily deletes the access and refresh tokens of f.
func revokeFamily(ctx context.Context, q *dbgen.Queries, f tokenFamily) error {
	if err := q.DeleteRefreshTokenFamily(ctx, dbgen.DeleteRefreshTokenFamilyParams{GrantID: f.grantID, FamilyID: f.id}); err != nil {
		return fmt.Errorf("delete refresh tokens: %w", err)
	}
	if err := q.DeleteGitCredentialsOfFamily(ctx, dbgen.DeleteGitCredentialsOfFamilyParams{GrantID: f.grantID, FamilyID: f.id}); err != nil {
		return fmt.Errorf("delete git credentials: %w", err)
	}
	if err := q.DeleteConnectorTokenFamily(ctx, dbgen.DeleteConnectorTokenFamilyParams{
		ConnectorGrantID:  uuid.NullUUID{UUID: f.grantID, Valid: true},
		ConnectorFamilyID: uuid.NullUUID{UUID: f.id, Valid: true}}); err != nil {
		return fmt.Errorf("delete access tokens: %w", err)
	}
	return nil
}

func validRefreshToken(s string) bool {
	rest, ok := strings.CutPrefix(s, RefreshTokenPrefix)
	return ok && auth.ValidTokenFormat(rest)
}

// issueConnectorTokens creates an access token and a refresh token of
// family f. The caller runs it in a transaction.
func (s *Service) issueConnectorTokens(ctx context.Context, q *dbgen.Queries, app OAuthApp, f tokenFamily, ip, grant string) (ConnectorTokens, error) {
	userID, grantID := f.userID, f.grantID
	g, err := q.GetConnectorGrantAuth(ctx, grantID)
	if err != nil {
		return ConnectorTokens{}, fmt.Errorf("get connector grant: %w", err)
	}
	perms := authz.AppPermissions{}
	_ = json.Unmarshal(g.Permissions, &perms)
	scopes := authz.ConnectorTokenScopes(perms, true)
	grantRef := uuid.NullUUID{UUID: grantID, Valid: true}
	if err := q.DeleteExpiredConnectorTokens(ctx, grantRef); err != nil {
		return ConnectorTokens{}, fmt.Errorf("delete expired connector tokens: %w", err)
	}
	id, err := newID()
	if err != nil {
		return ConnectorTokens{}, err
	}
	name := app.Name
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	idText := id.String()
	name += " (MCP " + idText[len(idText)-8:] + ")"
	access, hash := auth.NewAccessToken()
	if err := q.InsertConnectorToken(ctx, dbgen.InsertConnectorTokenParams{ID: id, UserID: userID, Name: name, TokenHash: hash,
		Hint: auth.TokenHint(access), Scopes: scopes, ExpiresAt: pgTime(s.now().Add(ConnectorAccessTTL)),
		ConnectorGrantID: grantRef, ConnectorFamilyID: uuid.NullUUID{UUID: f.id, Valid: true}}); err != nil {
		return ConnectorTokens{}, fmt.Errorf("insert connector token: %w", err)
	}
	rt, _ := auth.NewToken()
	refresh := RefreshTokenPrefix + rt
	if err := q.InsertRefreshToken(ctx, dbgen.InsertRefreshTokenParams{TokenHash: auth.HashToken(refresh), GrantID: grantID, FamilyID: f.id,
		ExpiresAt: pgTime(s.now().Add(ConnectorRefreshTTL))}); err != nil {
		return ConnectorTokens{}, fmt.Errorf("insert refresh token: %w", err)
	}
	if err := q.TouchOAuthApp(ctx, app.ID); err != nil {
		return ConnectorTokens{}, fmt.Errorf("touch connector client: %w", err)
	}
	if err := q.TouchConnectorGrant(ctx, grantID); err != nil {
		return ConnectorTokens{}, fmt.Errorf("touch connector grant: %w", err)
	}
	s.log.DebugContext(ctx, "connector token issued", "user_id", userID, "client_id", app.ClientID, "token_id", id,
		"grant", grant, "ip", ip)
	return ConnectorTokens{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(ConnectorAccessTTL.Seconds()),
		Scope: strings.Join(scopes, " ")}, nil
}

// RevokeConnectorToken revokes a token of clientID (RFC 7009): a refresh
// token ends its sign-in, and the connection when it was the last one; an
// access token ends only itself. Unknown tokens are ignored; an unknown
// client is an *OAuthError.
func (s *Service) RevokeConnectorToken(ctx context.Context, clientID, token, ip string) error {
	if !s.mcpEnabled {
		return ErrConnectorsDisabled
	}
	var result *OAuthError
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		app, err := lookupApp(ctx, q, clientID)
		if errors.Is(err, ErrNotFound) || err == nil && !app.Connector() {
			result = errInvalidClient
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case validRefreshToken(token):
			row, err := lockRefreshToken(ctx, q, token)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && row.AppID != app.ID {
				return nil
			}
			if err != nil {
				return err
			}
			if err := revokeFamily(ctx, q, tokenFamily{userID: row.UserID, grantID: row.GrantID, id: row.FamilyID}); err != nil {
				return err
			}
			if signedIn, err := q.ConnectorGrantSignedIn(ctx, row.GrantID); err != nil {
				return fmt.Errorf("get connector sign-ins: %w", err)
			} else if signedIn {
				return nil
			}
			if _, err := q.DeleteConnectorGrant(ctx, row.GrantID); err != nil {
				return fmt.Errorf("delete connector grant: %w", err)
			}
			return audit.Record(ctx, q, audit.Event{Actor: row.UserID, Action: ActionConnectorGrantRevoked,
				TargetType: "connector_grant", TargetID: row.GrantID.String(), IP: ip,
				Data: map[string]any{"client_id": app.ClientID, "by": "client"}})
		case auth.ValidAccessTokenFormat(token):
			row, err := q.GetConnectorTokenByHash(ctx, auth.HashToken(token))
			if errors.Is(err, pgx.ErrNoRows) || err == nil && row.ClientID != app.ClientID {
				return nil
			}
			if err != nil {
				return fmt.Errorf("get connector token: %w", err)
			}
			if _, err := q.DeleteToken(ctx, row.ID); err != nil {
				return fmt.Errorf("delete token: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if result != nil {
		return result
	}
	return nil
}

// ConnectorGrant resolves the grant of a connector token for the auth
// middleware (auth.ConnectorLookup) and records its use.
func (s *Service) ConnectorGrant(ctx context.Context, grantID uuid.UUID) (*auth.ConnectorGrant, error) {
	g, err := s.loadGrant(ctx, grantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrNoToken
	}
	if err != nil {
		return nil, err
	}
	if err := s.q.TouchConnectorGrant(ctx, g.ID); err != nil {
		return nil, fmt.Errorf("touch connector grant: %w", err)
	}
	if err := s.q.TouchOAuthApp(ctx, g.AppID); err != nil {
		return nil, fmt.Errorf("touch connector client: %w", err)
	}
	return g, nil
}

// ConnectionCaller returns user p as connection id of theirs acts, for the
// test of the connection.
func (s *Service) ConnectionCaller(ctx context.Context, p auth.Principal, id uuid.UUID) (auth.Principal, error) {
	g, err := s.loadGrant(ctx, id)
	if err != nil {
		return auth.Principal{}, err
	}
	return auth.Principal{UserID: p.UserID, Username: p.Username, Role: p.Role, Method: auth.MethodToken, Connector: g,
		Scopes: authz.ConnectorTokenScopes(g.Permissions, p.IsAdmin())}, nil
}

func (s *Service) loadGrant(ctx context.Context, id uuid.UUID) (*auth.ConnectorGrant, error) {
	row, err := s.q.GetConnectorGrantAuth(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get connector grant: %w", err)
	}
	perms := authz.AppPermissions{}
	if err := json.Unmarshal(row.Permissions, &perms); err != nil {
		return nil, fmt.Errorf("decode connector permissions: %w", err)
	}
	return &auth.ConnectorGrant{ID: row.ID, AppID: row.AppID, ClientID: row.ClientID, Name: row.Name, Permissions: perms,
		AllRepos: row.RepoSelection == RepoSelectionAll, RepoIDs: row.RepoIds, OwnerIDs: row.OwnerIds,
		Destructive: row.Destructive, GitAccess: row.GitAccess, ExpiresAt: row.ExpiresAt.Time}, nil
}
