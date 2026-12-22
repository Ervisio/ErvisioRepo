package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/auth/mfa"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
)

// Confirmation of sensitive changes: a browser session has to prove again who
// is there when the last proof is older than auth.confirm_ttl. The operations
// are listed here, by operationId; the ones that take a password or a code in
// their body (password change, second factors) check it in the mfa and identity
// packages. Access tokens, connectors and apps never come here.

// confirmAlways lists the operations that always need a confirmed session.
var confirmAlways = map[string]bool{
	// Ways into the account.
	"CreateAccessToken": true, "RenewAccessToken": true, "AddSshKey": true, "AddGpgKey": true,
	"AddEmail": true, "SetPrimaryEmail": true, "DeleteEmail": true, "BeginOidcLink": true, "UnlinkOidc": true,
	// What cannot be undone.
	"DeleteRepo": true, "TransferRepo": true, "DeleteOrg": true,
	// Apps and their secrets.
	"CreateMyOAuthApp": true, "CreateOrgOAuthApp": true, "UpdateOAuthApp": true, "DeleteOAuthApp": true,
	"CreateOAuthAppSecret": true, "DeleteOAuthAppSecret": true,
	"CreateMyApp": true, "CreateOrgApp": true, "UpdateApp": true, "DeleteApp": true, "CreateAppKey": true, "DeleteAppKey": true,
	// What an app may do on the account.
	"InstallApp": true, "UpdateAppInstallation": true, "AcceptAppInstallationPermissions": true,
	// Machines that run the workflows.
	"CreateRepoActionsRegistrationToken": true, "CreateOrgActionsRegistrationToken": true,
	"CreateInstanceActionsRegistrationToken": true,
	// Instance administration. Checks, retries, unlocking and what only
	// tightens access stay out.
	"UpdateInstanceSettings": true, "UpdateAdminUser": true, "ResetAdminUser2fa": true, "CreateAdminUserResetLink": true,
	"VerifyAdminUserEmail": true, "PutAdminStorageTarget": true, "DeleteAdminStorageTarget": true, "PutAdminStoragePolicy": true,
	"PutAdminStorageHotCache": true, "PromoteAdminStorageTarget": true, "PutAdminAvatarStorage": true,
	"SetAutoUpdate": true, "ApplyUpdate": true, "SetInstanceActionsCodeBuild": true, "DeleteInstanceActionsCodeBuild": true,
}

// confirmSome lists the operations that need it only for some requests. An
// error of the check leaves the answer to the operation itself.
var confirmSome = map[string]func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool{
	// Only for more people than now.
	"UpdateRepo": func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool {
		req, ok := request.(v1gen.UpdateRepoRequestObject)
		if !ok || req.Body == nil || req.Body.Visibility == nil || *req.Body.Visibility == v1gen.Private || s.repos == nil {
			return false
		}
		r, err := s.repos.Get(ctx, p, req.Owner, req.Name)
		return err == nil && string(r.Visibility) != string(v1gen.Public) && string(r.Visibility) != string(*req.Body.Visibility)
	},
	// Making somebody an owner is how an organization changes hands.
	"SetOrgMemberRole": func(_ context.Context, _ *v1Server, _ auth.Principal, request any) bool {
		req, ok := request.(v1gen.SetOrgMemberRoleRequestObject)
		return ok && req.Body != nil && req.Body.Role == v1gen.OrgRoleOwner
	},
	"CreateOrgInvite": func(_ context.Context, _ *v1Server, _ auth.Principal, request any) bool {
		req, ok := request.(v1gen.CreateOrgInviteRequestObject)
		return ok && req.Body != nil && req.Body.Role == v1gen.OrgRoleOwner
	},
	// Approving gives a program a token of the account.
	"DecideDeviceAuthorization": func(_ context.Context, _ *v1Server, _ auth.Principal, request any) bool {
		req, ok := request.(v1gen.DecideDeviceAuthorizationRequestObject)
		return ok && req.Body != nil && req.Body.Approve
	},
	"DecideActionsRunnerDevice": func(_ context.Context, _ *v1Server, _ auth.Principal, request any) bool {
		req, ok := request.(v1gen.DecideActionsRunnerDeviceRequestObject)
		return ok && req.Body != nil && req.Body.Approve
	},
	"DecideOAuthConsent": func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool {
		req, ok := request.(v1gen.DecideOAuthConsentRequestObject)
		if !ok || req.Body == nil || !req.Body.Approve || s.creds == nil {
			return false
		}
		b := req.Body
		c, err := s.creds.CheckAuthorize(ctx, p.UserID, credentials.AuthorizeRequest{ClientID: b.ClientId,
			RedirectURI: deref(b.RedirectUri), Scope: deref(b.Scope), State: deref(b.State), CodeChallenge: deref(b.CodeChallenge),
			CodeChallengeMethod: deref(b.CodeChallengeMethod)})
		return err == nil && !c.Granted && slices.ContainsFunc(c.Scopes, func(sc string) bool {
			return sc == auth.ScopeAdmin || strings.HasSuffix(sc, ":write")
		})
	},
	// AI connections that may delete things or use Git.
	"DecideConnectorConsent": func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool {
		req, ok := request.(v1gen.DecideConnectorConsentRequestObject)
		if !ok || req.Body == nil || !req.Body.Approve {
			return false
		}
		b := req.Body
		if deref(b.Destructive) || deref(b.GitAccess) {
			return true
		}
		// An id of zeros is no id, here as in credentials.DecideConnector.
		id := deref(b.ConnectionId)
		if b.GitAccess != nil || s.creds == nil || id == uuid.Nil && deref(b.Name) != "" {
			return false
		}
		// Not said: the connection it updates keeps the Git access it has.
		list, err := s.creds.ListConnections(ctx, p.UserID)
		return err == nil && slices.ContainsFunc(list, func(c credentials.Connection) bool {
			return c.GitAccess && c.Client.ClientID == b.ClientId && (id == uuid.Nil || c.ID == id)
		})
	},
	"UpdateConnection": func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool {
		req, ok := request.(v1gen.UpdateConnectionRequestObject)
		if !ok || req.Body == nil || s.creds == nil {
			return false
		}
		b := req.Body
		if *b == (v1gen.UpdateConnectionJSONRequestBody{Name: b.Name}) {
			return false // only a new name
		}
		c, err := s.creds.GetConnection(ctx, p.UserID, req.Id)
		if b.Destructive != nil {
			c.Destructive = *b.Destructive
		}
		if b.GitAccess != nil {
			c.GitAccess = *b.GitAccess
		}
		return err == nil && (c.Destructive || c.GitAccess)
	},
	"DecideConnectorAccessRequest": func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool {
		req, ok := request.(v1gen.DecideConnectorAccessRequestRequestObject)
		if !ok || req.Body == nil || !req.Body.Approve || s.creds == nil {
			return false
		}
		a, err := s.creds.GetAccessRequest(ctx, p.UserID, req.Id)
		if err != nil || a.Destructive || a.GitAccess {
			return err == nil
		}
		c, err := s.creds.GetConnection(ctx, p.UserID, a.ConnectionID)
		return err == nil && (c.Destructive || c.GitAccess)
	},
	// Keeping a build cache for longer than everybody may, or for ever.
	"PutRepoActionsBuildCache": func(ctx context.Context, s *v1Server, p auth.Principal, request any) bool {
		req, ok := request.(v1gen.PutRepoActionsBuildCacheRequestObject)
		if !ok || req.Body == nil || req.Body.KeepDays == nil || s.actions == nil {
			return false
		}
		set, _, err := s.actions.BuildCache(ctx, p, req.Owner, req.Name)
		return err == nil && set.CanExtend && set.Extends(*req.Body.KeepDays)
	},
}

var errConfirm = problemResponse{status: http.StatusForbidden, code: auth.CodeConfirm, detail: identity.ErrConfirm.Error()}

// requireConfirmation answers confirmation_required to a session that did not
// prove who is there in the last minutes.
func (s *v1Server) requireConfirmation(f v1gen.StrictHandlerFunc, operationID string) v1gen.StrictHandlerFunc {
	always, some := confirmAlways[operationID], confirmSome[operationID]
	if s.mfa == nil || !always && some == nil {
		return f
	}
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		p, ok := auth.PrincipalFrom(ctx)
		if ok && !p.Confirmed(time.Now()) && (always || some(ctx, s, p, request)) {
			return nil, errConfirm.write(w)
		}
		return f(ctx, w, r, request)
	}
}

func (p problemResponse) VisitGetConfirmationResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitConfirmSessionResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p problemResponse) VisitBeginPasskeyConfirmationResponse(w http.ResponseWriter) error {
	return p.write(w)
}

// confirmationProblem is mfaProblem for a caller whose session is valid: what
// is wrong is the proof, never the session.
func confirmationProblem(err error) (problemResponse, bool) {
	pr, ok := mfaProblem(err)
	if ok && pr.status == http.StatusUnauthorized {
		pr.status = http.StatusForbidden
	}
	return pr, ok
}

func (s *v1Server) confirmationDTO(ctx context.Context, p auth.Principal, until time.Time) (v1gen.Confirmation, error) {
	methods, err := s.mfa.ConfirmMethods(ctx, p)
	if err != nil {
		return v1gen.Confirmation{}, err
	}
	out := v1gen.Confirmation{Methods: make([]v1gen.ConfirmationMethods, 0, len(methods))}
	for _, m := range methods {
		out.Methods = append(out.Methods, v1gen.ConfirmationMethods(m))
	}
	if until.After(time.Now()) {
		out.ConfirmedUntil = &until
	}
	return out, nil
}

func (s *v1Server) GetConfirmation(ctx context.Context, _ v1gen.GetConfirmationRequestObject) (v1gen.GetConfirmationResponseObject, error) {
	if s.mfa == nil {
		return errMFAUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	out, err := s.confirmationDTO(ctx, p, p.ConfirmedUntil)
	if err != nil {
		return nil, err
	}
	return v1gen.GetConfirmation200JSONResponse(out), nil
}

func (s *v1Server) BeginPasskeyConfirmation(ctx context.Context, _ v1gen.BeginPasskeyConfirmationRequestObject) (v1gen.BeginPasskeyConfirmationResponseObject, error) {
	if s.mfa == nil {
		return errMFAUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	token, raw, err := s.mfa.BeginPasskeyConfirm(ctx, p, clientOf(ctx))
	if pr, ok := confirmationProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	opts, err := rawObject(raw)
	if err != nil {
		return nil, err
	}
	return v1gen.BeginPasskeyConfirmation200JSONResponse{Challenge: token, Options: opts}, nil
}

func (s *v1Server) ConfirmSession(ctx context.Context, req v1gen.ConfirmSessionRequestObject) (v1gen.ConfirmSessionResponseObject, error) {
	if s.mfa == nil {
		return errMFAUnavailable, nil
	}
	p, ok := caller(ctx)
	if !ok {
		return errAuthRequired, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	b := req.Body
	in := mfa.Confirmation{Reauth: mfa.Reauth{Password: deref(b.Password), Code: deref(b.Code)}, Challenge: deref(b.Challenge)}
	if b.Credential != nil {
		cred, ok := credentialBytes(*b.Credential)
		if !ok {
			return badRequest("invalid credential"), nil
		}
		in.Credential = cred
	}
	c := clientOf(ctx)
	c.Proof = proofOf(b.Proof)
	until, err := s.mfa.Confirm(ctx, p, in, c)
	if pr, ok := confirmationProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := s.confirmationDTO(ctx, p, until)
	if err != nil {
		return nil, err
	}
	return v1gen.ConfirmSession200JSONResponse(out), nil
}

func proofOf(p *v1gen.SolvedProof) *auth.Proof {
	if p == nil {
		return nil
	}
	return &auth.Proof{Challenge: p.Challenge, Solutions: p.Solutions}
}

func (p problemResponse) VisitCreateLoginProofResponse(w http.ResponseWriter) error {
	return p.write(w)
}

// loginProofs is the part of the account service that hands out proofs.
type loginProofs interface {
	LoginProof(ctx context.Context, login string, c identity.Client) (identity.LoginProof, error)
}

func (s *v1Server) CreateLoginProof(ctx context.Context, req v1gen.CreateLoginProofRequestObject) (v1gen.CreateLoginProofResponseObject, error) {
	ids, ok := s.identity.(loginProofs)
	if !ok {
		return errIdentityUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	need, err := ids.LoginProof(ctx, req.Body.Login, clientOf(ctx))
	if pr, ok := identityProblem(err); ok {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	out := v1gen.CreateLoginProof200JSONResponse{Needed: v1gen.LoginProofNeededNone}
	if need.Wait > 0 {
		out.Needed = v1gen.LoginProofNeededWait
		seconds := retryAfterSeconds(need.Wait)
		out.RetryAfter = &seconds
	}
	if ch := need.Challenge; ch != nil {
		out.Needed = v1gen.LoginProofNeededProof
		out.Challenge, out.Puzzles, out.Bits, out.ExpiresAt = &ch.Token, &ch.Puzzles, &ch.Bits, &ch.ExpiresAt
	}
	return noStoreProof(out), nil
}

// noStoreProof keeps challenges, good once, out of the caches.
type noStoreProof v1gen.CreateLoginProof200JSONResponse

func (n noStoreProof) VisitCreateLoginProofResponse(w http.ResponseWriter) error {
	return writeNoStoreJSON(w, http.StatusOK, v1gen.LoginProof(n))
}
