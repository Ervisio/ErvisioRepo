package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/importprogress"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

var errImportsUnavailable = problemResponse{status: http.StatusServiceUnavailable,
	detail: "imports are not available"}

// importsFail maps an error of the imports, the remotes or the remote
// links to a problem response.
func importsFail(err error, method, suffix string) (importsResponse, error) {
	var (
		ive *imports.ValidationError
		rve *remotes.ValidationError
		ae  *remotes.APIError
	)
	switch {
	case errors.As(err, &ive), errors.As(err, &rve), errors.Is(err, remotes.ErrBlocked),
		errors.Is(err, remotes.ErrNoSSH), errors.Is(err, remotes.ErrAuth):
		return badRequest(err.Error()), nil
	case errors.Is(err, imports.ErrNotFound), errors.Is(err, imports.ErrNotUpstream), errors.Is(err, remotes.ErrNotFound):
		return problemResponse{status: http.StatusNotFound, detail: err.Error()}, nil
	case errors.Is(err, imports.ErrForbidden), errors.Is(err, remotes.ErrForbidden):
		return problemResponse{status: http.StatusForbidden, detail: err.Error()}, nil
	case errors.Is(err, imports.ErrNotEmpty), errors.Is(err, imports.ErrInProgress), errors.Is(err, imports.ErrFinished),
		errors.Is(err, remotes.ErrInUse), errors.Is(err, remotes.ErrNameTaken), errors.Is(err, ghsync.ErrLinked):
		return problemResponse{status: http.StatusConflict, detail: err.Error()}, nil
	case errors.Is(err, remotes.ErrNoMasterKey), errors.Is(err, remotes.ErrSealed):
		return problemResponse{status: http.StatusServiceUnavailable, detail: err.Error()}, nil
	case errors.As(err, &ae):
		// The status and message of the provider, never a credential.
		return problemResponse{status: http.StatusBadGateway, detail: ae.Error()}, nil
	}
	r, err := ghsyncFail(err, method, suffix)
	if err != nil {
		return nil, err
	}
	return r.(importsResponse), nil
}

// importsResponse is answered by problemResponse and movedResponse.
type importsResponse interface {
	v1gen.ListRemoteCredentialsResponseObject
	v1gen.CreateRemoteCredentialResponseObject
	v1gen.GetRemoteCredentialResponseObject
	v1gen.UpdateRemoteCredentialResponseObject
	v1gen.DeleteRemoteCredentialResponseObject
	v1gen.CheckRemoteCredentialResponseObject
	v1gen.PreviewImportResponseObject
	v1gen.ListImportsResponseObject
	v1gen.CreateImportResponseObject
	v1gen.GetImportResponseObject
	v1gen.CancelImportResponseObject
	v1gen.MigrateRepoResponseObject
	v1gen.GetRepoImportResponseObject
	v1gen.GetRepoUpstreamResponseObject
	v1gen.PutRepoUpstreamResponseObject
	v1gen.DeleteRepoUpstreamResponseObject
	v1gen.SyncRepoUpstreamResponseObject
	v1gen.CompareRepoUpstreamResponseObject
	v1gen.ImportRepoUpstreamResponseObject
	v1gen.GetRemoteLinkResponseObject
	v1gen.PutRemoteLinkResponseObject
	v1gen.DeleteRemoteLinkResponseObject
	v1gen.ListRemoteLinkRefsResponseObject
	v1gen.RunRemoteLinkResponseObject
	v1gen.ResolveRemoteLinkConflictResponseObject
}

var (
	_ importsResponse = problemResponse{}
	_ importsResponse = movedResponse{}
)

func (p problemResponse) VisitListRemoteCredentialsResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitCreateRemoteCredentialResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitGetRemoteCredentialResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitUpdateRemoteCredentialResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitDeleteRemoteCredentialResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitCheckRemoteCredentialResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitPreviewImportResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p problemResponse) VisitListImportsResponse(w http.ResponseWriter) error     { return p.write(w) }
func (p problemResponse) VisitCreateImportResponse(w http.ResponseWriter) error    { return p.write(w) }
func (p problemResponse) VisitGetImportResponse(w http.ResponseWriter) error       { return p.write(w) }
func (p problemResponse) VisitCancelImportResponse(w http.ResponseWriter) error    { return p.write(w) }
func (p problemResponse) VisitMigrateRepoResponse(w http.ResponseWriter) error     { return p.write(w) }
func (p problemResponse) VisitGetRepoImportResponse(w http.ResponseWriter) error   { return p.write(w) }
func (p problemResponse) VisitGetRepoUpstreamResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitPutRepoUpstreamResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitDeleteRepoUpstreamResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitSyncRepoUpstreamResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitCompareRepoUpstreamResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitImportRepoUpstreamResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitGetRemoteLinkResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitPutRemoteLinkResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitDeleteRemoteLinkResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitListRemoteLinkRefsResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitRunRemoteLinkResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitResolveRemoteLinkConflictResponse(w http.ResponseWriter) error {
	return p.write(w)
}

func (m movedResponse) VisitListRemoteCredentialsResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitCreateRemoteCredentialResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitGetRemoteCredentialResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitUpdateRemoteCredentialResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitDeleteRemoteCredentialResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitCheckRemoteCredentialResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitPreviewImportResponse(w http.ResponseWriter) error   { return m.write(w) }
func (m movedResponse) VisitListImportsResponse(w http.ResponseWriter) error     { return m.write(w) }
func (m movedResponse) VisitCreateImportResponse(w http.ResponseWriter) error    { return m.write(w) }
func (m movedResponse) VisitGetImportResponse(w http.ResponseWriter) error       { return m.write(w) }
func (m movedResponse) VisitCancelImportResponse(w http.ResponseWriter) error    { return m.write(w) }
func (m movedResponse) VisitMigrateRepoResponse(w http.ResponseWriter) error     { return m.write(w) }
func (m movedResponse) VisitGetRepoImportResponse(w http.ResponseWriter) error   { return m.write(w) }
func (m movedResponse) VisitGetRepoUpstreamResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitPutRepoUpstreamResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitDeleteRepoUpstreamResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitSyncRepoUpstreamResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitCompareRepoUpstreamResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitImportRepoUpstreamResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitGetRemoteLinkResponse(w http.ResponseWriter) error    { return m.write(w) }
func (m movedResponse) VisitPutRemoteLinkResponse(w http.ResponseWriter) error    { return m.write(w) }
func (m movedResponse) VisitDeleteRemoteLinkResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitListRemoteLinkRefsResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitRunRemoteLinkResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitResolveRemoteLinkConflictResponse(w http.ResponseWriter) error {
	return m.write(w)
}

// ---- conversions ----

func optID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func idOf(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}

// kindsIn converts the kinds of a request: nil when absent (everything the
// provider supports), empty when given empty (none).
func kindsIn(in *[]v1gen.ImportKind) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(*in))
	for n, k := range *in {
		out[n] = string(k)
	}
	return out
}

func kindsOut(in []string) []v1gen.ImportKind {
	out := make([]v1gen.ImportKind, len(in))
	for n, k := range in {
		out[n] = v1gen.ImportKind(k)
	}
	return out
}

func remoteCredentialDTO(c remotes.Credential) v1gen.RemoteCredential {
	return v1gen.RemoteCredential{Id: c.ID, Owner: c.Owner, OwnerKind: v1gen.RemoteCredentialOwnerKind(c.OwnerKind),
		Name: c.Name, Provider: v1gen.RemoteProvider(c.Provider), Host: c.Host, Kind: v1gen.RemoteCredentialKind(c.Kind),
		Username: c.Username, PublicKey: c.PublicKey, HostKey: c.HostKey, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		LastUsedAt: c.LastUsedAt, LastCheckedAt: c.LastCheckedAt, LastCheckOk: c.LastCheckOK,
		LastCheckError: optString(c.LastCheckError)}
}

func genericImportDTO(i imports.Import) v1gen.Import {
	notes := i.Notes
	if notes == nil {
		notes = []string{}
	}
	return v1gen.Import{Id: i.ID, RepoId: optID(i.RepoID), RepoFullName: i.RepoFull, Url: i.URL,
		Provider: v1gen.RemoteProvider(i.Provider), CredentialId: optID(i.CredentialID),
		GithubConnectionId: optID(i.GitHubConnectionID), Mode: v1gen.ImportMode(i.Mode),
		ParentRepoId: optID(i.ParentRepoID), Link: v1gen.ImportLink(i.Link), Include: kindsOut(i.Include), Lfs: i.LFS,
		Source: v1gen.ImportSource(i.Source), Status: v1gen.ImportStatus(i.Status), Step: i.Step,
		LastError: i.LastError, Notes: notes, Progress: importProgressDTO(i.Progress), CreatedAt: i.CreatedAt,
		StartedAt: i.StartedAt, FinishedAt: i.FinishedAt}
}

// importProgressDTO is the progress of an import; nil when none was
// recorded.
func importProgressDTO(p importprogress.State) *v1gen.ImportProgress {
	if p.Empty() {
		return nil
	}
	now := time.Now()
	out := &v1gen.ImportProgress{Step: p.Step, Done: p.Done, Total: optCount(p.Total), BytesDone: optCount(p.Bytes),
		BytesTotal: optCount(p.BytesTotal), Phases: make([]v1gen.ImportPhaseCount, 0, len(p.Phases)),
		UpdatedAt: p.UpdatedAt}
	if p.Phase != "" {
		ph := v1gen.ImportPhase(p.Phase)
		out.Phase = &ph
	}
	if provider, until, ok := p.Waiting(now); ok {
		rp := v1gen.RemoteProvider(provider)
		out.WaitingFor, out.WaitUntil = &rp, &until
	}
	if left, ok := p.Left(now); ok {
		secs := int64(left.Round(time.Second) / time.Second)
		out.EtaSeconds = &secs
	}
	for _, c := range p.Phases {
		out.Phases = append(out.Phases, v1gen.ImportPhaseCount{Phase: v1gen.ImportPhase(c.Phase), Done: c.Done,
			Total: optCount(c.Total), BytesDone: optCount(c.Bytes), BytesTotal: optCount(c.BytesTotal)})
	}
	return out
}

// optCount is a count that is absent when zero (unknown).
func optCount(n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return &n
}

func importPreviewDTO(p imports.Preview) v1gen.ImportPreview {
	out := v1gen.ImportPreview{Url: p.URL, Provider: v1gen.RemoteProvider(p.Provider), RepoPath: p.RepoPath,
		SuggestedName: p.SuggestedName, Description: p.Description, DefaultBranch: p.DefaultBranch,
		Private: p.Private, Archived: p.Archived, Branches: p.Branches, Tags: p.Tags,
		NeedsCredential: p.NeedsCredential, Fork: p.Fork, ParentUrl: optString(p.ParentURL),
		ForkOf: make([]v1gen.ImportLocalRepo, 0, len(p.ForkOf)), Kinds: kindsOut(p.Kinds), Supported: p.Supported}
	for _, r := range p.ForkOf {
		out.ForkOf = append(out.ForkOf, v1gen.ImportLocalRepo{Id: r.ID, FullName: r.FullName,
			Via: v1gen.ImportLocalRepoVia(r.Via)})
	}
	return out
}

func branchResultsDTO(in []imports.BranchResult) []v1gen.UpstreamBranchResult {
	out := make([]v1gen.UpstreamBranchResult, 0, len(in))
	for _, b := range in {
		out = append(out, v1gen.UpstreamBranchResult{Branch: b.Branch,
			Result: v1gen.UpstreamBranchResultResult(b.Result), Sha: optString(b.SHA), Message: optString(b.Message)})
	}
	return out
}

func upstreamDTO(u imports.Upstream) v1gen.RepoUpstream {
	return v1gen.RepoUpstream{Url: u.URL, Provider: v1gen.RemoteProvider(u.Provider),
		CredentialId: optID(u.CredentialID), GithubConnectionId: optID(u.GitHubConnectionID), AutoSync: u.AutoSync,
		IntervalMinutes: u.IntervalMinutes, Status: v1gen.RepoUpstreamStatus(u.Status), LastError: u.LastError,
		Failures: u.Failures, LastResult: branchResultsDTO(u.LastResult), NextAttemptAt: u.NextAttemptAt,
		LastSyncAt: u.LastSyncAt, LastSuccessAt: u.LastSuccessAt, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
}

func remoteLinkDTO(l ghsync.RemoteLink) v1gen.RemoteLink {
	return v1gen.RemoteLink{Url: l.URL, Provider: v1gen.RemoteProvider(l.Provider), CredentialId: optID(l.CredentialID),
		Mode: v1gen.RemoteLinkMode(l.Mode), Prune: l.Prune, TrustRemote: l.TrustRemote,
		IntervalMinutes: l.IntervalMinutes, Enabled: l.Enabled, RunActions: l.RunActions,
		ReadOnly: l.Mode == ghsync.ModeMirror, Status: v1gen.RemoteLinkStatus(l.Status), LastError: l.LastError,
		Failures: l.Failures, NextAttemptAt: l.NextAttemptAt, LastRunAt: l.LastRunAt, LastSuccessAt: l.LastSuccessAt,
		LfsSkipped: l.LFSSkipped, CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt}
}

func remoteLinkRefDTO(r ghsync.Ref) v1gen.RemoteLinkRef {
	out := v1gen.RemoteLinkRef{Ref: r.Ref, LocalSha: r.LocalSHA, RemoteSha: r.RemoteSHA,
		Status: v1gen.RemoteLinkRefStatus(r.Status), LastError: r.LastError, Retries: r.Retries,
		Resolution: v1gen.RemoteLinkRefResolution(r.Resolution), UpdatedAt: r.UpdatedAt}
	if r.ConflictRef != "" {
		out.ConflictRef, out.ConflictSha = &r.ConflictRef, &r.ConflictSHA
	}
	return out
}

// ---- saved credentials ----

func (s *v1Server) ListRemoteCredentials(ctx context.Context, req v1gen.ListRemoteCredentialsRequestObject) (v1gen.ListRemoteCredentialsResponseObject, error) {
	if s.remotes == nil {
		return errImportsUnavailable, nil
	}
	cs, err := s.remotes.ListCredentials(ctx, principal(ctx), deref(req.Params.Owner))
	if err != nil {
		return importsFail(err, http.MethodGet, "")
	}
	out := make(v1gen.ListRemoteCredentials200JSONResponse, 0, len(cs))
	for _, c := range cs {
		out = append(out, remoteCredentialDTO(c))
	}
	return out, nil
}

func (s *v1Server) CreateRemoteCredential(ctx context.Context, req v1gen.CreateRemoteCredentialRequestObject) (v1gen.CreateRemoteCredentialResponseObject, error) {
	if s.remotes == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	c, err := s.remotes.CreateCredential(ctx, principal(ctx), remotes.CredentialInput{Owner: deref(b.Owner),
		Name: b.Name, Host: deref(b.Host), URL: deref(b.Url), Provider: string(deref(b.Provider)), Kind: string(b.Kind),
		Username: deref(b.Username), Secret: deref(b.Secret)})
	if err != nil {
		return importsFail(err, http.MethodPost, "")
	}
	return v1gen.CreateRemoteCredential201JSONResponse(remoteCredentialDTO(c)), nil
}

func (s *v1Server) GetRemoteCredential(ctx context.Context, req v1gen.GetRemoteCredentialRequestObject) (v1gen.GetRemoteCredentialResponseObject, error) {
	if s.remotes == nil {
		return errImportsUnavailable, nil
	}
	c, err := s.remotes.GetCredential(ctx, principal(ctx), req.CredentialId)
	if err != nil {
		return importsFail(err, http.MethodGet, "")
	}
	return v1gen.GetRemoteCredential200JSONResponse(remoteCredentialDTO(c)), nil
}

func (s *v1Server) UpdateRemoteCredential(ctx context.Context, req v1gen.UpdateRemoteCredentialRequestObject) (v1gen.UpdateRemoteCredentialResponseObject, error) {
	if s.remotes == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	c, err := s.remotes.UpdateCredential(ctx, principal(ctx), req.CredentialId, remotes.CredentialUpdate{
		Name: b.Name, Username: b.Username, Secret: b.Secret, RegenerateKey: deref(b.RegenerateKey),
		ResetHostKey: deref(b.ResetHostKey)})
	if err != nil {
		return importsFail(err, http.MethodPatch, "")
	}
	return v1gen.UpdateRemoteCredential200JSONResponse(remoteCredentialDTO(c)), nil
}

func (s *v1Server) DeleteRemoteCredential(ctx context.Context, req v1gen.DeleteRemoteCredentialRequestObject) (v1gen.DeleteRemoteCredentialResponseObject, error) {
	if s.remotes == nil {
		return errImportsUnavailable, nil
	}
	if err := s.remotes.DeleteCredential(ctx, principal(ctx), req.CredentialId); err != nil {
		return importsFail(err, http.MethodDelete, "")
	}
	return v1gen.DeleteRemoteCredential204Response{}, nil
}

func (s *v1Server) CheckRemoteCredential(ctx context.Context, req v1gen.CheckRemoteCredentialRequestObject) (v1gen.CheckRemoteCredentialResponseObject, error) {
	if s.remotes == nil {
		return errImportsUnavailable, nil
	}
	raw := ""
	if req.Body != nil {
		raw = deref(req.Body.Url)
	}
	ok, detail, err := s.remotes.CheckCredential(ctx, principal(ctx), req.CredentialId, raw)
	if err != nil {
		return importsFail(err, http.MethodPost, "")
	}
	return v1gen.CheckRemoteCredential200JSONResponse{Ok: ok, Detail: optString(detail)}, nil
}

// ---- imports ----

func (s *v1Server) PreviewImport(ctx context.Context, req v1gen.PreviewImportRequestObject) (v1gen.PreviewImportResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	p, err := s.imports.Preview(ctx, principal(ctx), imports.PreviewInput{URL: b.Url, Provider: string(deref(b.Provider)),
		CredentialID: idOf(b.CredentialId), GitHubConnectionID: idOf(b.GithubConnectionId), Owner: deref(b.Owner)})
	if err != nil {
		return importsFail(err, http.MethodPost, "")
	}
	return v1gen.PreviewImport200JSONResponse(importPreviewDTO(p)), nil
}

func (s *v1Server) ListImports(ctx context.Context, req v1gen.ListImportsRequestObject) (v1gen.ListImportsResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	offset, limit := page(req.Params.Offset, req.Params.Limit)
	is, more, err := s.imports.ListImports(ctx, principal(ctx), offset, limit)
	if err != nil {
		return importsFail(err, http.MethodGet, "")
	}
	out := v1gen.ListImports200JSONResponse{Body: make([]v1gen.Import, 0, len(is)),
		Headers: v1gen.ListImports200ResponseHeaders{XHasMore: hasMoreHeader(more)}}
	for _, i := range is {
		out.Body = append(out.Body, genericImportDTO(i))
	}
	return out, nil
}

func (s *v1Server) CreateImport(ctx context.Context, req v1gen.CreateImportRequestObject) (v1gen.CreateImportResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	i, err := s.imports.Start(ctx, principal(ctx), imports.StartInput{URL: b.Url, Provider: string(deref(b.Provider)),
		CredentialID: idOf(b.CredentialId), GitHubConnectionID: idOf(b.GithubConnectionId), Owner: deref(b.Owner),
		Name: deref(b.Name), Description: deref(b.Description), Visibility: string(deref(b.Visibility)),
		Mode: string(deref(b.Mode)), Parent: deref(b.Parent), Link: string(deref(b.Link)), Include: kindsIn(b.Include),
		LFS: deref(b.Lfs), AutoSync: deref(b.AutoSync), IntervalMinutes: deref(b.IntervalMinutes)}, clientOf(ctx))
	if err != nil {
		return importsFail(err, http.MethodPost, "")
	}
	return v1gen.CreateImport202JSONResponse(genericImportDTO(i)), nil
}

func (s *v1Server) GetImport(ctx context.Context, req v1gen.GetImportRequestObject) (v1gen.GetImportResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	i, err := s.imports.GetImport(ctx, principal(ctx), req.ImportId)
	if err != nil {
		return importsFail(err, http.MethodGet, "")
	}
	return v1gen.GetImport200JSONResponse(genericImportDTO(i)), nil
}

func (s *v1Server) CancelImport(ctx context.Context, req v1gen.CancelImportRequestObject) (v1gen.CancelImportResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	if err := s.imports.CancelImport(ctx, principal(ctx), req.ImportId); err != nil {
		return importsFail(err, http.MethodDelete, "")
	}
	return v1gen.CancelImport204Response{}, nil
}

func (s *v1Server) GetRepoImport(ctx context.Context, req v1gen.GetRepoImportRequestObject) (v1gen.GetRepoImportResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	i, err := s.imports.GetRepoImport(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return importsFail(err, http.MethodGet, "/import")
	}
	return v1gen.GetRepoImport200JSONResponse(genericImportDTO(i)), nil
}

// ---- Gitea-compatible migration ----

// giteaProviders maps the service of a Gitea migration to a provider; the
// services without an importer here bring their git data only.
var giteaProviders = map[v1gen.GiteaMigrateRepoOptionsService]string{
	"github": remotes.ProviderGitHub, "gitlab": remotes.ProviderGitLab, "gitea": remotes.ProviderGitea,
	"gogs": remotes.ProviderGitea, "git": remotes.ProviderGit, "onedev": remotes.ProviderGit,
	"gitbucket": remotes.ProviderGit, "codebase": remotes.ProviderGit, "codecommit": remotes.ProviderGit,
}

func (s *v1Server) MigrateRepo(ctx context.Context, req v1gen.MigrateRepoRequestObject) (v1gen.MigrateRepoResponseObject, error) {
	if s.imports == nil || s.repos == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	who := principal(ctx)
	provider := ""
	if b.Service != nil {
		provider = giteaProviders[*b.Service]
	}
	// Gitea imports the data it is asked for, nothing by default.
	include := []string{}
	if provider != remotes.ProviderGit {
		for kind, on := range map[string]*bool{ghsync.ImportLabels: b.Labels, ghsync.ImportMilestones: b.Milestones,
			ghsync.ImportIssues: b.Issues, ghsync.ImportPulls: b.PullRequests, ghsync.ImportReleases: b.Releases} {
			if deref(on) {
				include = append(include, kind)
			}
		}
	}
	visibility, link := "public", imports.LinkNone
	if deref(b.Private) {
		visibility = "private"
	}
	if deref(b.Mirror) {
		link = imports.LinkMirror
	}
	in := imports.StartInput{URL: b.CloneAddr, Provider: provider, Owner: deref(b.RepoOwner), Name: b.RepoName,
		Description: deref(b.Description), Visibility: visibility, Link: link, Include: include, LFS: deref(b.Lfs),
		Source: imports.SourceGitea, Secret: &imports.Secret{Username: deref(b.AuthUsername),
			Password: deref(b.AuthPassword), Token: deref(b.AuthToken)}}
	imp, err := s.imports.Start(ctx, who, in, clientOf(ctx))
	if err != nil {
		r, err := importsFail(err, http.MethodPost, "")
		// Gitea answers 422 to a request it cannot accept.
		if p, ok := r.(problemResponse); ok && p.status == http.StatusBadRequest {
			p.status = http.StatusUnprocessableEntity
			return p, nil
		}
		return r, err
	}
	owner, name, _ := strings.Cut(imp.RepoFull, "/")
	repo, err := s.repos.Get(ctx, who, owner, name)
	if err != nil {
		return importsFail(err, http.MethodPost, "")
	}
	out, err := s.giteaRepo(ctx, repo, imp)
	if err != nil {
		return nil, err
	}
	return v1gen.MigrateRepo201JSONResponse(out), nil
}

// giteaRepo is a repository as Gitea answers it, with the numeric ids of
// the GitHub-compatible API.
func (s *v1Server) giteaRepo(ctx context.Context, r repos.Repo, imp imports.Import) (v1gen.GiteaRepository, error) {
	ids := map[uuid.UUID]int64{}
	if s.db != nil {
		q := dbgen.New(s.db)
		keys := []uuid.UUID{r.ID, r.OwnerID}
		if err := q.AssignGitHubAPIIDs(ctx, keys); err != nil {
			return v1gen.GiteaRepository{}, err
		}
		rows, err := q.ListGitHubAPIIDs(ctx, keys)
		if err != nil {
			return v1gen.GiteaRepository{}, err
		}
		for _, row := range rows {
			ids[row.Uuid] = row.ID
		}
	}
	base := strings.TrimRight(s.meta.PublicURL, "/")
	host := base
	if _, rest, ok := strings.Cut(base, "://"); ok {
		host, _, _ = strings.Cut(rest, "/")
		if h, _, ok := strings.Cut(host, ":"); ok && !strings.HasPrefix(host, "[") {
			host = h
		}
	}
	html := base + "/" + r.Owner + "/" + r.Name
	return v1gen.GiteaRepository{Id: ids[r.ID], Owner: v1gen.GiteaUser{Id: ids[r.OwnerID], Login: r.Owner,
		FullName: "", AvatarUrl: r.OwnerAvatarURL}, Name: r.Name, FullName: r.FullName(), Description: r.Description,
		Empty: true, Private: r.Visibility != authz.Public, Fork: imp.Mode == imports.ModeFork,
		Mirror: imp.Link == imports.LinkMirror, HtmlUrl: html, SshUrl: "git@" + host + ":" + r.FullName() + ".git",
		CloneUrl: html + ".git", OriginalUrl: imp.URL, DefaultBranch: r.DefaultBranch, CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt}, nil
}

// ---- upstreams ----

func (s *v1Server) GetRepoUpstream(ctx context.Context, req v1gen.GetRepoUpstreamRequestObject) (v1gen.GetRepoUpstreamResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	u, err := s.imports.GetUpstream(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return importsFail(err, http.MethodGet, "/upstream")
	}
	return v1gen.GetRepoUpstream200JSONResponse(upstreamDTO(u)), nil
}

func (s *v1Server) PutRepoUpstream(ctx context.Context, req v1gen.PutRepoUpstreamRequestObject) (v1gen.PutRepoUpstreamResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	if !principal(ctx).ConnectorAllows(authz.AppWorkflows, authz.AppWrite) {
		// The sync brings in what the upstream has later on, when no
		// connection is asking for it any more.
		return importsFail(auth.DeniedPermission(authz.AppWorkflows, authz.AppWrite, "an upstream can change the workflow files"),
			http.MethodPut, "/upstream")
	}
	b := req.Body
	u, err := s.imports.PutUpstream(ctx, principal(ctx), req.Owner, req.Name, imports.UpstreamInput{URL: b.Url,
		Provider: string(deref(b.Provider)), CredentialID: idOf(b.CredentialId),
		GitHubConnectionID: idOf(b.GithubConnectionId), AutoSync: b.AutoSync, IntervalMinutes: b.IntervalMinutes})
	if err != nil {
		return importsFail(err, http.MethodPut, "/upstream")
	}
	return v1gen.PutRepoUpstream200JSONResponse(upstreamDTO(u)), nil
}

func (s *v1Server) DeleteRepoUpstream(ctx context.Context, req v1gen.DeleteRepoUpstreamRequestObject) (v1gen.DeleteRepoUpstreamResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	if err := s.imports.DeleteUpstream(ctx, principal(ctx), req.Owner, req.Name); err != nil {
		return importsFail(err, http.MethodDelete, "/upstream")
	}
	return v1gen.DeleteRepoUpstream204Response{}, nil
}

func (s *v1Server) SyncRepoUpstream(ctx context.Context, req v1gen.SyncRepoUpstreamRequestObject) (v1gen.SyncRepoUpstreamResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	res, err := s.imports.SyncUpstream(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return importsFail(err, http.MethodPost, "/upstream/sync")
	}
	return v1gen.SyncRepoUpstream200JSONResponse(branchResultsDTO(res)), nil
}

func (s *v1Server) CompareRepoUpstream(ctx context.Context, req v1gen.CompareRepoUpstreamRequestObject) (v1gen.CompareRepoUpstreamResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	cs, err := s.imports.CompareUpstream(ctx, principal(ctx), req.Owner, req.Name, deref(req.Params.Branch))
	if err != nil {
		return importsFail(err, http.MethodGet, "/upstream/compare")
	}
	out := make(v1gen.CompareRepoUpstream200JSONResponse, 0, len(cs))
	for _, c := range cs {
		out = append(out, v1gen.UpstreamComparison{Branch: c.Branch, LocalSha: optString(c.LocalSHA),
			UpstreamSha: optString(c.UpstreamSHA), Ahead: c.Ahead, Behind: c.Behind})
	}
	return out, nil
}

func (s *v1Server) ImportRepoUpstream(ctx context.Context, req v1gen.ImportRepoUpstreamRequestObject) (v1gen.ImportRepoUpstreamResponseObject, error) {
	if s.imports == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	i, err := s.imports.ImportUpstream(ctx, principal(ctx), req.Owner, req.Name, imports.ImportUpstreamInput{
		Owner: deref(b.Owner), Name: deref(b.Name), Description: deref(b.Description),
		Visibility: string(deref(b.Visibility)), Include: kindsIn(b.Include)}, clientOf(ctx))
	if err != nil {
		return importsFail(err, http.MethodPost, "/upstream/import")
	}
	return v1gen.ImportRepoUpstream202JSONResponse(genericImportDTO(i)), nil
}

// ---- remote links ----

func (s *v1Server) GetRemoteLink(ctx context.Context, req v1gen.GetRemoteLinkRequestObject) (v1gen.GetRemoteLinkResponseObject, error) {
	if s.github == nil {
		return errImportsUnavailable, nil
	}
	l, err := s.github.GetRemoteLink(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return importsFail(err, http.MethodGet, "/remote-link")
	}
	return v1gen.GetRemoteLink200JSONResponse(remoteLinkDTO(l)), nil
}

func (s *v1Server) PutRemoteLink(ctx context.Context, req v1gen.PutRemoteLinkRequestObject) (v1gen.PutRemoteLinkResponseObject, error) {
	if s.github == nil {
		return errImportsUnavailable, nil
	}
	b := req.Body
	l, err := s.github.PutRemoteLink(ctx, principal(ctx), req.Owner, req.Name, ghsync.RemoteLinkInput{URL: b.Url,
		Provider: string(deref(b.Provider)), CredentialID: idOf(b.CredentialId), Mode: string(b.Mode), Prune: b.Prune,
		TrustRemote: deref(b.TrustRemote), IntervalMinutes: b.IntervalMinutes, Enabled: b.Enabled,
		RunActions: b.RunActions})
	if err != nil {
		return importsFail(err, http.MethodPut, "/remote-link")
	}
	return v1gen.PutRemoteLink200JSONResponse(remoteLinkDTO(l)), nil
}

func (s *v1Server) DeleteRemoteLink(ctx context.Context, req v1gen.DeleteRemoteLinkRequestObject) (v1gen.DeleteRemoteLinkResponseObject, error) {
	if s.github == nil {
		return errImportsUnavailable, nil
	}
	if err := s.github.DeleteRemoteLink(ctx, principal(ctx), req.Owner, req.Name); err != nil {
		return importsFail(err, http.MethodDelete, "/remote-link")
	}
	return v1gen.DeleteRemoteLink204Response{}, nil
}

func (s *v1Server) ListRemoteLinkRefs(ctx context.Context, req v1gen.ListRemoteLinkRefsRequestObject) (v1gen.ListRemoteLinkRefsResponseObject, error) {
	if s.github == nil {
		return errImportsUnavailable, nil
	}
	rs, err := s.github.ListRemoteRefs(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return importsFail(err, http.MethodGet, "/remote-link/refs")
	}
	out := make(v1gen.ListRemoteLinkRefs200JSONResponse, 0, len(rs))
	for _, r := range rs {
		out = append(out, remoteLinkRefDTO(r))
	}
	return out, nil
}

func (s *v1Server) RunRemoteLink(ctx context.Context, req v1gen.RunRemoteLinkRequestObject) (v1gen.RunRemoteLinkResponseObject, error) {
	if s.github == nil {
		return errImportsUnavailable, nil
	}
	if err := s.github.RunRemote(ctx, principal(ctx), req.Owner, req.Name); err != nil {
		return importsFail(err, http.MethodPost, "/remote-link/run")
	}
	return v1gen.RunRemoteLink202Response{}, nil
}

func (s *v1Server) ResolveRemoteLinkConflict(ctx context.Context, req v1gen.ResolveRemoteLinkConflictRequestObject) (v1gen.ResolveRemoteLinkConflictResponseObject, error) {
	if s.github == nil {
		return errImportsUnavailable, nil
	}
	r, err := s.github.ResolveRemote(ctx, principal(ctx), req.Owner, req.Name, req.Body.Ref, string(req.Body.Resolution))
	if err != nil {
		return importsFail(err, http.MethodPost, "/remote-link/resolve")
	}
	return v1gen.ResolveRemoteLinkConflict200JSONResponse(remoteLinkRefDTO(r)), nil
}
