package repos

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
)

// Relations are the links of a repository that the repository page shows:
// the local repository it was forked from, the external upstream it
// follows and its import while that is not over (or failed lately).
type Relations struct {
	// Parent is set when the repository is a fork of a repository the
	// caller can read.
	Parent *Repo
	// Upstream is set when the repository follows an external upstream.
	Upstream *UpstreamRef
	// Import is set while an import is pending or running, or when it
	// failed in the last three days.
	Import *ImportRef
}

// UpstreamRef is where the external upstream of a repository is.
type UpstreamRef struct {
	URL, Provider string
}

// ImportRef is the state of the import of a repository.
type ImportRef struct {
	ID         uuid.UUID
	Status     string
	FinishedAt *time.Time
}

// Relations looks up the links of r with a few indexed reads.
func (s *Service) Relations(ctx context.Context, who auth.Principal, r Repo) (Relations, error) {
	var out Relations
	fork, err := s.q.GetRepoFork(ctx, r.ID)
	switch {
	case err == nil && fork.ParentID.Valid:
		p, perr := s.byID(ctx, s.q, who, fork.ParentID.UUID)
		switch {
		case perr == nil:
			out.Parent = &p
		case !errors.Is(perr, ErrNotFound):
			return out, perr
		}
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return out, fmt.Errorf("get repo fork: %w", err)
	}
	up, err := s.q.GetRepoUpstreamRef(ctx, r.ID)
	switch {
	case err == nil:
		out.Upstream = &UpstreamRef{URL: up.Url, Provider: up.Provider}
	case !errors.Is(err, pgx.ErrNoRows):
		return out, fmt.Errorf("get repo upstream: %w", err)
	}
	imp, err := s.q.GetRepoImportRef(ctx, uuid.NullUUID{UUID: r.ID, Valid: true})
	switch {
	case err == nil:
		ref := ImportRef{ID: imp.ID, Status: imp.Status}
		if imp.FinishedAt.Valid {
			t := imp.FinishedAt.Time
			ref.FinishedAt = &t
		}
		out.Import = &ref
	case !errors.Is(err, pgx.ErrNoRows):
		return out, fmt.Errorf("get repo import: %w", err)
	}
	return out, nil
}
