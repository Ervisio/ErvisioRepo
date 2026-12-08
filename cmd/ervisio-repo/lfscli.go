package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// lfsCmd runs the Git LFS maintenance commands:
//
//	ervisio-repo lfs relink --all | <owner>/<repo> [--dry-run] [--config <path>]
//
// relink makes repositories reference again the stored objects their LFS
// pointers name (see lfs.Server.Relink). --all covers the hot repositories.
func lfsCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "relink" {
		return fmt.Errorf("%w: lfs needs \"relink\"", errUsage)
	}
	fs := flag.NewFlagSet("lfs relink", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", defaultConfig, "path to the TOML configuration file")
	all := fs.Bool("all", false, "every hot repository")
	dryRun := fs.Bool("dry-run", false, "count the objects without linking them")
	if err := parseFlags(fs, args[1:]); err != nil {
		return err
	}
	if *all == (fs.NArg() == 1) || fs.NArg() > 1 {
		return fmt.Errorf("%w: lfs relink needs --all or one <owner>/<repo>", errUsage)
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	o, err := openOffline(ctx, cfg, stderr)
	if err != nil {
		return err
	}
	defer o.close()
	tiering, err := setupGitTiering(o.cfg, o.pool, o.storage, o.log)
	if err != nil {
		return err
	}
	if tiering == nil {
		return errors.New("lfs relink: no git storage policy configured")
	}
	srv, err := setupLFS(o.cfg, o.pool, o.storage, tiering.Tier, o.log)
	if err != nil {
		return err
	}
	if srv == nil {
		return errors.New("lfs relink: no lfs storage policy configured")
	}

	type target struct {
		id   uuid.UUID
		name string
	}
	var targets []target
	q := dbgen.New(o.pool)
	if *all {
		rows, err := q.ListReposByState(ctx, gitstore.StateHot)
		if err != nil {
			return fmt.Errorf("list hot repositories: %w", err)
		}
		for _, r := range rows {
			targets = append(targets, target{r.ID, r.OwnerName + "/" + r.Name})
		}
	} else {
		owner, name, ok := strings.Cut(fs.Arg(0), "/")
		if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
			return fmt.Errorf("%w: %q is not <owner>/<repo>", errUsage, fs.Arg(0))
		}
		r, err := q.GetRepoByPath(ctx, dbgen.GetRepoByPathParams{Owner: owner, Name: name})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("repository %s/%s not found", owner, name)
		}
		if err != nil {
			return fmt.Errorf("load repository: %w", err)
		}
		targets = append(targets, target{r.Repo.ID, owner + "/" + name})
	}

	failed := 0
	for _, t := range targets {
		res, err := srv.Relink(ctx, t.id, *dryRun)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			fmt.Fprintf(stderr, "%s: %v\n", t.name, err)
			continue
		}
		if res.Pointers == 0 {
			continue
		}
		verb := "linked"
		if *dryRun {
			verb = "to link"
		}
		fmt.Fprintf(stdout, "%s: %d objects, %d present, %d %s, %d not stored, %d size mismatch, %d of other repositories\n",
			t.name, res.Pointers, res.Present, res.Linked, verb, res.Missing, res.Mismatch, res.Foreign)
	}
	if failed > 0 {
		return fmt.Errorf("lfs relink: %d repositories failed", failed)
	}
	return nil
}
