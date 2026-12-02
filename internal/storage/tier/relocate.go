package tier

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/storage/blob"
)

// Relocation is a policy whose objects move from old primaries (From) to its
// current primary (To) after a promotion. Kept lists the old primaries that
// stay replicas of the policy: their copies are never deleted.
type Relocation struct {
	Policy string
	From   []string
	To     string
	Kept   []string
}

// Relocations lists the policies the running configuration is relocating.
func (t *Tier) Relocations() []Relocation {
	var out []Relocation
	for _, name := range slices.Sorted(maps.Keys(t.classes)) {
		c := t.classes[name]
		if len(c.draining) == 0 {
			continue
		}
		r := Relocation{Policy: name, To: c.primary.Name}
		for _, d := range c.draining {
			r.From = append(r.From, d.Name)
			if c.kept(d) {
				r.Kept = append(r.Kept, d.Name)
			}
		}
		out = append(out, r)
	}
	return out
}

// RelocationQueries are the queries the relocation needs besides Queries.
type RelocationQueries interface {
	ListStorageObjectsOnTarget(ctx context.Context, arg dbgen.ListStorageObjectsOnTargetParams) ([]dbgen.StorageObject, error)
	RelocateStorageObject(ctx context.Context, arg dbgen.RelocateStorageObjectParams) (int64, error)
}

// RelocateReport counts what one Relocate call did.
type RelocateReport struct {
	Moved      int64 // rows moved to the new primary
	MovedBytes int64
	Dropped    int64 // rows superseded by a newer write on the new primary
	Failed     int64 // left for the next pass
	// LastError is the last failure, if any.
	LastError error
}

// Relocate moves one page of the objects of policy recorded under the old
// primary from: for each, it makes sure the primary holds a verified copy
// (trusting a confirmed replica of the right size, copying and checking the
// sha256 otherwise), moves the row, then frees the old copy. Freeing means
// deleting it, unless the old primary is the cache target of the policy:
// then the file becomes a cache entry when the cache admits it. An old
// primary that stays a replica keeps its copy: it is the replica copy of the
// moved row, so the row's replicas_ok stays true when it was.
//
// It reads up to limit rows after the key after, with parallel workers, and
// returns the last key read, or "" when the page was the last one. It is
// idempotent and can stop at any point: rows move one by one.
func (t *Tier) Relocate(ctx context.Context, q RelocationQueries, policy, from, after string, limit int32, parallel int) (RelocateReport, string, error) {
	var rep RelocateReport
	c, ok := t.classes[policy]
	if !ok {
		return rep, "", fmt.Errorf("%w %q", ErrUnknownPolicy, policy)
	}
	src := c.drainingTarget(from)
	if src == nil {
		return rep, "", fmt.Errorf("relocate %s: %q is not an old primary of the policy", policy, from)
	}
	rows, err := q.ListStorageObjectsOnTarget(ctx, dbgen.ListStorageObjectsOnTargetParams{
		Policy: policy, Target: from, After: after, MaxRows: limit,
	})
	if err != nil {
		return rep, "", fmt.Errorf("list %s objects on %s: %w", policy, from, err)
	}
	if len(rows) == 0 {
		return rep, "", nil
	}
	var mu sync.Mutex
	work := make(chan dbgen.StorageObject)
	var wg sync.WaitGroup
	for range max(1, min(parallel, len(rows))) {
		wg.Go(func() {
			for row := range work {
				moved, err := c.relocateOne(ctx, q, src, row)
				mu.Lock()
				switch {
				case err != nil:
					rep.Failed++
					rep.LastError = err
				case moved:
					rep.Moved++
					rep.MovedBytes += row.Size
				default:
					rep.Dropped++
				}
				mu.Unlock()
				if err != nil && ctx.Err() == nil {
					t.log.WarnContext(ctx, "relocate storage object", "policy", policy, "key", row.Key, "error", err)
				}
			}
		})
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		work <- row
	}
	close(work)
	wg.Wait()
	next := ""
	if len(rows) == int(limit) {
		next = rows[len(rows)-1].Key
	}
	return rep, next, ctx.Err()
}

func (c *Class) drainingTarget(name string) *Target {
	for _, d := range c.draining {
		if d.Name == name {
			return d
		}
	}
	return nil
}

// kept reports whether the old primary d stays a replica of the class: its
// files are replica copies, so the relocation must leave them alone.
func (c *Class) kept(d *Target) bool {
	return slices.ContainsFunc(c.replicas, func(r *Target) bool { return r.Name == d.Name })
}

// relocateOne moves one row from the old primary from to the primary. It
// reports whether the row moved; false with a nil error means the row was
// superseded by a newer one on the primary and only removed.
func (c *Class) relocateOne(ctx context.Context, q RelocationQueries, from *Target, row dbgen.StorageObject) (bool, error) {
	cur, err := c.t.q.GetStorageObject(ctx, dbgen.GetStorageObjectParams{Target: c.primary.Name, Key: row.Key})
	switch {
	case err == nil:
		// Written again since the promotion: reads already use the new
		// row, the old one is dead.
		if err := c.t.q.DeleteStorageObject(ctx, dbgen.DeleteStorageObjectParams{Target: from.Name, Key: row.Key}); err != nil {
			return false, fmt.Errorf("drop superseded row %s: %w", row.Key, err)
		}
		if !c.kept(from) {
			c.freeOld(ctx, from, row, cur.Size == row.Size && bytes.Equal(cur.Sha256, row.Sha256))
		}
		return false, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return false, fmt.Errorf("load %s: %w", row.Key, err)
	}

	if err := c.ensureOnPrimary(ctx, from, row); err != nil {
		return false, err
	}
	n, err := q.RelocateStorageObject(ctx, dbgen.RelocateStorageObjectParams{
		NewTarget: c.primary.Name, OldTarget: from.Name, Key: row.Key, Sha256: row.Sha256,
	})
	if err != nil {
		return false, fmt.Errorf("move row %s: %w", row.Key, err)
	}
	if n == 0 {
		return false, fmt.Errorf("move row %s: changed meanwhile, retried by the next pass", row.Key)
	}
	if !c.kept(from) {
		c.freeOld(ctx, from, row, true)
	}
	if !row.ReplicasOk && c.t.onStored != nil {
		if err := c.t.onStored(ctx, ObjectRef{Target: c.primary.Name, Key: row.Key}); err != nil {
			c.t.log.WarnContext(ctx, "enqueue replication", "key", row.Key, "error", err)
		}
	}
	return true, nil
}

// ensureOnPrimary makes sure the primary holds a verified copy of row. A
// confirmed replica of the right size is trusted (the primary was one of the
// replicas); anything else is re-hashed or copied with its sha256 checked,
// from the old primary or, if that copy is unreadable, from a replica.
func (c *Class) ensureOnPrimary(ctx context.Context, from *Target, row dbgen.StorageObject) error {
	if row.ReplicasOk {
		if info, err := c.primary.Store.Stat(ctx, row.Key); err == nil && info.Size == row.Size {
			return nil
		}
	}
	err := copyVerified(ctx, from, c.primary, row.Key, row.Size, row.Sha256)
	if err == nil || ctx.Err() != nil || !row.ReplicasOk {
		return err
	}
	for _, r := range c.replicas {
		if copyVerified(ctx, r, c.primary, row.Key, row.Size, row.Sha256) == nil {
			return nil
		}
	}
	return err
}

// freeOld releases the copy of row left on the old primary. When that target
// is where the policy caches its files, the copy is the cache file of the
// key: the same content becomes a cache entry (with its file time as last
// use, so the TTL and the LRU see its real age) if the cache admits it, and
// a file the cache registered meanwhile is left alone.
func (c *Class) freeOld(ctx context.Context, from *Target, row dbgen.StorageObject, same bool) {
	if c.cache != nil && c.cache.name == from.Name {
		if c.cache.has(row.Key) {
			return
		}
		if same && c.cache.admits(c.name, row.Size) {
			when := c.t.now()
			if info, err := from.Store.Stat(ctx, row.Key); err == nil && !info.ModTime.IsZero() {
				when = info.ModTime
			}
			c.cache.add(cacheEntry{key: row.Key, policy: c.name, size: row.Size, sha256: row.Sha256, lastAccess: when, persisted: when})
			return
		}
	}
	if err := from.Store.Delete(ctx, row.Key); err != nil && !errors.Is(err, blob.ErrNotFound) {
		c.t.log.WarnContext(ctx, "free relocated object", "target", from.Name, "key", row.Key, "error", err)
	}
}

// ClearDrained removes what is left of policy on the old primary from once
// no row points there any more: git manifests (copied to the new primary at
// start) and files no row references. Files registered in the cache of the
// policy stay, and an old primary that stays a replica is not touched. It
// returns how many files were deleted.
func (t *Tier) ClearDrained(ctx context.Context, policy, from string) (int, error) {
	c, ok := t.classes[policy]
	if !ok {
		return 0, fmt.Errorf("%w %q", ErrUnknownPolicy, policy)
	}
	src := c.drainingTarget(from)
	if src == nil {
		return 0, fmt.Errorf("clear %s: %q is not an old primary of the policy", policy, from)
	}
	if c.kept(src) {
		return 0, nil
	}
	cached := func(key string) bool { return c.cache != nil && c.cache.name == src.Name && c.cache.has(key) }
	prefix := policy + "/"
	var keys []string
	if err := src.Store.List(ctx, prefix, func(i blob.Info) error {
		if strings.HasPrefix(i.Key, prefix) && !cached(i.Key) {
			keys = append(keys, i.Key)
		}
		return nil
	}); err != nil {
		return 0, fmt.Errorf("list %s on %s: %w", prefix, from, err)
	}
	n := 0
	for batch := range slices.Chunk(keys, 500) {
		rows, err := t.q.ListStorageObjectsByKeys(ctx, dbgen.ListStorageObjectsByKeysParams{Target: from, Keys: batch})
		if err != nil {
			return n, fmt.Errorf("check rows on %s: %w", from, err)
		}
		live := make(map[string]bool, len(rows))
		for _, r := range rows {
			live[r.Key] = true
		}
		for _, k := range batch {
			if live[k] || cached(k) {
				continue
			}
			if err := src.Store.Delete(ctx, k); err != nil && !errors.Is(err, blob.ErrNotFound) {
				return n, fmt.Errorf("delete %s from %s: %w", k, from, err)
			}
			n++
		}
	}
	return n, nil
}
