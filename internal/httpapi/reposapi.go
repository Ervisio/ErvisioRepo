package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/quota"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
	"github.com/Ervisio/ErvisioRepo/internal/repoinit"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Repos is the repository service used by the /repos endpoints; it is
// implemented by *repos.Service.
type Repos interface {
	Get(ctx context.Context, who auth.Principal, owner, name string) (repos.Repo, error)
	GetByID(ctx context.Context, who auth.Principal, id uuid.UUID) (repos.Repo, error)
	Create(ctx context.Context, who auth.Principal, in repos.CreateInput, c identity.Client) (repos.Repo, error)
	ListOwner(ctx context.Context, who auth.Principal, owner string, offset, limit int) ([]repos.Repo, error)
	AuthorizeAdmin(ctx context.Context, who auth.Principal, owner, name string) (repos.Repo, error)
	SetAvatar(ctx context.Context, who auth.Principal, owner, name, avatarURL string, c identity.Client) (repos.Repo, error)
	MarkOwnerAvatars(ctx context.Context, list []repos.Repo) error
	StorageFootprints(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]repos.Footprint, error)
	ListMine(ctx context.Context, who auth.Principal, offset, limit int) ([]repos.Repo, error)
	AuthorizeLinkedRepository(ctx context.Context, who auth.Principal, owner, name string) error
	Update(ctx context.Context, who auth.Principal, owner, name string, in repos.UpdateInput, c identity.Client) (repos.Repo, error)
	Transfer(ctx context.Context, who auth.Principal, owner, name string, in repos.TransferInput, c identity.Client) (repos.Repo, error)
	Delete(ctx context.Context, who auth.Principal, owner, name string, c identity.Client) error
	ListCollaborators(ctx context.Context, who auth.Principal, owner, name string) ([]repos.Collaborator, error)
	SetCollaborator(ctx context.Context, who auth.Principal, owner, name, username, permission string, c identity.Client) error
	RemoveCollaborator(ctx context.Context, who auth.Principal, owner, name, username string, c identity.Client) error
	Star(ctx context.Context, who auth.Principal, owner, name string) error
	Unstar(ctx context.Context, who auth.Principal, owner, name string) error
	IsStarred(ctx context.Context, who auth.Principal, owner, name string) (bool, error)
	MarkStarred(ctx context.Context, who auth.Principal, list []repos.Repo) error
	ListStargazers(ctx context.Context, who auth.Principal, owner, name string, offset, limit int) ([]repos.Stargazer, error)
	ListStarred(ctx context.Context, who auth.Principal, username string, offset, limit int) ([]repos.StarredRepo, error)
	Relations(ctx context.Context, who auth.Principal, r repos.Repo) (repos.Relations, error)
}

var _ Repos = (*repos.Service)(nil)

var errReposUnavailable = problemResponse{status: http.StatusServiceUnavailable, detail: "repositories are not available"}

// movedResponse answers a request to the old path of a renamed or
// transferred repository: 301 for GET, 307 otherwise (the method and body
// must be repeated at Location).
type movedResponse struct {
	status   int
	location string
}

func (m movedResponse) write(w http.ResponseWriter) error {
	w.Header().Set("Location", m.location)
	writeProblem(w, m.status, "repository moved")
	return nil
}

// reposFail maps a service error to a response, or passes it on as a 500.
// suffix is the part of the request path after /repos/{owner}/{name}, kept
// in the Location of a redirect.
func reposFail(err error, method, suffix string) (repoResponse, error) {
	var mv *repos.MovedError
	if errors.As(err, &mv) {
		status := http.StatusTemporaryRedirect
		if method == http.MethodGet {
			status = http.StatusMovedPermanently
		}
		return movedResponse{status: status, location: "/api/v1/repos/" + url.PathEscape(mv.Owner) + "/" +
			url.PathEscape(mv.Name) + suffix}, nil
	}
	var ve *repos.ValidationError
	var denied *auth.ConnectorDenied
	switch {
	case errors.As(err, &ve):
		return badRequest(err.Error()), nil
	case errors.As(err, &denied):
		return problemResponse{status: denied.Status, detail: denied.Msg}, nil
	case errors.Is(err, repos.ErrNotFound):
		return problemResponse{status: http.StatusNotFound, detail: err.Error()}, nil
	case errors.Is(err, repos.ErrForbidden):
		return problemResponse{status: http.StatusForbidden, detail: refusedDetail(err)}, nil
	case errors.Is(err, repos.ErrNameTaken), quota.IsExceeded(err):
		return problemResponse{status: http.StatusConflict, detail: err.Error()}, nil
	case errors.Is(err, gitstore.ErrBusy), errors.Is(err, gitstore.ErrCold):
		return problemResponse{status: http.StatusServiceUnavailable, detail: "repository is being prepared, retry later",
			retryAfter: retryHydrating}, nil
	case errors.Is(err, gitstore.ErrDegraded), errors.Is(err, gitstore.ErrHotMissing):
		return problemResponse{status: http.StatusServiceUnavailable, detail: "repository is temporarily unavailable"}, nil
	}
	return nil, err
}

// repoResponse is answered by problemResponse and movedResponse.
type repoResponse interface {
	v1gen.GetRepoResponseObject
	v1gen.UpdateRepoResponseObject
	v1gen.DeleteRepoResponseObject
	v1gen.TransferRepoResponseObject
	v1gen.ListRepoCollaboratorsResponseObject
	v1gen.SetRepoCollaboratorResponseObject
	v1gen.RemoveRepoCollaboratorResponseObject
	v1gen.ListMyReposResponseObject
	v1gen.CreateUserRepoResponseObject
	v1gen.ListUserReposResponseObject
	v1gen.ListOrgReposResponseObject
	v1gen.CreateOrgRepoResponseObject
	v1gen.StarRepoResponseObject
	v1gen.UnstarRepoResponseObject
	v1gen.ListStargazersResponseObject
	v1gen.ListUserStarredResponseObject
	v1gen.UploadRepoAvatarResponseObject
	v1gen.DeleteRepoAvatarResponseObject
}

// repoDTO converts a repository for the caller. Storage is instance
// infrastructure: only instance admins see the real state and sizeBytes;
// the size breakdown is the payload of the repository and goes to every
// reader.
func repoDTO(ctx context.Context, r repos.Repo, size repos.Footprint) v1gen.Repo {
	state := v1gen.RepoStorageStateHot
	var gitSize *int64
	if principal(ctx).IsAdmin() {
		state = v1gen.RepoStorageState(r.StorageState)
		gitSize = &r.SizeBytes
	}
	return v1gen.Repo{Id: r.ID, Owner: r.Owner, OwnerKind: v1gen.RepoOwnerKind(r.OwnerKind), Name: r.Name,
		FullName: r.FullName(), Description: r.Description, Visibility: v1gen.Visibility(r.Visibility),
		DefaultBranch: r.DefaultBranch, StorageState: state, SizeBytes: gitSize, TotalSizeBytes: size.Total(),
		Sizes:      sizesDTO(size),
		StarsCount: r.StarsCount, Starred: r.Starred, Permission: v1gen.Permission(r.Permission.String()),
		AvatarUrl: r.AvatarURL, OwnerAvatarUrl: r.OwnerAvatarURL, HiddenSections: sectionsDTO(r.HiddenSections),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func sectionsDTO(names []string) v1gen.RepoHiddenSections {
	out := make(v1gen.RepoHiddenSections, 0, len(names))
	for _, n := range names {
		out = append(out, v1gen.RepoSection(n))
	}
	return out
}

func sizesDTO(f repos.Footprint) v1gen.RepoSizes {
	return v1gen.RepoSizes{Git: f.Git, Lfs: f.LFS, Releases: f.Releases, Attachments: f.Attachments,
		ActionsArtifacts: f.ActionsArtifacts, ActionsLogs: f.ActionsLogs, ActionsCache: f.ActionsCache}
}

func (s *v1Server) repoList(ctx context.Context, list []repos.Repo) ([]v1gen.Repo, error) {
	out := make([]v1gen.Repo, 0, len(list))
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(list))
	for i, r := range list {
		ids[i] = r.ID
	}
	sizes, err := s.repos.StorageFootprints(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		out = append(out, repoDTO(ctx, r, sizes[r.ID]))
	}
	return out, nil
}

// reposOut converts repositories for the caller, with their starred flag
// loaded in one query.
func (s *v1Server) reposOut(ctx context.Context, list []repos.Repo) ([]v1gen.Repo, error) {
	if s.repos == nil {
		return nil, repos.ErrNotFound
	}
	if err := s.repos.MarkStarred(ctx, principal(ctx), list); err != nil {
		return nil, err
	}
	if err := s.repos.MarkOwnerAvatars(ctx, list); err != nil {
		return nil, err
	}
	return s.repoList(ctx, list)
}

// repoOut is reposOut for one repository.
func (s *v1Server) repoOut(ctx context.Context, r repos.Repo) (v1gen.Repo, error) {
	out, err := s.reposOut(ctx, []repos.Repo{r})
	if err != nil {
		return v1gen.Repo{}, err
	}
	return out[0], nil
}

func page(offset, limit *int) (int, int) {
	o, l := 0, 0
	if offset != nil {
		o = *offset
	}
	if limit != nil {
		l = *limit
	}
	return o, l
}

// createRepo creates a repository and, when asked, its first commit.
func (s *v1Server) createRepo(ctx context.Context, in repos.CreateInput, b *v1gen.RepoCreate) (repos.Repo, error) {
	init := repoinit.Options{Readme: deref(b.AutoInit), Gitignore: deref(b.GitignoreTemplate),
		License: deref(b.LicenseTemplate)}
	return repoinit.Create(ctx, s.repos, s.browse, principal(ctx), in, init, clientOf(ctx), s.log)
}

func createInput(owner string, b *v1gen.RepoCreate) repos.CreateInput {
	in := repos.CreateInput{Owner: owner, Name: b.Name}
	if b.Description != nil {
		in.Description = *b.Description
	}
	if b.Visibility != nil {
		in.Visibility = string(*b.Visibility)
	}
	if b.DefaultBranch != nil {
		in.DefaultBranch = *b.DefaultBranch
	}
	return in
}

func (s *v1Server) ListMyRepos(ctx context.Context, req v1gen.ListMyReposRequestObject) (v1gen.ListMyReposResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	o, l := page(req.Params.Offset, req.Params.Limit)
	list, err := s.repos.ListMine(ctx, principal(ctx), o, l)
	if err != nil {
		return reposFail(err, http.MethodGet, "")
	}
	out, err := s.reposOut(ctx, list)
	if err != nil {
		return nil, err
	}
	return v1gen.ListMyRepos200JSONResponse(out), nil
}

func (s *v1Server) CreateUserRepo(ctx context.Context, req v1gen.CreateUserRepoRequestObject) (v1gen.CreateUserRepoResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	p := principal(ctx)
	r, err := s.createRepo(ctx, createInput(p.Username, req.Body), req.Body)
	if err != nil {
		return reposFail(err, http.MethodPost, "")
	}
	out, err := s.repoOut(ctx, r)
	if err != nil {
		return nil, err
	}
	return v1gen.CreateUserRepo201JSONResponse(out), nil
}

func (s *v1Server) ListUserRepos(ctx context.Context, req v1gen.ListUserReposRequestObject) (v1gen.ListUserReposResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	o, l := page(req.Params.Offset, req.Params.Limit)
	list, err := s.repos.ListOwner(ctx, principal(ctx), req.Username, o, l)
	if err != nil {
		return reposFail(err, http.MethodGet, "")
	}
	out, err := s.reposOut(ctx, list)
	if err != nil {
		return nil, err
	}
	return v1gen.ListUserRepos200JSONResponse(out), nil
}

func (s *v1Server) ListOrgRepos(ctx context.Context, req v1gen.ListOrgReposRequestObject) (v1gen.ListOrgReposResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	o, l := page(req.Params.Offset, req.Params.Limit)
	list, err := s.repos.ListOwner(ctx, principal(ctx), req.Org, o, l)
	if err != nil {
		return reposFail(err, http.MethodGet, "")
	}
	out, err := s.reposOut(ctx, list)
	if err != nil {
		return nil, err
	}
	return v1gen.ListOrgRepos200JSONResponse(out), nil
}

func (s *v1Server) CreateOrgRepo(ctx context.Context, req v1gen.CreateOrgRepoRequestObject) (v1gen.CreateOrgRepoResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	r, err := s.createRepo(ctx, createInput(req.Org, req.Body), req.Body)
	if err != nil {
		return reposFail(err, http.MethodPost, "")
	}
	out, err := s.repoOut(ctx, r)
	if err != nil {
		return nil, err
	}
	return v1gen.CreateOrgRepo201JSONResponse(out), nil
}

func (s *v1Server) GetRepo(ctx context.Context, req v1gen.GetRepoRequestObject) (v1gen.GetRepoResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	r, err := s.repos.Get(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return reposFail(err, http.MethodGet, "")
	}
	out, err := s.repoOut(ctx, r)
	if err != nil {
		return nil, err
	}
	if c, ok := s.issues.(openCounter); ok {
		is, ps, err := c.OpenCounts(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		out.OpenIssuesCount, out.OpenPullsCount = &is, &ps
	}
	if n, ok, err := s.repoOpenTodos(ctx, r.Owner, r.Name); err != nil {
		return nil, err
	} else if ok {
		out.OpenTodoCount = &n
	}
	rel, err := s.repos.Relations(ctx, principal(ctx), r)
	if err != nil {
		return nil, err
	}
	setRelations(&out, rel)
	return v1gen.GetRepo200JSONResponse(out), nil
}

// setRelations fills the fork, upstream and import links of getRepo.
func setRelations(out *v1gen.Repo, rel repos.Relations) {
	if p := rel.Parent; p != nil {
		out.Parent = &v1gen.RepoParent{Owner: p.Owner, Name: p.Name, FullName: p.FullName()}
	}
	if u := rel.Upstream; u != nil {
		out.Upstream = &v1gen.RepoUpstreamRef{Url: u.URL, Provider: v1gen.RemoteProvider(u.Provider)}
		if pu, err := remotes.ParseURL(u.URL); err == nil && pu.Scheme != "ssh" {
			out.Upstream.WebUrl = optString(pu.WebBase() + "/" + pu.RepoPath())
		}
	}
	if i := rel.Import; i != nil {
		out.Import = &v1gen.RepoImportRef{Id: i.ID, Status: v1gen.RepoImportRefStatus(i.Status), FinishedAt: i.FinishedAt}
	}
}

// openCounter is the optional part of Issues that counts open issues and
// pull requests for the repository tabs.
type openCounter interface {
	OpenCounts(ctx context.Context, repoID uuid.UUID) (issues, pulls int64, err error)
}

func (s *v1Server) UpdateRepo(ctx context.Context, req v1gen.UpdateRepoRequestObject) (v1gen.UpdateRepoResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	in := repos.UpdateInput{Name: req.Body.Name, Description: req.Body.Description, DefaultBranch: req.Body.DefaultBranch}
	if req.Body.Visibility != nil {
		v := string(*req.Body.Visibility)
		in.Visibility = &v
	}
	if req.Body.HiddenSections != nil {
		names := make([]string, 0, len(*req.Body.HiddenSections))
		for _, n := range *req.Body.HiddenSections {
			names = append(names, string(n))
		}
		in.HiddenSections = &names
	}
	r, err := s.repos.Update(ctx, principal(ctx), req.Owner, req.Name, in, clientOf(ctx))
	if err != nil {
		return reposFail(err, http.MethodPatch, "")
	}
	out, err := s.repoOut(ctx, r)
	if err != nil {
		return nil, err
	}
	return v1gen.UpdateRepo200JSONResponse(out), nil
}

func (s *v1Server) DeleteRepo(ctx context.Context, req v1gen.DeleteRepoRequestObject) (v1gen.DeleteRepoResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if err := s.repos.Delete(ctx, principal(ctx), req.Owner, req.Name, clientOf(ctx)); err != nil {
		return reposFail(err, http.MethodDelete, "")
	}
	return v1gen.DeleteRepo204Response{}, nil
}

func (s *v1Server) TransferRepo(ctx context.Context, req v1gen.TransferRepoRequestObject) (v1gen.TransferRepoResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	in := repos.TransferInput{NewOwner: req.Body.NewOwner}
	if req.Body.NewName != nil {
		in.NewName = *req.Body.NewName
	}
	r, err := s.repos.Transfer(ctx, principal(ctx), req.Owner, req.Name, in, clientOf(ctx))
	if err != nil {
		return reposFail(err, http.MethodPost, "/transfer")
	}
	out, err := s.repoOut(ctx, r)
	if err != nil {
		return nil, err
	}
	return v1gen.TransferRepo200JSONResponse(out), nil
}

func (s *v1Server) ListRepoCollaborators(ctx context.Context, req v1gen.ListRepoCollaboratorsRequestObject) (v1gen.ListRepoCollaboratorsResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	list, err := s.repos.ListCollaborators(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return reposFail(err, http.MethodGet, "/collaborators")
	}
	out := make(v1gen.ListRepoCollaborators200JSONResponse, 0, len(list))
	for _, c := range list {
		out = append(out, v1gen.RepoCollaborator{Username: c.Username, DisplayName: c.DisplayName,
			Permission: v1gen.Permission(c.Permission.String()), Since: c.Since})
	}
	return out, nil
}

func (s *v1Server) SetRepoCollaborator(ctx context.Context, req v1gen.SetRepoCollaboratorRequestObject) (v1gen.SetRepoCollaboratorResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	if err := s.repos.SetCollaborator(ctx, principal(ctx), req.Owner, req.Name, req.Username,
		string(req.Body.Permission), clientOf(ctx)); err != nil {
		return reposFail(err, http.MethodPut, "/collaborators/"+url.PathEscape(req.Username))
	}
	return v1gen.SetRepoCollaborator204Response{}, nil
}

func (s *v1Server) RemoveRepoCollaborator(ctx context.Context, req v1gen.RemoveRepoCollaboratorRequestObject) (v1gen.RemoveRepoCollaboratorResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if err := s.repos.RemoveCollaborator(ctx, principal(ctx), req.Owner, req.Name, req.Username, clientOf(ctx)); err != nil {
		return reposFail(err, http.MethodDelete, "/collaborators/"+url.PathEscape(req.Username))
	}
	return v1gen.RemoveRepoCollaborator204Response{}, nil
}

// Visit methods let problemResponse and movedResponse answer every
// repository operation.
func (p problemResponse) VisitGetRepoResponse(w http.ResponseWriter) error    { return p.write(w) }
func (p problemResponse) VisitUpdateRepoResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitUploadRepoAvatarResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitDeleteRepoAvatarResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitDeleteRepoResponse(w http.ResponseWriter) error     { return p.write(w) }
func (p problemResponse) VisitTransferRepoResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p problemResponse) VisitListMyReposResponse(w http.ResponseWriter) error    { return p.write(w) }
func (p problemResponse) VisitCreateUserRepoResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitListUserReposResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p problemResponse) VisitListOrgReposResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p problemResponse) VisitCreateOrgRepoResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p problemResponse) VisitSetRepoCollaboratorResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitRemoveRepoCollaboratorResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitListRepoCollaboratorsResponse(w http.ResponseWriter) error {
	return p.write(w)
}

func (m movedResponse) VisitGetRepoResponse(w http.ResponseWriter) error    { return m.write(w) }
func (m movedResponse) VisitUpdateRepoResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitUploadRepoAvatarResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitDeleteRepoAvatarResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitDeleteRepoResponse(w http.ResponseWriter) error     { return m.write(w) }
func (m movedResponse) VisitTransferRepoResponse(w http.ResponseWriter) error   { return m.write(w) }
func (m movedResponse) VisitListMyReposResponse(w http.ResponseWriter) error    { return m.write(w) }
func (m movedResponse) VisitCreateUserRepoResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitListUserReposResponse(w http.ResponseWriter) error  { return m.write(w) }
func (m movedResponse) VisitListOrgReposResponse(w http.ResponseWriter) error   { return m.write(w) }
func (m movedResponse) VisitCreateOrgRepoResponse(w http.ResponseWriter) error  { return m.write(w) }
func (m movedResponse) VisitSetRepoCollaboratorResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitRemoveRepoCollaboratorResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitListRepoCollaboratorsResponse(w http.ResponseWriter) error {
	return m.write(w)
}
