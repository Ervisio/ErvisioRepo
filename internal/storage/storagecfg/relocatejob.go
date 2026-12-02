package storagecfg

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
	"github.com/Ervisio/ErvisioRepo/internal/storage/tier"
)

// Relocation job schedule. A pass works for at most relocateBudget, then
// the next one (every relocateInterval) carries on where the rows are.
const (
	relocateInterval = 5 * time.Minute
	relocateBudget   = 25 * time.Minute
	relocateBatch    = 500
	relocateParallel = 8
)

// RelocateArgs is the background move of the objects of promoted policies.
type RelocateArgs struct{}

// Kind implements river.JobArgs.
func (RelocateArgs) Kind() string { return "storage_relocate" }

// InsertOpts keeps one pass queued or running at a time; a failed pass is
// not retried, the next one comes on schedule.
func (RelocateArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 1, UniqueOpts: river.UniqueOpts{ByArgs: true,
		ByState: []rivertype.JobState{rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning,
			rivertype.JobStateRetryable, rivertype.JobStateScheduled}}}
}

// RelocationJobsOption registers the relocation pass on t, which runs only
// while the running configuration has draining targets.
func (s *Service) RelocationJobsOption(t *tier.Tier) jobs.Option {
	return func(r *jobs.Registry) {
		river.AddWorker(r.Workers, &relocateWorker{s: s, t: t})
		r.Periodic = append(r.Periodic, river.NewPeriodicJob(river.PeriodicInterval(relocateInterval),
			func() (river.JobArgs, *river.InsertOpts) { return RelocateArgs{}, nil }, &river.PeriodicJobOpts{RunOnStart: true}))
	}
}

type relocateWorker struct {
	river.WorkerDefaults[RelocateArgs]
	s *Service
	t *tier.Tier
}

// Timeout leaves the last batch of a pass time to finish.
func (*relocateWorker) Timeout(*river.Job[RelocateArgs]) time.Duration {
	return relocateBudget + 10*time.Minute
}

func (w *relocateWorker) Work(ctx context.Context, _ *river.Job[RelocateArgs]) error {
	deadline := time.Now().Add(relocateBudget)
	var errs []error
	for _, r := range w.t.Relocations() {
		for _, from := range r.From {
			if err := w.s.relocate(ctx, w.t, r, from, deadline); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// relocate runs batches of one policy until no row is left on its old
// primary from or the deadline passes, and records the progress. Once
// nothing is left it clears the old primary, unless it stays a replica, and
// drops it from the draining list of the overlay.
func (s *Service) relocate(ctx context.Context, t *tier.Tier, r tier.Relocation, from string, deadline time.Time) error {
	log := s.opt.Log.With("policy", r.Policy, "from", from, "to", r.To)
	doc, err := Load(ctx, s.q)
	if err != nil {
		return err
	}
	if !slices.Contains(doc.Policies[r.Policy].Draining, from) {
		return nil // finished since the start: the next one forgets it
	}
	var total tier.RelocateReport
	after := ""
	for time.Now().Before(deadline) && ctx.Err() == nil {
		rep, next, err := t.Relocate(ctx, s.q, r.Policy, from, after, relocateBatch, relocateParallel)
		total.Moved += rep.Moved
		total.MovedBytes += rep.MovedBytes
		total.Dropped += rep.Dropped
		total.Failed += rep.Failed
		if rep.LastError != nil {
			total.LastError = rep.LastError
		}
		if err != nil {
			total.LastError = err
			break
		}
		if next == "" {
			break
		}
		after = next
	}
	if total.Moved+total.Dropped+total.Failed > 0 || total.LastError != nil {
		log.InfoContext(ctx, "storage relocation pass", "moved", total.Moved, "bytes", total.MovedBytes,
			"superseded", total.Dropped, "failed", total.Failed)
	}
	if err := s.recordRelocationRun(context.WithoutCancel(ctx), r,
		total.Moved+total.Dropped, total.MovedBytes, total.Failed, total.LastError); err != nil {
		log.WarnContext(ctx, "record relocation progress", "error", err)
	}
	if total.LastError != nil || ctx.Err() != nil {
		return fmt.Errorf("relocate %s from %s: %w", r.Policy, from, errors.Join(total.LastError, ctx.Err()))
	}
	left, err := s.q.StorageObjectsLeftOnTarget(ctx, dbgen.StorageObjectsLeftOnTargetParams{Policy: r.Policy, Target: from})
	if err != nil {
		return fmt.Errorf("count %s objects on %s: %w", r.Policy, from, err)
	}
	if left.Objects > 0 {
		return nil
	}
	if slices.Contains(r.Kept, from) {
		if err := s.finishRelocation(ctx, r.Policy, from); err != nil {
			return fmt.Errorf("finish relocation of %s: %w", r.Policy, err)
		}
		log.InfoContext(ctx, "storage relocation finished: the old primary stays a replica of this data type")
		return nil
	}
	n, err := t.ClearDrained(ctx, r.Policy, from)
	if err != nil {
		return fmt.Errorf("clear %s on %s: %w", r.Policy, from, err)
	}
	if err := s.finishRelocation(ctx, r.Policy, from); err != nil {
		return fmt.Errorf("finish relocation of %s: %w", r.Policy, err)
	}
	log.InfoContext(ctx, "storage relocation finished: the old primary holds nothing of this data type any more", "leftovers_deleted", n)
	return nil
}
