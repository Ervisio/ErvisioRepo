package unlicense

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func failure(w http.ResponseWriter) {
	http.Error(w, "Account unavailable", http.StatusServiceUnavailable)
}

func reply(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func (g *gateway) account(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if r.Method != http.MethodGet {
		redirect(w, home)
		return
	}
	prefs, err := g.q.GetUserPreferences(r.Context(), s.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		prefs.Theme = "system"
	} else if err != nil {
		failure(w)
		return
	}
	user, err := g.q.GetUserByID(r.Context(), s.UserID)
	if err != nil {
		failure(w)
		return
	}
	row, err := g.q.UnlicenseSettingsFor(r.Context(), s.UserID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		failure(w)
		return
	}
	reply(w, map[string]any{"id": s.UserID, "username": s.Username, "locale": user.Locale, "theme": prefs.Theme, "accent": prefs.Accent, "avatar": user.AvatarUrl, "displayName": user.DisplayName, "repo": g.repo.Scheme + "://" + g.repo.Host,
		"claudeSaved": len(row.ClaudeKey) > 0, "settings": json.RawMessage(row.Preferences), "credential": json.RawMessage(row.Provider), "canSaveKey": g.aead != nil})
}

func (g *gateway) theme(w http.ResponseWriter, r *http.Request, s auth.Session) {
	var in struct{ Theme string }
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&in) != nil {
		problem(w, 400, "invalid_theme")
		return
	}
	switch in.Theme {
	case "dark", "light", "system", "black":
		_, err := g.q.UpsertUserPreferences(r.Context(), dbgen.UpsertUserPreferencesParams{UserID: s.UserID, Theme: pgtype.Text{String: in.Theme, Valid: true}})
		if err != nil {
			failure(w)
			return
		}
		reply(w, in)
	default:
		problem(w, 400, "invalid_theme")
	}
}

// The private worker returns only normalized, allowlisted preferences.
func (g *gateway) save(r *http.Request, s auth.Session, resp *http.Response) error {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || !json.Valid(data) {
		return errors.New("invalid preferences")
	}
	if err = g.q.SaveUnlicensePreferences(r.Context(), dbgen.SaveUnlicensePreferencesParams{UserID: s.UserID, Preferences: data}); err != nil {
		return errors.New("could not save preferences")
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return nil
}

type destination struct {
	Base string `json:"base"`
	Mode string `json:"mode"`
	Auth string `json:"auth"`
}

func (g *gateway) credential(w http.ResponseWriter, r *http.Request, s auth.Session) {
	if r.Method != http.MethodPost {
		redirect(w, home)
		return
	}
	var input struct {
		destination
		Key    string `json:"key"`
		Forget bool   `json:"forget"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil {
		http.Error(w, "Invalid input", http.StatusBadRequest)
		return
	}
	if r.URL.Path == "/api/claude/key" {
		param := dbgen.SaveUnlicenseClaudeKeyParams{UserID: s.UserID}
		if !input.Forget {
			if g.aead == nil || len(input.Key) > 4096 || strings.TrimSpace(input.Key) == "" {
				problem(w, 400, "invalid_key")
				return
			}
			param.ClaudeKey = g.aead.Seal(nil, nil, []byte(input.Key), append(s.UserID[:], "claude-check"...)) //nolint:gosec // NewGCMWithRandomNonce generates the nonce.
		}
		if err := g.q.SaveUnlicenseClaudeKey(r.Context(), param); err != nil {
			failure(w)
			return
		}
		reply(w, map[string]bool{"claudeSaved": !input.Forget})
		return
	}
	arg := dbgen.SaveUnlicenseCredentialParams{UserID: s.UserID}
	if !input.Forget {
		input.Base = strings.TrimRight(strings.TrimSpace(input.Base), "/")
		u, err := url.Parse(input.Base)
		if g.aead == nil || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			input.Key == "" || len(input.Key) > 4096 || len(input.Base) > 2048 || len(input.Auth) > 32 || len(input.Mode) > 32 {
			http.Error(w, "Invalid provider", http.StatusBadRequest)
			return
		}
		arg.Provider, _ = json.Marshal(input.destination)
		arg.SealedKey = g.aead.Seal(nil, nil, []byte(input.Key), append(s.UserID[:], arg.Provider...)) //nolint:gosec // NewGCMWithRandomNonce generates the nonce and requires nil here.
	}
	if err := g.q.SaveUnlicenseCredential(r.Context(), arg); err != nil {
		failure(w)
		return
	}
	reply(w, map[string]any{"credential": json.RawMessage(arg.Provider)})
}

// Plaintext credentials only reach the private worker, never the web client.
func (g *gateway) provider(r *http.Request, s auth.Session) (string, error) {
	row, err := g.q.UnlicenseSettingsFor(r.Context(), s.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err == nil && strings.HasPrefix(r.URL.Path, "/api/claude/") {
		if len(row.ClaudeKey) == 0 || g.aead == nil {
			return "", nil
		}
		key, e := g.aead.Open(nil, nil, row.ClaudeKey, append(s.UserID[:], "claude-check"...))
		if e != nil {
			return "", e
		}
		return base64.StdEncoding.EncodeToString(key), nil
	}
	if err != nil || len(row.SealedKey) == 0 {
		return "", err
	}
	var d destination
	if g.aead == nil || json.Unmarshal(row.Provider, &d) != nil {
		return "", errors.New("provider unavailable")
	}
	canonical, _ := json.Marshal(d)
	key, err := g.aead.Open(nil, nil, row.SealedKey, append(s.UserID[:], canonical...))
	if err != nil {
		return "", err
	}
	data, _ := json.Marshal(map[string]any{"provider": d, "key": string(key)})
	return base64.StdEncoding.EncodeToString(data), nil
}
