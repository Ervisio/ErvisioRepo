package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/defaultbranch"
	"github.com/Ervisio/ErvisioRepo/internal/events"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/githooks"
	"github.com/Ervisio/ErvisioRepo/internal/gitjournal"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/gittransport"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
	"github.com/Ervisio/ErvisioRepo/internal/presence"
	"github.com/Ervisio/ErvisioRepo/internal/protection"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
)

// hookCmd is "ervisio-repo hook <name> [args]", run by git through the
// managed hook scripts. It loads no configuration: everything it needs is
// in the environment set by the server.
func hookCmd(ctx context.Context, args []string, stdin io.Reader, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "error: missing hook name")
		return 2
	}
	return githooks.RunHook(ctx, args[0], args[1:], stdin, stderr, os.Getenv)
}

// gitJournal is the write path of the git journal: the hook server, the
// branch protection rules it enforces and the journal jobs. Close it after
// the transports have stopped.
type gitJournal struct {
	Journal    *gitjournal.Journal
	Hooks      *githooks.Server
	Protection *protection.Engine
	Jobs       jobs.Option
	// GitHub is the GitHub sync service; its hooks refuse pushes to mirrors.
	GitHub *ghsync.Service
	// Head keeps the default branch on an existing branch.
	Head *defaultbranch.Service
	// Remotes and Imports import from any Git URL and follow upstreams.
	Remotes *remotes.Service
	Imports *imports.Service
}

// setupGitJournal configures Git size accounting, remote journaling when configured,
// and the hook server, which enforces the branch protection
// rules and publishes push events on bus; it returns nil without a git tier. Call Journal.SetEnqueuer once
// the job runner exists.
func setupGitJournal(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, t *gitstore.Tier, bus *events.Bus,
	pres *presence.Service, log *slog.Logger) (*gitJournal, error) {
	if t == nil {
		return nil, nil
	}
	prot, err := protection.New(protection.Options{Pool: pool, Tier: t, Log: log.With("component", "protection")})
	if err != nil {
		return nil, err
	}
	key, err := optionalMasterKey(cfg.Security.MasterKeyFile)
	if err != nil {
		return nil, err
	}
	gh, err := ghsync.New(ghsync.Options{Pool: pool, Tier: t, MasterKey: key, PublicURL: cfg.Server.PublicURL,
		Log: log.With("component", "ghsync")})
	if err != nil {
		return nil, err
	}
	g := &gitJournal{Protection: prot, GitHub: gh}
	// File locks are checked after the branch protection rules.
	locks := &presence.Hooks{Service: pres}
	chain := &protection.Hooks{Engine: prot, Next: locks, Log: log.With("component", "protection")}
	j, err := gitjournal.New(gitjournal.Options{
		Pool: pool, Tier: t,
		Durability:  cfg.Storage.Policy[gitstore.Policy].Durability,
		MaxPushSize: int64(cfg.Git.MaxPushSize),
		Log:         log.With("component", "git-journal"),
	})
	if err != nil {
		return nil, err
	}
	head, err := defaultbranch.New(defaultbranch.Options{Pool: pool, Tier: t, Journal: j, Log: log.With("component", "default-branch")})
	if err != nil {
		return nil, err
	}
	g.Journal, g.Jobs, g.Head = j, gitjournal.JobsOption(j), head
	// The default branch is repaired before the journal records the refs,
	// so that the new HEAD is journaled with them.
	locks.Next = &defaultbranch.Hooks{Service: head, Next: j}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("git hooks: locate executable: %w", err)
	}
	if g.Remotes, g.Imports, err = setupImports(cfg, pool, t, gh, key, exe, log); err != nil {
		return nil, err
	}
	srv, err := githooks.Start(ctx, githooks.Options{
		Dir: t.HotRoot(), Executable: exe, Handler: &events.PushHooks{Bus: bus, Skip: ghsync.Quiet, Origin: ghsync.Origin, Next: &ghsync.Hooks{Service: gh, Next: chain}, Log: log.With("component", "events")}, Log: log.With("component", "git-hooks"),
	})
	if err != nil {
		return nil, err
	}
	g.Hooks = srv
	return g, nil
}

// Close stops the hook server.
func (g *gitJournal) Close() {
	if g != nil {
		_ = g.Hooks.Close()
	}
}

// TransportHooks adapts the hook server to gittransport.Hooks, or returns
// nil (no hooks) without a git tier.
func (g *gitJournal) TransportHooks(t *gitstore.Tier, q audit.Inserter, log *slog.Logger) gittransport.Hooks {
	if g == nil {
		return nil
	}
	return transportHooks{srv: g.Hooks, tier: t, audit: q, log: log}
}

type transportHooks struct {
	srv   *githooks.Server
	tier  *gitstore.Tier
	audit audit.Inserter
	log   *slog.Logger
}

// HookEnv implements gittransport.Hooks. The transport holds the Write
// lease of the repository while git runs.
func (h transportHooks) HookEnv(ctx context.Context, p gittransport.Push) ([]string, func(), error) {
	// The hooks find the caller, with the limits of an AI connection, in the
	// context.
	sess, err := h.srv.BeginPath(auth.WithPrincipal(ctx, p.Pusher), p.Repo.ID, h.tier.HotPath(p.Repo.ID), p.Pusher.Actor(), p.Transport)
	if err != nil {
		return nil, nil, err
	}
	if p.Pusher.GitCredential == nil {
		return sess.Env(), sess.Close, nil
	}
	return sess.Env(), func() {
		sess.Close()
		ctx := context.WithoutCancel(ctx)
		if err := credentials.RecordGitPush(ctx, h.audit, p.Pusher, credentials.GitPush{Repo: p.Repo.FullName(), IP: p.RemoteIP,
			Refs: sess.Updated(), Refused: strings.TrimSuffix(sess.Rejected(), protection.AskHint)}); err != nil {
			h.log.ErrorContext(ctx, "record push of a connection", "repo", p.Repo.ID, "error", err)
		}
	}, nil
}
