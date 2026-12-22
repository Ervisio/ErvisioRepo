package actions

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Reasons a job or a run has not started (Wait.Reason).
const (
	// WaitNeeds: the jobs it needs are not done.
	WaitNeeds = "needs"
	// WaitApproval: its environment, or the run, needs an approval.
	WaitApproval = waitApproval
	// WaitConcurrency: another job or run holds its concurrency group.
	WaitConcurrency = waitConcurrency
	// WaitMaxParallel: its matrix runs max-parallel jobs already.
	WaitMaxParallel = waitMaxParallel
	// WaitNoRunner: no runner has its labels (MissingLabels).
	WaitNoRunner = "no_runner"
	// WaitOffline: the runners with its labels are offline or paused.
	WaitOffline = "offline"
	// WaitBusy: the runners with its labels are full (Position).
	WaitBusy = "busy"
	// WaitStarting: a runner is free, or is being started, for it.
	WaitStarting = "starting"
)

// Wait is why a job or a run has not started.
type Wait struct {
	Reason string
	// Since is when it became ready to run.
	Since *time.Time
	// MissingLabels are the runs-on labels the closest runner lacks.
	MissingLabels []string
	// Position is its place in the queue of the runners that can take it,
	// from 1 (0: unknown).
	Position int
	// Holder is what it waits for (concurrency, max-parallel).
	Holder *WaitHolder
}

// WaitHolder is the job, or the run when JobID is empty, that holds what
// another one waits for.
type WaitHolder struct {
	JobID        uuid.UUID
	JobName      string
	RunID        uuid.UUID
	RunNumber    int64
	WorkflowName string
}

// runWait is why a run waits as a whole; nil when it does not.
func (s *Service) runWait(ctx context.Context, run dbgen.ActionsRun) *Wait {
	w := &Wait{Since: timePtr(run.UpdatedAt.Time, true)}
	switch run.Status {
	case "waiting":
		w.Reason = WaitApproval
	case "pending":
		w.Reason = WaitConcurrency
		others, err := s.q.ListActiveActionsRunsInGroup(ctx, dbgen.ListActiveActionsRunsInGroupParams{RepoID: run.RepoID,
			ConcurrencyGroup: run.ConcurrencyGroup, ID: run.ID})
		if err != nil {
			s.log.Warn("holder of the concurrency group", "run_id", run.ID, "err", err)
		}
		for _, o := range others {
			if o.Status == "queued" || o.Status == "in_progress" {
				w.Holder = &WaitHolder{RunID: o.ID, RunNumber: o.RunNumber, WorkflowName: o.WorkflowName}
				break
			}
		}
	default:
		return nil
	}
	return w
}

// jobWaits explains the jobs of a repository that have not started. What it
// cannot find out it leaves out: the reasons are for display only.
func (s *Service) jobWaits(ctx context.Context, repo repos.Repo, rows []dbgen.ActionsJob) map[uuid.UUID]*Wait {
	out := map[uuid.UUID]*Wait{}
	var holders []uuid.UUID
	var queued []dbgen.ActionsJob
	for _, j := range rows {
		w := &Wait{Since: timePtr(j.QueuedAt.Time, j.QueuedAt.Valid)}
		switch j.Status {
		case "blocked":
			if decodeExtra(j.Inputs).Expanded || len(j.Needs) == 0 {
				continue
			}
			w.Reason = WaitNeeds
		case "waiting":
			w.Reason = j.WaitReason
			if w.Reason == "" {
				if w.Reason = WaitConcurrency; j.Environment != "" && !j.ApprovedBy.Valid {
					w.Reason = WaitApproval
				}
			}
			if j.WaitJobID.Valid {
				holders = append(holders, j.WaitJobID.UUID)
			}
		case "queued":
			queued = append(queued, j)
		default:
			continue
		}
		out[j.ID] = w
	}
	if len(holders) > 0 {
		s.fillHolders(ctx, rows, holders, out)
	}
	if len(queued) > 0 {
		s.explainQueued(ctx, repo, queued, out)
	}
	return out
}

func (s *Service) fillHolders(ctx context.Context, rows []dbgen.ActionsJob, ids []uuid.UUID, out map[uuid.UUID]*Wait) {
	list, err := s.q.ListActionsJobHolders(ctx, ids)
	if err != nil {
		s.log.Warn("jobs holding a group", "err", err)
		return
	}
	byID := map[uuid.UUID]*WaitHolder{}
	for _, h := range list {
		if h.Status != "completed" {
			byID[h.ID] = &WaitHolder{JobID: h.ID, JobName: h.Name, RunID: h.RunID, RunNumber: h.RunNumber, WorkflowName: h.WorkflowName}
		}
	}
	for _, j := range rows {
		if w := out[j.ID]; w != nil && j.WaitJobID.Valid {
			w.Holder = byID[j.WaitJobID.UUID]
		}
	}
}

// explainQueued compares queued jobs with the runners of the repository.
func (s *Service) explainQueued(ctx context.Context, repo repos.Repo, jobs []dbgen.ActionsJob, out map[uuid.UUID]*Wait) {
	drop := func(what string, err error) {
		s.log.Warn(what, "repo_id", repo.ID, "err", err)
		for _, j := range jobs {
			delete(out, j.ID)
		}
	}
	runners, err := s.q.ListActionsRunnersForRepo(ctx, dbgen.ListActionsRunnersForRepoParams{OwnerID: nullID(repo.OwnerID), RepoID: nullID(repo.ID)})
	if err != nil {
		drop("runners of the repository", err)
		return
	}
	ids := make([]uuid.UUID, 0, len(runners))
	for _, rn := range runners {
		ids = append(ids, rn.ID)
	}
	running, err := s.q.ListRunningActionsJobsOfRunners(ctx, ids)
	if err != nil {
		drop("running jobs of the runners", err)
		return
	}
	load := map[uuid.UUID]int32{}
	for _, j := range running {
		load[j.RunnerID.UUID]++
	}
	cloud := s.cloudLabels(ctx)
	for _, j := range jobs {
		s.explainOne(ctx, j, runners, load, cloud, out[j.ID])
	}
}

func (s *Service) explainOne(ctx context.Context, j dbgen.ActionsJob, runners []dbgen.ActionsRunner, load map[uuid.UUID]int32,
	cloud []string, w *Wait) {
	var active []uuid.UUID
	missing := slices.Clone(j.RunsOn)
	matched, starting := false, containsAll(cloud, j.RunsOn)
	for _, rn := range runners {
		if rn.JobID.Valid {
			// Started for one job.
			starting = starting || rn.JobID.UUID == j.ID
			continue
		}
		lacks := slices.DeleteFunc(slices.Clone(j.RunsOn), func(l string) bool { return slices.Contains(rn.MatchLabels, l) })
		if len(lacks) > 0 {
			if len(lacks) < len(missing) {
				missing = lacks
			}
			continue
		}
		matched = true
		switch {
		case rn.Paused:
		case !s.online(rn):
			starting = starting || (rn.WakeEnabled && rn.WakeUrl != "")
		default:
			active = append(active, rn.ID)
			starting = starting || load[rn.ID] < max(rn.Capacity, 1)
		}
	}
	switch {
	case starting:
		w.Reason = WaitStarting
	case len(active) > 0:
		w.Reason = WaitBusy
		ahead, err := s.q.CountActionsJobsAhead(ctx, dbgen.CountActionsJobsAheadParams{CreatedAt: j.CreatedAt, ID: j.ID, RunnerIds: active})
		if err != nil {
			s.log.Warn("position in the queue", "job_id", j.ID, "err", err)
			return
		}
		w.Position = int(ahead) + 1
	case matched:
		w.Reason = WaitOffline
	default:
		w.Reason, w.MissingLabels = WaitNoRunner, missing
	}
}

// cloudLabels are the labels AWS CodeBuild takes jobs for, none when it is
// off.
func (s *Service) cloudLabels(ctx context.Context) []string {
	row, err := s.q.GetActionsCodeBuild(ctx)
	if err != nil || !row.Enabled {
		return nil
	}
	labels := cbExplicitLabels(row.Sizes)
	if row.Overflow {
		labels = append(labels, row.OverflowLabels...)
	}
	return labels
}

func containsAll(set, want []string) bool {
	if len(set) == 0 {
		return false
	}
	for _, l := range want {
		if !slices.Contains(set, l) {
			return false
		}
	}
	return true
}
