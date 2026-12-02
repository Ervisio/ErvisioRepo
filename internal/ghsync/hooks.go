package ghsync

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/events"
	"github.com/Ervisio/ErvisioRepo/internal/githooks"
)

// Hooks wraps the git hook handler chain: it refuses user writes to the
// branches and tags of a mirror (of GitHub or of any Git remote) and to
// refs/upstream/*, and schedules a debounced backup or sync run after a
// user push. Writes made by this package (Protocol and the others of
// own) pass through and schedule nothing (loop prevention).
type Hooks struct {
	Service *Service
	Next    githooks.Handler
}

const (
	mirrorRefusal       = "this repository is a read-only mirror of a GitHub repository: push to GitHub instead"
	remoteMirrorRefusal = "this repository is a read-only mirror of another Git server: push there instead"
	upstreamRefusal     = "refs/upstream/ holds the copy of the upstream repository kept by the server: it cannot be written"
)

// UpstreamPrefix is the namespace of the copy of the external upstream of
// a repository (internal/imports).
const UpstreamPrefix = "refs/upstream/"

// mode returns the kind and mode of the enabled link of the repository of
// a user session ("" when there is none).
func (h *Hooks) mode(ctx context.Context, s *githooks.Session) (kind, mode string) {
	if h.Service == nil || own(s.Protocol) {
		return "", ""
	}
	row, err := h.Service.q.GetSyncLinkModeByRepo(ctx, s.RepoID)
	if err != nil {
		return "", "" // no link (or a database error, reported by the next handlers)
	}
	return row.Kind, row.Mode
}

// mirrorWrite reports whether updates touch the branches or tags of a
// mirror (internal refs such as merge request heads stay writable).
func mirrorWrite(updates []githooks.RefUpdate) bool {
	for _, u := range updates {
		if strings.HasPrefix(u.Ref, headsPrefix) || strings.HasPrefix(u.Ref, tagsPrefix) {
			return true
		}
	}
	return false
}

func upstreamWrite(updates []githooks.RefUpdate) bool {
	for _, u := range updates {
		if strings.HasPrefix(u.Ref, UpstreamPrefix) {
			return true
		}
	}
	return false
}

// refuse returns the refusal of a user write, or nil.
func (h *Hooks) refuse(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate) error {
	if !own(s.Protocol) && upstreamWrite(updates) {
		return &githooks.Reject{Msg: upstreamRefusal}
	}
	if !mirrorWrite(updates) {
		return nil
	}
	switch kind, mode := h.mode(ctx, s); {
	case mode != ModeMirror:
		return nil
	case kind == linkRemote:
		return &githooks.Reject{Msg: remoteMirrorRefusal}
	default:
		return &githooks.Reject{Msg: mirrorRefusal}
	}
}

// PreReceive implements githooks.Handler.
func (h *Hooks) PreReceive(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, q githooks.Quarantine, out io.Writer) error {
	if err := h.refuse(ctx, s, updates); err != nil {
		return err
	}
	if h.Next == nil {
		return nil
	}
	return h.Next.PreReceive(ctx, s, updates, q, out)
}

// Prepared implements githooks.Preparer (web edits, merges).
func (h *Hooks) Prepared(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, out io.Writer) error {
	if err := h.refuse(ctx, s, updates); err != nil {
		return err
	}
	if p, ok := h.Next.(githooks.Preparer); ok {
		return p.Prepared(ctx, s, updates, out)
	}
	return nil
}

// Committed implements githooks.Handler. Backups after a push are
// scheduled by HandleEvent from the events.KindPush bus event.
func (h *Hooks) Committed(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, out io.Writer) error {
	if h.Next != nil {
		return h.Next.Committed(ctx, s, updates, out)
	}
	return nil
}

// Finish implements githooks.Handler.
func (h *Hooks) Finish(s *githooks.Session) {
	if h.Next != nil {
		h.Next.Finish(s)
	}
}

// HandleEvent schedules a debounced run of a backup or sync link (to
// GitHub or to any Git remote) after a push (events.KindPush). Writes of
// this package are skipped by the equal-SHA check of the run.
func (s *Service) HandleEvent(ctx context.Context, ev events.Event) error {
	if ev.Kind != events.KindPush || ev.RepoID == uuid.Nil {
		return nil
	}
	row, err := s.q.GetSyncLinkModeByRepo(ctx, ev.RepoID)
	if noRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get sync mode: %w", err)
	}
	if row.Mode != ModeBackup && row.Mode != ModeSync {
		return nil
	}
	var args river.JobArgs = RunArgs{RepoID: ev.RepoID, Debounced: true}
	if row.Kind == linkRemote {
		args = RemoteRunArgs{RepoID: ev.RepoID, Debounced: true}
	}
	if err := s.enqueue(ctx, args); err != nil {
		return fmt.Errorf("enqueue sync run: %w", err)
	}
	return nil
}

// EventHandler is HandleEvent as an events.Handler, to register for
// events.KindPush.
func (s *Service) EventHandler() events.Handler { return events.HandlerFunc(s.HandleEvent) }
