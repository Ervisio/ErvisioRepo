package cache

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// The methods below serve the cache management of the REST and GitHub
// compatible APIs. They do no access control: the caller has already
// checked that the user may manage the Actions of the repository.

// ErrNotFound is a cache entry that does not exist in the repository.
var ErrNotFound = errors.New("cache entry not found")

// Audit log actions of the cache management.
const (
	ActionCacheDeleted  = "actions.cache_deleted"
	ActionCachesDeleted = "actions.caches_deleted"
)

// Sort orders of List.
const (
	SortLastUsed = "last_used"
	SortCreated  = "created"
	SortSize     = "size"
)

const deleteBatch = 200

// Entry is a complete cache entry.
type Entry struct {
	ID         int64
	Key        string
	Version    string
	Ref        string
	Size       int64
	CreatedAt  time.Time
	LastUsedAt time.Time
}

func entryFrom(e dbgen.ActionsCache) Entry {
	return Entry{ID: e.ID, Key: e.Key, Version: e.Version, Ref: e.Scope, Size: e.Size, CreatedAt: e.CreatedAt.Time,
		LastUsedAt: e.LastUsedAt.Time}
}

// ListFilter selects the entries of a repository.
type ListFilter struct {
	Key       string // "" = every key
	Prefix    bool   // Key matches the start of the key instead of any part of it
	Ref       string // "" = every ref; a bare branch name means refs/heads/<name>
	Sort      string // SortLastUsed (default), SortCreated or SortSize
	Ascending bool
	Offset    int
	Max       int
}

// Page is a page of entries with the count and bytes of all the entries
// the filter selects.
type Page struct {
	Entries []Entry
	Total   int64
	Bytes   int64
}

// Usage is what the cache of a repository holds, and its size limit.
type Usage struct {
	Count int64
	Bytes int64
	Limit int64
}

// Actor is who deletes entries, for the audit log.
type Actor struct {
	UserID uuid.UUID
	IP     string
	OrgID  uuid.UUID // organization owning the repository; zero for a user
	Repo   string    // owner/name
}

// FullRef is the ref entries are saved under for ref: a bare branch name
// becomes refs/heads/<name>.
func FullRef(ref string) string {
	if ref == "" || strings.HasPrefix(ref, "refs/") {
		return ref
	}
	return "refs/heads/" + ref
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// List returns a page of the complete entries of a repository.
func (s *Service) List(ctx context.Context, repoID uuid.UUID, f ListFilter) (Page, error) {
	var pattern pgtype.Text
	if f.Key != "" {
		p := likePrefix(f.Key)
		if !f.Prefix {
			p = "%" + p
		}
		pattern = text(p)
	}
	scope := text(FullRef(f.Ref))
	sort := f.Sort
	if sort != SortCreated && sort != SortSize {
		sort = SortLastUsed
	}
	rows, err := s.q.ListRepoActionsCaches(ctx, dbgen.ListRepoActionsCachesParams{RepoID: repoID, KeyPattern: pattern,
		Scope: scope, Sort: sort, Ascending: f.Ascending,
		Off: int32(min(max(f.Offset, 0), 1<<30)), Lim: int32(min(max(f.Max, 1), 100))}) //nolint:gosec // clamped
	if err != nil {
		return Page{}, fmt.Errorf("list caches: %w", err)
	}
	n, err := s.q.CountRepoActionsCaches(ctx, dbgen.CountRepoActionsCachesParams{RepoID: repoID, KeyPattern: pattern, Scope: scope})
	if err != nil {
		return Page{}, fmt.Errorf("count caches: %w", err)
	}
	out := Page{Entries: make([]Entry, 0, len(rows)), Total: n.Entries, Bytes: n.Bytes}
	for _, e := range rows {
		out.Entries = append(out.Entries, entryFrom(e))
	}
	return out, nil
}

// Usage returns the count and bytes of the complete entries of a
// repository.
func (s *Service) Usage(ctx context.Context, repoID uuid.UUID) (Usage, error) {
	n, err := s.q.CountRepoActionsCaches(ctx, dbgen.CountRepoActionsCachesParams{RepoID: repoID})
	if err != nil {
		return Usage{}, fmt.Errorf("cache usage: %w", err)
	}
	return Usage{Count: n.Entries, Bytes: n.Bytes, Limit: s.max}, nil
}

// Refs returns the refs holding complete entries of a repository.
func (s *Service) Refs(ctx context.Context, repoID uuid.UUID) ([]string, error) {
	refs, err := s.q.ListRepoActionsCacheScopes(ctx, repoID)
	if err != nil {
		return nil, fmt.Errorf("list cache refs: %w", err)
	}
	return refs, nil
}

// Delete removes a complete entry of a repository with its stored blob.
func (s *Service) Delete(ctx context.Context, repoID uuid.UUID, id int64, by Actor) (Entry, error) {
	e, err := s.q.GetActionsCache(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (e.RepoID != repoID || !e.Complete)) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, fmt.Errorf("get cache: %w", err)
	}
	if err := s.remove(ctx, e); err != nil {
		return Entry{}, err
	}
	out := entryFrom(e)
	s.record(ctx, repoID, by, ActionCacheDeleted, map[string]any{"repo": by.Repo, "id": e.ID, "key": e.Key,
		"ref": e.Scope, "version": e.Version, "bytes": e.Size})
	s.log.InfoContext(ctx, "actions cache deleted", "repo_id", repoID, "cache_id", e.ID, "bytes", e.Size,
		"by", by.UserID)
	return out, nil
}

// DeleteMatching removes the complete entries of a repository whose key
// is exactly key and whose ref is ref, each only when not empty: both
// empty removes every entry. It returns what it removed, also when it
// stops on an error.
func (s *Service) DeleteMatching(ctx context.Context, repoID uuid.UUID, key, ref string, by Actor) ([]Entry, error) {
	ref = FullRef(ref)
	var (
		out   []Entry
		bytes int64
		err   error
	)
	for err == nil {
		var batch []dbgen.ActionsCache
		batch, err = s.q.ListRepoActionsCachesForDelete(ctx, dbgen.ListRepoActionsCachesForDeleteParams{
			RepoID: repoID, Key: text(key), Scope: text(ref), Lim: deleteBatch})
		if err != nil {
			err = fmt.Errorf("list caches: %w", err)
			break
		}
		for _, e := range batch {
			if err = s.remove(ctx, e); err != nil {
				break
			}
			out = append(out, entryFrom(e))
			bytes += e.Size
		}
		if len(batch) < deleteBatch {
			break
		}
	}
	if len(out) > 0 {
		s.record(ctx, repoID, by, ActionCachesDeleted, map[string]any{"repo": by.Repo, "key": key, "ref": ref,
			"count": len(out), "bytes": bytes})
		s.log.InfoContext(ctx, "actions caches deleted", "repo_id", repoID, "count", len(out), "bytes", bytes,
			"by", by.UserID)
	}
	return out, err
}

// record appends a deletion to the audit log. The entries are gone
// already, so a failure is logged instead of returned.
func (s *Service) record(ctx context.Context, repoID uuid.UUID, by Actor, action string, data map[string]any) {
	if err := audit.Record(ctx, s.q, audit.Event{Actor: by.UserID, Action: action, TargetType: "repo",
		TargetID: repoID.String(), IP: by.IP, OrgID: by.OrgID, Data: data}); err != nil {
		s.log.ErrorContext(ctx, "audit cache deletion", "error", err)
	}
}
