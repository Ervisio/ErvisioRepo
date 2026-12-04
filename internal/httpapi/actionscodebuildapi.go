package httpapi

import (
	"context"
	"net/http"

	"github.com/Ervisio/ErvisioRepo/internal/actions"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

// AWS CodeBuild reserve of runners (instance admins only).

func codeBuildDTO(c actions.CodeBuild) v1gen.ActionsCodeBuild {
	sizes := make([]v1gen.ActionsCodeBuildSize, 0, len(c.Sizes))
	for _, s := range c.Sizes {
		sizes = append(sizes, v1gen.ActionsCodeBuildSize(s))
	}
	labels := c.OverflowLabels
	if labels == nil {
		labels = []string{}
	}
	return v1gen.ActionsCodeBuild{Configured: c.Configured, Enabled: c.Enabled, Region: c.Region, Project: c.Project,
		AccessKeyId: c.AccessKeyID, HasSecret: c.HasSecret, DefaultSize: v1gen.ActionsCodeBuildSize(c.DefaultSize),
		Sizes: sizes, Overflow: c.Overflow, OverflowAfterSeconds: c.OverflowAfter, OverflowLabels: labels,
		MaxBuilds: c.MaxBuilds, HostMode: c.HostMode, Image: c.Image, RunnerVersion: c.RunnerVersion,
		LiveBuilds: c.LiveBuilds, PausedUntil: c.PausedUntil, LastError: c.LastError, LastErrorAt: c.LastErrorAt,
		UpdatedAt: c.UpdatedAt}
}

func (s *v1Server) GetInstanceActionsCodeBuild(ctx context.Context, _ v1gen.GetInstanceActionsCodeBuildRequestObject) (v1gen.GetInstanceActionsCodeBuildResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	sc, err := s.actions.InstanceScope(principal(ctx))
	if err != nil {
		return actionsFail(err, http.MethodGet, "")
	}
	c, err := s.actions.GetCodeBuild(ctx, sc)
	if err != nil {
		return actionsFail(err, http.MethodGet, "")
	}
	return v1gen.GetInstanceActionsCodeBuild200JSONResponse(codeBuildDTO(c)), nil
}

func (s *v1Server) SetInstanceActionsCodeBuild(ctx context.Context, req v1gen.SetInstanceActionsCodeBuildRequestObject) (v1gen.SetInstanceActionsCodeBuildResponseObject, error) {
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
	b := req.Body
	in := actions.CodeBuildInput{Enabled: b.Enabled, Region: b.Region, Project: b.Project, AccessKeyID: b.AccessKeyId,
		SecretKey: b.SecretAccessKey, Overflow: b.Overflow, OverflowLabels: b.OverflowLabels, MaxBuilds: b.MaxBuilds,
		OverflowAfter: 120}
	for _, sz := range b.Sizes {
		in.Sizes = append(in.Sizes, string(sz))
	}
	if b.DefaultSize != nil {
		in.DefaultSize = string(*b.DefaultSize)
	}
	if b.OverflowAfterSeconds != nil {
		in.OverflowAfter = *b.OverflowAfterSeconds
	}
	if b.HostMode != nil {
		in.HostMode = *b.HostMode
	}
	if b.Image != nil {
		in.Image = *b.Image
	}
	if b.RunnerVersion != nil {
		in.RunnerVersion = *b.RunnerVersion
	}
	c, err := s.actions.SetCodeBuild(ctx, who, sc, in, clientOf(ctx).IP)
	if err != nil {
		return actionsFail(err, http.MethodPut, "")
	}
	return v1gen.SetInstanceActionsCodeBuild200JSONResponse(codeBuildDTO(c)), nil
}

func (s *v1Server) DeleteInstanceActionsCodeBuild(ctx context.Context, _ v1gen.DeleteInstanceActionsCodeBuildRequestObject) (v1gen.DeleteInstanceActionsCodeBuildResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	who := principal(ctx)
	sc, err := s.actions.InstanceScope(who)
	if err != nil {
		return actionsFail(err, http.MethodDelete, "")
	}
	if err := s.actions.DeleteCodeBuild(ctx, who, sc, clientOf(ctx).IP); err != nil {
		return actionsFail(err, http.MethodDelete, "")
	}
	return v1gen.DeleteInstanceActionsCodeBuild204Response{}, nil
}

func (s *v1Server) TestInstanceActionsCodeBuild(ctx context.Context, _ v1gen.TestInstanceActionsCodeBuildRequestObject) (v1gen.TestInstanceActionsCodeBuildResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	sc, err := s.actions.InstanceScope(principal(ctx))
	if err != nil {
		return actionsFail(err, http.MethodPost, "")
	}
	t, err := s.actions.TestCodeBuild(ctx, sc)
	if err != nil {
		return actionsFail(err, http.MethodPost, "")
	}
	out := v1gen.ActionsCodeBuildTest{Ok: t.OK, Message: t.Message}
	if t.OK {
		out.EnvironmentType, out.Image, out.ComputeType = &t.EnvironmentType, &t.Image, &t.ComputeType
		out.Privileged = &t.Privileged
	}
	return v1gen.TestInstanceActionsCodeBuild200JSONResponse(out), nil
}

func (s *v1Server) ListInstanceActionsCodeBuildBuilds(ctx context.Context, req v1gen.ListInstanceActionsCodeBuildBuildsRequestObject) (v1gen.ListInstanceActionsCodeBuildBuildsResponseObject, error) {
	if s.actions == nil {
		return errActionsUnavailable, nil
	}
	sc, err := s.actions.InstanceScope(principal(ctx))
	if err != nil {
		return actionsFail(err, http.MethodGet, "")
	}
	limit := 0
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	list, err := s.actions.ListCodeBuildBuilds(ctx, sc, limit)
	if err != nil {
		return actionsFail(err, http.MethodGet, "")
	}
	out := make(v1gen.ListInstanceActionsCodeBuildBuilds200JSONResponse, 0, len(list))
	for _, b := range list {
		item := v1gen.ActionsCodeBuildBuild{Id: b.ID, BuildId: b.BuildID, Size: v1gen.ActionsCodeBuildSize(b.Size),
			Reason: v1gen.ActionsCodeBuildBuildReason(b.Reason), Status: v1gen.ActionsCodeBuildBuildStatus(b.Status),
			Claimed: b.Claimed, Error: b.Error, CreatedAt: b.CreatedAt, FinishedAt: b.FinishedAt}
		if b.ConsoleURL != "" {
			u := b.ConsoleURL
			item.ConsoleUrl = &u
		}
		item.Job.Id, item.Job.Name, item.Job.Status, item.Job.Conclusion = b.JobID, b.JobName, b.JobStatus, b.JobConclusion
		item.Job.RunId, item.Job.RunNumber, item.Job.Owner, item.Job.Repo = b.RunID, b.RunNumber, b.Owner, b.Repo
		out = append(out, item)
	}
	return out, nil
}

func (p problemResponse) VisitGetInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitGetInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitSetInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitSetInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitDeleteInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitDeleteInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitTestInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitTestInstanceActionsCodeBuildResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (p problemResponse) VisitListInstanceActionsCodeBuildBuildsResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (m movedResponse) VisitListInstanceActionsCodeBuildBuildsResponse(w http.ResponseWriter) error {
	return m.write(w)
}
