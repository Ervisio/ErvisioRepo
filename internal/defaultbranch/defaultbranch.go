// Package defaultbranch keeps the default branch of every repository on a
// branch that exists, with the HEAD of its bare repository and of its
// journal pointing at it. Writes that create or delete branches pick a new
// default when the old one is gone (Hooks), a periodic sweep repairs the
// repositories written before (JobsOption), and Set changes it on request.
package defaultbranch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

const headsPrefix = "refs/heads/"

// ErrNoBranch is returned by Set for a branch the repository does not have.
var ErrNoBranch = errors.New("defaultbranch: no such branch")

// Pick chooses the default branch among branch names (without
// refs/heads/): the only one, else main, else master, else the first in
// byte order. Invalid names are ignored; "" means there is none.
func Pick(branches []string) string {
	valid := slices.DeleteFunc(slices.Clone(branches), func(b string) bool { return git.ValidateBranchName(b) != nil })
	for _, b := range []string{"main", "master"} {
		if slices.Contains(valid, b) {
			return b
		}
	}
	if len(valid) == 0 {
		return ""
	}
	return slices.Min(valid)
}

// Journal replicates a repository whose refs or HEAD changed outside a
// push (*gitjournal.Journal).
type Journal interface {
	Sync(ctx context.Context, repo uuid.UUID) error
}

// Options configures a Service.
type Options struct {
	Pool *pgxpool.Pool
	Tier *gitstore.Tier
	// Journal records the new HEAD right away; nil leaves it to the
	// journal sweep, which replicates every repository marked dirty.
	Journal Journal
	Log     *slog.Logger
}

// Service changes and repairs default branches.
type Service struct {
	o   Options
	q   *dbgen.Queries
	log *slog.Logger
}

// New builds a Service.
func New(o Options) (*Service, error) {
	if o.Pool == nil || o.Tier == nil {
		return nil, errors.New("defaultbranch: pool and tier are required")
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, q: dbgen.New(o.Pool), log: log}, nil
}

// heads is the branch set and the HEAD target of a repository.
type heads struct {
	branches []string
	head     string
}

func readHeads(ctx context.Context, path string) (heads, error) {
	branches, err := git.Branches(ctx, path)
	if err != nil {
		return heads{}, err
	}
	head, err := git.Head(ctx, path)
	if err != nil {
		return heads{}, err
	}
	return heads{branches: branches, head: head}, nil
}

func snapshotHeads(snap *gitstore.RefsSnapshot) heads {
	h := heads{head: snap.Head}
	for ref := range snap.Refs {
		if b, ok := strings.CutPrefix(ref, headsPrefix); ok {
			h.branches = append(h.branches, b)
		}
	}
	return h
}

// broken reports whether HEAD does not point at def, an existing branch,
// or def is missing while another branch can take its place.
func (h heads) broken(def string) bool {
	if slices.Contains(h.branches, def) {
		return h.head != headsPrefix+def
	}
	return Pick(h.branches) != ""
}

// Set makes branch the default branch of the repository: its record, the
// HEAD of the bare repository and of the journal. While the repository
// has branches, branch must be one of them (else ErrNoBranch). A cold
// repository is hydrated first.
func (s *Service) Set(ctx context.Context, repoID uuid.UUID, branch string) error {
	if err := git.ValidateBranchName(branch); err != nil {
		return err
	}
	l, err := s.o.Tier.Acquire(ctx, repoID, gitstore.Write)
	if err != nil {
		return fmt.Errorf("acquire repository: %w", err)
	}
	err = func() error {
		defer l.Release()
		h, err := readHeads(ctx, l.Path)
		if err != nil {
			return err
		}
		if len(h.branches) > 0 && !slices.Contains(h.branches, branch) {
			return ErrNoBranch
		}
		if err := s.markDirty(ctx, repoID); err != nil {
			return err
		}
		if err := pointHead(ctx, l.Path, h.head, branch); err != nil {
			return err
		}
		return s.setRecord(ctx, repoID, branch)
	}()
	if err != nil {
		return err
	}
	s.sync(ctx, repoID)
	return nil
}

// repair points the default branch and HEAD of the repository at path,
// whose Write lease the caller holds, at an existing branch: the default
// branch when it exists, else Pick. A repository without branches keeps
// both. It reports whether anything changed.
func (s *Service) repair(ctx context.Context, repoID uuid.UUID, path string) (bool, error) {
	def, err := s.q.GetRepoDefaultBranch(ctx, repoID)
	if err != nil {
		return false, fmt.Errorf("get default branch: %w", err)
	}
	h, err := readHeads(ctx, path)
	if err != nil || !h.broken(def) {
		return false, err
	}
	want := def
	if !slices.Contains(h.branches, def) {
		want = Pick(h.branches)
	}
	if err := pointHead(ctx, path, h.head, want); err != nil {
		return false, err
	}
	if want != def {
		if err := s.setRecord(ctx, repoID, want); err != nil {
			return false, err
		}
		s.log.InfoContext(ctx, "default branch picked", "repo", repoID, "missing", def, "default", want)
	}
	return true, nil
}

func (s *Service) setRecord(ctx context.Context, repoID uuid.UUID, branch string) error {
	if err := s.q.SetRepoDefaultBranch(ctx, dbgen.SetRepoDefaultBranchParams{ID: repoID, DefaultBranch: branch}); err != nil {
		return fmt.Errorf("set default branch: %w", err)
	}
	return nil
}

// pointHead sets HEAD to branch unless it is there already.
func pointHead(ctx context.Context, path, head, branch string) error {
	if head == headsPrefix+branch {
		return nil
	}
	return git.SetHead(ctx, path, branch)
}

// markDirty records, before HEAD changes, that the journal is behind the
// hot copy: eviction keeps the repository until the journal has the new
// HEAD.
func (s *Service) markDirty(ctx context.Context, repoID uuid.UUID) error {
	if err := s.q.MarkRepoJournalDirty(ctx, repoID); err != nil {
		return fmt.Errorf("mark journal dirty: %w", err)
	}
	return nil
}

// sync records the new HEAD in the journal once the lease is released. On
// failure the dirty marker stays and the journal sweep retries.
func (s *Service) sync(ctx context.Context, repoID uuid.UUID) {
	if s.o.Journal == nil {
		return
	}
	if err := s.o.Journal.Sync(context.WithoutCancel(ctx), repoID); err != nil {
		s.log.WarnContext(ctx, "default branch: sync journal", "repo", repoID, "error", err)
	}
}
