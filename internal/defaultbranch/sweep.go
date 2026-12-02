package defaultbranch

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
)

const (
	sweepInterval = 24 * time.Hour
	sweepTimeout  = 6 * time.Hour
	sweepBatch    = 200
	sweepWorkers  = 4
)

type sweepArgs struct{}

func (sweepArgs) Kind() string { return "default_branch_sweep" }

func (sweepArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByPeriod: time.Hour}}
}

type sweepWorker struct {
	river.WorkerDefaults[sweepArgs]
	s *Service
}

func (*sweepWorker) Timeout(*river.Job[sweepArgs]) time.Duration { return sweepTimeout }

func (w *sweepWorker) Work(ctx context.Context, _ *river.Job[sweepArgs]) error { return w.s.Sweep(ctx) }

// JobsOption registers the sweep, run at start and then once a day.
func JobsOption(s *Service) jobs.Option {
	return func(r *jobs.Registry) {
		river.AddWorker(r.Workers, &sweepWorker{s: s})
		r.Periodic = append(r.Periodic, river.NewPeriodicJob(river.PeriodicInterval(sweepInterval),
			func() (river.JobArgs, *river.InsertOpts) { return sweepArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true}))
	}
}

// Sweep repairs every repository whose default branch is missing or is
// not the target of HEAD. It reads the latest refs snapshot of the journal
// (or, without a journal, the hot copy) and takes the Write lease, which
// hydrates a cold repository, only for those that need a repair.
func (s *Service) Sweep(ctx context.Context) error {
	var repaired, failed atomic.Int64
	var wg sync.WaitGroup
	sem := make(chan struct{}, sweepWorkers)
	err := func() error {
		var after uuid.UUID
		for {
			rows, err := s.q.ListRepoHeadsAfter(ctx, dbgen.ListRepoHeadsAfterParams{After: after, Lim: sweepBatch})
			if err != nil {
				return fmt.Errorf("list repositories: %w", err)
			}
			for _, row := range rows {
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return ctx.Err()
				}
				wg.Go(func() {
					defer func() { <-sem }()
					ok, err := s.check(ctx, row)
					switch {
					case err != nil:
						failed.Add(1)
						s.log.WarnContext(ctx, "default branch sweep", "repo", row.ID, "error", err)
					case ok:
						repaired.Add(1)
					}
				})
			}
			if len(rows) < sweepBatch {
				return nil
			}
			after = rows[len(rows)-1].ID
		}
	}()
	wg.Wait()
	if repaired.Load() > 0 || failed.Load() > 0 {
		s.log.InfoContext(ctx, "default branch sweep done", "repaired", repaired.Load(), "failed", failed.Load())
	}
	return err
}

// check repairs the repository of row when what peek reads says so.
func (s *Service) check(ctx context.Context, row dbgen.ListRepoHeadsAfterRow) (bool, error) {
	if row.JournalDirtySince.Valid {
		return false, nil // the journal is behind the hot copy: next sweep
	}
	h, ok, err := s.peek(ctx, row)
	if err != nil || !ok || !h.broken(row.DefaultBranch) {
		return false, err
	}
	return s.repairLeased(ctx, row.ID)
}

// peek reads the branches and HEAD of a repository without hydrating it:
// from its latest refs snapshot, or from the hot copy when there is no
// journal. ok is false when they cannot be read now.
func (s *Service) peek(ctx context.Context, row dbgen.ListRepoHeadsAfterRow) (heads, bool, error) {
	store := s.o.Tier.Store()
	if store == nil {
		if row.StorageState != gitstore.StateHot {
			return heads{}, false, nil
		}
		l, err := s.o.Tier.Acquire(ctx, row.ID, gitstore.Read)
		if errors.Is(err, gitstore.ErrNotFound) {
			return heads{}, false, nil
		}
		if err != nil {
			return heads{}, false, fmt.Errorf("acquire repository: %w", err)
		}
		defer l.Release()
		h, err := readHeads(ctx, l.Path)
		return h, err == nil, err
	}
	if row.ManifestSeq <= 0 || (row.StorageState != gitstore.StateHot && row.StorageState != gitstore.StateCold) {
		return heads{}, false, nil
	}
	snap, err := store.LoadRefs(ctx, row.ID, row.ManifestSeq)
	if err != nil {
		return heads{}, false, fmt.Errorf("load refs snapshot: %w", err)
	}
	return snapshotHeads(snap), true, nil
}

// repairLeased repairs a repository under its Write lease, then syncs the
// journal, whose snapshot may lack the right HEAD even when the hot copy
// has it.
func (s *Service) repairLeased(ctx context.Context, repoID uuid.UUID) (bool, error) {
	l, err := s.o.Tier.Acquire(ctx, repoID, gitstore.Write)
	if errors.Is(err, gitstore.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("acquire repository: %w", err)
	}
	changed, err := func() (bool, error) {
		defer l.Release()
		if err := s.markDirty(ctx, repoID); err != nil {
			return false, err
		}
		return s.repair(ctx, repoID, l.Path)
	}()
	if err != nil {
		return false, err
	}
	s.sync(ctx, repoID)
	return changed, nil
}
