package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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

// ErrNoEmail means the account has no such email address.
var ErrNoEmail = errors.New("the account has no such email address")

// shownLogin is what the admins see of a login that matches no account.
// People type their password into the name field by mistake, so anything
// long enough to be one is cut.
func shownLogin(login string) string {
	const shortestPassword = 8 // lower bound of auth.password_min_length
	if utf8.RuneCountInString(login) < shortestPassword {
		return login
	}
	r := []rune(login)
	return string(r[:2]) + "…"
}

// recordLock audits a sign-in lock when it starts and when its wait reaches
// the maximum.
func (s *Service) recordLock(k auth.Lock) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wait := k.Wait.Round(time.Second).String()
	s.log.WarnContext(ctx, "sign-in attempts delayed after repeated failures", "channel", string(k.Key.Channel),
		"kind", string(k.Key.Kind), "address", k.Key.Address, "reason", k.Reason, "failures", k.Failures, "wait", wait)
	ev := audit.Event{Action: audit.ActionAuthLocked, TargetType: "address", TargetID: k.Key.Address, IP: k.Key.Address,
		Data: map[string]any{"channel": k.Key.Channel, "kind": k.Key.Kind, "reason": k.Reason, "name": k.Name,
			"failures": k.Failures, "wait": wait}}
	if id, err := uuid.Parse(k.Key.Account); err == nil {
		ev.TargetType, ev.TargetID = "user", id.String()
	}
	s.record(ctx, ev)
}

// SignInLock is a delay in force, as shown to the instance admins.
type SignInLock struct {
	ID      string
	Channel auth.Channel
	Kind    auth.LockKind
	// Address is the client address or its /64 network; empty for a lock
	// that covers every address.
	Address string
	// Username is the locked account; empty for an address, or for a login
	// that matches no account.
	Username string
	auth.Detail
	Failures    int
	LastFailure time.Time
	Until       time.Time
	// Proof reports that the website asks for a proof instead of the wait.
	Proof bool
}

// maxListedLocks bounds AdminListLocks; the longest waits come first.
const maxListedLocks = 200

// AdminListLocks returns the sign-in delays in force and their number.
func (s *Service) AdminListLocks(ctx context.Context) ([]SignInLock, int, error) {
	locks := s.limiter.Locks()
	total := len(locks)
	locks = locks[:min(total, maxListedLocks)]
	ids := make([]uuid.UUID, 0, len(locks))
	for _, k := range locks {
		if id, err := uuid.Parse(k.Key.Account); err == nil {
			ids = append(ids, id)
		}
	}
	names := map[string]string{}
	if len(ids) > 0 {
		rows, err := s.q.ListUsernamesByIDs(ctx, ids)
		if err != nil {
			return nil, 0, fmt.Errorf("list usernames: %w", err)
		}
		for _, r := range rows {
			names[r.ID.String()] = r.Username
		}
	}
	out := make([]SignInLock, 0, len(locks))
	for _, k := range locks {
		out = append(out, SignInLock{ID: k.ID, Channel: k.Key.Channel, Kind: k.Key.Kind, Address: k.Key.Address,
			Username: names[k.Key.Account], Detail: k.Detail, Failures: k.Failures, LastFailure: k.LastFailure, Until: k.Until,
			Proof: k.Proof})
	}
	return out, total, nil
}

// AdminUnlock lifts one sign-in delay.
func (s *Service) AdminUnlock(ctx context.Context, actor uuid.UUID, id string, c Client) error {
	k, ok := s.limiter.Unlock(id)
	if !ok {
		return ErrNotFound
	}
	ev := audit.Event{Actor: actor, Action: audit.ActionAdminAuthUnlocked, TargetType: "address", TargetID: k.Key.Address, IP: c.IP,
		Data: map[string]any{"channel": k.Key.Channel, "kind": k.Key.Kind, "address": k.Key.Address}}
	if uid, err := uuid.Parse(k.Key.Account); err == nil {
		ev.TargetType, ev.TargetID = "user", uid.String()
	}
	s.record(ctx, ev)
	return nil
}

// unlockNotice asks the running server to forget sign-in failures.
type unlockNotice struct {
	Account string `json:"account,omitempty"`
	Address string `json:"address,omitempty"`
	All     bool   `json:"all,omitempty"`
}

func (s *Service) notifyUnlock(ctx context.Context, n unlockNotice) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return fmt.Errorf("encode unlock: %w", err)
	}
	if err := s.q.NotifySignInUnlock(ctx, string(raw)); err != nil {
		return fmt.Errorf("notify unlock: %w", err)
	}
	return nil
}

func (s *Service) unlocked(n unlockNotice) int {
	switch {
	case n.All:
		return s.limiter.ClearAll()
	case n.Account != "":
		return s.limiter.ClearAccount(n.Account)
	case n.Address != "":
		return s.limiter.ClearAddress(n.Address)
	}
	return 0
}

// WatchUnlocks lifts the sign-in delays named by the recovery commands of
// the CLI (another process), until ctx ends.
func (s *Service) WatchUnlocks(ctx context.Context) {
	for ctx.Err() == nil {
		err := s.listenUnlocks(ctx)
		if ctx.Err() != nil {
			return
		}
		s.log.WarnContext(ctx, "sign-in unlock listener", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

func (s *Service) listenUnlocks(ctx context.Context) error {
	c, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire: %w", err)
	}
	conn := c.Hijack()
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(cctx)
	}()
	if err := dbgen.New(conn).ListenSignInUnlock(ctx); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	for {
		msg, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait: %w", err)
		}
		var n unlockNotice
		if err := json.Unmarshal([]byte(msg.Payload), &n); err != nil {
			s.log.WarnContext(ctx, "sign-in unlock: bad notification")
			continue
		}
		s.log.InfoContext(ctx, "sign-in locks lifted by the command line", "locks", s.unlocked(n))
	}
}

// Recovery from the server's command line and from the web admin. actor is
// uuid.Nil on the command line.

func recoveryData(actor uuid.UUID) map[string]any {
	if actor == uuid.Nil {
		return map[string]any{"via": "cli"}
	}
	return nil
}

func (s *Service) humanAccount(ctx context.Context, q *dbgen.Queries, username string) (dbgen.GetUserByUsernameRow, error) {
	u, err := q.GetUserByUsername(ctx, username)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, ErrNotFound
	}
	if err != nil {
		return u, fmt.Errorf("get user: %w", err)
	}
	if u.IsBot {
		return u, ErrBotAccount
	}
	return u, nil
}

// UnlockAccount forgets the sign-in failures of an account on every channel
// and address, in this process and in the running server.
func (s *Service) UnlockAccount(ctx context.Context, actor uuid.UUID, username string, c Client) error {
	u, err := s.humanAccount(ctx, s.q, username)
	if err != nil {
		return err
	}
	n := unlockNotice{Account: u.ID.String()}
	s.unlocked(n)
	s.record(ctx, audit.Event{Actor: actor, Action: audit.ActionAdminAuthUnlocked, TargetType: "user", TargetID: u.ID.String(),
		IP: c.IP, Data: recoveryData(actor)})
	return s.notifyUnlock(ctx, n)
}

// UnlockAddress forgets the sign-in failures of a client address, or every
// failure when ip is empty.
func (s *Service) UnlockAddress(ctx context.Context, actor uuid.UUID, ip string, c Client) error {
	n := unlockNotice{Address: ip, All: ip == ""}
	s.unlocked(n)
	s.record(ctx, audit.Event{Actor: actor, Action: audit.ActionAdminAuthUnlocked, TargetType: "address", TargetID: ip,
		IP: c.IP, Data: recoveryData(actor)})
	return s.notifyUnlock(ctx, n)
}

// ResetLink is a one-time link to choose a new password. It is shown once
// and never stored.
type ResetLink struct {
	URL       string
	ExpiresAt time.Time
}

// AdminResetLink creates a link to choose a new password for an account, to
// hand over by any channel. It replaces the earlier ones and, unlike a link
// sent by mail, does not verify an address.
func (s *Service) AdminResetLink(ctx context.Context, actor uuid.UUID, username string, c Client) (ResetLink, error) {
	token, hash := auth.NewToken()
	expires := s.now().Add(time.Duration(s.policy.Get().ResetTokenTTL))
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		u, err := s.humanAccount(ctx, q, username)
		if err != nil {
			return err
		}
		if err := q.DeleteOneTimeTokens(ctx, dbgen.DeleteOneTimeTokensParams{UserID: u.ID, Purpose: PurposeResetPassword}); err != nil {
			return fmt.Errorf("delete old links: %w", err)
		}
		if err := q.InsertOneTimeToken(ctx, dbgen.InsertOneTimeTokenParams{TokenHash: hash, Purpose: PurposeResetPassword,
			UserID: u.ID, ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true}}); err != nil {
			return fmt.Errorf("insert link: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: actor, Action: audit.ActionAdminUserResetLink, TargetType: "user",
			TargetID: u.ID.String(), IP: c.IP, Data: recoveryData(actor)})
	})
	if err != nil {
		return ResetLink{}, err
	}
	return ResetLink{URL: pageLink(s.publicURL, "/reset-password", token), ExpiresAt: expires}, nil
}

// SetPassword replaces the password of an account without a link, signs it
// out everywhere and lifts its sign-in locks (command line only).
func (s *Service) SetPassword(ctx context.Context, actor uuid.UUID, username, password string, c Client) error {
	if err := s.checkPassword(password); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	var id uuid.UUID
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		u, err := s.humanAccount(ctx, q, username)
		if err != nil {
			return err
		}
		id = u.ID
		if err := q.UpsertPassword(ctx, dbgen.UpsertPasswordParams{UserID: id, Hash: hash}); err != nil {
			return fmt.Errorf("store password: %w", err)
		}
		if err := q.DeleteOneTimeTokens(ctx, dbgen.DeleteOneTimeTokensParams{UserID: id, Purpose: PurposeResetPassword}); err != nil {
			return fmt.Errorf("delete reset links: %w", err)
		}
		if _, err := q.DeleteUserSessions(ctx, id); err != nil {
			return fmt.Errorf("revoke sessions: %w", err)
		}
		if err := forgetDevices(ctx, q, id); err != nil {
			return err
		}
		return audit.Record(ctx, q, audit.Event{Actor: actor, Action: audit.ActionAdminUserPassword, TargetType: "user",
			TargetID: id.String(), IP: c.IP, Data: recoveryData(actor)})
	})
	if err != nil {
		return err
	}
	n := unlockNotice{Account: id.String()}
	s.unlocked(n)
	return s.notifyUnlock(ctx, n)
}

// AdminVerifyEmail marks an address of an account as verified without a
// mail: the primary one when address is empty. It returns the address.
func (s *Service) AdminVerifyEmail(ctx context.Context, actor uuid.UUID, username, address string, c Client) (string, error) {
	if address != "" {
		a, err := NormalizeEmail(address)
		if err != nil {
			return "", err
		}
		address = a
	}
	var done string
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		u, err := s.humanAccount(ctx, q, username)
		if err != nil {
			return err
		}
		list, err := q.ListUserEmails(ctx, u.ID)
		if err != nil {
			return fmt.Errorf("list emails: %w", err)
		}
		for _, e := range list {
			if address == "" && !e.IsPrimary || address != "" && !strings.EqualFold(e.Address, address) {
				continue
			}
			done = e.Address
			n, err := q.MarkEmailVerified(ctx, dbgen.MarkEmailVerifiedParams{ID: e.ID, UserID: u.ID})
			if err != nil {
				return fmt.Errorf("mark email verified: %w", err)
			}
			if n == 0 {
				return nil // it already was
			}
			return audit.Record(ctx, q, audit.Event{Actor: actor, Action: audit.ActionAdminUserEmail, TargetType: "user",
				TargetID: u.ID.String(), IP: c.IP, Data: recoveryData(actor)})
		}
		return ErrNoEmail
	})
	return done, err
}

// pageLink is the address of a page of the web interface, with the one-time
// token it needs, if any.
func pageLink(publicURL, path, token string) string {
	u, err := url.Parse(publicURL)
	if err != nil {
		return publicURL + path
	}
	u = u.JoinPath(path)
	if token != "" {
		u.RawQuery = url.Values{"token": {token}}.Encode()
	}
	return u.String()
}
