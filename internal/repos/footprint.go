package repos

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// Footprint is the recorded logical payload of a repository by kind, in
// bytes. Replicas, storage caches and in-flight uploads are not counted.
type Footprint struct {
	Git              int64
	LFS              int64
	Releases         int64
	Attachments      int64
	ActionsArtifacts int64
	ActionsLogs      int64
	ActionsCache     int64
}

// Repo is the size of the repository itself: Git and LFS objects.
func (f Footprint) Repo() int64 { return f.Git + f.LFS }

// Total is everything the repository stores.
func (f Footprint) Total() int64 {
	return f.Git + f.LFS + f.Releases + f.Attachments + f.ActionsArtifacts + f.ActionsLogs + f.ActionsCache
}

// StorageFootprints returns the payload of each authorized repository ID.
func (s *Service) StorageFootprints(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Footprint, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.q.ListRepoStorageFootprints(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list repository storage footprints: %w", err)
	}
	sizes := make(map[uuid.UUID]Footprint, len(rows))
	for _, r := range rows {
		sizes[r.ID] = Footprint{Git: r.GitBytes, LFS: r.LfsBytes, Releases: r.ReleaseBytes, Attachments: r.AttachmentBytes,
			ActionsArtifacts: r.ArtifactBytes, ActionsLogs: r.LogBytes, ActionsCache: r.CacheBytes}
	}
	return sizes, nil
}
