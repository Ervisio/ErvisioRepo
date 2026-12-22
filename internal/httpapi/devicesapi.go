package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

// Trusted devices, names of the sessions, and the notices about access tokens
// that expire soon.

func (p problemResponse) VisitRenameSessionResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitListTrustedDevicesResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitRenameTrustedDeviceResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitForgetTrustedDeviceResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitForgetTrustedDevicesResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitRenewAccessTokenResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitListAccountNoticesResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitMarkAccountNoticesReadResponse(w http.ResponseWriter) error {
	return p.write(w)
}

func (s *v1Server) RenameSession(ctx context.Context, req v1gen.RenameSessionRequestObject) (v1gen.RenameSessionResponseObject, error) {
	acct, p, pr := s.account(ctx)
	if pr != nil {
		return *pr, nil
	}
	if req.Body == nil {
		return badRequest("request body required"), nil
	}
	err := acct.RenameSession(ctx, p.UserID, req.Id, req.Body.Name)
	if pr, ok := accountProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.RenameSession204Response{}, nil
}

func (s *v1Server) ListTrustedDevices(ctx context.Context, _ v1gen.ListTrustedDevicesRequestObject) (v1gen.ListTrustedDevicesResponseObject, error) {
	acct, p, pr := s.account(ctx)
	if pr != nil {
		return *pr, nil
	}
	list, err := acct.ListTrustedDevices(ctx, p.UserID, clientOf(ctx))
	if err != nil {
		return nil, err
	}
	out := make(v1gen.ListTrustedDevices200JSONResponse, 0, len(list))
	for _, d := range list {
		out = append(out, v1gen.TrustedDevice{Id: d.ID, Current: d.Current, Name: nonEmpty(d.Name), Ip: d.IP, UserAgent: d.UserAgent,
			CreatedAt: d.CreatedAt, LastUsedAt: d.LastUsedAt, ExpiresAt: d.ExpiresAt})
	}
	return out, nil
}

func (s *v1Server) RenameTrustedDevice(ctx context.Context, req v1gen.RenameTrustedDeviceRequestObject) (v1gen.RenameTrustedDeviceResponseObject, error) {
	acct, p, pr := s.account(ctx)
	if pr != nil {
		return *pr, nil
	}
	if req.Body == nil {
		return badRequest("request body required"), nil
	}
	err := acct.RenameTrustedDevice(ctx, p.UserID, req.Id, req.Body.Name)
	if pr, ok := accountProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.RenameTrustedDevice204Response{}, nil
}

func (s *v1Server) ForgetTrustedDevice(ctx context.Context, req v1gen.ForgetTrustedDeviceRequestObject) (v1gen.ForgetTrustedDeviceResponseObject, error) {
	acct, p, pr := s.account(ctx)
	if pr != nil {
		return *pr, nil
	}
	err := acct.ForgetTrustedDevice(ctx, p.UserID, req.Id, clientOf(ctx))
	if pr, ok := accountProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.ForgetTrustedDevice204Response{}, nil
}

func (s *v1Server) ForgetTrustedDevices(ctx context.Context, _ v1gen.ForgetTrustedDevicesRequestObject) (v1gen.ForgetTrustedDevicesResponseObject, error) {
	acct, p, pr := s.account(ctx)
	if pr != nil {
		return *pr, nil
	}
	if err := acct.ForgetTrustedDevices(ctx, p.UserID, clientOf(ctx)); err != nil {
		return nil, err
	}
	return v1gen.ForgetTrustedDevices204Response{}, nil
}

func (s *v1Server) RenewAccessToken(ctx context.Context, req v1gen.RenewAccessTokenRequestObject) (v1gen.RenewAccessTokenResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	var expires time.Time
	if req.Body != nil && req.Body.ExpiresAt != nil {
		expires = *req.Body.ExpiresAt
	}
	t, err := s.creds.RenewToken(ctx, p, req.Id, expires, clientOf(ctx).IP)
	if pr, ok := credentialsProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	return v1gen.RenewAccessToken200JSONResponse(tokenDTO(t)), nil
}

func (s *v1Server) ListAccountNotices(ctx context.Context, _ v1gen.ListAccountNoticesRequestObject) (v1gen.ListAccountNoticesResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	list, err := s.creds.TokenNotices(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	out := make(v1gen.ListAccountNotices200JSONResponse, 0, len(list))
	for _, n := range list {
		dto := v1gen.AccountNotice{Id: n.TokenID, Kind: v1gen.TokenExpiring, Unread: n.Unread, CreatedAt: n.CreatedAt}
		dto.Token.Id, dto.Token.Name, dto.Token.ExpiresAt = n.TokenID, n.Name, n.ExpiresAt
		out = append(out, dto)
	}
	return out, nil
}

func (s *v1Server) MarkAccountNoticesRead(ctx context.Context, _ v1gen.MarkAccountNoticesReadRequestObject) (v1gen.MarkAccountNoticesReadResponseObject, error) {
	if s.creds == nil {
		return errCredentialsUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	if err := s.creds.ReadTokenNotices(ctx, p.UserID); err != nil {
		return nil, err
	}
	return v1gen.MarkAccountNoticesRead204Response{}, nil
}
