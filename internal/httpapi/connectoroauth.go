package httpapi

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
)

// connectorConsentPath is the SPA route of the connector consent page.
const connectorConsentPath = "/oauth/consent"

// mountConnectorOAuth mounts the OAuth authorization server of the MCP
// connectors (docs/MCP-PLAN.md M1): discovery (RFC 9728, RFC 8414),
// dynamic client registration (RFC 7591), authorization, token (RFC 6749)
// and revocation (RFC 7009). They use no cookies, so they need no CSRF
// protection, and allow any origin for browser-based MCP clients. With
// mcp.enabled off they answer 404.
func mountConnectorOAuth(r chi.Router, d Deps) {
	if d.Credentials == nil {
		return
	}
	creds := d.Credentials
	h := &connectorOAuth{d: d, creds: creds}
	r.Group(func(r chi.Router) {
		r.Use(h.enabled, corsAnyOrigin)
		r.Get("/.well-known/oauth-protected-resource", h.resourceMetadata)
		r.Get("/.well-known/oauth-protected-resource/mcp", h.resourceMetadata)
		r.Get("/.well-known/oauth-authorization-server", h.serverMetadata)
		r.Post("/oauth/register", h.register)
		r.Get("/oauth/authorize", h.authorize)
		r.Post("/oauth/token", h.token)
		r.Post("/oauth/revoke", h.revoke)
		for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp",
			"/.well-known/oauth-authorization-server", "/oauth/register", "/oauth/token", "/oauth/revoke"} {
			r.Options(p, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		}
	})
}

// mountMCP mounts the MCP endpoint of the connectors (docs/MCP-PLAN.md M3):
// a connector access token is required (401 with the RFC 9728 challenge
// otherwise), and the tools call the REST API in-process through root.
// With mcp.enabled off it answers 404.
func mountMCP(r chi.Router, d Deps, root http.Handler) {
	if d.Credentials == nil || d.MCP == nil || d.Auth == nil {
		return
	}
	h := &connectorOAuth{d: d, creds: d.Credentials}
	mcp := d.MCP(root)
	metadata := d.Credentials.Issuer() + "/.well-known/oauth-protected-resource/mcp"
	r.Group(func(r chi.Router) {
		r.Use(h.enabled, corsAnyOrigin)
		r.Options("/mcp", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		r.With(d.Auth.RequireConnector(metadata)).Handle("/mcp", mcp)
	})
}

// JSON bodies of the OAuth endpoints, shaped by the RFCs (documented in
// api/openapi.yaml; the generated code leaves them out with the operations).
type (
	resourceMetadataBody struct {
		Resource               string   `json:"resource"`
		AuthorizationServers   []string `json:"authorization_servers"`
		ScopesSupported        []string `json:"scopes_supported"`
		BearerMethodsSupported []string `json:"bearer_methods_supported"`
		ResourceName           string   `json:"resource_name"`
	}
	serverMetadataBody struct {
		Issuer                                 string   `json:"issuer"`
		AuthorizationEndpoint                  string   `json:"authorization_endpoint"`
		TokenEndpoint                          string   `json:"token_endpoint"`
		RegistrationEndpoint                   string   `json:"registration_endpoint,omitempty"`
		RevocationEndpoint                     string   `json:"revocation_endpoint"`
		ScopesSupported                        []string `json:"scopes_supported"`
		ResponseTypesSupported                 []string `json:"response_types_supported"`
		GrantTypesSupported                    []string `json:"grant_types_supported"`
		CodeChallengeMethodsSupported          []string `json:"code_challenge_methods_supported"`
		TokenEndpointAuthMethodsSupported      []string `json:"token_endpoint_auth_methods_supported"`
		RevocationEndpointAuthMethodsSupported []string `json:"revocation_endpoint_auth_methods_supported"`
		AuthorizationResponseIssSupported      bool     `json:"authorization_response_iss_parameter_supported"`
	}
	oauthErrorBody struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description,omitempty"`
	}
	tokenResponseBody struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
	}
)

type connectorOAuth struct {
	d     Deps
	creds *credentials.Service
}

func (h *connectorOAuth) enabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.creds.ConnectorsEnabled() {
			writeProblem(w, http.StatusNotFound, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// corsAnyOrigin lets browser-based clients (MCP Inspector) call the OAuth
// endpoints. No credentials are allowed, so cookies never travel.
func corsAnyOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Expose-Headers", "WWW-Authenticate, Mcp-Session-Id")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, MCP-Protocol-Version, Mcp-Session-Id")
			h.Set("Access-Control-Max-Age", "86400")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *connectorOAuth) resourceMetadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, resourceMetadataBody{Resource: h.creds.MCPResource(),
		AuthorizationServers: []string{h.creds.Issuer()}, ScopesSupported: authz.ConnectorScopes,
		BearerMethodsSupported: []string{"header"}, ResourceName: "ErvisioRepo"})
}

func (h *connectorOAuth) serverMetadata(w http.ResponseWriter, _ *http.Request) {
	base := h.creds.Issuer()
	m := serverMetadataBody{Issuer: base, AuthorizationEndpoint: base + "/oauth/authorize",
		TokenEndpoint: base + "/oauth/token", RevocationEndpoint: base + "/oauth/revoke", ScopesSupported: authz.ConnectorScopes,
		ResponseTypesSupported: []string{"code"}, GrantTypesSupported: []string{"authorization_code", "refresh_token"},
		CodeChallengeMethodsSupported: []string{"S256"}, TokenEndpointAuthMethodsSupported: []string{"none"},
		RevocationEndpointAuthMethodsSupported: []string{"none"}, AuthorizationResponseIssSupported: true}
	if h.creds.DynamicRegistration() {
		m.RegistrationEndpoint = base + "/oauth/register"
	}
	writeJSON(w, http.StatusOK, m)
}

// writeOAuthError answers an RFC 6749 / RFC 7591 JSON error, or 500.
func (h *connectorOAuth) writeOAuthError(w http.ResponseWriter, r *http.Request, err error) {
	var oe *credentials.OAuthError
	switch {
	case errors.As(err, &oe):
		if oe.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(oe.RetryAfter.Seconds())+1))
		}
		if oe.Status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_client"`)
		}
		writeJSON(w, oe.Status, oauthErrorBody{Error: oe.Code, ErrorDescription: oe.Description})
	case errors.Is(err, credentials.ErrConnectorsDisabled), errors.Is(err, credentials.ErrRegistrationDisabled):
		writeProblem(w, http.StatusNotFound, err.Error())
	default:
		h.d.Log.ErrorContext(r.Context(), "connector oauth", "path", r.URL.Path, "error", err)
		writeJSON(w, http.StatusInternalServerError, oauthErrorBody{Error: "server_error", ErrorDescription: "Internal server error."})
	}
}

func (h *connectorOAuth) register(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxOAuthBody)
	var in credentials.ClientRegistration
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		h.writeOAuthError(w, r, &credentials.OAuthError{Status: http.StatusBadRequest, Code: "invalid_client_metadata",
			Description: "The body must be JSON."})
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		h.writeOAuthError(w, r, &credentials.OAuthError{Status: http.StatusBadRequest, Code: "invalid_client_metadata",
			Description: "The body is not valid client metadata."})
		return
	}
	out, err := h.creds.RegisterConnectorClient(r.Context(), in, auth.ClientIP(r, h.d.Auth.TrustedProxies))
	if err != nil {
		h.writeOAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func connectorAuthorizeRequest(q url.Values) credentials.ConnectorAuthorizeRequest {
	return credentials.ConnectorAuthorizeRequest{ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"),
		ResponseType: q.Get("response_type"), Scope: q.Get("scope"), State: q.Get("state"),
		CodeChallenge: q.Get("code_challenge"), CodeChallengeMethod: q.Get("code_challenge_method"),
		Resource: q.Get("resource")}
}

// authorize validates the request and sends the browser to the consent
// page, which signs the user in first when needed.
func (h *connectorOAuth) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	err := h.creds.CheckConnectorAuthorize(r.Context(), connectorAuthorizeRequest(q))
	var ae *credentials.ConnectorAuthorizeError
	var bad *credentials.AuthorizeError
	switch {
	case err == nil:
		http.Redirect(w, r, connectorConsentPath+"?"+q.Encode(), http.StatusFound) //nolint:gosec // fixed same-origin path
	case errors.As(err, &ae):
		http.Redirect(w, r, ae.URL(), http.StatusFound)
	case errors.As(err, &bad):
		writeProblem(w, http.StatusBadRequest, bad.Msg)
	case errors.Is(err, credentials.ErrConnectorsDisabled):
		writeProblem(w, http.StatusNotFound, err.Error())
	default:
		h.d.Log.ErrorContext(r.Context(), "connector authorize", "error", err)
		writeProblem(w, http.StatusInternalServerError, "")
	}
}

// connectorForm parses the form-encoded body of the token and revocation
// endpoints. A client_id sent with HTTP Basic is accepted too.
func connectorForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxOAuthBody)
	if err := r.ParseForm(); err != nil {
		return nil, false
	}
	f := r.PostForm
	if user, _, ok := r.BasicAuth(); ok && f.Get("client_id") == "" {
		if id, err := url.QueryUnescape(user); err == nil {
			f.Set("client_id", id)
		}
	}
	return f, true
}

func (h *connectorOAuth) token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Pragma", "no-cache")
	f, ok := connectorForm(w, r)
	if !ok {
		h.writeOAuthError(w, r, &credentials.OAuthError{Status: http.StatusBadRequest, Code: "invalid_request",
			Description: "The body must be form-encoded."})
		return
	}
	tok, err := h.creds.ConnectorToken(r.Context(), credentials.ConnectorTokenRequest{GrantType: f.Get("grant_type"),
		ClientID: f.Get("client_id"), Code: f.Get("code"), RedirectURI: f.Get("redirect_uri"),
		CodeVerifier: f.Get("code_verifier"), RefreshToken: f.Get("refresh_token"), Resource: f.Get("resource")},
		auth.ClientIP(r, h.d.Auth.TrustedProxies))
	if err != nil {
		h.writeOAuthError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, tokenResponseBody{AccessToken: tok.AccessToken, TokenType: "Bearer",
		ExpiresIn: tok.ExpiresIn, RefreshToken: tok.RefreshToken, Scope: tok.Scope})
}

func (h *connectorOAuth) revoke(w http.ResponseWriter, r *http.Request) {
	f, ok := connectorForm(w, r)
	if !ok {
		h.writeOAuthError(w, r, &credentials.OAuthError{Status: http.StatusBadRequest, Code: "invalid_request",
			Description: "The body must be form-encoded."})
		return
	}
	err := h.creds.RevokeConnectorToken(r.Context(), f.Get("client_id"), f.Get("token"),
		auth.ClientIP(r, h.d.Auth.TrustedProxies))
	if err != nil {
		h.writeOAuthError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}
