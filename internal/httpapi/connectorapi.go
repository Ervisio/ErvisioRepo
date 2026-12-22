package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

// MCP connectors in /api/v1 (docs/MCP-PLAN.md M2): the consent page of
// /oauth/authorize, the AI connections of the account and the registered
// clients for admins. The OAuth endpoints are in connectoroauth.go.

func (p problemResponse) VisitGetConnectorConsentResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitDecideConnectorConsentResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitListConnectionsResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitGetConnectionResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p problemResponse) VisitUpdateConnectionResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitRevokeConnectionResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitListConnectorClientsResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitDeleteConnectorClientResponse(w http.ResponseWriter) error {
	return p.write(w)
}

// connectorProblem maps the errors of the connector operations.
func connectorProblem(err error) (problemResponse, bool) {
	switch {
	case err == nil:
		return problemResponse{}, false
	case errors.Is(err, credentials.ErrConnectorsDisabled):
		return problemResponse{status: http.StatusNotFound, detail: err.Error()}, true
	case errors.Is(err, credentials.ErrNotFound):
		return problemResponse{status: http.StatusNotFound, detail: "connection not found"}, true
	}
	return oauthProblem(err)
}

func connectorClientDTO(c credentials.ConnectorClient) v1gen.ConnectorClient {
	out := v1gen.ConnectorClient{ClientId: c.ClientID, Name: c.Name, RedirectUris: nonNil(c.RedirectURIs),
		RedirectHosts: nonNil(c.RedirectHosts()), Unverified: true, CreatedAt: c.CreatedAt, LastUsedAt: c.LastUsedAt}
	if c.ClientURI != "" {
		out.ClientUri = &c.ClientURI
	}
	if c.LogoURI != "" {
		out.LogoUri = &c.LogoURI
	}
	return out
}

func aiConnectionDTO(c credentials.Connection) v1gen.Connection {
	out := v1gen.Connection{Id: c.ID, Client: connectorClientDTO(c.Client), Permissions: v1gen.ConnectorPermissions(c.Permissions),
		RepoSelection: v1gen.ConnectionRepoSelection(c.RepoSelection), Destructive: c.Destructive,
		ReconnectNeeded: c.ReconnectNeeded, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, LastUsedAt: c.LastUsedAt,
		Repos: make([]v1gen.ConnectionRepo, 0, len(c.Repos)), Owners: make([]v1gen.ConnectionOwner, 0, len(c.Owners))}
	if out.Permissions == nil {
		out.Permissions = v1gen.ConnectorPermissions{}
	}
	for _, r := range c.Repos {
		out.Repos = append(out.Repos, v1gen.ConnectionRepo{Id: r.ID, Owner: r.Owner, Name: r.Name})
	}
	for _, o := range c.Owners {
		out.Owners = append(out.Owners, v1gen.ConnectionOwner{Id: o.ID, Name: o.Name, Kind: o.Kind})
	}
	return out
}

func uuids(p *[]uuid.UUID) []uuid.UUID {
	if p == nil {
		return nil
	}
	return *p
}

func (s *v1Server) GetConnectorConsent(ctx context.Context, req v1gen.GetConnectorConsentRequestObject) (v1gen.GetConnectorConsentResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	pr := req.Params
	c, err := s.creds.ConnectorConsent(ctx, p, credentials.ConnectorAuthorizeRequest{ClientID: pr.ClientId,
		RedirectURI: deref(pr.RedirectUri), ResponseType: deref(pr.ResponseType), Scope: deref(pr.Scope),
		State: deref(pr.State), CodeChallenge: deref(pr.CodeChallenge), CodeChallengeMethod: deref(pr.CodeChallengeMethod),
		Resource: deref(pr.Resource)})
	var ae *credentials.ConnectorAuthorizeError
	if errors.As(err, &ae) {
		return v1gen.GetConnectorConsent409JSONResponse{Url: ae.URL()}, nil
	}
	if prob, ok := connectorProblem(err); ok {
		return prob, nil
	}
	if err != nil {
		return nil, err
	}
	areas := make([]string, 0, len(authz.ConnectorAccountAreas))
	for _, a := range authz.ConnectorAccountAreas {
		if a != authz.ConnectorAdmin || c.AdminAvailable {
			areas = append(areas, a)
		}
	}
	out := v1gen.GetConnectorConsent200JSONResponse{Client: connectorClientDTO(c.Client), RedirectUri: c.RedirectURI,
		Resource: c.Resource, RequestedScopes: nonNil(c.RequestedScopes), Permissions: v1gen.ConnectorPermissions(c.Permissions),
		RepositoryAreas: authz.ConnectorRepoAreas, AccountAreas: areas, AdminAvailable: c.AdminAvailable}
	if c.Existing != nil {
		e := aiConnectionDTO(*c.Existing)
		out.Existing = &e
	}
	return out, nil
}

func (s *v1Server) DecideConnectorConsent(ctx context.Context, req v1gen.DecideConnectorConsentRequestObject) (v1gen.DecideConnectorConsentResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	b := req.Body
	d := credentials.ConnectorDecision{Approve: b.Approve, RepoIDs: uuids(b.RepoIds), OwnerIDs: uuids(b.OwnerIds),
		Destructive: deref(b.Destructive), RepoSelection: string(deref(b.RepoSelection))}
	if b.Permissions != nil {
		d.Permissions = authz.AppPermissions(*b.Permissions)
	}
	u, err := s.creds.DecideConnector(ctx, p, credentials.ConnectorAuthorizeRequest{ClientID: b.ClientId,
		RedirectURI: deref(b.RedirectUri), ResponseType: deref(b.ResponseType), Scope: deref(b.Scope), State: deref(b.State),
		CodeChallenge: deref(b.CodeChallenge), CodeChallengeMethod: deref(b.CodeChallengeMethod), Resource: deref(b.Resource)},
		d, clientOf(ctx).IP)
	if prob, ok := connectorProblem(err); ok {
		return prob, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.DecideConnectorConsent200JSONResponse{Url: u}, nil
}

func (s *v1Server) ListConnections(ctx context.Context, _ v1gen.ListConnectionsRequestObject) (v1gen.ListConnectionsResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	list, err := s.creds.ListConnections(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	out := make(v1gen.ListConnections200JSONResponse, 0, len(list))
	for _, c := range list {
		out = append(out, aiConnectionDTO(c))
	}
	return out, nil
}

func (s *v1Server) GetConnection(ctx context.Context, req v1gen.GetConnectionRequestObject) (v1gen.GetConnectionResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	c, err := s.creds.GetConnection(ctx, p.UserID, req.Id)
	if prob, ok := connectorProblem(err); ok {
		return prob, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.GetConnection200JSONResponse(aiConnectionDTO(c)), nil
}

func (s *v1Server) UpdateConnection(ctx context.Context, req v1gen.UpdateConnectionRequestObject) (v1gen.UpdateConnectionResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	b := req.Body
	in := credentials.ConnectionUpdate{RepoIDs: b.RepoIds, OwnerIDs: b.OwnerIds, Destructive: b.Destructive}
	if b.Permissions != nil {
		in.Permissions = authz.AppPermissions(*b.Permissions)
	}
	if b.RepoSelection != nil {
		sel := string(*b.RepoSelection)
		in.RepoSelection = &sel
	}
	c, err := s.creds.UpdateConnection(ctx, p, req.Id, in, clientOf(ctx).IP)
	if prob, ok := connectorProblem(err); ok {
		return prob, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.UpdateConnection200JSONResponse(aiConnectionDTO(c)), nil
}

func (p problemResponse) VisitListConnectionActivityResponse(w http.ResponseWriter) error {
	return p.write(w)
}

func (s *v1Server) ListConnectionActivity(ctx context.Context, req v1gen.ListConnectionActivityRequestObject) (v1gen.ListConnectionActivityResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	limit := 20
	if req.Params.Limit != nil {
		limit = min(max(*req.Params.Limit, 1), 100)
	}
	list, more, usage, err := s.creds.ConnectionActivity(ctx, p.UserID, req.Id, deref(req.Params.Before), limit)
	if prob, ok := connectorProblem(err); ok {
		return prob, nil
	}
	if err != nil {
		return nil, err
	}
	out := v1gen.ConnectionActivity{Items: make([]v1gen.ConnectionEvent, 0, len(list)), HasMore: more,
		Usage: v1gen.ConnectionUsage{LastHour: usage.LastHour, LastDay: usage.LastDay, FailedLastDay: usage.FailedLastDay,
			HourlyLimit: usage.HourlyLimit}}
	for _, e := range list {
		out.Items = append(out.Items, v1gen.ConnectionEvent{Id: e.ID, At: e.At, Action: e.Action, Tool: e.Tool, Repo: e.Repo,
			Outcome: e.Outcome})
	}
	return v1gen.ListConnectionActivity200JSONResponse(out), nil
}

func (s *v1Server) RevokeConnection(ctx context.Context, req v1gen.RevokeConnectionRequestObject) (v1gen.RevokeConnectionResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	err := s.creds.RevokeConnection(ctx, p.UserID, req.Id, clientOf(ctx).IP)
	if prob, ok := connectorProblem(err); ok {
		return prob, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.RevokeConnection204Response{}, nil
}

func (s *v1Server) ListConnectorClients(ctx context.Context, _ v1gen.ListConnectorClientsRequestObject) (v1gen.ListConnectorClientsResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	list, err := s.creds.ListConnectorClients(ctx)
	if err != nil {
		return nil, err
	}
	out := make(v1gen.ListConnectorClients200JSONResponse, 0, len(list))
	for _, c := range list {
		dto := connectorClientDTO(c)
		users := c.Users
		dto.Users = &users
		out = append(out, dto)
	}
	return out, nil
}

func (s *v1Server) DeleteConnectorClient(ctx context.Context, req v1gen.DeleteConnectorClientRequestObject) (v1gen.DeleteConnectorClientResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	err := s.creds.DeleteConnectorClient(ctx, p.UserID, req.ClientId, clientOf(ctx).IP)
	if errors.Is(err, credentials.ErrNotFound) {
		return problemResponse{status: http.StatusNotFound, detail: "client not found"}, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.DeleteConnectorClient204Response{}, nil
}
