package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

func (p problemResponse) VisitQueryRunsStatesResponse(w http.ResponseWriter) error { return p.write(w) }

// QueryRunsStates answers the latest run of each repository that the caller
// can read, for the build marks beside repository names.
func (s *v1Server) QueryRunsStates(ctx context.Context, req v1gen.QueryRunsStatesRequestObject) (v1gen.QueryRunsStatesResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if s.dashboard == nil {
		return errDashboardUnavailable, nil
	}
	names := strings.Split(req.Params.Repos, ",")
	if len(names) > maxRefsStateRepos {
		return badRequest("repos lists more than " + strconv.Itoa(maxRefsStateRepos) + " repositories"), nil
	}
	p := principal(ctx)
	out := v1gen.RunsStateList{Repos: make([]v1gen.RunsStateEntry, 0, len(names))}
	var ids []uuid.UUID
	at := map[uuid.UUID][]int{}
	for _, full := range names {
		owner, name, ok := strings.Cut(strings.TrimSpace(full), "/")
		if !ok || owner == "" || name == "" {
			return badRequest("repos must be a comma-separated owner/name list"), nil
		}
		e := v1gen.RunsStateEntry{Owner: owner, Name: name}
		repo, err := s.repos.Get(ctx, p, owner, name)
		var mv *repos.MovedError
		var ve *repos.ValidationError
		switch {
		case err == nil:
			if at[repo.ID] == nil {
				ids = append(ids, repo.ID)
			}
			at[repo.ID] = append(at[repo.ID], len(out.Repos))
		case errors.As(err, &mv):
			code, to := v1gen.RunsStateEntryErrorMoved, mv.Owner+"/"+mv.Name
			e.Error, e.MovedTo = &code, &to
		case errors.Is(err, repos.ErrNotFound), errors.Is(err, repos.ErrForbidden), errors.As(err, &ve):
			code := v1gen.RunsStateEntryErrorNotFound
			e.Error = &code
		default:
			return nil, err
		}
		out.Repos = append(out.Repos, e)
	}
	if len(ids) == 0 {
		return v1gen.QueryRunsStates200JSONResponse(out), nil
	}
	runs, err := s.dashboard.LatestRuns(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, r := range runs {
		for _, i := range at[id] {
			out.Repos[i].Run = &v1gen.RunState{Id: r.ID, RunNumber: r.RunNumber, WorkflowName: r.WorkflowName, Title: r.Title,
				Status: v1gen.RunStateStatus(r.Status), Conclusion: r.Conclusion, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
		}
	}
	return v1gen.QueryRunsStates200JSONResponse(out), nil
}
