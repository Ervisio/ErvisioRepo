// Package extaccounts keeps the people known by their account on another
// forge (GitHub, GitLab, Gitea/Forgejo/Codeberg, SourceForge): the authors
// of imported issues, comments, reviews and releases who have no local
// account, and the commit authors whose address a provider resolved.
//
// Imported content keeps the user who started the import as its local
// author (author_id, for permissions) and names who wrote it with
// external_author_id. A local user linked to the account on the provider
// is the author instead, and no external account is recorded.
package extaccounts

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Sources of the people shown as authors: the AccountSource of the API,
// and the provider of an external account (every one but SourceErvisio).
const (
	SourceErvisio     = "ervisio"
	SourceGitHub      = "github"
	SourceGitLab      = "gitlab"
	SourceGitea       = "gitea"
	SourceForgejo     = "forgejo"
	SourceCodeberg    = "codeberg"
	SourceSourceForge = "sourceforge"
	SourceOther       = "other"
)

const (
	maxLogin = 255
	maxName  = 255
	maxURL   = 2048
)

// Account is a person known by their account on a provider.
type Account struct {
	ID       uuid.UUID
	Provider string
	// Host is host[:port] of the provider, lower case.
	Host string
	// ExternalID is the id on the provider; empty when only the login is
	// known.
	ExternalID  string
	Login       string
	DisplayName string
	AvatarURL   string
	ProfileURL  string
}

// Person is the author of something as shown: a local user or an
// external account.
type Person struct {
	// Username is the local username, or the login on the provider.
	Username    string
	DisplayName string
	AvatarURL   string
	// Source is SourceErvisio or the provider of the account.
	Source string
	// ProfileURL is the page of the account on the provider; empty for a
	// local user.
	ProfileURL string
}

// External reports whether p is an account of another provider.
func (p Person) External() bool { return p.Source != "" && p.Source != SourceErvisio }

// Person is how a is shown.
func (a Account) Person() Person {
	return Person{Username: a.Login, DisplayName: a.DisplayName, AvatarURL: a.AvatarURL, Source: a.Provider,
		ProfileURL: a.ProfileURL}
}

// ProviderOf returns the provider named source in the attributions of the
// importers (GitHub, GitLab, Gitea, Forgejo, Codeberg, SourceForge); ""
// for another name.
func ProviderOf(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "github":
		return SourceGitHub
	case "gitlab":
		return SourceGitLab
	case "gitea":
		return SourceGitea
	case "forgejo":
		return SourceForgejo
	case "codeberg":
		return SourceCodeberg
	case "sourceforge":
		return SourceSourceForge
	}
	return ""
}

// DefaultBase is the web URL of the public instance of a provider, for
// the attributions whose import names no server; "" when the provider
// has none.
func DefaultBase(provider string) string {
	switch provider {
	case SourceGitHub:
		return "https://github.com"
	case SourceGitLab:
		return "https://gitlab.com"
	case SourceCodeberg:
		return "https://codeberg.org"
	case SourceSourceForge:
		return "https://sourceforge.net"
	}
	return ""
}

// New builds the account login (id when known, the display name, avatar
// and profile URLs the provider gave, any of them empty) of the provider
// whose web URL is base. The URLs the provider lets derive from the login
// fill those it did not give. ok is false without a usable login or base.
func New(provider, base, id, login, name, avatar, profile string) (Account, bool) {
	login = strings.TrimSpace(login)
	if !validLogin(login) {
		return Account{}, false
	}
	b, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(base), "/"))
	if err != nil || (b.Scheme != "https" && b.Scheme != "http") || b.Host == "" || b.User != nil {
		return Account{}, false
	}
	switch provider {
	case SourceGitHub, SourceGitLab, SourceGitea, SourceForgejo, SourceCodeberg, SourceSourceForge:
	default:
		provider = SourceOther
	}
	web := b.Scheme + "://" + b.Host
	a := Account{Provider: provider, Host: strings.ToLower(b.Host), Login: login,
		ExternalID: clip(strings.TrimSpace(id), 64), DisplayName: clip(strings.TrimSpace(name), maxName),
		AvatarURL: httpsURL(avatar), ProfileURL: webURL(profile)}
	if a.ExternalID == "0" {
		a.ExternalID = ""
	}
	if a.DisplayName == a.Login {
		a.DisplayName = ""
	}
	esc := url.PathEscape(login)
	switch provider {
	case SourceGitHub:
		bot, isBot := strings.CutSuffix(login, "[bot]")
		if a.ProfileURL == "" {
			if isBot {
				a.ProfileURL = web + "/apps/" + url.PathEscape(bot)
			} else {
				a.ProfileURL = web + "/" + esc
			}
		}
		if a.AvatarURL == "" {
			switch {
			case a.Host == "github.com" && a.ExternalID != "":
				a.AvatarURL = "https://avatars.githubusercontent.com/u/" + url.PathEscape(a.ExternalID) + "?v=4"
			case a.Host == "github.com":
				a.AvatarURL = "https://avatars.githubusercontent.com/" + esc
			case b.Scheme == "https" && !isBot:
				a.AvatarURL = web + "/" + esc + ".png"
			}
		}
	case SourceGitLab:
		if a.ProfileURL == "" {
			a.ProfileURL = web + "/" + esc
		}
	case SourceGitea, SourceForgejo, SourceCodeberg:
		if a.ProfileURL == "" {
			a.ProfileURL = web + "/" + esc
		}
		if a.AvatarURL == "" && b.Scheme == "https" {
			a.AvatarURL = web + "/user/avatar/" + esc + "/80"
		}
	case SourceSourceForge:
		if strings.EqualFold(login, "anonymous") {
			break
		}
		if a.ProfileURL == "" {
			a.ProfileURL = "https://sourceforge.net/u/" + esc + "/profile/"
		}
		if a.AvatarURL == "" {
			a.AvatarURL = "https://sourceforge.net/u/" + esc + "/user_icon"
		}
	}
	return a, true
}

// validLogin accepts the logins of the providers: printable, without
// spaces or slashes.
func validLogin(login string) bool {
	if login == "" || len(login) > maxLogin || !utf8.ValidString(login) {
		return false
	}
	for _, r := range login {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '/' || r == '\\' || r == '@' {
			return false
		}
	}
	return true
}

func httpsURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) > maxURL || !strings.HasPrefix(raw, "https://") {
		return ""
	}
	if u, err := url.Parse(raw); err != nil || u.Host == "" || u.User != nil {
		return ""
	}
	return raw
}

func webURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) > maxURL || (!strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "http://")) {
		return ""
	}
	if u, err := url.Parse(raw); err != nil || u.Host == "" || u.User != nil {
		return ""
	}
	return raw
}

func clip(s string, limit int) string {
	s = strings.ToValidUTF8(s, "")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}

// ---- storage ----

// Ensure returns the id of the account a, recorded or brought up to date:
// matched on the id on the provider when known, else on the login. A
// login that moved to another account (renamed accounts) is taken from
// the stale row. It runs outside any transaction of the caller (a unique
// violation of a concurrent insert is retried).
func Ensure(ctx context.Context, q *dbgen.Queries, a Account) (uuid.UUID, error) {
	var err error
	for range 3 {
		var id uuid.UUID
		id, err = ensure(ctx, q, a)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			continue
		}
		return id, err
	}
	return uuid.Nil, err
}

func ensure(ctx context.Context, q *dbgen.Queries, a Account) (uuid.UUID, error) {
	if a.ExternalID != "" {
		row, err := q.GetExternalAccountByExternalID(ctx, dbgen.GetExternalAccountByExternalIDParams{Host: a.Host, ExternalID: a.ExternalID})
		switch {
		case err == nil:
			if !strings.EqualFold(row.Login, a.Login) {
				if err := q.FreeExternalLogin(ctx, dbgen.FreeExternalLoginParams{Host: a.Host, Login: a.Login, Keep: row.ID}); err != nil {
					return uuid.Nil, fmt.Errorf("free external login: %w", err)
				}
			}
			return row.ID, update(ctx, q, row, a)
		case !errors.Is(err, pgx.ErrNoRows):
			return uuid.Nil, fmt.Errorf("get external account: %w", err)
		}
	}
	row, err := q.GetExternalAccountByLogin(ctx, dbgen.GetExternalAccountByLoginParams{Host: a.Host, Login: a.Login})
	switch {
	case err == nil && (a.ExternalID == "" || row.ExternalID == "" || row.ExternalID == a.ExternalID):
		return row.ID, update(ctx, q, row, a)
	case err == nil:
		// The login belonged to another account of the provider.
		if err := q.FreeExternalLogin(ctx, dbgen.FreeExternalLoginParams{Host: a.Host, Login: a.Login, Keep: uuid.Nil}); err != nil {
			return uuid.Nil, fmt.Errorf("free external login: %w", err)
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, fmt.Errorf("get external account: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("external account id: %w", err)
	}
	id, err = q.InsertExternalAccount(ctx, dbgen.InsertExternalAccountParams{ID: id, Provider: a.Provider, Host: a.Host,
		ExternalID: a.ExternalID, Login: a.Login, DisplayName: a.DisplayName, AvatarUrl: a.AvatarURL, ProfileUrl: a.ProfileURL})
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert external account: %w", err)
	}
	return id, nil
}

// update writes what a brings to the recorded row, if anything.
func update(ctx context.Context, q *dbgen.Queries, row dbgen.ExternalAccount, a Account) error {
	differs := func(have, want string) bool { return want != "" && have != want }
	if row.Login == a.Login && !differs(row.ExternalID, a.ExternalID) && !differs(row.DisplayName, a.DisplayName) &&
		!differs(row.AvatarUrl, a.AvatarURL) && !differs(row.ProfileUrl, a.ProfileURL) {
		return nil
	}
	if err := q.UpdateExternalAccount(ctx, dbgen.UpdateExternalAccountParams{ID: row.ID, ExternalID: a.ExternalID,
		Login: a.Login, DisplayName: a.DisplayName, AvatarUrl: a.AvatarURL, ProfileUrl: a.ProfileURL}); err != nil {
		return fmt.Errorf("update external account: %w", err)
	}
	return nil
}

// FromRow converts a stored account.
func FromRow(r dbgen.ExternalAccount) Account {
	return Account{ID: r.ID, Provider: r.Provider, Host: r.Host, ExternalID: r.ExternalID, Login: r.Login,
		DisplayName: r.DisplayName, AvatarURL: r.AvatarUrl, ProfileURL: r.ProfileUrl}
}

// Load returns the accounts of ids.
func Load(ctx context.Context, q *dbgen.Queries, ids []uuid.UUID) (map[uuid.UUID]Account, error) {
	out := map[uuid.UUID]Account{}
	want := dedupe(ids)
	if len(want) == 0 {
		return out, nil
	}
	rows, err := q.ListExternalAccounts(ctx, want)
	if err != nil {
		return nil, fmt.Errorf("list external accounts: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = FromRow(r)
	}
	return out, nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range ids {
		if id != uuid.Nil && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// ---- people of a page ----

// Directory holds the people a page shows: local users and external
// accounts by id.
type Directory struct {
	users    map[uuid.UUID]Person
	external map[uuid.UUID]Person
}

// LoadPeople loads the local users and the external accounts of a page in
// one query each.
func LoadPeople(ctx context.Context, q *dbgen.Queries, users, external []uuid.UUID) (Directory, error) {
	d := Directory{users: map[uuid.UUID]Person{}, external: map[uuid.UUID]Person{}}
	if want := dedupe(users); len(want) > 0 {
		rows, err := q.UserCardsByIDs(ctx, want)
		if err != nil {
			return d, fmt.Errorf("list users: %w", err)
		}
		for _, r := range rows {
			d.users[r.ID] = Person{Username: r.Name, DisplayName: r.DisplayName, AvatarURL: r.AvatarUrl, Source: SourceErvisio}
		}
	}
	accounts, err := Load(ctx, q, external)
	if err != nil {
		return d, err
	}
	for id, a := range accounts {
		d.external[id] = a.Person()
	}
	return d, nil
}

// Of returns who is shown for a local author user and an external author
// ext (uuid.Nil when none): the external account when there is one, the
// local user otherwise; nil when neither is known (a deleted account).
func (d Directory) Of(user, ext uuid.UUID) *Person {
	if p, ok := d.external[ext]; ok && ext != uuid.Nil {
		return &p
	}
	if p, ok := d.users[user]; ok && user != uuid.Nil {
		return &p
	}
	return nil
}

// ---- no-reply commit addresses ----

var (
	ghNoreply    = regexp.MustCompile(`^(?:([0-9]+)\+)?([A-Za-z0-9][A-Za-z0-9-]*(?:\[bot\])?)$`)
	glNoreply    = regexp.MustCompile(`^([0-9]+)-([A-Za-z0-9_.][A-Za-z0-9_.-]*)$`)
	giteaNoreply = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)
)

// FromNoreply returns the account a no-reply commit address of a provider
// names (id+login@users.noreply.github.com, id-login@users.noreply.<GitLab
// host>, login@noreply.codeberg.org); ok is false for any other address.
// The account is not recorded.
func FromNoreply(email string) (Account, bool) {
	local, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(email)), "@")
	if !ok || local == "" {
		return Account{}, false
	}
	switch {
	case domain == "users.noreply.github.com":
		if m := ghNoreply.FindStringSubmatch(local); m != nil {
			return New(SourceGitHub, "https://github.com", m[1], m[2], "", "", "")
		}
	case domain == "noreply.codeberg.org":
		if giteaNoreply.MatchString(local) {
			return New(SourceCodeberg, "https://codeberg.org", "", local, "", "", "")
		}
	case strings.HasPrefix(domain, "users.noreply."):
		host := strings.TrimPrefix(domain, "users.noreply.")
		if m := glNoreply.FindStringSubmatch(local); m != nil {
			return New(SourceGitLab, "https://"+host, m[1], m[2], "", "", "")
		}
		if m := ghNoreply.FindStringSubmatch(local); m != nil && m[1] != "" {
			return New(SourceGitHub, "https://"+host, m[1], m[2], "", "", "")
		}
	}
	return Account{}, false
}

// ---- attribution lines of older imports ----

var attributionRe = regexp.MustCompile(`\A_Originally by @(\S+) on (GitHub|GitLab|Gitea|Forgejo|Codeberg|SourceForge)\._\n\n`)

// ParseAttribution splits the line that older imports put at the start of
// content written by an account without a local user ("_Originally by
// @login on GitHub._"): the login, the source name and the body after the
// line. ok is false when body has none.
func ParseAttribution(body string) (login, source, rest string, ok bool) {
	m := attributionRe.FindStringSubmatchIndex(body)
	if m == nil {
		return "", "", "", false
	}
	return body[m[2]:m[3]], body[m[4]:m[5]], body[m[1]:], true
}
