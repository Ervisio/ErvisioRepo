package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/db"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/storage/storagecfg"
	"github.com/Ervisio/ErvisioRepo/internal/storage/tier"
)

// manifestCopyParallel bounds the git manifests copied at once at start.
const manifestCopyParallel = 16

// copyPromotedManifests brings the git manifests of the old primaries of a
// promotion to the new primary (see gitstore.CopyManifests). It runs while
// the tier is built, so nothing reads or writes a manifest meanwhile; a
// failure stops the start, because serving a stale manifest would lose
// pushes.
func copyPromotedManifests(ctx context.Context, t *tier.Tier, log *slog.Logger) error {
	c, err := t.Class(gitstore.Policy)
	if errors.Is(err, tier.ErrUnknownPolicy) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, from := range c.Draining() {
		started := time.Now()
		n, total, err := gitstore.CopyManifests(ctx, c, from, manifestCopyParallel)
		if err != nil {
			return fmt.Errorf("copy the git manifests from %s to the new primary %s (the server starts once they are copied; check that both targets are reachable): %w",
				from.Name, c.Primary().Name, err)
		}
		log.Info("git manifests brought to the promoted primary", "from", from.Name, "to", c.Primary().Name,
			"copied", n, "manifests", total, "duration", time.Since(started).Round(time.Millisecond))
	}
	return nil
}

// storageService opens the storage configuration service for a command run
// next to the server: the "running" configuration is what a start would use
// now.
func storageService(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) (*storagecfg.Service, error) {
	key, err := optionalMasterKey(cfg.Security.MasterKeyFile)
	if err != nil {
		return nil, err
	}
	res, err := storagecfg.Apply(ctx, dbgen.New(pool), key, cfg.Storage, log)
	if err != nil {
		return nil, err
	}
	return storagecfg.NewService(storagecfg.Options{Pool: pool, File: cfg.Storage, Running: res.Storage,
		RunningDoc: res.Doc, StoredAtStart: res.Stored, Fallback: res.Fallback, FallbackCause: res.Cause, MasterKey: key, Log: log})
}

// promoteCmd runs `storage promote --policy <name|all> --to <target>`: the
// same change as Make primary in Admin > Storage. It is saved in the storage
// overlay and applies at the next restart.
func promoteCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("storage promote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", defaultConfig, "path to the TOML configuration file")
	policy := fs.String("policy", "", `data type to promote, or "all" for every data type that has the target as a replica`)
	to := fs.String("to", "", "replica target that becomes the primary")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: unexpected arguments %v", errUsage, fs.Args())
	}
	if *policy == "" || *to == "" {
		return fmt.Errorf("%w: storage promote needs --policy <name|all> and --to <target>", errUsage)
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	log := newLogger(cfg.Log, stderr)
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	svc, err := storageService(ctx, cfg, pool, log)
	if err != nil {
		return err
	}
	var policies []string
	if *policy != "all" {
		policies = []string{*policy}
	}
	v, err := svc.Promote(ctx, uuid.Nil, "", *to, policies)
	var verr *storagecfg.ValidationError
	if errors.As(err, &verr) {
		for _, e := range verr.Errors {
			fmt.Fprintf(stderr, "refusing: %s\n", e.Msg)
		}
		return errors.New("the promotion was not saved")
	}
	if err != nil {
		return err
	}
	for _, p := range v.Policies {
		if len(p.Draining) == 0 || p.Primary != *to {
			continue
		}
		fmt.Fprintf(stdout, "%s: primary %s -> %s, replicas [%s]\n", p.Name, strings.Join(p.Draining, ","), p.Primary, strings.Join(p.Replicas, ","))
		for _, d := range p.Draining {
			if slices.Contains(p.Replicas, d) {
				fmt.Fprintf(stdout, "  %s stays a replica of %s and keeps its copies\n", d, p.Name)
			} else {
				fmt.Fprintf(stdout, "  %s is emptied once the objects of %s have moved (local disk: kept as cache when the hot cache admits them)\n", d, p.Name)
			}
		}
	}
	fmt.Fprintln(stdout, "saved: restart the server to apply it. At start the git manifests are copied to the new primary,")
	fmt.Fprintln(stdout, "then the objects move in the background; follow them with `ervisio-repo storage relocation`.")
	return nil
}

// relocationCmd runs `storage relocation`: the progress of every promotion.
func relocationCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("storage relocation", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", defaultConfig, "path to the TOML configuration file")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: unexpected arguments %v", errUsage, fs.Args())
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	log := newLogger(cfg.Log, stderr)
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	svc, err := storageService(ctx, cfg, pool, log)
	if err != nil {
		return err
	}
	rels, err := svc.Relocations(ctx)
	if err != nil {
		return err
	}
	if len(rels) == 0 {
		fmt.Fprintln(stdout, "no promotion recorded")
		return nil
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "POLICY\tFROM\tTO\tOLD PRIMARY\tSTATE\tLEFT\tMOVED\tFAILED\tLAST RUN\tERROR")
	for _, r := range rels {
		state := r.State
		if r.State == storagecfg.RelocationPendingRestart {
			state = "waiting for restart"
		}
		left := fmt.Sprintf("%d of %d (%s)", r.ObjectsLeft, r.ObjectsTotal, sizeText(r.BytesLeft))
		last := "-"
		if !r.LastRunAt.IsZero() {
			last = r.LastRunAt.Local().Format(time.DateTime)
		}
		old := "emptied"
		if r.Keep {
			old = "stays replica"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d (%s)\t%d\t%s\t%s\n", r.Policy, strings.Join(r.From, ","), r.To, old, state,
			left, r.Moved, sizeText(r.MovedBytes), r.Failed, last, r.LastError)
	}
	return tw.Flush()
}

func sizeText(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
