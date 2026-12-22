package httpapi

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/actions"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

const buildCachePath = "/actions/build-cache"

func buildCacheSettingsDTO(b actions.BuildCacheSettings) v1gen.ActionsBuildCacheSettings {
	return v1gen.ActionsBuildCacheSettings{Enabled: b.Enabled, KeepDays: b.KeepDays, Folders: nonNil(b.Folders), Available: b.Available,
		MaxKeepDays: b.MaxKeepDays, CanExtend: b.CanExtend, RepoLimitBytes: b.RepoLimit}
}

func buildCachePartDTO(p actions.BuildCachePart) v1gen.ActionsBuildCachePart {
	return v1gen.ActionsBuildCachePart{Name: p.Name, Bytes: p.Bytes}
}

func buildCacheEntryDTO(e actions.BuildCacheEntry) v1gen.ActionsBuildCacheEntry {
	out := v1gen.ActionsBuildCacheEntry{Id: e.ID, RunnerId: e.RunnerID, Runner: e.Runner, RunnerOnline: e.RunnerOnline,
		Kind: v1gen.ActionsBuildCacheEntryKind(e.Kind), Scope: e.Scope, Job: e.Job, Bytes: e.Bytes, Parts: mapList(e.Parts, buildCachePartDTO),
		SavedAt: e.SavedAt, UsedAt: e.UsedAt, RunNumber: e.RunNumber, Workflow: e.Workflow, Deleting: e.Deleting}
	if e.RunID != uuid.Nil {
		out.RunId = &e.RunID
	}
	return out
}

func buildCacheUseDTO(u *actions.BuildCacheUse) *v1gen.ActionsBuildCacheUse {
	if u == nil {
		return nil
	}
	out := &v1gen.ActionsBuildCacheUse{State: v1gen.ActionsBuildCacheUseState(u.State), Reason: u.Reason, Detail: optStr(u.Detail),
		RunNumber: u.RunNumber, Workflow: u.Workflow, Scope: u.Scope, Bytes: u.Bytes, Parts: mapList(u.Parts, buildCachePartDTO), Saved: u.Saved, SavedBytes: u.SavedBytes}
	if u.ReadOnly {
		out.ReadOnly = &u.ReadOnly
	}
	if id, err := uuid.Parse(u.RunID); err == nil {
		out.RunId = &id
	}
	return out
}

func runnerBuildCacheDTO(b *actions.RunnerBuildCache) *v1gen.ActionsRunnerBuildCache {
	if b == nil {
		return nil
	}
	return &v1gen.ActionsRunnerBuildCache{Problem: optStr(b.Problem), Bytes: b.Bytes, LimitBytes: b.Limit, Repositories: len(b.Repos)}
}

func (s *v1Server) GetRepoActionsBuildCache(ctx context.Context, req v1gen.GetRepoActionsBuildCacheRequestObject) (v1gen.GetRepoActionsBuildCacheResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	set, list, err := s.actions.BuildCache(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return actionsFail(err, http.MethodGet, buildCachePath)
	}
	out := v1gen.GetRepoActionsBuildCache200JSONResponse{Settings: buildCacheSettingsDTO(set), Items: mapList(list, buildCacheEntryDTO)}
	for _, e := range list {
		out.TotalBytes += e.Bytes
	}
	return out, nil
}

func (s *v1Server) PutRepoActionsBuildCache(ctx context.Context, req v1gen.PutRepoActionsBuildCacheRequestObject) (v1gen.PutRepoActionsBuildCacheResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("a request body is required"), nil
	}
	in := actions.BuildCacheInput{Enabled: req.Body.Enabled, KeepDays: req.Body.KeepDays, Folders: req.Body.Folders}
	if in.Enabled != nil && !*in.Enabled && !destructiveAllowed(ctx) {
		return errDestructive, nil // it deletes what the runners keep
	}
	set, err := s.actions.SetBuildCache(ctx, principal(ctx), req.Owner, req.Name, in, clientOf(ctx).IP)
	if err != nil {
		return actionsFail(err, http.MethodPut, buildCachePath)
	}
	return v1gen.PutRepoActionsBuildCache200JSONResponse(buildCacheSettingsDTO(set)), nil
}

func (s *v1Server) ClearRepoActionsBuildCache(ctx context.Context, req v1gen.ClearRepoActionsBuildCacheRequestObject) (v1gen.ClearRepoActionsBuildCacheResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	n, bytes, err := s.actions.ClearBuildCache(ctx, principal(ctx), req.Owner, req.Name, clientOf(ctx).IP)
	if err != nil {
		return actionsFail(err, http.MethodDelete, buildCachePath)
	}
	return v1gen.ClearRepoActionsBuildCache200JSONResponse{Deleted: n, FreedBytes: bytes}, nil
}

func (s *v1Server) DeleteRepoActionsBuildCacheEntry(ctx context.Context, req v1gen.DeleteRepoActionsBuildCacheEntryRequestObject) (v1gen.DeleteRepoActionsBuildCacheEntryResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	err := s.actions.DeleteBuildCacheEntry(ctx, principal(ctx), req.Owner, req.Name, req.RunnerId, req.Entry, clientOf(ctx).IP)
	if err != nil {
		return actionsFail(err, http.MethodDelete, buildCachePath+"/"+req.RunnerId.String()+"/"+req.Entry)
	}
	return v1gen.DeleteRepoActionsBuildCacheEntry204Response{}, nil
}

func (p problemResponse) VisitGetRepoActionsBuildCacheResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitGetRepoActionsBuildCacheResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitPutRepoActionsBuildCacheResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitPutRepoActionsBuildCacheResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitClearRepoActionsBuildCacheResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitClearRepoActionsBuildCacheResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitDeleteRepoActionsBuildCacheEntryResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitDeleteRepoActionsBuildCacheEntryResponse(w http.ResponseWriter) error {
	return m.write(w)
}
