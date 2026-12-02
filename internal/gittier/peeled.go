package gittier

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// recordPeeled stores the peeled tags of the snapshot of a repository about
// to be evicted when the snapshot predates them (git_refs_peeled), so that
// its refs can be advertised while it is cold. path is the hot copy, equal
// to the snapshot. Best effort: without the row the advertisement takes
// the hot path.
func (e *Evictor) recordPeeled(ctx context.Context, path string, id uuid.UUID, snap *gitstore.RefsSnapshot) {
	if snap == nil || snap.Known() || !hasTags(snap) {
		return
	}
	if ok, err := e.q.HasRefsPeeled(ctx, dbgen.HasRefsPeeledParams{RepoID: id, Seq: snap.Seq}); err == nil && ok {
		return
	}
	seen := map[string]bool{}
	var oids []string
	for _, oid := range snap.Refs {
		if !seen[oid] {
			seen[oid] = true
			oids = append(oids, oid)
		}
	}
	info, err := git.Peel(ctx, path, oids)
	if err != nil {
		e.o.Log.WarnContext(ctx, "peel refs before eviction", "repo", id, "error", err)
		return
	}
	peeled := map[string]string{}
	for name, oid := range snap.Refs {
		if p := info[oid].Peeled; p != "" {
			peeled[name] = p
		}
	}
	b, err := json.Marshal(peeled)
	if err == nil {
		err = e.q.PutRefsPeeled(ctx, dbgen.PutRefsPeeledParams{RepoID: id, Seq: snap.Seq, Peeled: b})
	}
	if err != nil {
		e.o.Log.WarnContext(ctx, "record peeled refs", "repo", id, "error", err)
	}
}

func hasTags(snap *gitstore.RefsSnapshot) bool {
	for name := range snap.Refs {
		if strings.HasPrefix(name, "refs/tags/") {
			return true
		}
	}
	return false
}
