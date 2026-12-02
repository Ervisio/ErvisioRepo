// Package refevents counts the ref updates of every repository
// (repos.refs_seq) and delivers them to the event streams of every
// instance over the Postgres channel erepo_refs. Clients that mirror a
// repository poll the counter or follow the stream instead of running
// git fetch.
package refevents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Event is a committed ref update.
type Event struct {
	RepoID uuid.UUID `json:"r"`
	Seq    int64     `json:"s"`
	Owner  string    `json:"o"`
	Name   string    `json:"n"`
}

// Bump counts a committed ref update of repo and notifies the streams.
func Bump(ctx context.Context, pool *pgxpool.Pool, repo uuid.UUID) (Event, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return Event{}, fmt.Errorf("bump refs: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := dbgen.New(tx)
	row, err := q.BumpRepoRefs(ctx, repo)
	if err != nil {
		return Event{}, fmt.Errorf("bump refs: %w", err)
	}
	ev := Event{RepoID: repo, Seq: row.RefsSeq, Owner: row.OwnerName, Name: row.Name}
	b, err := json.Marshal(ev)
	if err != nil {
		return Event{}, fmt.Errorf("encode refs event: %w", err)
	}
	// Delivered at commit, to the listeners of every instance.
	if err := q.NotifyRefs(ctx, string(b)); err != nil {
		return Event{}, fmt.Errorf("notify refs: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Event{}, fmt.Errorf("bump refs: %w", err)
	}
	return ev, nil
}

// subBuffer is how many events a slow stream may lag behind before it is
// closed.
const subBuffer = 256

// Hub fans the notifications out to the streams of this instance.
type Hub struct {
	pool *pgxpool.Pool
	log  *slog.Logger

	mu   sync.Mutex
	subs map[*Subscription]struct{}
}

// NewHub returns a Hub; Run delivers the notifications.
func NewHub(pool *pgxpool.Pool, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Hub{pool: pool, log: log, subs: map[*Subscription]struct{}{}}
}

// Subscription receives every event; the caller filters what its client
// may see. Events is closed when events may have been lost (slow stream,
// listener reconnected): the client reconnects and re-reads the state.
type Subscription struct {
	ch  chan Event
	hub *Hub
}

// Events returns the event channel.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Close ends the subscription.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.dropLocked(s)
}

// Subscribe opens a subscription.
func (h *Hub) Subscribe() *Subscription {
	s := &Subscription{ch: make(chan Event, subBuffer), hub: h}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s
}

func (h *Hub) dropLocked(s *Subscription) {
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.ch)
	}
}

func (h *Hub) publish(ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.ch <- ev:
		default:
			h.dropLocked(s)
		}
	}
}

func (h *Hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		h.dropLocked(s)
	}
}

// Run listens on the channel until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	first := true
	for ctx.Err() == nil {
		err := h.listenOnce(ctx, &first)
		if ctx.Err() != nil {
			break
		}
		h.log.Warn("refs events listener", "error", err)
		h.closeAll()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	h.closeAll()
}

func (h *Hub) listenOnce(ctx context.Context, first *bool) error {
	c, err := h.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire: %w", err)
	}
	conn := c.Hijack()
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(cctx)
	}()
	if err := dbgen.New(conn).ListenRefs(ctx); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if !*first {
		h.closeAll()
	}
	*first = false
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait: %w", err)
		}
		var ev Event
		if err := json.Unmarshal([]byte(n.Payload), &ev); err != nil || ev.RepoID == uuid.Nil {
			h.log.Warn("refs events: bad notification")
			continue
		}
		h.publish(ev)
	}
}
