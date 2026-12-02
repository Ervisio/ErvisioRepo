package lfs

import (
	"context"
	"fmt"
	"io"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// The write path of the imports from other Git servers (internal/imports):
// the objects come from the LFS server of the remote, and are hashed and
// charged exactly like an upload.

// ErrBadContent: an object did not match its oid or its size.
var ErrBadContent = errBadContent

// Missing returns the oids among oids that the repository does not
// reference yet.
func (s *Server) Missing(ctx context.Context, repoID uuid.UUID, oids []string) ([]string, error) {
	var out []string
	for len(oids) > 0 {
		n := min(len(oids), maxBatchObjects)
		have, err := s.has(ctx, repoID, oids[:n])
		if err != nil {
			return nil, err
		}
		for _, oid := range oids[:n] {
			if _, ok := have[oid]; !ok {
				out = append(out, oid)
			}
		}
		oids = oids[n:]
	}
	return out, nil
}

// ImportObject stores size bytes of body as the object oid of the
// repository: the content is hashed by the server (ErrBadContent when it
// does not match), stored once for the instance and charged to the quota
// of the repository owner (a quota.ExceededError when it is full).
func (s *Server) ImportObject(ctx context.Context, repoID uuid.UUID, oid string, size int64, body io.Reader) error {
	if !validOID(oid) {
		return fmt.Errorf("%w: invalid oid", errBadContent)
	}
	row, err := s.q.GetRepo(ctx, repoID)
	if err != nil {
		return fmt.Errorf("get repository: %w", err)
	}
	return s.receive(ctx, repos.Repo{ID: repoID, OwnerID: row.Repo.OwnerID}, oid, size, body)
}
