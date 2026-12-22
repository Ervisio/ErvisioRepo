package identity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Trusted devices and confirmations: when the second factor is skipped, and
// when a session has to prove again who is there.

// Audit actions of this file.
const (
	actionDeviceTrusted   = "user.device_trusted"
	actionDeviceForgotten = "user.device_forgotten"
	actionConfirmed       = "user.session_confirmed"
	actionAdminForgotten  = "admin.user_devices_forgotten"
)

// Errors of this file.
var (
	// ErrConfirm asks the user to prove again who they are.
	ErrConfirm    = errors.New("confirm who you are to go on")
	ErrDeviceName = errors.New("the name can have up to 64 characters")
)

const (
	maxDeviceName = 64
	// maxTrustedDevices bounds the devices of an account; a new one takes the
	// place of the oldest.
	maxTrustedDevices = 20
)

// TrustedDevice is a browser that skips the second factor of an account.
type TrustedDevice struct {
	ID         uuid.UUID
	Name       string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
	LastUsedAt time.Time
	ExpiresAt  time.Time
	// Current is the browser that asks.
	Current bool
}

// NewDevice is a device just trusted, with the token for its cookie.
type NewDevice struct {
	Token     string
	ExpiresAt time.Time
}

// TrustedDeviceTTL is how long a browser may skip the second factor; zero
// when the instance does not allow it.
func (s *Service) TrustedDeviceTTL() time.Duration {
	return time.Duration(s.policy.Get().TrustedDeviceTTL)
}

// trustedSince is the oldest instant a device may have been trusted at. ok is
// false when no device is.
func (s *Service) trustedSince() (since pgtype.Timestamptz, ok bool) {
	ttl := s.TrustedDeviceTTL()
	return pgtype.Timestamptz{Time: s.now().Add(-ttl), Valid: true}, ttl > 0
}

func (s *Service) findDevice(ctx context.Context, userID uuid.UUID, tokens []string) (dbgen.FindTrustedDeviceRow, bool, error) {
	since, ok := s.trustedSince()
	if !ok || len(tokens) == 0 {
		return dbgen.FindTrustedDeviceRow{}, false, nil
	}
	hashes := make([][]byte, 0, len(tokens))
	for _, t := range tokens {
		hashes = append(hashes, auth.HashToken(t))
	}
	d, err := s.q.FindTrustedDevice(ctx, dbgen.FindTrustedDeviceParams{UserID: userID, TokenHashes: hashes, CreatedAfter: since})
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, fmt.Errorf("find trusted device: %w", err)
	}
	return d, true, nil
}

// UseTrustedDevice reports whether the browser of c skips the second factor of
// an account whose first factor was just checked, and records the use.
func (s *Service) UseTrustedDevice(ctx context.Context, userID uuid.UUID, c Client) (bool, error) {
	d, ok, err := s.findDevice(ctx, userID, c.Devices)
	if err != nil || !ok {
		return false, err
	}
	if err := s.q.TouchTrustedDevice(ctx, dbgen.TouchTrustedDeviceParams{ID: d.ID, Ip: c.IP, UserAgent: cutAgent(c.UserAgent),
		Now: pgtype.Timestamptz{Time: s.now(), Valid: true}}); err != nil {
		return false, fmt.Errorf("touch trusted device: %w", err)
	}
	return true, nil
}

// TrustDevice makes the browser of c skip the second factor of the account
// from now on. It returns nil when the instance does not allow it.
func (s *Service) TrustDevice(ctx context.Context, userID uuid.UUID, name string, c Client) (*NewDevice, error) {
	ttl := s.TrustedDeviceTTL()
	if ttl <= 0 {
		return nil, nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("device id: %w", err)
	}
	token, hash := auth.NewToken()
	now := s.now()
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		if err := q.InsertTrustedDevice(ctx, dbgen.InsertTrustedDeviceParams{ID: id, TokenHash: hash, UserID: userID, Name: name,
			Ip: c.IP, UserAgent: cutAgent(c.UserAgent), Now: pgtype.Timestamptz{Time: now, Valid: true}}); err != nil {
			return fmt.Errorf("insert trusted device: %w", err)
		}
		if err := q.DeleteOldTrustedDevices(ctx, dbgen.DeleteOldTrustedDevicesParams{UserID: userID, Keep: maxTrustedDevices}); err != nil {
			return fmt.Errorf("delete old trusted devices: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: userID, Action: actionDeviceTrusted, TargetType: "device",
			TargetID: id.String(), IP: c.IP})
	})
	if err != nil {
		return nil, err
	}
	return &NewDevice{Token: token, ExpiresAt: now.Add(ttl)}, nil
}

func cutAgent(ua string) string {
	if len(ua) > 512 {
		return strings.ToValidUTF8(ua[:512], "")
	}
	return ua
}

// ListTrustedDevices returns the trusted devices of the account, the last
// used first.
func (s *Service) ListTrustedDevices(ctx context.Context, userID uuid.UUID, c Client) ([]TrustedDevice, error) {
	since, ok := s.trustedSince()
	if !ok {
		return nil, nil
	}
	rows, err := s.q.ListTrustedDevices(ctx, dbgen.ListTrustedDevicesParams{UserID: userID, CreatedAfter: since})
	if err != nil {
		return nil, fmt.Errorf("list trusted devices: %w", err)
	}
	ttl := s.TrustedDeviceTTL()
	out := make([]TrustedDevice, 0, len(rows))
	for _, r := range rows {
		mine := slices.ContainsFunc(c.Devices, func(t string) bool { return string(auth.HashToken(t)) == string(r.TokenHash) })
		out = append(out, TrustedDevice{ID: r.ID, Name: r.Name, IP: r.Ip, UserAgent: r.UserAgent, CreatedAt: r.CreatedAt.Time,
			LastUsedAt: r.LastUsedAt.Time, ExpiresAt: r.CreatedAt.Time.Add(ttl), Current: mine})
	}
	return out, nil
}

// ForgetTrustedDevice asks one device for the second factor again.
func (s *Service) ForgetTrustedDevice(ctx context.Context, userID, id uuid.UUID, c Client) error {
	n, err := s.q.DeleteTrustedDevice(ctx, dbgen.DeleteTrustedDeviceParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("delete trusted device: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	s.record(ctx, audit.Event{Actor: userID, Action: actionDeviceForgotten, TargetType: "device", TargetID: id.String(), IP: c.IP})
	return nil
}

// ForgetTrustedDevices asks every device for the second factor again.
func (s *Service) ForgetTrustedDevices(ctx context.Context, userID uuid.UUID, c Client) error {
	if err := forgetDevices(ctx, s.q, userID); err != nil {
		return err
	}
	s.record(ctx, audit.Event{Actor: userID, Action: actionDeviceForgotten, TargetType: "user", TargetID: userID.String(), IP: c.IP})
	return nil
}

// AdminForgetTrustedDevices does it for the account of somebody else.
func (s *Service) AdminForgetTrustedDevices(ctx context.Context, actor uuid.UUID, username string, c Client) error {
	return s.tx(ctx, func(q *dbgen.Queries) error {
		u, err := s.humanAccount(ctx, q, username)
		if err != nil {
			return err
		}
		if err := forgetDevices(ctx, q, u.ID); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Event{Actor: actor, Action: actionAdminForgotten, TargetType: "user",
			TargetID: u.ID.String(), IP: c.IP})
	})
}

// dropSignIns belongs to every change of the password or of the second factors:
// it forgets what the old ones opened, the trusted devices and the sign-ins
// that wait for a second factor.
func dropSignIns(ctx context.Context, q *dbgen.Queries, userID uuid.UUID) error {
	if err := q.DeleteUserMFAChallenges(ctx, userID); err != nil {
		return fmt.Errorf("delete mfa challenges: %w", err)
	}
	return forgetDevices(ctx, q, userID)
}

func forgetDevices(ctx context.Context, q *dbgen.Queries, userID uuid.UUID) error {
	if _, err := q.DeleteUserTrustedDevices(ctx, userID); err != nil {
		return fmt.Errorf("forget trusted devices: %w", err)
	}
	return nil
}

func checkDeviceName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxDeviceName || !utf8.ValidString(name) ||
		strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return "", ErrDeviceName
	}
	return name, nil
}

// RenameSession names the device of a session; an empty name removes it.
func (s *Service) RenameSession(ctx context.Context, userID, id uuid.UUID, name string) error {
	name, err := checkDeviceName(name)
	if err != nil {
		return err
	}
	n, err := s.q.RenameUserSession(ctx, dbgen.RenameUserSessionParams{ID: id, UserID: userID, Name: name})
	if err != nil {
		return fmt.Errorf("rename session: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RenameTrustedDevice names a trusted device; an empty name removes it.
func (s *Service) RenameTrustedDevice(ctx context.Context, userID, id uuid.UUID, name string) error {
	name, err := checkDeviceName(name)
	if err != nil {
		return err
	}
	n, err := s.q.RenameTrustedDevice(ctx, dbgen.RenameTrustedDeviceParams{ID: id, UserID: userID, Name: name})
	if err != nil {
		return fmt.Errorf("rename trusted device: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// deviceName is the name the user gave to the browser of c: the one of the
// session it had, or of the trusted device it is.
func (s *Service) deviceName(ctx context.Context, userID uuid.UUID, oldToken string, c Client) (string, error) {
	if auth.ValidTokenFormat(oldToken) {
		name, err := s.q.SessionDeviceName(ctx, dbgen.SessionDeviceNameParams{TokenHash: auth.HashToken(oldToken), UserID: userID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", fmt.Errorf("name of the device: %w", err)
		}
		if name != "" {
			return name, nil
		}
	}
	d, _, err := s.findDevice(ctx, userID, c.Devices)
	return d.Name, err
}

// ConfirmSession records that the user of the session of p just proved who
// they are.
func (s *Service) ConfirmSession(ctx context.Context, p auth.Principal) error {
	if p.Method != auth.MethodSession {
		return nil
	}
	if _, err := s.q.ConfirmSession(ctx, dbgen.ConfirmSessionParams{ID: p.SessionID, UserID: p.UserID,
		ConfirmedAt: pgtype.Timestamptz{Time: s.now(), Valid: true}}); err != nil {
		return fmt.Errorf("confirm session: %w", err)
	}
	return nil
}

// RecordConfirmation audits a confirmation and returns until when it holds.
func (s *Service) RecordConfirmation(ctx context.Context, p auth.Principal, method string, c Client) time.Time {
	s.record(ctx, audit.Event{Actor: p.UserID, Action: actionConfirmed, TargetType: "session", TargetID: p.SessionID.String(),
		IP: c.IP, Data: map[string]any{"method": method}})
	return s.now().Add(s.sessions.InForce().Confirm)
}

// HasPassword reports whether the account can sign in with a password.
func (s *Service) HasPassword(ctx context.Context, userID uuid.UUID) (bool, error) {
	ok, err := s.q.UserHasPassword(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("check password: %w", err)
	}
	return ok, nil
}
