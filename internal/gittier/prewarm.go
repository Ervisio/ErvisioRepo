package gittier

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// PrewarmEvery is the shortest interval between two hydrations a client
// asks for the same repository (prewarm API, page views).
const PrewarmEvery = 10 * time.Minute

// Prewarmer starts the hydration of a cold repository that a person is
// about to use, in the background: a desktop client opening it, a
// signed-in visitor of its pages. Repositories the hot cache does not keep
// (larger than LargeRepo, or cache off) are left cold.
type Prewarmer struct {
	h         *Hydrator
	q         *dbgen.Queries
	largeRepo int64
	noCache   bool

	mu   sync.Mutex
	last map[uuid.UUID]time.Time
}

// NewPrewarmer returns a Prewarmer starting hydrations with h. largeRepo
// and noCache are the Evictor options of the same name.
func NewPrewarmer(pool *pgxpool.Pool, h *Hydrator, largeRepo int64, noCache bool) *Prewarmer {
	return &Prewarmer{h: h, q: dbgen.New(pool), largeRepo: largeRepo, noCache: noCache, last: map[uuid.UUID]time.Time{}}
}

// Prewarm starts hydrating repository id if it is cold and was not
// prewarmed in the last PrewarmEvery. It returns the storage state and
// whether this call started the hydration.
func (p *Prewarmer) Prewarm(ctx context.Context, id uuid.UUID) (string, bool, error) {
	row, err := p.q.GetRepoStorage(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, fmt.Errorf("%s: %w", id, gitstore.ErrNotFound)
	}
	if err != nil {
		return "", false, fmt.Errorf("load repository state %s: %w", id, err)
	}
	switch {
	case row.StorageState != gitstore.StateCold && row.StorageState != gitstore.StateHydrating,
		p.noCache, p.largeRepo > 0 && row.SizeBytes > p.largeRepo,
		!p.claim(id):
		return row.StorageState, false, nil
	}
	p.h.Start(id)
	return row.StorageState, row.StorageState == gitstore.StateCold, nil
}

// Start implements gitbrowse.Hydrator: a signed-in visitor opened the
// pages of a cold repository.
func (p *Prewarmer) Start(id uuid.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, _ = p.Prewarm(ctx, id)
}

// claim reports whether id may be prewarmed now and records it.
func (p *Prewarmer) claim(id uuid.UUID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if t, ok := p.last[id]; ok && now.Sub(t) < PrewarmEvery {
		return false
	}
	if len(p.last) >= 4096 {
		for k, t := range p.last {
			if now.Sub(t) >= PrewarmEvery {
				delete(p.last, k)
			}
		}
	}
	p.last[id] = now
	return true
}
