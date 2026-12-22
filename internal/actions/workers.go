package actions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
	"github.com/Ervisio/ErvisioRepo/internal/storage/blob"
)

// tasksChannel is the NOTIFY channel that wakes runners polling for tasks;
// logChannel carries "<job id>:<length>" when log rows are added.
const (
	tasksChannel = "ervisio_actions_tasks"
	logChannel   = "ervisio_actions_logs"
)

const (
	sweepInterval    = time.Minute
	scheduleInterval = time.Minute
	// stuckRunAfter is when the sweeper advances a run nobody touched.
	stuckRunAfter = 10 * time.Minute
	// archiveAfter is when the sweeper archives logs a lost job left.
	archiveAfter = 15 * time.Minute
	// reportLostAfter is when the sweeper asks again for a report whose
	// queue job was lost.
	reportLostAfter = 2 * time.Minute
)

// ReportArgs reports a run to the check runs and commit statuses.
type ReportArgs struct {
	RunID uuid.UUID `json:"run_id"`
}

func (ReportArgs) Kind() string { return "actions_report" }

// InsertOpts retries reports for a while.
func (ReportArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 8} }

// ArchiveArgs moves the log of a completed job to storage.
type ArchiveArgs struct {
	JobID uuid.UUID `json:"job_id"`
}

func (ArchiveArgs) Kind() string { return "actions_archive" }

// InsertOpts deduplicates archive jobs of one job.
func (ArchiveArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// SweepArgs fails jobs of vanished runners, times out jobs, marks
// runners offline and advances stuck runs.
type SweepArgs struct{}

func (SweepArgs) Kind() string { return "actions_sweep" }

// ScheduleArgs starts the due on.schedule workflows.
type ScheduleArgs struct{}

func (ScheduleArgs) Kind() string { return "actions_schedule" }

// RetentionArgs deletes the job logs of runs not tied to a release once
// they are older than actions.log_retention.
type RetentionArgs struct{}

func (RetentionArgs) Kind() string { return "actions_log_retention" }

// retentionInterval is how often RetentionArgs runs; retentionBatch bounds
// one pass so a large backlog is spread over several runs.
const (
	retentionInterval = time.Hour
	retentionBatch    = 500
)

// JobsOption registers the Actions workers and periodic jobs.
func (s *Service) JobsOption() jobs.Option {
	return func(r *jobs.Registry) {
		river.AddWorker(r.Workers, &reportWorker{s: s})
		river.AddWorker(r.Workers, &archiveWorker{s: s})
		river.AddWorker(r.Workers, &sweepWorker{s: s})
		river.AddWorker(r.Workers, &scheduleWorker{s: s})
		river.AddWorker(r.Workers, &retentionWorker{s: s})
		r.Periodic = append(r.Periodic,
			river.NewPeriodicJob(river.PeriodicInterval(retentionInterval),
				func() (river.JobArgs, *river.InsertOpts) { return RetentionArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(sweepInterval),
				func() (river.JobArgs, *river.InsertOpts) { return SweepArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
			river.NewPeriodicJob(river.PeriodicInterval(scheduleInterval),
				func() (river.JobArgs, *river.InsertOpts) { return ScheduleArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
		)
	}
}

type reportWorker struct {
	river.WorkerDefaults[ReportArgs]
	s *Service
}

func (w *reportWorker) Work(ctx context.Context, job *river.Job[ReportArgs]) error {
	return w.s.report(ctx, job.Args.RunID)
}

type archiveWorker struct {
	river.WorkerDefaults[ArchiveArgs]
	s *Service
}

func (*archiveWorker) Timeout(*river.Job[ArchiveArgs]) time.Duration { return 30 * time.Minute }

func (w *archiveWorker) Work(ctx context.Context, job *river.Job[ArchiveArgs]) error {
	return w.s.archiveLog(ctx, job.Args.JobID)
}

type sweepWorker struct {
	river.WorkerDefaults[SweepArgs]
	s *Service
}

func (w *sweepWorker) Work(ctx context.Context, _ *river.Job[SweepArgs]) error {
	return w.s.sweep(ctx)
}

type scheduleWorker struct {
	river.WorkerDefaults[ScheduleArgs]
	s *Service
}

func (w *scheduleWorker) Work(ctx context.Context, _ *river.Job[ScheduleArgs]) error {
	return w.s.runSchedules(ctx)
}

type retentionWorker struct {
	river.WorkerDefaults[RetentionArgs]
	s *Service
}

func (*retentionWorker) Timeout(*river.Job[RetentionArgs]) time.Duration { return 30 * time.Minute }

func (w *retentionWorker) Work(ctx context.Context, _ *river.Job[RetentionArgs]) error {
	return w.s.expireLogs(ctx)
}

// expireLogs deletes the logs and step summaries of completed jobs of runs
// not tied to a release, archived or still in the database, and marks them
// expired.
func (s *Service) expireLogs(ctx context.Context) error {
	keep := time.Duration(s.cfg.LogRetention)
	if keep <= 0 {
		return nil
	}
	rows, err := s.q.ListUnreleasedActionsJobLogs(ctx, dbgen.ListUnreleasedActionsJobLogsParams{
		CompletedBefore: ts(s.now().Add(-keep)), Lim: retentionBatch})
	if err != nil {
		return fmt.Errorf("list unreleased job logs: %w", err)
	}
	for _, j := range rows {
		if err := s.q.DeleteActionsLogRows(ctx, j.ID); err != nil {
			return fmt.Errorf("delete log rows: %w", err)
		}
		if err := s.q.DeleteActionsStepSummaries(ctx, j.ID); err != nil {
			return fmt.Errorf("delete step summaries: %w", err)
		}
		if j.LogKey != "" && s.logs != nil {
			if err := s.logs.Delete(ctx, j.LogKey); err != nil && !errors.Is(err, blob.ErrNotFound) {
				return fmt.Errorf("delete archived log: %w", err)
			}
		}
		if err := s.q.ExpireActionsJobLog(ctx, j.ID); err != nil {
			return fmt.Errorf("expire job log: %w", err)
		}
	}
	if len(rows) > 0 {
		s.log.Info("deleted job logs", "count", len(rows), "older_than", keep)
	}
	if len(rows) == retentionBatch {
		s.enqueue(ctx, RetentionArgs{})
	}
	return nil
}

// sweep is the periodic clean-up of the job queue.
func (s *Service) sweep(ctx context.Context) error {
	now := s.now()
	off := s.offlineAfter()
	if _, err := s.q.MarkStaleActionsRunnersOffline(ctx, ts(now.Add(-off))); err != nil {
		return fmt.Errorf("mark runners offline: %w", err)
	}
	// A job is lost once nobody reported it as running for twice as long as
	// a runner may be silent. While the server was down no runner could
	// report: after a start they get that long to come back.
	if grace := 2 * off; now.Sub(s.started) >= grace {
		vanished, err := s.q.ListVanishedActionsJobs(ctx, ts(now.Add(-grace)))
		if err != nil {
			return fmt.Errorf("vanished jobs: %w", err)
		}
		for _, j := range vanished {
			msg := "The runner of this job was removed from the server."
			if !j.RunnerDeleted {
				msg = fmt.Sprintf("The runner %s stopped responding while running this job.", j.RunnerName)
			}
			s.loseJob(ctx, j.ID, msg)
		}
	}
	if err := s.failQueuedTooLong(ctx, now); err != nil {
		return err
	}
	timedOut, err := s.q.ListTimedOutActionsJobs(ctx)
	if err != nil {
		return fmt.Errorf("timed out jobs: %w", err)
	}
	for _, j := range timedOut {
		s.appendServerLog(ctx, j.ID, "The job exceeded its maximum execution time.")
		if err := s.q.RequestActionsJobCancel(ctx, j.ID); err != nil {
			s.log.Warn("cancel timed out job", "job_id", j.ID, "err", err)
		}
		if err := s.completeJob(ctx, j.ID, "timed_out"); err != nil {
			s.log.Warn("time out job", "job_id", j.ID, "err", err)
		}
	}
	due, err := s.q.ListActionsRunsReportDue(ctx, ts(now.Add(-reportLostAfter)))
	if err != nil {
		return fmt.Errorf("reports due: %w", err)
	}
	for _, id := range due {
		s.enqueue(ctx, ReportArgs{RunID: id})
	}
	stuck, err := s.q.ListStuckActionsRuns(ctx, ts(now.Add(-stuckRunAfter)))
	if err != nil {
		return fmt.Errorf("stuck runs: %w", err)
	}
	for _, id := range stuck {
		_ = s.q.TouchActionsRun(ctx, id)
		if err := s.advance(ctx, id); err != nil {
			s.log.Warn("advance stuck run", "run_id", id, "err", err)
		}
	}
	unarchived, err := s.q.ListUnarchivedActionsJobs(ctx, ts(now.Add(-archiveAfter)))
	if err != nil {
		return fmt.Errorf("unarchived logs: %w", err)
	}
	for _, id := range unarchived {
		s.enqueue(ctx, ArchiveArgs{JobID: id})
	}
	if err := s.q.DeleteExpiredActionsRegistrationTokens(ctx); err != nil {
		return fmt.Errorf("expired registration tokens: %w", err)
	}
	// Device codes stay an hour past expiry so a late poll still reads
	// "expired" rather than an unknown code.
	if err := s.q.DeleteExpiredActionsRunnerDevices(ctx, ts(now.Add(-time.Hour))); err != nil {
		return fmt.Errorf("expired runner devices: %w", err)
	}
	if err := s.autoUpdateRunners(ctx, now); err != nil {
		s.log.Warn("automatic runner updates", "err", err)
	}
	if n, err := s.q.DeleteUsedEphemeralActionsRunners(ctx, ts(now.Add(-off))); err != nil {
		return fmt.Errorf("used ephemeral runners: %w", err)
	} else if n > 0 {
		s.log.Info("deleted used ephemeral runners", "count", n)
	}
	return nil
}

// failQueuedTooLong fails the jobs that waited longer than
// actions.max_queue_time for a runner.
func (s *Service) failQueuedTooLong(ctx context.Context, now time.Time) error {
	limit := time.Duration(s.cfg.MaxQueueTime)
	if limit <= 0 {
		return nil
	}
	expired, err := s.q.ListQueueExpiredActionsJobs(ctx, ts(now.Add(-limit)))
	if err != nil {
		return fmt.Errorf("queue expired jobs: %w", err)
	}
	for _, j := range expired {
		s.log.Warn("actions job waited too long for a runner", "job_id", j.ID, "run_id", j.RunID)
		s.appendServerLog(ctx, j.ID, fmt.Sprintf("No runner with the labels %s picked up this job within %s.",
			strings.Join(j.RunsOn, ", "), shortDuration(limit)))
		if err := s.completeJob(ctx, j.ID, "failure"); err != nil {
			s.log.Warn("fail queued job", "job_id", j.ID, "err", err)
		}
	}
	return nil
}

// shortDuration formats d without zero tails: 24h, 1h30m, 90s.
func shortDuration(d time.Duration) string {
	out := d.Round(time.Second).String()
	if strings.HasSuffix(out, "m0s") {
		out = strings.TrimSuffix(out, "0s")
	}
	if strings.HasSuffix(out, "h0m") {
		out = strings.TrimSuffix(out, "0m")
	}
	return out
}
