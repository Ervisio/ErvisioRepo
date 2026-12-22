// Package refevents counts the ref updates of every repository
// (repos.refs_seq) and delivers them to the event streams of every
// instance over the Postgres channel erepo_refs. Clients that mirror a
// repository poll the counter or follow the stream instead of running
// git fetch. The same streams carry the changes of workflow runs, Todo
// lists and inboxes, which triggers (migration 00722) announce on the
// channel erepo_live.
package refevents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Kinds of events.
const (
	KindRefs  = ""      // a committed ref update: RepoID, Seq, Owner, Name
	KindRun   = "run"   // a workflow run was created or changed state: RepoID, RunID, Status, Conclusion
	KindTodo  = "todo"  // a Todo list changed: RepoID or OrgID
	KindInbox = "inbox" // the notifications of UserID changed
)

// Event is a committed change; the fields that are set depend on Kind.
type Event struct {
	Kind       string    `json:"k,omitzero"`
	RepoID     uuid.UUID `json:"r"`
	Seq        int64     `json:"s,omitzero"`
	Owner      string    `json:"o,omitzero"`
	Name       string    `json:"n,omitzero"`
	OrgID      uuid.UUID `json:"g,omitzero"`
	UserID     uuid.UUID `json:"u,omitzero"`
	RunID      uuid.UUID `json:"i,omitzero"`
	Status     string    `json:"t,omitzero"`
	Conclusion string    `json:"c,omitzero"`
}

// valid reports whether the event says what it is about.
func (e Event) valid() bool {
	switch e.Kind {
	case KindRefs, KindRun:
		return e.RepoID != uuid.Nil
	case KindTodo:
		return e.RepoID != uuid.Nil || e.OrgID != uuid.Nil
	case KindInbox:
		return e.UserID != uuid.Nil
	default:
		return false // written by a newer server
	}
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

// Subscription receives every event of its kinds; the caller filters what
// its client may see. Events is closed when events may have been lost (slow stream,
// listener reconnected): the client reconnects and re-reads the state.
type Subscription struct {
	ch    chan Event
	kinds []string
	hub   *Hub
}

// Events returns the event channel.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Close ends the subscription.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.dropLocked(s)
}

// Subscribe opens a subscription to the events of the given kinds.
func (h *Hub) Subscribe(kinds ...string) *Subscription {
	s := &Subscription{ch: make(chan Event, subBuffer), kinds: kinds, hub: h}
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
		if !slices.Contains(s.kinds, ev.Kind) {
			continue
		}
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

// Run listens on the channels until ctx ends.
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
	q := dbgen.New(conn)
	if err := q.ListenRefs(ctx); err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	if err := q.ListenLive(ctx); err != nil {
		return fmt.Errorf("listen live: %w", err)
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
		if err := json.Unmarshal([]byte(n.Payload), &ev); err != nil || !ev.valid() {
			h.log.Warn("events: bad notification", "channel", n.Channel)
			continue
		}
		h.publish(ev)
	}
}
