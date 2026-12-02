// Package importprogress records the live progress of an import: the
// phase it is in (labels, issues, pull requests, release assets...), how
// many items of the phase are done out of how many, the bytes of its
// downloads, and the rate-limit wait a request may be sleeping on.
//
// The import job puts a Tracker in the context of its importers (With);
// they and the API clients report to the one they find there (From). A
// nil Tracker ignores every call, so code shared with other callers needs
// no check. The Tracker keeps the state in memory and saves it at most
// every few seconds, and at once on a new step, a new phase or a wait, so
// an update costs nothing most of the time.
//
// A retried import starts from the saved state: a phase it runs again does
// not count back from zero. Its count holds until the new attempt passes
// it, since the items before were handled by the earlier attempt and are
// skipped quickly.
package importprogress

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// Phases of the non-git data and of the LFS objects.
const (
	Labels         = "labels"
	Milestones     = "milestones"
	PullHeads      = "pull_heads"
	Pulls          = "pulls"
	Reviews        = "reviews"
	ReviewComments = "review_comments"
	Issues         = "issues"
	Comments       = "issue_comments"
	Releases       = "releases"
	Assets         = "release_assets"
	Actions        = "actions"
	LFS            = "lfs"
)

// saveEvery is the most often the state is saved by counts alone.
const saveEvery = 3 * time.Second

// Count is the progress of one phase.
type Count struct {
	Phase string `json:"phase"`
	Done  int64  `json:"done"`
	// Total is 0 when unknown.
	Total      int64 `json:"total,omitempty"`
	Bytes      int64 `json:"bytes,omitempty"`
	BytesTotal int64 `json:"bytesTotal,omitempty"`
}

// State is the saved progress of an import.
type State struct {
	// Step is the step of the import the progress belongs to.
	Step string `json:"step,omitempty"`
	// Count is the current phase.
	Count
	// WaitFor names the provider whose rate limit a request waits for,
	// until WaitUntil.
	WaitFor   string     `json:"waitFor,omitempty"`
	WaitUntil *time.Time `json:"waitUntil,omitempty"`
	// Since is when this attempt started the phase; Base and BaseBytes
	// the counts it had then. The rate since then gives the estimate.
	Since     time.Time `json:"since,omitzero"`
	Base      int64     `json:"base,omitempty"`
	BaseBytes int64     `json:"baseBytes,omitempty"`
	// Phases are the phases of the step finished before, in order.
	Phases    []Count   `json:"phases,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

// Decode reads a saved state; a missing or unreadable one is empty.
func Decode(raw []byte) State {
	var s State
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return State{}
	}
	return s
}

// Empty reports whether nothing was recorded.
func (s State) Empty() bool { return s.Step == "" }

// Waiting returns the provider and the end of the rate-limit wait the
// import is in at now; false when there is none.
func (s State) Waiting(now time.Time) (string, time.Time, bool) {
	if s.WaitFor == "" || s.WaitUntil == nil || !s.WaitUntil.After(now) {
		return "", time.Time{}, false
	}
	return s.WaitFor, *s.WaitUntil, true
}

// Left estimates the time the current phase needs to finish from its rate
// since Since (bytes when it knows their total, items otherwise); false
// when it cannot tell: no total, too early, no progress yet, or a state
// that was not saved for a while.
func (s State) Left(now time.Time) (time.Duration, bool) {
	done, total, base := s.Done, s.Total, s.Base
	if s.BytesTotal > 0 {
		done, total, base = s.Bytes, s.BytesTotal, s.BaseBytes
	}
	if total <= 0 || done >= total || done <= base || s.Since.IsZero() || s.UpdatedAt.IsZero() {
		return 0, false
	}
	elapsed := s.UpdatedAt.Sub(s.Since)
	stale := now.Sub(s.UpdatedAt)
	if elapsed < 10*time.Second || stale > time.Minute {
		return 0, false
	}
	rate := float64(done-base) / elapsed.Seconds()
	left := time.Duration(float64(total-done)/rate*float64(time.Second)) - max(stale, 0)
	return max(left, 0), true
}

// Tracker records the progress of one run of an import job.
type Tracker struct {
	ctx  context.Context //nolint:containedctx // the context of the job, for the saves
	save func(context.Context, State) error
	log  *slog.Logger

	mu sync.Mutex
	st State
	// prev is what the earlier attempts saved; floors are the counts they
	// reached in each phase of the current step.
	prev   State
	floors map[string]Count
	floor  Count
	// done and bytes are what this attempt counted in the phase; active
	// tells that this attempt started the phase.
	done, bytes int64
	active      bool
	last        time.Time

	wmu     sync.Mutex
	written time.Time
}

// New returns the tracker of a job run whose earlier attempts saved prev;
// save writes the state (with the context of the job, ctx).
func New(ctx context.Context, prev State, save func(context.Context, State) error, log *slog.Logger) *Tracker {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Tracker{ctx: ctx, save: save, log: log, prev: prev, floors: map[string]Count{}}
}

type key struct{}

// With returns ctx carrying t.
func With(ctx context.Context, t *Tracker) context.Context { return context.WithValue(ctx, key{}, t) }

// From returns the tracker of ctx; nil when there is none.
func From(ctx context.Context) *Tracker {
	t, _ := ctx.Value(key{}).(*Tracker)
	return t
}

// Step starts a step of the import. The step an earlier attempt saved is
// resumed: its finished phases are kept, and the counts it reached are
// the floors of the phases it runs again.
func (t *Tracker) Step(name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.st.Step == name {
		t.mu.Unlock()
		return
	}
	t.st = State{Step: name}
	t.floors = map[string]Count{}
	if p := t.prev; p.Step == name {
		t.st.Phases = slices.Clone(p.Phases)
		for _, c := range p.Phases {
			t.floors[c.Phase] = c
		}
		if p.Phase != "" {
			t.floors[p.Phase] = p.Count
			t.st.Count = p.Count // shown until the phase that runs first starts
		}
	}
	t.floor, t.done, t.bytes, t.active = Count{}, 0, 0, false
	t.flushLocked()
}

// Phase starts a phase of the current step; the phase before is recorded
// as finished. Starting the phase that runs already does nothing.
func (t *Tracker) Phase(name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.active && t.st.Phase == name {
		t.mu.Unlock()
		return
	}
	if t.active && t.st.Phase != "" {
		t.finishLocked()
	}
	t.floor = t.floors[name]
	t.done, t.bytes, t.active = 0, 0, true
	t.st.Count = Count{Phase: name, Done: t.floor.Done, Total: t.floor.Total, Bytes: t.floor.Bytes,
		BytesTotal: t.floor.BytesTotal}
	t.st.Since, t.st.Base, t.st.BaseBytes = time.Now(), t.floor.Done, t.floor.Bytes
	t.flushLocked()
}

// finishLocked records the current phase among the finished ones.
func (t *Tracker) finishLocked() {
	c := t.st.Count
	if i := slices.IndexFunc(t.st.Phases, func(p Count) bool { return p.Phase == c.Phase }); i >= 0 {
		t.st.Phases[i] = c
		return
	}
	t.st.Phases = append(t.st.Phases, c)
}

// Total sets the number of items of the phase (0: unknown).
func (t *Tracker) Total(n int64) {
	t.update(func() { t.st.Total = max(n, 0) })
}

// BytesTotal sets the number of bytes the phase downloads (0: unknown).
func (t *Tracker) BytesTotal(n int64) {
	t.update(func() { t.st.BytesTotal = max(n, 0) })
}

// Add counts n more items done.
func (t *Tracker) Add(n int64) {
	t.update(func() {
		t.done += n
		t.st.Done = max(t.done, t.floor.Done)
	})
}

// AddBytes counts n more bytes downloaded (negative: taken back, after a
// failed download).
func (t *Tracker) AddBytes(n int64) {
	t.update(func() {
		t.bytes += n
		t.st.Bytes = max(t.bytes, t.floor.Bytes, 0)
	})
}

// Wait records that a request to provider waits for its rate limit until
// until; the returned function ends the wait.
func (t *Tracker) Wait(provider string, until time.Time) func() {
	if t == nil {
		return func() {}
	}
	until = until.UTC().Truncate(time.Second)
	t.mu.Lock()
	t.st.WaitFor, t.st.WaitUntil = provider, &until
	t.flushLocked()
	return func() {
		t.mu.Lock()
		if t.st.WaitUntil == nil || !t.st.WaitUntil.Equal(until) {
			t.mu.Unlock()
			return // another request waits now
		}
		t.st.WaitFor, t.st.WaitUntil = "", nil
		t.flushLocked()
	}
}

// Rebase starts the rate of the phase from its counts now: what was
// counted before (found done without work) does not speed up the
// estimate.
func (t *Tracker) Rebase() {
	t.update(func() {
		t.st.Since, t.st.Base, t.st.BaseBytes = time.Now(), t.st.Done, t.st.Bytes
	})
}

// Flush saves the state now.
func (t *Tracker) Flush() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.flushLocked()
}

// update applies f and saves the state when the last save is old enough.
func (t *Tracker) update(f func()) {
	if t == nil {
		return
	}
	t.mu.Lock()
	f()
	if time.Since(t.last) < saveEvery {
		t.mu.Unlock()
		return
	}
	t.flushLocked()
}

// flushLocked saves a copy of the state and unlocks t.mu: the write runs
// outside the lock, ordered by wmu, and a write older than the last one
// is dropped.
func (t *Tracker) flushLocked() {
	now := time.Now()
	t.last = now
	t.st.UpdatedAt = now
	st := t.st
	st.Phases = slices.Clone(t.st.Phases)
	t.mu.Unlock()

	t.wmu.Lock()
	defer t.wmu.Unlock()
	if st.UpdatedAt.Before(t.written) {
		return
	}
	if err := t.save(t.ctx, st); err != nil {
		if t.ctx.Err() == nil {
			t.log.WarnContext(t.ctx, "save import progress", "error", err)
		}
		return
	}
	t.written = st.UpdatedAt
}
