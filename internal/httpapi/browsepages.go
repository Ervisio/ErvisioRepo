package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
)

// Code reads in pages (flat file lists, parts of many files, patches) and
// the creation and deletion of branches and tags. The first ones are made
// for programs that read a lot, such as the MCP connector.

var errPushRequired = problemResponse{status: http.StatusForbidden, detail: "push permission is required"}

// errDestructive refuses an AI connection without the destructive switch.
// The wording matters: internal/mcp recognizes "connection".
var errDestructive = problemResponse{status: http.StatusForbidden,
	detail: "the connection does not allow destructive actions"}

// destructiveAllowed reports whether the caller may delete things, rewrite
// history or weaken a protection rule.
func destructiveAllowed(ctx context.Context) bool {
	p, _ := auth.PrincipalFrom(ctx)
	return p.AllowsDestructive()
}

func (s *v1Server) ListTreeFiles(ctx context.Context, req v1gen.ListTreeFilesRequestObject) (v1gen.ListTreeFilesResponseObject, error) {
	p := req.Params
	suffix := withQuery("/tree/files", refQuery(p.Ref, url.Values{"path": {deref(p.Path)}, "glob": {deref(p.Glob)},
		"depth": {intParam(p.Depth)}, "offset": {intParam(p.Offset)}, "limit": {intParam(p.Limit)}}))
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodGet, suffix)
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	limit := 1000
	if p.Limit != nil {
		limit = *p.Limit
	}
	list, err := s.browse.TreeFiles(ctx, gitRepo(repo), gitbrowse.TreeFilesQuery{Ref: deref(p.Ref), Path: deref(p.Path),
		Glob: deref(p.Glob), Depth: deref(p.Depth), Offset: int(deref(p.Offset)), Limit: limit})
	if err != nil {
		return browsePageFail(err, http.MethodGet, suffix)
	}
	out := v1gen.TreeFileList{Ref: resolvedDTO(list.Ref), Path: list.Path, Total: list.Total, HasMore: list.HasMore,
		Items: make([]v1gen.TreeFileEntry, 0, len(list.Items))}
	for _, e := range list.Items {
		item := v1gen.TreeFileEntry{Path: e.Path, Type: v1gen.TreeFileEntryType(e.Type), Size: e.Size}
		if e.Type == gitbrowse.TypeTree {
			item.Files = &e.Files
		}
		out.Items = append(out.Items, item)
	}
	return v1gen.ListTreeFiles200JSONResponse(out), nil
}

func (s *v1Server) GetBlobs(ctx context.Context, req v1gen.GetBlobsRequestObject) (v1gen.GetBlobsResponseObject, error) {
	p := req.Params
	lines := deref(p.Lines)
	if len(lines) > len(p.Path) {
		return badRequest("lines has more entries than path"), nil
	}
	reqs := make([]gitbrowse.PartRequest, len(p.Path))
	for i, path := range p.Path {
		reqs[i].Path = path
		if i < len(lines) {
			var err error
			if reqs[i].From, reqs[i].To, err = lineRange(lines[i]); err != nil {
				return badRequest(err.Error()), nil
			}
		}
	}
	extra := url.Values{"maxBytes": {intParam(p.MaxBytes)}, "path": p.Path}
	q := refQuery(p.Ref, extra)
	if len(lines) > 0 {
		q["lines"] = lines // positional: the empty ones count
	}
	suffix := withQuery("/blobs", q)
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodGet, suffix)
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	limit := 256 << 10
	if p.MaxBytes != nil {
		limit = min(max(*p.MaxBytes, 1<<10), 4<<20)
	}
	ref, parts, err := s.browse.BlobParts(ctx, gitRepo(repo), deref(p.Ref), reqs, limit)
	if err != nil {
		return browsePageFail(err, http.MethodGet, suffix)
	}
	out := v1gen.BlobParts{Ref: resolvedDTO(ref), Files: make([]v1gen.BlobPart, 0, len(parts))}
	for _, b := range parts {
		dto, err := s.blobPartDTO(ctx, b)
		if err != nil {
			return nil, err
		}
		out.Files = append(out.Files, dto)
	}
	return v1gen.GetBlobs200JSONResponse(out), nil
}

// blobPartDTO converts a part. A failure that is not about the path (git
// did not run) fails the whole request.
func (s *v1Server) blobPartDTO(ctx context.Context, b gitbrowse.BlobPart) (v1gen.BlobPart, error) {
	out := v1gen.BlobPart{Path: b.Path, Oid: b.OID, Size: b.Size, Binary: b.Binary, ContentType: b.ContentType,
		StartLine: b.StartLine, EndLine: b.EndLine, TotalLines: b.TotalLines}
	if b.Err != nil {
		resp, err := browseFail(b.Err, http.MethodGet, "")
		if err != nil {
			return out, err
		}
		msg := b.Err.Error()
		if p, ok := resp.(problemResponse); ok {
			msg = p.detail
		}
		out.Error = &msg
		return out, nil
	}
	if b.LFS != nil {
		out.Lfs = &v1gen.LfsPointer{Oid: b.LFS.OID, Size: b.LFS.Size}
	}
	if !b.Binary {
		text := string(b.Content)
		out.Content = &text
	}
	if b.NextLine > 0 {
		out.NextLine = &b.NextLine
	}
	if b.LineCut {
		out.LineCut = &b.LineCut
	}
	return out, nil
}

// lineRange parses "from-to", "from-", "-to", "line" or "".
func lineRange(s string) (from, to int, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, nil
	}
	a, b, ranged := strings.Cut(s, "-")
	parse := func(v string) int {
		if v == "" {
			return 0
		}
		n, perr := strconv.Atoi(v)
		if perr != nil || n < 1 {
			err = fmt.Errorf("invalid line range %q", s)
		}
		return n
	}
	from = parse(a)
	if !ranged {
		return from, from, err
	}
	return from, parse(b), err
}

func (s *v1Server) GetPatch(ctx context.Context, req v1gen.GetPatchRequestObject) (v1gen.GetPatchResponseObject, error) {
	p := req.Params
	q := gitbrowse.PatchQuery{Base: deref(p.Base), Head: p.Head, Paths: deref(p.Path), StatOnly: deref(p.StatOnly),
		Cursor: deref(p.Cursor), Limit: deref(p.Limit)}
	values := patchQuery(q)
	values.Set("head", q.Head)
	if q.Base != "" {
		values.Set("base", q.Base)
	}
	suffix := withQuery("/patch", values)
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodGet, suffix)
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	page, err := s.browse.Patch(ctx, gitRepo(repo), q)
	if err != nil {
		return browsePageFail(err, http.MethodGet, suffix)
	}
	return v1gen.GetPatch200JSONResponse(patchDTO(page, q)), nil
}

func (s *v1Server) GetPullPatch(ctx context.Context, req v1gen.GetPullPatchRequestObject) (v1gen.GetPullPatchResponseObject, error) {
	if s.pulls == nil {
		return errPullsUnavailable, nil
	}
	p := req.Params
	q := gitbrowse.PatchQuery{Paths: deref(p.Path), StatOnly: deref(p.StatOnly), Cursor: deref(p.Cursor), Limit: deref(p.Limit)}
	page, err := s.pulls.Patch(ctx, principal(ctx), req.Owner, req.Name, req.Number, q)
	if err != nil {
		resp, err := pullsFail(err, http.MethodGet, withQuery(pullSuffix(req.Number, "/patch"), patchQuery(q)))
		if err != nil {
			return nil, err
		}
		return resp.(v1gen.GetPullPatchResponseObject), nil
	}
	return v1gen.GetPullPatch200JSONResponse(patchDTO(page, q)), nil
}

// patchQuery is the query of a patch request, kept in redirects.
func patchQuery(q gitbrowse.PatchQuery) url.Values {
	v := url.Values{}
	if len(q.Paths) > 0 {
		v["path"] = q.Paths
	}
	if q.StatOnly {
		v.Set("statOnly", "true")
	}
	if q.Cursor > 0 {
		v.Set("cursor", strconv.FormatInt(q.Cursor, 10))
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	return v
}

func patchDTO(p gitbrowse.PatchPage, q gitbrowse.PatchQuery) v1gen.PatchPage {
	out := v1gen.PatchPage{Base: p.Base, Head: p.Head}
	if q.StatOnly || q.Cursor == 0 {
		out.Files, out.Additions, out.Deletions = &p.Files, &p.Additions, &p.Deletions
	}
	if p.Next > 0 {
		out.Next = &p.Next
	}
	if !q.StatOnly {
		text := string(p.Patch)
		out.Patch = &text
		return out
	}
	items := make([]v1gen.PatchFile, 0, len(p.Items))
	for _, f := range p.Items {
		item := v1gen.PatchFile{Status: v1gen.PatchFileStatus(f.Status), Path: f.NewPath, Additions: f.Additions,
			Deletions: f.Deletions, Binary: f.Binary}
		if f.OldPath != f.NewPath {
			item.OldPath = &f.OldPath
		}
		items = append(items, item)
	}
	out.Items = &items
	return out
}

// intParam is an optional integer as a query value.
func intParam[T ~int](p *T) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(int(*p))
}

// ---- branches and tags ----

func (s *v1Server) CreateBranch(ctx context.Context, req v1gen.CreateBranchRequestObject) (v1gen.CreateBranchResponseObject, error) {
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodPost, "/branches")
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	if !authz.Allowed(repo.Permission, authz.ActPush) {
		return errPushRequired, nil
	}
	b, err := s.browse.CreateBranch(ctx, gitRepo(repo), req.Body.Name, deref(req.Body.From), principal(ctx).UserID)
	if err != nil {
		return browsePageFail(err, http.MethodPost, "/branches")
	}
	return v1gen.CreateBranch201JSONResponse(v1gen.Branch{Name: b.Name, Commit: summaryDTO(b.Commit)}), nil
}

func (s *v1Server) DeleteBranch(ctx context.Context, req v1gen.DeleteBranchRequestObject) (v1gen.DeleteBranchResponseObject, error) {
	suffix := "/branches/" + url.PathEscape(req.Branch)
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodDelete, suffix)
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	if !authz.Allowed(repo.Permission, authz.ActPush) {
		return errPushRequired, nil
	}
	if err := s.browse.DeleteBranch(ctx, gitRepo(repo), req.Branch, principal(ctx).UserID); err != nil {
		return browsePageFail(err, http.MethodDelete, suffix)
	}
	return v1gen.DeleteBranch204Response{}, nil
}

func (s *v1Server) CreateTag(ctx context.Context, req v1gen.CreateTagRequestObject) (v1gen.CreateTagResponseObject, error) {
	if req.Body == nil {
		return badRequest("missing body"), nil
	}
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodPost, "/tags")
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	if !authz.Allowed(repo.Permission, authz.ActPush) {
		return errPushRequired, nil
	}
	t, err := s.browse.CreateTag(ctx, gitRepo(repo), gitbrowse.TagInput{Name: req.Body.Name, Target: deref(req.Body.Target),
		Message: deref(req.Body.Message), ActorID: principal(ctx).UserID})
	if err != nil {
		return browsePageFail(err, http.MethodPost, "/tags")
	}
	return v1gen.CreateTag201JSONResponse(v1gen.GitTag{Name: t.Name, Commit: summaryDTO(t.Commit), Annotated: t.Annotated,
		Message: t.Message}), nil
}

func (s *v1Server) DeleteTag(ctx context.Context, req v1gen.DeleteTagRequestObject) (v1gen.DeleteTagResponseObject, error) {
	suffix := "/tags/" + url.PathEscape(req.Tag)
	repo, fail, err := s.browseRepo(ctx, req.Owner, req.Name, http.MethodDelete, suffix)
	if fail != nil || err != nil {
		return pageResponse(fail), err
	}
	if !authz.Allowed(repo.Permission, authz.ActPush) {
		return errPushRequired, nil
	}
	if err := s.browse.DeleteTag(ctx, gitRepo(repo), req.Tag, principal(ctx).UserID); err != nil {
		return browsePageFail(err, http.MethodDelete, suffix)
	}
	return v1gen.DeleteTag204Response{}, nil
}

// ---- responses ----

// browsePageResponse is answered by problemResponse and movedResponse.
type browsePageResponse interface {
	v1gen.ListTreeFilesResponseObject
	v1gen.GetBlobsResponseObject
	v1gen.GetPatchResponseObject
	v1gen.GetPullPatchResponseObject
	v1gen.CreateBranchResponseObject
	v1gen.DeleteBranchResponseObject
	v1gen.CreateTagResponseObject
	v1gen.DeleteTagResponseObject
}

// pageResponse converts the answer of browseRepo, nil included.
func pageResponse(r browseResponse) browsePageResponse {
	out, _ := r.(browsePageResponse)
	return out
}

func browsePageFail(err error, method, suffix string) (browsePageResponse, error) {
	r, err := browseFail(err, method, suffix)
	if err != nil {
		return nil, err
	}
	return pageResponse(r), nil
}

func (p problemResponse) VisitListTreeFilesResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitGetBlobsResponse(w http.ResponseWriter) error      { return p.write(w) }
func (p problemResponse) VisitGetPatchResponse(w http.ResponseWriter) error      { return p.write(w) }
func (p problemResponse) VisitGetPullPatchResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p problemResponse) VisitCreateBranchResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p problemResponse) VisitDeleteBranchResponse(w http.ResponseWriter) error  { return p.write(w) }
func (p problemResponse) VisitCreateTagResponse(w http.ResponseWriter) error     { return p.write(w) }
func (p problemResponse) VisitDeleteTagResponse(w http.ResponseWriter) error     { return p.write(w) }

func (m movedResponse) VisitListTreeFilesResponse(w http.ResponseWriter) error { return m.write(w) }
func (m movedResponse) VisitGetBlobsResponse(w http.ResponseWriter) error      { return m.write(w) }
func (m movedResponse) VisitGetPatchResponse(w http.ResponseWriter) error      { return m.write(w) }
func (m movedResponse) VisitGetPullPatchResponse(w http.ResponseWriter) error  { return m.write(w) }
func (m movedResponse) VisitCreateBranchResponse(w http.ResponseWriter) error  { return m.write(w) }
func (m movedResponse) VisitDeleteBranchResponse(w http.ResponseWriter) error  { return m.write(w) }
func (m movedResponse) VisitCreateTagResponse(w http.ResponseWriter) error     { return m.write(w) }
func (m movedResponse) VisitDeleteTagResponse(w http.ResponseWriter) error     { return m.write(w) }
