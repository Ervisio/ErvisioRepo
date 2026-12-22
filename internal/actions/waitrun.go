package actions

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
)

// runWaitTick bounds how long WaitRun goes without looking at the run: the
// end of a job that unblocks no other sends no notification.
const runWaitTick = 2 * time.Second

// WaitRun returns a run with its jobs once it is completed, once a job not
// in known fails, or after d, whichever comes first.
func (s *Service) WaitRun(ctx context.Context, who auth.Principal, owner, name string, runID uuid.UUID, known []uuid.UUID, d time.Duration) (Run, []Job, error) {
	deadline := s.now().Add(d)
	for {
		changed := s.hub.tasksChanged()
		run, err := s.GetRun(ctx, who, owner, name, runID)
		if err != nil {
			return Run{}, nil, err
		}
		jobs, err := s.ListJobs(ctx, who, owner, name, runID, 0)
		if errors.Is(err, ErrNotFound) {
			return run, nil, nil // a run imported from GitHub has no jobs here
		}
		if err != nil {
			return Run{}, nil, err
		}
		left := deadline.Sub(s.now())
		if run.Status == "completed" || left <= 0 || slices.ContainsFunc(jobs, func(j Job) bool {
			return (j.Conclusion == "failure" || j.Conclusion == "timed_out") && !slices.Contains(known, j.ID)
		}) {
			return run, jobs, nil
		}
		s.wait(ctx, changed, min(left, runWaitTick))
		if ctx.Err() != nil {
			return Run{}, nil, ctx.Err()
		}
	}
}
