package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Jobs lost for reasons of the infrastructure (the machine or the network
// failed, not the job) run again once, on whatever runner takes them.

// loseJob ends a job the infrastructure lost: it is queued again when it may
// run twice, else it fails. msg is the last line of its log.
func (s *Service) loseJob(ctx context.Context, jobID uuid.UUID, msg string) {
	next, err := s.retryJob(ctx, jobID)
	if err != nil {
		s.log.Warn("retry lost actions job", "job_id", jobID, "err", err)
	}
	if next == uuid.Nil {
		s.log.Warn("actions job lost", "job_id", jobID, "reason", msg)
		s.appendServerLog(ctx, jobID, msg)
		conclusion := "failure"
		if j, err := s.q.GetActionsJob(ctx, jobID); err == nil && j.CancelRequested {
			// Somebody had cancelled it: the runner just never confirmed.
			conclusion = "cancelled"
		}
		if err := s.completeJob(ctx, jobID, conclusion); err != nil {
			s.log.Warn("fail lost job", "job_id", jobID, "err", err)
		}
		return
	}
	s.log.Warn("actions job lost, queued again", "job_id", jobID, "retry_id", next, "reason", msg)
	s.appendServerLog(ctx, jobID, strings.TrimSuffix(msg, ".")+". The job was queued again automatically.")
	s.enqueue(ctx, ArchiveArgs{JobID: jobID})
}

// retryJob replaces a running job with a queued copy of itself and returns
// the id of the copy, uuid.Nil when the job must not run again.
func (s *Service) retryJob(ctx context.Context, jobID uuid.UUID) (uuid.UUID, error) {
	var next uuid.UUID
	var runID uuid.UUID
	err := s.tx(ctx, func(q *dbgen.Queries) error {
		next = uuid.Nil
		j, err := q.GetActionsJob(ctx, jobID)
		if err != nil {
			return fmt.Errorf("get job: %w", err)
		}
		// The run first, as advance does.
		run, err := q.GetActionsRunForUpdate(ctx, j.RunID)
		if err != nil {
			return fmt.Errorf("lock run: %w", err)
		}
		if j, err = q.GetActionsJobForUpdate(ctx, jobID); err != nil {
			return fmt.Errorf("lock job: %w", err)
		}
		if run.Status == "completed" || run.Attempt != j.Attempt || j.Status != "in_progress" || !retryable(j) {
			return nil
		}
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("job id: %w", err)
		}
		if _, err := q.RetryActionsJob(ctx, dbgen.RetryActionsJobParams{NewID: id, ID: j.ID}); err != nil {
			return fmt.Errorf("queue job again: %w", err)
		}
		if err := q.SupersedeActionsJob(ctx, j.ID); err != nil {
			return fmt.Errorf("replace job: %w", err)
		}
		if err := q.CompleteOpenActionsSteps(ctx, dbgen.CompleteOpenActionsStepsParams{Conclusion: "cancelled", JobID: j.ID}); err != nil {
			return fmt.Errorf("complete steps: %w", err)
		}
		next, runID = id, run.ID
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	if next != uuid.Nil {
		s.masks.Delete(jobID)
		s.notifyTasks(ctx)
		s.reportRun(ctx, runID)
	}
	return next, nil
}

// retryable reports whether a lost job may run a second time on its own:
// once, and never when it may have changed something outside of it (a
// deployment, a push, a release, a package).
func retryable(j dbgen.ActionsJob) bool {
	if j.RetryOf.Valid || j.CancelRequested || j.Environment != "" {
		return false
	}
	perms := jobPermissions(j.Permissions)
	return perms.of("contents") != "write" && perms.of("packages") != "write"
}

// permissions are the declared token permissions of a job.
type permissions map[string]string

func jobPermissions(raw []byte) permissions {
	var p map[string]string
	_ = json.Unmarshal(raw, &p)
	if p == nil {
		return defaultPermissions()
	}
	return p
}

// of is the access to one permission; "all" stands for the ones not named.
func (p permissions) of(name string) string {
	if v, ok := p[name]; ok {
		return v
	}
	return p["all"]
}
