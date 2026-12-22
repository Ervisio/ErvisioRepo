package credentials

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
	"github.com/Ervisio/ErvisioRepo/internal/mail"
)

// Personal access tokens always expire. Their owner is warned a week and a day
// before, on the site and by mail, and can extend them with the same secret.

// ActionTokenRenewed is the audit action of a renewal.
const ActionTokenRenewed = "token.renewed" //nolint:gosec // audit action name, not a credential

// ErrTokenExpired means a token cannot be renewed any more.
var ErrTokenExpired = errors.New("the token has expired: create a new one")

const day = 24 * time.Hour

// RenewToken moves the expiry of a token of p and keeps its secret. A zero
// expires gives it its earlier lifetime again, from now.
func (s *Service) RenewToken(ctx context.Context, p auth.Principal, id uuid.UUID, expires time.Time, ip string) (Token, error) {
	var out Token
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		t, err := q.GetUserTokenForUpdate(ctx, dbgen.GetUserTokenForUpdateParams{UserID: p.UserID, TokenID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get token: %w", err)
		}
		now, old := s.now(), t.ExpiresAt.Time
		if !old.After(now) {
			return ErrTokenExpired
		}
		last := now.Add(s.maxTTL())
		if expires.IsZero() {
			since := t.CreatedAt.Time
			if t.RenewedAt.Valid {
				since = t.RenewedAt.Time
			}
			if expires = now.Add(old.Sub(since)); expires.After(last) {
				expires = last
			}
		}
		if !expires.After(old) || expires.After(last) {
			return ErrExpiry
		}
		expires = expires.UTC()
		if err := q.RenewToken(ctx, dbgen.RenewTokenParams{ID: id, ExpiresAt: pgTime(expires), RenewedAt: pgTime(now)}); err != nil {
			return fmt.Errorf("renew token: %w", err)
		}
		out = Token{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: t.Scopes, ExpiresAt: expires, LastUsedAt: ts(t.LastUsedAt),
			CreatedAt: t.CreatedAt.Time, RenewedAt: &now}
		return audit.Record(ctx, q, audit.Event{Actor: p.UserID, Action: ActionTokenRenewed, TargetType: "token",
			TargetID: id.String(), IP: ip, Data: map[string]any{"name": t.Name, "from": old, "expires_at": expires}})
	})
	return out, err
}

// TokenNotice warns the owner of a token that it expires soon.
type TokenNotice struct {
	TokenID   uuid.UUID
	Name      string
	ExpiresAt time.Time
	CreatedAt time.Time
	Unread    bool
}

// TokenNotices lists the warnings of userID that still matter.
func (s *Service) TokenNotices(ctx context.Context, userID uuid.UUID) ([]TokenNotice, error) {
	rows, err := s.q.ListTokenNotices(ctx, dbgen.ListTokenNoticesParams{UserID: userID, Now: pgTime(s.now())})
	if err != nil {
		return nil, fmt.Errorf("list token notices: %w", err)
	}
	out := make([]TokenNotice, 0, len(rows))
	for _, r := range rows {
		out = append(out, TokenNotice{TokenID: r.ID, Name: r.Name, ExpiresAt: r.ExpiresAt.Time, CreatedAt: r.ExpiryNoticeAt.Time,
			Unread: r.Unread})
	}
	return out, nil
}

// CountTokenNotices returns the unread warnings of userID.
func (s *Service) CountTokenNotices(ctx context.Context, userID uuid.UUID) (int64, error) {
	n, err := s.q.CountUnreadTokenNotices(ctx, dbgen.CountUnreadTokenNoticesParams{UserID: userID, Now: pgTime(s.now())})
	if err != nil {
		return 0, fmt.Errorf("count token notices: %w", err)
	}
	return n, nil
}

// ReadTokenNotices marks the warnings of userID as read.
func (s *Service) ReadTokenNotices(ctx context.Context, userID uuid.UUID) error {
	if err := s.q.MarkTokenNoticesRead(ctx, dbgen.MarkTokenNoticesReadParams{UserID: userID, Now: pgTime(s.now())}); err != nil {
		return fmt.Errorf("mark token notices read: %w", err)
	}
	return nil
}

// ExpiryWarnings gives the warnings and sends their mail.
type ExpiryWarnings struct {
	Pool *pgxpool.Pool
	// Sender is nil when the instance does not send mail.
	Sender    mail.Sender
	PublicURL string
	Log       *slog.Logger
	Now       func() time.Time // defaults to time.Now
}

// TokenExpiryArgs looks for the tokens that expire soon.
type TokenExpiryArgs struct{}

// Kind implements river.JobArgs.
func (TokenExpiryArgs) Kind() string { return "token_expiry" }

// TokenExpiryMailArgs mails one warning.
type TokenExpiryMailArgs struct {
	TokenID uuid.UUID `json:"token_id"`
	// Days is the warning: 7 or 1 days before.
	Days int16 `json:"days"`
}

// Kind implements river.JobArgs.
func (TokenExpiryMailArgs) Kind() string { return "token_expiry_mail" }

// InsertOpts implements river.JobArgsWithInsertOpts.
func (TokenExpiryMailArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 5} }

// JobsOption registers the workers and the hourly look.
func (e *ExpiryWarnings) JobsOption() jobs.Option {
	return func(r *jobs.Registry) {
		river.AddWorker(r.Workers, &expiryWorker{e: e})
		river.AddWorker(r.Workers, &expiryMailWorker{e: e})
		r.Periodic = append(r.Periodic, river.NewPeriodicJob(river.PeriodicInterval(time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return TokenExpiryArgs{}, nil }, &river.PeriodicJobOpts{RunOnStart: true}))
	}
}

func (e *ExpiryWarnings) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

type expiryWorker struct {
	river.WorkerDefaults[TokenExpiryArgs]
	e *ExpiryWarnings
}

// Work gives the warning of the day before first: a token that is due for both
// (the server was off, or it is the first run) gets only that one.
func (w *expiryWorker) Work(ctx context.Context, _ *river.Job[TokenExpiryArgs]) error {
	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return fmt.Errorf("token expiry: %w", err)
	}
	for _, days := range []int16{1, 7} {
		if err := w.warn(ctx, client, days); err != nil {
			return err
		}
	}
	return nil
}

func (w *expiryWorker) warn(ctx context.Context, client *river.Client[pgx.Tx], days int16) error {
	tx, err := w.e.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	now, ahead := w.e.now(), time.Duration(days)*day
	ids, err := dbgen.New(tx).MarkExpiringTokens(ctx, dbgen.MarkExpiringTokensParams{Days: days, Now: pgTime(now),
		ExpiresBefore: pgTime(now.Add(ahead)), MinLife: pgtype.Interval{Days: int32(days) + 1, Valid: true}})
	if err != nil {
		return fmt.Errorf("mark expiring tokens: %w", err)
	}
	if w.e.Sender != nil {
		for _, id := range ids {
			if _, err := client.InsertTx(ctx, tx, TokenExpiryMailArgs{TokenID: id, Days: days}, nil); err != nil {
				return fmt.Errorf("enqueue token mail: %w", err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	if len(ids) > 0 {
		w.e.Log.InfoContext(ctx, "access tokens about to expire", "days", days, "tokens", len(ids))
	}
	return nil
}

type expiryMailWorker struct {
	river.WorkerDefaults[TokenExpiryMailArgs]
	e *ExpiryWarnings
}

// tokenMail is the data of the token_expiring template.
type tokenMail struct {
	Instance, Username, Token, Hint, Left, Date, LastUsed, Link string
}

// Work mails a warning unless the token was renewed or revoked meanwhile, or
// the user turned the mails off.
func (w *expiryMailWorker) Work(ctx context.Context, j *river.Job[TokenExpiryMailArgs]) error {
	if w.e.Sender == nil {
		return nil
	}
	t, err := dbgen.New(w.e.Pool).GetTokenForNotice(ctx, j.Args.TokenID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get token: %w", err)
	}
	now := w.e.now()
	if t.ExpiryNotice != j.Args.Days || !t.ExpiresAt.Time.After(now) || !t.EmailNotifications || t.Email == "" {
		return nil
	}
	base := strings.TrimRight(w.e.PublicURL, "/")
	data := tokenMail{Instance: base, Username: t.Username, Token: t.Name, Hint: t.Hint, Left: timeLeft(t.ExpiresAt.Time.Sub(now), t.Locale),
		Date: t.ExpiresAt.Time.UTC().Format("2006-01-02 15:04 UTC"), Link: base + "/settings?section=tokens"}
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		data.Instance = u.Host
	}
	if t.LastUsedAt.Valid {
		data.LastUsed = t.LastUsedAt.Time.UTC().Format("2006-01-02")
	}
	subject, body, err := mail.Render(t.Locale, mail.TemplateTokenExpiring, data)
	if err != nil {
		return err
	}
	if err := w.e.Sender.Send(ctx, mail.Message{To: t.Email, Subject: subject, Body: body}); err != nil {
		return fmt.Errorf("send token warning: %w", err)
	}
	return nil
}

// timeLeft says in words how long a token still lasts.
func timeLeft(d time.Duration, locale string) string {
	unit, one, many := day, "day", "days"
	if locale == "it" {
		one, many = "giorno", "giorni"
	}
	if d < 2*day-time.Hour {
		unit, one, many = time.Hour, "hour", "hours"
		if locale == "it" {
			one, many = "ora", "ore"
		}
	}
	n := int(math.Round(float64(d) / float64(unit)))
	if n <= 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
