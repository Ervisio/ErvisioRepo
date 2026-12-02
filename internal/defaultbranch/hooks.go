package defaultbranch

import (
	"context"
	"io"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/githooks"
)

// Hooks is a githooks.Handler that, once git has committed updates that
// create or delete branches, repairs the default branch and HEAD of the
// repository, then hands every call to Next. Place it before the journal,
// which records the new HEAD with the refs of the same update.
type Hooks struct {
	Service *Service
	Next    githooks.Handler
}

var (
	_ githooks.Handler  = (*Hooks)(nil)
	_ githooks.Preparer = (*Hooks)(nil)
)

// PreReceive hands the push to Next.
func (h *Hooks) PreReceive(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, q githooks.Quarantine, out io.Writer) error {
	if h.Next != nil {
		return h.Next.PreReceive(ctx, s, updates, q, out)
	}
	return nil
}

// Prepared hands the updates to Next when it is a githooks.Preparer.
func (h *Hooks) Prepared(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, out io.Writer) error {
	if p, ok := h.Next.(githooks.Preparer); ok {
		return p.Prepared(ctx, s, updates, out)
	}
	return nil
}

// Committed repairs the default branch when branches came or went, then
// hands the updates to Next. A failure is logged: the sweep retries it.
func (h *Hooks) Committed(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, out io.Writer) error {
	if h.Service != nil && branchesChanged(updates) {
		if _, err := h.Service.repair(context.WithoutCancel(ctx), s.RepoID, s.RepoPath); err != nil {
			h.Service.log.WarnContext(ctx, "default branch: repair after update", "repo", s.RepoID, "error", err)
		}
	}
	if h.Next != nil {
		return h.Next.Committed(ctx, s, updates, out)
	}
	return nil
}

// Finish hands the end of the session to Next.
func (h *Hooks) Finish(s *githooks.Session) {
	if h.Next != nil {
		h.Next.Finish(s)
	}
}

// branchesChanged reports whether updates may have created or deleted a
// branch (forced updates also carry a zero old value).
func branchesChanged(updates []githooks.RefUpdate) bool {
	for _, u := range updates {
		if strings.HasPrefix(u.Ref, headsPrefix) && (githooks.ZeroOID(u.Old) || githooks.ZeroOID(u.New)) {
			return true
		}
	}
	return false
}
