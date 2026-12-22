package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

// Codes of the sign-in and account errors, next to the ones of the auth
// middleware. They are part of the API: the web interface translates them.
const (
	codeInvalidCredentials = "invalid_credentials" //nolint:gosec // error code, not a credential
	codeOTPInvalid         = "otp_invalid"
	codeChallengeExpired   = "challenge_expired"
	codePasskeyInvalid     = "passkey_invalid"
	codeRateLimited        = "rate_limited"
	codeSuspended          = "account_suspended"
	codeEmailNotVerified   = "email_not_verified"
	codeWeakPassword       = "weak_password"
	codeUsernameInvalid    = "username_invalid"
	codeUsernameReserved   = "username_reserved"
	codeUsernameTaken      = "username_taken"
	codeEmailInvalid       = "email_invalid"
	codeEmailTaken         = "email_taken"
	codeEmailLimit         = "email_limit"
	codeEmailPrimary       = "email_primary"
	codeEmailUnverified    = "email_unverified"
	codeLinkInvalid        = "link_invalid"
	codeRegistrationClosed = "registration_closed"
	codeInviteRequired     = "invite_required"
	codeMailDisabled       = "mail_disabled"
	codeReauthFailed       = "reauth_failed"
	code2FARequired        = "two_factor_required"
	code2FAMissing         = "two_factor_missing"
	code2FAExists          = "two_factor_exists"
	code2FANoSetup         = "two_factor_no_setup"
	code2FANotSetUp        = "two_factor_not_set_up"
	codePasskeysOff        = "passkeys_unavailable"
	codePasskeyName        = "passkey_name_invalid"
	codeDeviceName         = "device_name_invalid"
	codeRenewExpired       = "token_expired_renew"
)

// writeProblem writes an RFC 9457 error. detail must never contain secrets.
func writeProblem(w http.ResponseWriter, status int, detail string) {
	writeProblemCode(w, status, "", detail)
}

// writeProblemCode is writeProblem with a machine-readable code.
func writeProblemCode(w http.ResponseWriter, status int, code, detail string) {
	p := v1gen.Problem{Type: "about:blank", Title: http.StatusText(status), Status: status}
	if detail != "" {
		p.Detail = &detail
	}
	if code != "" {
		p.Code = &code
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}

func problemHandler(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { writeProblem(w, status, "") }
}
