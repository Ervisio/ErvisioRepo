package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// ErrNoSession means the token does not name a live session.
var ErrNoSession = errors.New("no valid session")

// SessionStore is the subset of dbgen.Querier used by Sessions.
type SessionStore interface {
	InsertSession(ctx context.Context, arg dbgen.InsertSessionParams) error
	GetSessionByTokenHash(ctx context.Context, tokenHash []byte) (dbgen.GetSessionByTokenHashRow, error)
	TouchSession(ctx context.Context, id uuid.UUID) error
	ExtendSession(ctx context.Context, arg dbgen.ExtendSessionParams) (int64, error)
	DeleteSession(ctx context.Context, id uuid.UUID) error
	DeleteUserSessions(ctx context.Context, userID uuid.UUID) (int64, error)
}

// Session is a live browser session.
type Session struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Username  string
	Role      string
	CSRFToken string
	// ExpiresAt is the last instant of the session however much it is used.
	ExpiresAt time.Time
	// Temporary sessions end with the browser, or after a short time without
	// use.
	Temporary bool
	// ConfirmedUntil is when the user has to prove again who they are before
	// a sensitive change.
	ConfirmedUntil time.Time
	// Extended reports that ExpiresAt moved further than the cookie of the
	// browser goes: it has to be set again.
	Extended bool
}

// CookieExpiry is when the browser may forget the session cookie; zero means
// when it closes.
func (s Session) CookieExpiry() time.Time {
	if s.Temporary {
		return time.Time{}
	}
	return s.ExpiresAt
}

// Principal returns the caller authenticated by s.
func (s Session) Principal() Principal {
	return Principal{UserID: s.UserID, Username: s.Username, Role: s.Role, Method: MethodSession, SessionID: s.ID,
		ConfirmedUntil: s.ConfirmedUntil}
}

// NewSession is a session just created, with the secrets to hand to the
// browser. They are never stored in clear.
type NewSession struct {
	Session
	Token string
}

// Lifetimes bound the sessions.
type Lifetimes struct {
	// Idle is the longest time without use and MaxAge the longest one since
	// the sign-in.
	Idle   time.Duration
	MaxAge time.Duration
	// TemporaryIdle replaces Idle for the sessions that end with the browser.
	TemporaryIdle time.Duration
	// Confirm is how long a proof of identity is good for sensitive changes.
	Confirm time.Duration
}

// temporaryMaxAge bounds the sessions that should end with the browser: some
// browsers restore them when they start, and a page left open keeps one in use.
const temporaryMaxAge = 24 * time.Hour

// Defaults of the lifetimes left at zero.
const (
	defaultTemporaryIdle = 2 * time.Hour
	defaultConfirm       = 15 * time.Minute
)

// Of returns the idle time and the maximum age of a session.
func (l Lifetimes) Of(temporary bool) (idle, maxAge time.Duration) {
	if !temporary {
		return l.Idle, l.MaxAge
	}
	return min(l.TemporaryIdle, l.Idle), min(temporaryMaxAge, l.MaxAge)
}

// Sessions manages database sessions with an idle and an absolute expiry.
type Sessions struct {
	Store  SessionStore
	Idle   time.Duration
	MaxAge time.Duration
	// Lifetimes, when set, replaces Idle and MaxAge with the values in force
	// at each call, so that a settings change applies at once.
	Lifetimes func() Lifetimes
	Now       func() time.Time // defaults to time.Now
}

// InForce returns the lifetimes that apply now.
func (s *Sessions) InForce() Lifetimes {
	l := Lifetimes{Idle: s.Idle, MaxAge: s.MaxAge}
	if s.Lifetimes != nil {
		l = s.Lifetimes()
	}
	if l.TemporaryIdle <= 0 {
		l.TemporaryIdle = defaultTemporaryIdle
	}
	if l.Confirm <= 0 {
		l.Confirm = defaultConfirm
	}
	return l
}

func (s *Sessions) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Browser is where a session starts. IP, UserAgent and Name are informational.
type Browser struct {
	IP        string
	UserAgent string
	// Name is the one the user gave to the device.
	Name string
	// Temporary asks for a session that ends with the browser.
	Temporary bool
}

// Create starts a session for a user who just proved who they are.
func (s *Sessions) Create(ctx context.Context, user Principal, b Browser) (NewSession, error) {
	token, hash := NewToken()
	csrf, _ := NewToken()
	id, err := uuid.NewV7()
	if err != nil {
		return NewSession{}, fmt.Errorf("session id: %w", err)
	}
	if len(b.UserAgent) > 512 {
		b.UserAgent = b.UserAgent[:512]
	}
	life, now := s.InForce(), s.now()
	_, maxAge := life.Of(b.Temporary)
	expires := now.Add(maxAge)
	if err := s.Store.InsertSession(ctx, dbgen.InsertSessionParams{
		ID: id, TokenHash: hash, UserID: user.UserID, CsrfToken: csrf, Ip: b.IP, UserAgent: b.UserAgent,
		ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true}, Persistent: !b.Temporary,
		ConfirmedAt: pgtype.Timestamptz{Time: now, Valid: true}, Name: b.Name,
	}); err != nil {
		return NewSession{}, fmt.Errorf("insert session: %w", err)
	}
	return NewSession{
		Session: Session{ID: id, UserID: user.UserID, Username: user.Username, Role: user.Role, CSRFToken: csrf, ExpiresAt: expires,
			Temporary: b.Temporary, ConfirmedUntil: now.Add(life.Confirm)},
		Token: token,
	}, nil
}

// Lookup returns the live session named by token. An expired session, or
// one of a suspended user, is deleted and reported as ErrNoSession.
func (s *Sessions) Lookup(ctx context.Context, token string) (Session, error) {
	if !ValidTokenFormat(token) {
		return Session{}, ErrNoSession
	}
	return s.LookupHash(ctx, HashToken(token))
}

// LookupHash rechecks a parent session referenced by an internal grant.
// The hash must come from the server's session store, never from a browser.
func (s *Sessions) LookupHash(ctx context.Context, hash []byte) (Session, error) {
	row, err := s.Store.GetSessionByTokenHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("get session: %w", err)
	}
	life := s.InForce()
	last, ended := s.ends(row, life)
	if ended {
		if err := s.Store.DeleteSession(ctx, row.ID); err != nil {
			return Session{}, fmt.Errorf("delete expired session: %w", err)
		}
		return Session{}, ErrNoSession
	}
	if err := s.Store.TouchSession(ctx, row.ID); err != nil {
		return Session{}, fmt.Errorf("touch session: %w", err)
	}
	out := Session{ID: row.ID, UserID: row.UserID, Username: row.Username, Role: row.Role,
		CSRFToken: row.CsrfToken, ExpiresAt: row.ExpiresAt.Time, Temporary: !row.Persistent}
	if row.ConfirmedAt.Valid {
		out.ConfirmedUntil = row.ConfirmedAt.Time.Add(life.Confirm)
	}
	// A longer maximum age applies too: to the sessions of the releases that
	// had a shorter one, and after a change of the setting.
	if row.CreatedAt.Valid && last.After(row.ExpiresAt.Time.Add(time.Minute)) {
		n, err := s.Store.ExtendSession(ctx, dbgen.ExtendSessionParams{ID: row.ID, ExpiresAt: pgtype.Timestamptz{Time: last, Valid: true}})
		if err != nil {
			return Session{}, fmt.Errorf("extend session: %w", err)
		}
		out.ExpiresAt, out.Extended = last, n == 1 && row.Persistent
	}
	return out, nil
}

// ends returns the last instant the session of row may reach however much it is
// used, and whether it is over: too old, unused for too long, or of a suspended
// account. The stored expiry was set at sign-in; a shorter maximum age set since
// then applies to the open sessions too.
func (s *Sessions) ends(row dbgen.GetSessionByTokenHashRow, life Lifetimes) (last time.Time, ended bool) {
	now := s.now()
	idle, maxAge := life.Of(!row.Persistent)
	last = row.CreatedAt.Time.Add(maxAge)
	return last, row.CreatedAt.Valid && !last.After(now) || !row.ExpiresAt.Time.After(now) ||
		!row.LastSeenAt.Time.Add(idle).After(now) || row.SuspendedAt.Valid
}

// Peek returns the user and role of the live session named by token and leaves
// it as it is: looking is no use of the session.
func (s *Sessions) Peek(ctx context.Context, token string) (Principal, error) {
	row, err := s.Store.GetSessionByTokenHash(ctx, HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrNoSession
	}
	if err != nil {
		return Principal{}, fmt.Errorf("get session: %w", err)
	}
	if _, ended := s.ends(row, s.InForce()); ended {
		return Principal{}, ErrNoSession
	}
	return Principal{UserID: row.UserID, Username: row.Username, Role: row.Role, Method: MethodSession, SessionID: row.ID}, nil
}

// Revoke deletes one session.
func (s *Sessions) Revoke(ctx context.Context, id uuid.UUID) error {
	if err := s.Store.DeleteSession(ctx, id); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// RevokeUser deletes every session of a user.
func (s *Sessions) RevokeUser(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.Store.DeleteUserSessions(ctx, userID); err != nil {
		return fmt.Errorf("delete user sessions: %w", err)
	}
	return nil
}
