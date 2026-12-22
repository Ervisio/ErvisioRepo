package mfa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
)

// A session confirms who is there with the password, a code or a passkey; the
// sensitive changes of the next minutes (auth.confirm_ttl) ask no more.

// Ways to confirm a session.
const (
	ConfirmPassword = "password"
	ConfirmPasskey  = "passkey"
	ConfirmCode     = "code"
)

// Confirmation is a proof of identity of a signed-in user: a Reauth or the
// response to BeginPasskeyConfirm.
type Confirmation struct {
	Reauth
	Challenge  string
	Credential []byte
}

// ConfirmMethods lists how the account of p can confirm a session. It is empty
// for an account that only signs in through an external provider.
func (s *Service) ConfirmMethods(ctx context.Context, p auth.Principal) ([]string, error) {
	out := []string{}
	has, err := s.ids.HasPassword(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	if has {
		out = append(out, ConfirmPassword)
	}
	f, err := s.factors(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	if f.passkeys > 0 && s.wa != nil {
		out = append(out, ConfirmPasskey)
	}
	if f.totp || f.recovery > 0 {
		out = append(out, ConfirmCode)
	}
	return out, nil
}

// BeginPasskeyConfirm returns the options to confirm the session of p with a
// passkey of the account, and the token to send back with the response.
func (s *Service) BeginPasskeyConfirm(ctx context.Context, p auth.Principal, c identity.Client) (string, json.RawMessage, error) {
	if s.wa == nil {
		return "", nil, ErrWebAuthnOff
	}
	u, err := s.loadUser(ctx, p.UserID, false)
	if err != nil {
		return "", nil, err
	}
	if len(u.creds) == 0 || len(u.handle) == 0 {
		return "", nil, ErrNotEnabled
	}
	assertion, session, err := s.wa.BeginLogin(u, webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return "", nil, fmt.Errorf("begin confirmation: %w", err)
	}
	return s.ceremony(ctx, kindConfirm, uuid.NullUUID{UUID: p.UserID, Valid: true}, assertion, session, c)
}

// Confirm checks a proof of identity and returns until when the session of p
// may make sensitive changes.
func (s *Service) Confirm(ctx context.Context, p auth.Principal, in Confirmation, c identity.Client) (time.Time, error) {
	method := ConfirmCode
	switch {
	case len(in.Credential) > 0:
		method = ConfirmPasskey
		if err := s.provePasskey(ctx, p, in, c); err != nil {
			return time.Time{}, err
		}
	default:
		if in.Password != "" {
			method = ConfirmPassword
		}
		if err := s.prove(ctx, p, in.Reauth, c); err != nil {
			return time.Time{}, err
		}
	}
	if err := s.ids.ConfirmSession(ctx, p); err != nil {
		return time.Time{}, err
	}
	return s.ids.RecordConfirmation(ctx, p, method, c), nil
}

func (s *Service) provePasskey(ctx context.Context, p auth.Principal, in Confirmation, c identity.Client) error {
	if s.wa == nil {
		return ErrWebAuthnOff
	}
	ch, session, err := s.takeCeremony(ctx, in.Challenge, kindConfirm)
	if errors.Is(err, ErrChallenge) || err == nil && ch.UserID.UUID != p.UserID {
		return ErrInvalidPasskey // the session is fine, only this response is not
	}
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(in.Credential)
	if err != nil {
		return s.rejectPasskey("", c)
	}
	u, err := s.loadUser(ctx, p.UserID, false)
	if err != nil {
		return err
	}
	cred, err := s.wa.ValidateLogin(u, session, parsed)
	if err != nil || cred.Authenticator.CloneWarning {
		return s.rejectPasskey(u.name, c)
	}
	return s.touchCredential(ctx, p.UserID, cred)
}
