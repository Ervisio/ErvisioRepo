package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Re-runs. A new attempt runs every job again, or only the failed ones or a
// single one with the jobs that depend on them; the other jobs are carried
// over finished, with their outputs, log and artifacts.

// RerunRun starts a new attempt of a completed run with every job, from
// the workflow file the run was planned from.
func (s *Service) RerunRun(ctx context.Context, who auth.Principal, owner, name string, runID uuid.UUID) (Run, error) {
	return s.rerun(ctx, who, owner, name, runID, func(q *dbgen.Queries, run dbgen.ActionsRun, _ []dbgen.ActionsJob) error {
		return s.replanRun(ctx, q, run)
	})
}

// RerunFailed starts a new attempt that repeats the jobs that did not
// succeed and the ones that need them.
func (s *Service) RerunFailed(ctx context.Context, who auth.Principal, owner, name string, runID uuid.UUID) (Run, error) {
	return s.rerun(ctx, who, owner, name, runID, func(q *dbgen.Queries, run dbgen.ActionsRun, rows []dbgen.ActionsJob) error {
		again := map[uuid.UUID]bool{}
		for _, r := range rows {
			if !decodeExtra(r.Inputs).Expanded && r.Conclusion != "success" && r.Conclusion != "skipped" {
				again[r.ID] = true
			}
		}
		if len(again) == 0 {
			return invalid("no job of this run failed")
		}
		return s.repeatJobs(ctx, q, run, rows, again)
	})
}

// RerunJob starts a new attempt that repeats one job of the last attempt
// and the ones that need it.
func (s *Service) RerunJob(ctx context.Context, who auth.Principal, owner, name string, jobID uuid.UUID) (Run, error) {
	_, repo, err := s.repoFor(ctx, who, owner, name, authz.ActPush)
	if err != nil {
		return Run{}, err
	}
	job, _, err := s.jobOf(ctx, repo, jobID)
	if err != nil {
		return Run{}, err
	}
	return s.rerun(ctx, who, owner, name, job.RunID, func(q *dbgen.Queries, run dbgen.ActionsRun, rows []dbgen.ActionsJob) error {
		again := map[uuid.UUID]bool{}
		for _, r := range rows {
			if r.ID != jobID {
				continue
			}
			again[r.ID] = true
			// A reusable workflow call stands for all of its jobs.
			if extra := decodeExtra(r.Inputs); extra.Expanded {
				for _, c := range rows {
					if strings.HasPrefix(c.JobKey, extra.Callee) {
						again[c.ID] = true
					}
				}
			}
		}
		if len(again) == 0 {
			return invalid("the job belongs to an earlier attempt of the run")
		}
		return s.repeatJobs(ctx, q, run, rows, again)
	})
}

// rerun opens a new attempt of a completed run and lets plan insert its
// jobs from the ones of the last attempt.
func (s *Service) rerun(ctx context.Context, who auth.Principal, owner, name string, runID uuid.UUID,
	plan func(q *dbgen.Queries, run dbgen.ActionsRun, rows []dbgen.ActionsJob) error) (Run, error) {
	if who.UserID == uuid.Nil && who.Installation == nil {
		return Run{}, ErrForbidden
	}
	_, repo, err := s.repoFor(ctx, who, owner, name, authz.ActPush)
	if err != nil {
		return Run{}, err
	}
	run, err := s.runByID(ctx, repo, runID)
	if err != nil {
		return Run{}, err
	}
	if run.Status != "completed" {
		return Run{}, ErrConflict
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		locked, err := q.GetActionsRunForUpdate(ctx, run.ID)
		if err != nil {
			return fmt.Errorf("lock run: %w", err)
		}
		if locked.Status != "completed" {
			return ErrConflict
		}
		rows, err := q.ListActionsJobs(ctx, dbgen.ListActionsJobsParams{RunID: locked.ID, Attempt: locked.Attempt})
		if err != nil {
			return fmt.Errorf("list jobs: %w", err)
		}
		locked.Attempt++
		if err := q.StartActionsRunAttempt(ctx, dbgen.StartActionsRunAttemptParams{Attempt: locked.Attempt,
			TriggerActorID: nullID(who.Actor()), ID: locked.ID}); err != nil {
			return fmt.Errorf("start attempt: %w", err)
		}
		run = locked
		return plan(q, locked, rows)
	})
	if err != nil {
		return Run{}, err
	}
	return s.startAttempt(ctx, who, repo, run)
}

// startAttempt sets the jobs of a new attempt going.
func (s *Service) startAttempt(ctx context.Context, who auth.Principal, repo repos.Repo, run dbgen.ActionsRun) (Run, error) {
	s.log.Info("workflow run re-run", "run_id", run.ID, "attempt", run.Attempt, "by", who.Username)
	if err := s.advance(ctx, run.ID); err != nil {
		s.log.Warn("advance re-run", "run_id", run.ID, "err", err)
	}
	s.reportRun(ctx, run.ID)
	run, err := s.q.GetActionsRun(ctx, run.ID)
	if err != nil {
		return Run{}, fmt.Errorf("get run: %w", err)
	}
	return s.runFrom(ctx, repo, run), nil
}

// replanRun inserts every job of the workflow again.
func (s *Service) replanRun(ctx context.Context, q *dbgen.Queries, run dbgen.ActionsRun) error {
	pw, err := parseWorkflow(run.WorkflowPath, run.Workflow)
	if err != nil {
		return invalid("%s: %v", run.WorkflowPath, err)
	}
	var ev struct {
		Inputs map[string]any `json:"inputs"`
	}
	_ = json.Unmarshal(run.EventPayload, &ev)
	return s.insertTemplates(ctx, q, run, pw, jobExtra{Inputs: ev.Inputs, Path: run.WorkflowPath}, defaultPermissions())
}

// repeatPlan says what a partial re-run does with each job key.
type repeatPlan struct {
	// replan: planned again from its template, matrix included.
	replan map[string]bool
	// reopen: a reusable workflow call that waits again for its jobs.
	reopen map[string]bool
	// drop: jobs of a call that is planned again as a whole.
	drop map[string]bool
}

// repeatJobs inserts the jobs of a new attempt from the rows of the last
// one: those in again run again as they were, the jobs that depend on them
// are planned again and the others are carried over.
func (s *Service) repeatJobs(ctx context.Context, q *dbgen.Queries, run dbgen.ActionsRun, rows []dbgen.ActionsJob,
	again map[uuid.UUID]bool) error {
	p := planRepeat(rows, again)
	templates := map[string]dbgen.ActionsJob{}
	for _, r := range rows {
		if !p.replan[r.JobKey] {
			continue
		}
		if t, ok := templateOf(r); ok {
			if _, seen := templates[r.JobKey]; !seen {
				templates[r.JobKey] = t
			}
		}
	}
	for key := range p.replan {
		if _, ok := templates[key]; !ok && !p.drop[key] {
			// The run predates the templates: everything runs again.
			return s.replanRun(ctx, q, run)
		}
	}
	done := map[string]bool{}
	for _, r := range rows {
		key := r.JobKey
		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("job id: %w", err)
		}
		switch {
		case p.drop[key]:
		case p.replan[key]:
			if done[key] {
				continue
			}
			done[key] = true
			t := templates[key]
			if _, err := q.InsertActionsJob(ctx, dbgen.InsertActionsJobParams{ID: id, RunID: run.ID, RepoID: run.RepoID,
				Attempt: run.Attempt, JobKey: key, Name: t.Name, Needs: t.Needs, Payload: t.Payload, IfExpr: t.IfExpr,
				RunsOn: []string{}, TimeoutMinutes: s.maxTimeoutMinutes(), Permissions: t.Permissions, Inputs: t.Inputs,
				Status: "blocked", FailFast: true, Outputs: []byte("{}")}); err != nil {
				return fmt.Errorf("plan job %s again: %w", key, err)
			}
		case again[r.ID] || p.reopen[key]:
			// waiting: advance admits it like a job that just became ready.
			status := "waiting"
			if p.reopen[key] {
				status = "blocked"
			}
			if err := q.RepeatActionsJob(ctx, dbgen.RepeatActionsJobParams{NewID: id, Attempt: run.Attempt, Status: status,
				ID: r.ID}); err != nil {
				return fmt.Errorf("repeat job %s: %w", key, err)
			}
		default:
			if err := q.CarryActionsJob(ctx, dbgen.CarryActionsJobParams{NewID: id, Attempt: run.Attempt, ID: r.ID}); err != nil {
				return fmt.Errorf("carry job %s over: %w", key, err)
			}
		}
	}
	return nil
}

// planRepeat follows the needs and the reusable workflow calls from the
// jobs to repeat to everything their results reach.
func planRepeat(rows []dbgen.ActionsJob, again map[uuid.UUID]bool) repeatPlan {
	p := repeatPlan{replan: map[string]bool{}, reopen: map[string]bool{}, drop: map[string]bool{}}
	dirty := map[string]bool{}
	for _, r := range rows {
		if !again[r.ID] {
			continue
		}
		dirty[r.JobKey] = true
		if len(r.RunsOn) == 0 {
			// Never evaluated, a mistake in its expressions, or a call.
			p.replan[r.JobKey] = true
		}
	}
	for changed := true; changed; {
		changed = false
		mark := func(set map[string]bool, key string) {
			if !set[key] {
				set[key], changed = true, true
			}
		}
		for _, r := range rows {
			for _, n := range r.Needs {
				if dirty[n] {
					mark(p.replan, r.JobKey)
				}
			}
			if p.replan[r.JobKey] || p.reopen[r.JobKey] {
				mark(dirty, r.JobKey)
			}
			extra := decodeExtra(r.Inputs)
			if !extra.Expanded {
				continue
			}
			for _, c := range rows {
				if !strings.HasPrefix(c.JobKey, extra.Callee) {
					continue
				}
				if p.replan[r.JobKey] || p.drop[r.JobKey] {
					mark(p.drop, c.JobKey)
				} else if dirty[c.JobKey] {
					mark(p.reopen, r.JobKey)
				}
			}
		}
	}
	return p
}

// templateOf returns a job as it was before it was evaluated; false when the
// row no longer holds that.
func templateOf(r dbgen.ActionsJob) (dbgen.ActionsJob, bool) {
	extra := decodeExtra(r.Inputs)
	switch {
	case r.Template != nil:
		r.Payload = r.Template
	case extra.Expanded || len(r.RunsOn) > 0:
		return r, false
	}
	extra.Expanded, extra.Callee, extra.CalleeInputs, extra.CalleeOutputs = false, "", nil, nil
	r.Inputs = extra.encode()
	r.Name = strings.TrimPrefix(r.JobKey, extra.Prefix)
	if extra.Caller != "" {
		r.Name = extra.Caller + " / " + r.Name
	}
	r.Name = truncate(r.Name, 1024)
	return r, true
}
