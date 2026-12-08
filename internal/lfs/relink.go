package lfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
	"github.com/Ervisio/ErvisioRepo/internal/storage/blob"
)

// RelinkResult counts the objects named by the LFS pointers of a repository.
type RelinkResult struct {
	Pointers int // distinct objects named by the pointers
	Present  int // already referenced by the repository
	Linked   int // referenced again by this run (or that would be, on a dry run)
	Missing  int // not stored on the instance: they need an upload
	Mismatch int // stored with another size than the pointer says
	Foreign  int // referenced by other repositories only: they need an upload
}

// Relink makes the repository reference again the stored objects that its
// LFS pointers name and that no repository references: the rows the GC of
// 1.32.0 and earlier dropped, because its scan did not see the pointers.
// The content is not uploaded again, so possession is not proven: this is
// an administrator's recovery, and objects other repositories reference are
// left to a normal upload. A cold repository is hydrated first.
func (s *Server) Relink(ctx context.Context, repoID uuid.UUID, dryRun bool) (RelinkResult, error) {
	var res RelinkResult
	if s.o.Git == nil {
		return res, errors.New("lfs relink: no git tier")
	}
	row, err := s.q.GetRepo(ctx, repoID)
	if err != nil {
		return res, fmt.Errorf("get repository: %w", err)
	}
	repo := repos.Repo{ID: repoID, OwnerID: row.Repo.OwnerID}
	lease, err := s.o.Git.Acquire(ctx, repoID, gitstore.Read)
	if err != nil {
		return res, fmt.Errorf("acquire: %w", err)
	}
	refs, err := scanPointers(ctx, lease.Path)
	lease.Release()
	if err != nil {
		return res, err
	}
	oids := slices.Sorted(maps.Keys(refs))
	res.Pointers = len(oids)
	missing, err := s.Missing(ctx, repoID, oids)
	if err != nil {
		return res, err
	}
	res.Present = len(oids) - len(missing)
	for _, oid := range missing {
		obj, err := s.o.Storage.Stat(ctx, objectKey(oid))
		switch {
		case errors.Is(err, blob.ErrNotFound):
			res.Missing++
			continue
		case err != nil:
			return res, fmt.Errorf("stat lfs object %s: %w", oid, err)
		}
		if size := refs[oid]; (size >= 0 && obj.Size != size) || !bytes.Equal(obj.SHA256, oidBytes(oid)) {
			res.Mismatch++
			continue
		}
		n, err := s.q.CountLFSObjectRefs(ctx, oid)
		if err != nil {
			return res, fmt.Errorf("count lfs object references: %w", err)
		}
		if n > 0 {
			res.Foreign++
			continue
		}
		if !dryRun {
			if err := s.grant(ctx, repo, oid, obj.Size); err != nil {
				return res, err
			}
		}
		res.Linked++
	}
	if res.Linked > 0 && !dryRun {
		s.o.Log.InfoContext(ctx, "git lfs: objects linked again", "repo", repoID, "count", res.Linked)
	}
	return res, nil
}
