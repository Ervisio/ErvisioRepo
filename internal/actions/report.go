package actions

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
	"github.com/Ervisio/ErvisioRepo/internal/statuses"
)

// RunURL is the web page of a run.
func (s *Service) RunURL(repo repos.Repo, run dbgen.ActionsRun) string {
	return s.public + "/" + repo.FullName() + "/actions/runs/" + run.ID.String()
}

// JobURL is the web page of a job.
func (s *Service) JobURL(repo repos.Repo, run dbgen.ActionsRun, jobID uuid.UUID) string {
	return s.RunURL(repo, run) + "/jobs/" + jobID.String()
}

// reportRun asks for a report of a run after its state changed. The changes
// made until that report starts share it.
func (s *Service) reportRun(ctx context.Context, runID uuid.UUID) {
	n, err := s.q.MarkActionsRunReport(ctx, runID)
	if err != nil {
		s.log.Warn("mark run for reporting", "run_id", runID, "err", err)
		return
	}
	if n > 0 {
		s.enqueue(ctx, ReportArgs{RunID: runID})
	}
}

// report mirrors a run to one check run per job and one commit status per
// workflow, writing only what changed since the last report. River retries
// it.
func (s *Service) report(ctx context.Context, runID uuid.UUID) error {
	d, err := s.d()
	if err != nil {
		return err
	}
	if d.Statuses == nil {
		return nil
	}
	// One report of a run at a time: a slower, older one must not write
	// "running" over the final state.
	lock := &s.reports[runID[15]%uint8(len(s.reports))]
	lock.Lock()
	defer lock.Unlock()
	if err := s.q.TakeActionsRunReport(ctx, runID); err != nil {
		return fmt.Errorf("start report: %w", err)
	}
	run, err := s.q.GetActionsRun(ctx, runID)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get run: %w", err)
	}
	repo, err := d.Repos.GetByID(ctx, system, run.RepoID)
	if err != nil {
		return fmt.Errorf("get repo: %w", err)
	}
	rows, err := s.q.ListActionsJobs(ctx, dbgen.ListActionsJobsParams{RunID: run.ID, Attempt: run.Attempt})
	if err != nil {
		return fmt.Errorf("list jobs: %w", err)
	}
	for _, j := range rows {
		if decodeExtra(j.Inputs).Expanded {
			// A reusable workflow call: its jobs are reported instead.
			continue
		}
		if err := s.reportJob(ctx, d, repo, run, j); err != nil {
			return err
		}
	}
	state, desc := statusOf(run)
	reported := strconv.Itoa(int(run.Attempt)) + " " + state + " " + desc
	if reported == run.Reported {
		return nil
	}
	if _, err := d.Statuses.CreateStatus(ctx, system, repo.Owner, repo.Name, run.Sha, statuses.StatusInput{
		State: state, Context: truncate(run.WorkflowName+" / "+run.Event, 255), Description: desc,
		TargetURL: s.RunURL(repo, run)}); err != nil {
		var ve *statuses.ValidationError
		if !errors.As(err, &ve) {
			return fmt.Errorf("commit status: %w", err)
		}
		// Refused for good (the limit of the context): a retry cannot help.
		s.log.Warn("commit status refused", "run_id", run.ID, "err", err)
	}
	if err := s.q.SetActionsRunReported(ctx, dbgen.SetActionsRunReportedParams{Reported: reported, ID: run.ID}); err != nil {
		return fmt.Errorf("set reported state: %w", err)
	}
	return nil
}

func (s *Service) reportJob(ctx context.Context, d *Deps, repo repos.Repo, run dbgen.ActionsRun, j dbgen.ActionsJob) error {
	status, conclusion := "queued", ""
	switch j.Status {
	case "in_progress":
		status = "in_progress"
	case "completed":
		status, conclusion = "completed", j.Conclusion
	}
	var started, completed *time.Time
	if j.StartedAt.Valid {
		started = &j.StartedAt.Time
	}
	if j.CompletedAt.Valid && status == "completed" {
		completed = &j.CompletedAt.Time
	}
	name := truncate(run.WorkflowName+" / "+j.Name, 255)
	out := &statuses.Output{Title: j.Name, Summary: jobSummary(j)}
	url := s.JobURL(repo, run, j.ID)
	reported := j.ID.String() + " " + status + " " + conclusion + " " + out.Summary
	if j.CheckRunID.Valid && j.Reported == reported {
		return nil
	}
	if j.CheckRunID.Valid {
		p := statuses.CheckRunPatch{Status: &status, DetailsURL: &url, Output: out}
		if conclusion != "" {
			p.Conclusion = &conclusion
		}
		p.StartedAt, p.CompletedAt = started, completed
		if _, err := d.Statuses.UpdateCheckRun(ctx, system, repo.Owner, repo.Name, j.CheckRunID.UUID, p); err != nil {
			return fmt.Errorf("update check run: %w", err)
		}
		return s.setReported(ctx, j.ID, j.CheckRunID.UUID, reported)
	}
	in := statuses.CheckRunInput{Name: name, HeadSHA: run.Sha, Status: status, Conclusion: conclusion,
		ExternalID: j.ID.String(), DetailsURL: url, Output: out, App: AppName, StartedAt: started, CompletedAt: completed}
	cr, err := d.Statuses.CreateCheckRun(ctx, system, repo.Owner, repo.Name, in)
	if err != nil {
		return fmt.Errorf("create check run: %w", err)
	}
	return s.setReported(ctx, j.ID, cr.ID, reported)
}

func (s *Service) setReported(ctx context.Context, jobID, checkRunID uuid.UUID, reported string) error {
	if err := s.q.SetActionsJobReported(ctx, dbgen.SetActionsJobReportedParams{CheckRunID: nullID(checkRunID),
		Reported: reported, ID: jobID}); err != nil {
		return fmt.Errorf("set check run: %w", err)
	}
	return nil
}

func jobSummary(j dbgen.ActionsJob) string {
	switch j.Status {
	case "blocked":
		return "Waiting for the jobs it needs."
	case "waiting":
		switch j.WaitReason {
		case waitMaxParallel:
			return "Waiting for another job of its matrix to finish (max-parallel)."
		case waitConcurrency:
			return "Waiting for its concurrency group."
		}
		if j.Environment != "" && !j.ApprovedBy.Valid {
			return "Waiting for the environment " + j.Environment + "."
		}
		return "Waiting for its turn."
	case "queued":
		return "Waiting for a runner."
	case "in_progress":
		return "Running."
	}
	return "Job " + j.Conclusion + "."
}

// statusOf maps a run to a commit status state.
func statusOf(run dbgen.ActionsRun) (string, string) {
	if run.Status != "completed" {
		if run.NeedsApproval {
			return "pending", "Waiting for approval"
		}
		return "pending", "Run #" + strconv.FormatInt(run.RunNumber, 10) + " is " + run.Status
	}
	if run.Error != "" {
		return "failure", truncate("Invalid workflow file: "+run.Error, 140)
	}
	switch run.Conclusion {
	case "success", "skipped", "neutral":
		return "success", "Run #" + strconv.FormatInt(run.RunNumber, 10) + " succeeded"
	case "cancelled":
		return "error", "Run #" + strconv.FormatInt(run.RunNumber, 10) + " was cancelled"
	case "action_required":
		return "pending", "Run #" + strconv.FormatInt(run.RunNumber, 10) + " needs approval"
	}
	return "failure", "Run #" + strconv.FormatInt(run.RunNumber, 10) + " failed"
}
