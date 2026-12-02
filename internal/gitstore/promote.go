package gitstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/storage/blob"
	"github.com/Ervisio/ErvisioRepo/internal/storage/tier"
)

// manifestVersion is the part of a manifest that orders two copies of it.
type manifestVersion struct {
	Repo       uuid.UUID `json:"repo"`
	Generation int64     `json:"generation"`
	RefsSeq    int64     `json:"refs_seq"`
}

func parseManifestVersion(data []byte) (manifestVersion, bool) {
	var v manifestVersion
	if err := json.Unmarshal(data, &v); err != nil || v.Repo == uuid.Nil {
		return v, false
	}
	return v, true
}

// newer reports whether a describes a later state of the repository than b:
// every push raises the sequence number, a compaction the generation.
func (a manifestVersion) newer(b manifestVersion) bool {
	if a.RefsSeq != b.RefsSeq {
		return a.RefsSeq > b.RefsSeq
	}
	return a.Generation > b.Generation
}

// CopyManifests brings the repository manifests from the old primary from to
// the primary of the git class c after a promotion. It must run before
// anything reads or writes a manifest (before the server listens and before
// the jobs start).
//
// Manifests are mutable and were mirrored to the replicas only on a best
// effort basis, so the copy the new primary holds from its time as a replica
// may be missing or stale. A manifest is copied when the primary has none or
// an older one (lower sequence, or same sequence and lower generation), with
// a conditional put. Repeating the copy at every start is safe: once
// promoted, only the new primary is written, so its manifests are never the
// older ones. It returns how many manifests were copied and how many exist
// on the old primary.
func CopyManifests(ctx context.Context, c *tier.Class, from *tier.Target, parallel int) (copied, total int, err error) {
	dst := c.Primary().Store
	cp, ok := dst.(blob.ConditionalPutter)
	if !ok || !dst.Caps().ConditionalPut {
		return 0, 0, fmt.Errorf("%w (target %s)", ErrNoConditionalPut, c.Primary().Name)
	}
	root := c.FullKey("")
	var keys []string
	if err := from.Store.List(ctx, root, func(i blob.Info) error {
		if k, err := ParseKey(strings.TrimPrefix(i.Key, root)); err == nil && k.Kind == KindManifest {
			keys = append(keys, i.Key)
		}
		return nil
	}); err != nil {
		return 0, 0, fmt.Errorf("list manifests on %s: %w", from.Name, err)
	}

	var (
		mu    sync.Mutex
		first error
		wg    sync.WaitGroup
	)
	work := make(chan string)
	for range max(1, min(parallel, len(keys))) {
		wg.Go(func() {
			for key := range work {
				done, err := copyManifest(ctx, from.Store, dst, cp, key)
				mu.Lock()
				if done {
					copied++
				}
				if err != nil && first == nil {
					first = err
				}
				mu.Unlock()
			}
		})
	}
	for _, k := range keys {
		mu.Lock()
		stop := first != nil
		mu.Unlock()
		if stop || ctx.Err() != nil {
			break
		}
		work <- k
	}
	close(work)
	wg.Wait()
	if first == nil {
		first = ctx.Err()
	}
	return copied, len(keys), first
}

// copyManifest copies one manifest when the destination lacks it or holds
// an older version of it.
func copyManifest(ctx context.Context, src, dst blob.Store, cp blob.ConditionalPutter, key string) (bool, error) {
	data, _, err := readManifest(ctx, src, key)
	if errors.Is(err, blob.ErrNotFound) {
		return false, nil // deleted meanwhile
	}
	if err != nil {
		return false, err
	}
	cur, info, err := readManifest(ctx, dst, key)
	cond := blob.Condition{IfNoneMatch: true}
	switch {
	case errors.Is(err, blob.ErrNotFound):
	case err != nil:
		return false, err
	default:
		if bytes.Equal(data, cur) {
			return false, nil
		}
		oldV, okOld := parseManifestVersion(data)
		curV, okCur := parseManifestVersion(cur)
		// An unreadable old copy never replaces a readable one; a readable
		// one replaces an unreadable one.
		if !okOld || (okCur && !oldV.newer(curV)) {
			return false, nil
		}
		cond = blob.Condition{IfMatch: info.ETag}
	}
	sum := sha256.Sum256(data)
	if _, err := cp.PutConditional(ctx, key, bytes.NewReader(data), int64(len(data)), cond,
		blob.PutOpts{SHA256: fmt.Sprintf("%x", sum), ContentType: "application/json"}); err != nil {
		return false, fmt.Errorf("copy manifest %s: %w", key, err)
	}
	return true, nil
}

func drainingStores(c *tier.Class) []blob.Store {
	var out []blob.Store
	for _, d := range c.Draining() {
		out = append(out, d.Store)
	}
	return out
}

func readManifest(ctx context.Context, s blob.Store, key string) ([]byte, blob.Info, error) {
	rc, info, err := s.Get(ctx, key, nil)
	if err != nil {
		return nil, info, fmt.Errorf("read manifest %s: %w", key, err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, MaxManifestSize+1))
	if err != nil {
		return nil, info, fmt.Errorf("read manifest %s: %w", key, err)
	}
	if len(data) > MaxManifestSize {
		return nil, info, fmt.Errorf("%w: %s larger than %d bytes", ErrInvalidManifest, key, MaxManifestSize)
	}
	return data, info, nil
}
