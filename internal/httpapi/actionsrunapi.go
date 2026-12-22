package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/actions"
	"github.com/Ervisio/ErvisioRepo/internal/actions/artifacts"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Partial re-runs, artifacts and step summaries of a workflow run.

var errArtifactsUnavailable = problemResponse{status: http.StatusServiceUnavailable, detail: "artifacts are not available"}

func artifactPath(id int64) string { return "/actions/artifacts/" + strconv.FormatInt(id, 10) }

func actionsDTOWait(w *actions.Wait) *v1gen.ActionsWait {
	if w == nil {
		return nil
	}
	out := &v1gen.ActionsWait{Reason: v1gen.ActionsWaitReason(w.Reason), Since: w.Since}
	if len(w.MissingLabels) > 0 {
		out.MissingLabels = &w.MissingLabels
	}
	if w.Position > 0 {
		out.Position = &w.Position
	}
	if h := w.Holder; h != nil {
		out.Holder = &v1gen.ActionsWaitHolder{RunId: h.RunID, RunNumber: h.RunNumber, WorkflowName: h.WorkflowName}
		if h.JobID != uuid.Nil {
			out.Holder.JobId, out.Holder.JobName = &h.JobID, &h.JobName
		}
	}
	return out
}

func actionsDTOArtifact(a artifacts.Artifact) v1gen.ActionsArtifact {
	return v1gen.ActionsArtifact{Id: a.ID, Name: a.Name, SizeBytes: a.Size, Digest: a.Digest, Attempt: int(a.Attempt),
		Expired: a.Expired, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt}
}

func (s *v1Server) RerunFailedActionsRunJobs(ctx context.Context, req v1gen.RerunFailedActionsRunJobsRequestObject) (v1gen.RerunFailedActionsRunJobsResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	run, err := s.actions.RerunFailed(ctx, principal(ctx), req.Owner, req.Name, req.RunId)
	if err != nil {
		return actionsFail(err, http.MethodPost, runPath(req.RunId)+"/rerun-failed")
	}
	return v1gen.RerunFailedActionsRunJobs201JSONResponse(actionsDTORun(run)), nil
}

func (s *v1Server) RerunActionsJob(ctx context.Context, req v1gen.RerunActionsJobRequestObject) (v1gen.RerunActionsJobResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	run, err := s.actions.RerunJob(ctx, principal(ctx), req.Owner, req.Name, req.JobId)
	if err != nil {
		return actionsFail(err, http.MethodPost, jobPath(req.JobId)+"/rerun")
	}
	return v1gen.RerunActionsJob201JSONResponse(actionsDTORun(run)), nil
}

func (s *v1Server) ListActionsRunSummaries(ctx context.Context, req v1gen.ListActionsRunSummariesRequestObject) (v1gen.ListActionsRunSummariesResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	attempt, ok := attemptOf(req.Params.Attempt)
	if !ok {
		return badRequest("attempt is out of range"), nil
	}
	list, truncated, err := s.actions.ListSummaries(ctx, principal(ctx), req.Owner, req.Name, req.RunId, attempt)
	if err != nil {
		return actionsFail(err, http.MethodGet, runPath(req.RunId)+"/summaries")
	}
	return v1gen.ListActionsRunSummaries200JSONResponse{Truncated: truncated,
		Summaries: mapList(list, func(x actions.StepSummary) v1gen.ActionsStepSummary {
			return v1gen.ActionsStepSummary{JobId: x.JobID, JobName: x.JobName, StepIndex: int(x.Index), StepName: x.StepName,
				Markdown: x.Content}
		})}, nil
}

func attemptOf(p *int) (int32, bool) {
	a := deref(p)
	return int32(a), a >= 0 && a <= 1<<30 // #nosec G115 -- checked
}

// artifactsRepo resolves the repository whose artifacts the caller reads,
// or deletes when write is set.
func (s *v1Server) artifactsRepo(ctx context.Context, owner, name string, write bool, method, suffix string) (repos.Repo, actionsResponse, error) {
	if s.actions == nil || s.artifacts == nil {
		return repos.Repo{}, errArtifactsUnavailable, nil
	}
	r, err := s.actions.ArtifactRepo(ctx, principal(ctx), owner, name, write)
	if err != nil {
		fail, err := actionsFail(err, method, suffix)
		return repos.Repo{}, fail, err
	}
	return r, nil, nil
}

func artifactFail(err error) (actionsResponse, error) {
	switch {
	case errors.Is(err, artifacts.ErrNotFound), errors.Is(err, artifacts.ErrNoFile):
		return problemResponse{status: http.StatusNotFound, detail: err.Error()}, nil
	case errors.Is(err, artifacts.ErrNotZip):
		return problemResponse{status: http.StatusUnprocessableEntity, detail: err.Error()}, nil
	}
	return nil, err
}

func (s *v1Server) ListActionsRunArtifacts(ctx context.Context, req v1gen.ListActionsRunArtifactsRequestObject) (v1gen.ListActionsRunArtifactsResponseObject, error) {
	suffix := runPath(req.RunId) + "/artifacts"
	attempt, ok := attemptOf(req.Params.Attempt)
	if !ok {
		return badRequest("attempt is out of range"), nil
	}
	r, fail, err := s.artifactsRepo(ctx, req.Owner, req.Name, false, http.MethodGet, suffix)
	if fail != nil || err != nil {
		return fail, err
	}
	run, err := s.actions.GetRun(ctx, principal(ctx), req.Owner, req.Name, req.RunId)
	if err != nil {
		return actionsFail(err, http.MethodGet, suffix)
	}
	if attempt == 0 {
		attempt = run.Attempt
	}
	list, err := s.artifacts.ListRun(ctx, r.ID, run.ID, attempt)
	if err != nil {
		return nil, err
	}
	return v1gen.ListActionsRunArtifacts200JSONResponse(mapList(list, actionsDTOArtifact)), nil
}

func (s *v1Server) DownloadActionsArtifact(ctx context.Context, req v1gen.DownloadActionsArtifactRequestObject) (v1gen.DownloadActionsArtifactResponseObject, error) {
	r, fail, err := s.artifactsRepo(ctx, req.Owner, req.Name, false, http.MethodGet, artifactPath(req.ArtifactId)+"/download")
	if fail != nil || err != nil {
		return fail, err
	}
	u, err := s.artifacts.DownloadURL(ctx, r.ID, req.ArtifactId)
	if err != nil {
		return artifactFail(err)
	}
	return v1gen.DownloadActionsArtifact302Response{Headers: v1gen.DownloadActionsArtifact302ResponseHeaders{Location: &u}}, nil
}

func (s *v1Server) ListActionsArtifactFiles(ctx context.Context, req v1gen.ListActionsArtifactFilesRequestObject) (v1gen.ListActionsArtifactFilesResponseObject, error) {
	r, fail, err := s.artifactsRepo(ctx, req.Owner, req.Name, false, http.MethodGet, artifactPath(req.ArtifactId)+"/files")
	if fail != nil || err != nil {
		return fail, err
	}
	list, total, err := s.artifacts.Files(ctx, r.ID, req.ArtifactId)
	if err != nil {
		return artifactFail(err)
	}
	return v1gen.ListActionsArtifactFiles200JSONResponse{Total: total, Files: mapList(list, func(f artifacts.File) v1gen.ActionsArtifactEntry {
		return v1gen.ActionsArtifactEntry{Path: f.Path, Size: f.Size}
	})}, nil
}

func (s *v1Server) GetActionsArtifactFile(ctx context.Context, req v1gen.GetActionsArtifactFileRequestObject) (v1gen.GetActionsArtifactFileResponseObject, error) {
	r, fail, err := s.artifactsRepo(ctx, req.Owner, req.Name, false, http.MethodGet,
		withQuery(artifactPath(req.ArtifactId)+"/file", url.Values{"path": {req.Params.Path}}))
	if fail != nil || err != nil {
		return fail, err
	}
	f, err := s.artifacts.File(ctx, r.ID, req.ArtifactId, req.Params.Path)
	if err != nil {
		return artifactFail(err)
	}
	out := v1gen.GetActionsArtifactFile200JSONResponse{Path: f.Path, Size: f.Size, Binary: f.Binary, Truncated: f.Truncated}
	if !f.Binary {
		out.Content = &f.Text
	}
	return out, nil
}

func (s *v1Server) DeleteActionsArtifact(ctx context.Context, req v1gen.DeleteActionsArtifactRequestObject) (v1gen.DeleteActionsArtifactResponseObject, error) {
	r, fail, err := s.artifactsRepo(ctx, req.Owner, req.Name, true, http.MethodDelete, artifactPath(req.ArtifactId))
	if fail != nil || err != nil {
		return fail, err
	}
	if err := s.artifacts.Delete(ctx, r.ID, req.ArtifactId); err != nil {
		return artifactFail(err)
	}
	return v1gen.DeleteActionsArtifact204Response{}, nil
}

func (s *v1Server) SetInstanceActionsRunnerPinned(ctx context.Context, req v1gen.SetInstanceActionsRunnerPinnedRequestObject) (v1gen.SetInstanceActionsRunnerPinnedResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	who := principal(ctx)
	sc, err := s.actions.InstanceScope(who)
	if err != nil {
		return actionsFail(err, http.MethodPut, "")
	}
	r, err := s.actions.SetRunnerPinned(ctx, who, sc, req.RunnerId, req.Body.Pinned, clientOf(ctx).IP)
	if err != nil {
		return actionsFail(err, http.MethodPut, "")
	}
	return v1gen.SetInstanceActionsRunnerPinned200JSONResponse(actionsDTORunner(r)), nil
}

func (p problemResponse) VisitRerunFailedActionsRunJobsResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitRerunFailedActionsRunJobsResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitListActionsRunArtifactsResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitListActionsRunArtifactsResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitListActionsRunSummariesResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitListActionsRunSummariesResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitDeleteActionsArtifactResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitDeleteActionsArtifactResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitListActionsArtifactFilesResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitListActionsArtifactFilesResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitGetActionsArtifactFileResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitGetActionsArtifactFileResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitDownloadActionsArtifactResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitDownloadActionsArtifactResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitRerunActionsJobResponse(w http.ResponseWriter) error { return p.write(w) }
func (m movedResponse) VisitRerunActionsJobResponse(w http.ResponseWriter) error   { return m.write(w) }
func (p problemResponse) VisitSetInstanceActionsRunnerPinnedResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitSetInstanceActionsRunnerPinnedResponse(w http.ResponseWriter) error {
	return m.write(w)
}
