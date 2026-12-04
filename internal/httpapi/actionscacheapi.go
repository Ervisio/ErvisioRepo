package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Ervisio/ErvisioRepo/internal/actions/cache"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

var errCachesUnavailable = problemResponse{status: http.StatusServiceUnavailable, detail: "the actions cache is not available"}

// cachesRepo resolves a repository whose build caches the caller manages
// (maintainers, as for the Actions settings).
func (s *v1Server) cachesRepo(ctx context.Context, owner, name, method, suffix string) (repos.Repo, actionsResponse, error) {
	if s.actions == nil || s.caches == nil {
		return repos.Repo{}, errCachesUnavailable, nil
	}
	r, err := s.actions.ManagedRepo(ctx, principal(ctx), owner, name)
	if err != nil {
		fail, err := actionsFail(err, method, suffix)
		return repos.Repo{}, fail, err
	}
	return r, nil, nil
}

func cacheActor(ctx context.Context, r repos.Repo) cache.Actor {
	return cache.Actor{UserID: principal(ctx).UserID, IP: clientOf(ctx).IP, OrgID: r.OrgID(), Repo: r.FullName()}
}

func cacheDTO(e cache.Entry) v1gen.ActionsCache {
	return v1gen.ActionsCache{Id: e.ID, Key: e.Key, Version: e.Version, Ref: e.Ref, SizeBytes: e.Size,
		CreatedAt: e.CreatedAt, LastUsedAt: e.LastUsedAt}
}

func (s *v1Server) ListRepoActionsCaches(ctx context.Context, req v1gen.ListRepoActionsCachesRequestObject) (v1gen.ListRepoActionsCachesResponseObject, error) {
	r, fail, err := s.cachesRepo(ctx, req.Owner, req.Name, http.MethodGet, "/actions/caches")
	if fail != nil || err != nil {
		return fail, err
	}
	p := req.Params
	f := cache.ListFilter{Key: deref(p.Key), Ref: deref(p.Ref)}
	if p.Sort != nil {
		switch *p.Sort {
		case v1gen.CacheSortCreated:
			f.Sort = cache.SortCreated
		case v1gen.CacheSortSize:
			f.Sort = cache.SortSize
		}
	}
	f.Ascending = p.Direction != nil && *p.Direction == v1gen.CacheSortAsc
	f.Offset, f.Max = page(p.Offset, p.Limit)
	if f.Max == 0 {
		f.Max = 30
	}
	list, err := s.caches.List(ctx, r.ID, f)
	if err != nil {
		return nil, err
	}
	usage, err := s.caches.Usage(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	refs, err := s.caches.Refs(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	if refs == nil {
		refs = []string{}
	}
	return v1gen.ListRepoActionsCaches200JSONResponse{Items: mapList(list.Entries, cacheDTO), Total: list.Total,
		TotalBytes: list.Bytes, Refs: refs,
		Usage: v1gen.ActionsCacheUsage{Count: usage.Count, Bytes: usage.Bytes, LimitBytes: usage.Limit}}, nil
}

func (s *v1Server) DeleteRepoActionsCaches(ctx context.Context, req v1gen.DeleteRepoActionsCachesRequestObject) (v1gen.DeleteRepoActionsCachesResponseObject, error) {
	p := req.Params
	key, ref := deref(p.Key), deref(p.Ref)
	if key == "" && ref == "" && !deref(p.All) {
		return badRequest("give key or ref, or all=true to delete every cache entry"), nil
	}
	r, fail, err := s.cachesRepo(ctx, req.Owner, req.Name, http.MethodDelete, "/actions/caches")
	if fail != nil || err != nil {
		return fail, err
	}
	list, err := s.caches.DeleteMatching(ctx, r.ID, key, ref, cacheActor(ctx, r))
	if err != nil {
		return nil, err
	}
	var freed int64
	for _, e := range list {
		freed += e.Size
	}
	return v1gen.DeleteRepoActionsCaches200JSONResponse{Deleted: int64(len(list)), FreedBytes: freed}, nil
}

func (s *v1Server) DeleteRepoActionsCache(ctx context.Context, req v1gen.DeleteRepoActionsCacheRequestObject) (v1gen.DeleteRepoActionsCacheResponseObject, error) {
	suffix := "/actions/caches/" + strconv.FormatInt(req.CacheId, 10)
	r, fail, err := s.cachesRepo(ctx, req.Owner, req.Name, http.MethodDelete, suffix)
	if fail != nil || err != nil {
		return fail, err
	}
	if _, err := s.caches.Delete(ctx, r.ID, req.CacheId, cacheActor(ctx, r)); err != nil {
		if errors.Is(err, cache.ErrNotFound) {
			return problemResponse{status: http.StatusNotFound, detail: err.Error()}, nil
		}
		return nil, err
	}
	return v1gen.DeleteRepoActionsCache204Response{}, nil
}
