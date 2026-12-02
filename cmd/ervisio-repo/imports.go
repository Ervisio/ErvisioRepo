package main

import (
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/netguard"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// setupImports builds the remotes (saved credentials, guarded git
// transport) and the imports from any Git URL, and lets the sync engine
// of gh run generic remote links. exe is the server binary, which git
// runs as GIT_SSH for SSH remotes. The imports need their repository
// service, fork network and job runner set later.
func setupImports(cfg *config.Config, pool *pgxpool.Pool, t *gitstore.Tier, gh *ghsync.Service, key []byte,
	exe string, log *slog.Logger) (*remotes.Service, *imports.Service, error) {
	guard, err := netguard.New(cfg.Imports.AllowPrivate, cfg.Imports.AllowedCIDRs)
	if err != nil {
		return nil, nil, fmt.Errorf("imports: %w", err)
	}
	rs, err := remotes.New(remotes.Options{Pool: pool, MasterKey: key, Guard: guard, Executable: exe,
		Log: log.With("component", "remotes")})
	if err != nil {
		return nil, nil, err
	}
	rs.SetGitHub(gh)
	gh.SetRemotes(rs)
	imp, err := imports.New(imports.Options{Pool: pool, Tier: t, Remotes: rs, GitHub: gh,
		Log: log.With("component", "imports")})
	if err != nil {
		return nil, nil, err
	}
	return rs, imp, nil
}
