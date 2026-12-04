package ghapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Ervisio/ErvisioRepo/internal/actions/cache"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// ---- build caches (actions/cache) ----

type ghCache struct {
	ID             int64  `json:"id"`
	Ref            string `json:"ref"`
	Key            string `json:"key"`
	Version        string `json:"version"`
	LastAccessedAt string `json:"last_accessed_at"`
	CreatedAt      string `json:"created_at"`
	SizeInBytes    int64  `json:"size_in_bytes"`
}

func cacheObj(e cache.Entry) ghCache {
	return ghCache{ID: e.ID, Ref: e.Ref, Key: e.Key, Version: e.Version, LastAccessedAt: ts(e.LastUsedAt),
		CreatedAt: ts(e.CreatedAt), SizeInBytes: e.Size}
}

func cacheList(list []cache.Entry, total int64) map[string]any {
	out := make([]ghCache, 0, len(list))
	for _, e := range list {
		out = append(out, cacheObj(e))
	}
	return map[string]any{"total_count": total, "actions_caches": out}
}

// cachesRepo loads the repository whose caches the caller manages: as
// for the Actions settings, maintainers only. The service is nil when
// the server keeps no caches.
func (c *call) cachesRepo(write bool) (Caches, repos.Repo, error) {
	load := c.loadRepo
	if write {
		load = c.loadRepoWrite
	}
	r, err := load()
	if err != nil {
		return nil, repos.Repo{}, err
	}
	allowed := authz.Allowed(r.Permission, authz.ActSettings) && c.who.Grant == nil
	if c.who.Installation != nil {
		// appGate checked the actions permission; the installation must
		// cover the repository.
		allowed = c.who.WritesTo(r.ID, r.OwnerID)
	}
	if !allowed {
		return nil, repos.Repo{}, errf(http.StatusForbidden, "Resource not accessible: you do not have permission to do this")
	}
	return c.s.d.Caches, r, nil
}

func (c *call) cacheActor(r repos.Repo) cache.Actor {
	return cache.Actor{UserID: c.who.UserID, IP: c.client().IP, OrgID: r.OrgID(), Repo: r.FullName()}
}

// listCaches is GET /actions/caches: key is a prefix, ref exact.
func (c *call) listCaches() error {
	svc, r, err := c.cachesRepo(false)
	if err != nil {
		return err
	}
	if svc == nil {
		return c.ok(http.StatusOK, cacheList(nil, 0))
	}
	p := c.pager()
	f := cache.ListFilter{Key: c.query("key"), Prefix: true, Ref: c.query("ref"), Ascending: c.query("direction") == "asc",
		Offset: p.offset(), Max: p.per}
	switch c.query("sort") {
	case "created_at":
		f.Sort = cache.SortCreated
	case "size_in_bytes":
		f.Sort = cache.SortSize
	}
	page, err := svc.List(c.ctx, r.ID, f)
	if err != nil {
		return err
	}
	c.link(p, int64(p.offset()+len(page.Entries)) < page.Total)
	return c.ok(http.StatusOK, cacheList(page.Entries, page.Total))
}

// deleteCachesByKey is DELETE /actions/caches?key=&ref=: the entries
// with exactly that key (and ref, when given).
func (c *call) deleteCachesByKey() error {
	key := c.query("key")
	if key == "" {
		return errf(http.StatusUnprocessableEntity, "Validation Failed: key is required")
	}
	svc, r, err := c.cachesRepo(true)
	if err != nil {
		return err
	}
	if svc == nil {
		return errNotFound
	}
	list, err := svc.DeleteMatching(c.ctx, r.ID, key, c.query("ref"), c.cacheActor(r))
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errNotFound
	}
	return c.ok(http.StatusOK, cacheList(list, int64(len(list))))
}

func (c *call) deleteCache() error {
	svc, r, err := c.cachesRepo(true)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(chi.URLParam(c.r, "cache"), 10, 64)
	if err != nil || id <= 0 || svc == nil {
		return errNotFound
	}
	if _, err := svc.Delete(c.ctx, r.ID, id, c.cacheActor(r)); err != nil {
		return err
	}
	return c.noContent()
}

// cacheUsage is GET /actions/cache/usage.
func (c *call) cacheUsage() error {
	svc, r, err := c.cachesRepo(false)
	if err != nil {
		return err
	}
	var u cache.Usage
	if svc != nil {
		if u, err = svc.Usage(c.ctx, r.ID); err != nil {
			return err
		}
	}
	return c.ok(http.StatusOK, map[string]any{"full_name": r.FullName(), "active_caches_size_in_bytes": u.Bytes,
		"active_caches_count": u.Count})
}
