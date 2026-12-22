package protection

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// ErrWeaker refuses an AI connection without the destructive switch that
// would relax a rule. Weakening a rule opens the way to what the rule
// forbids, so it counts as destructive.
var ErrWeaker = errors.New("the connection does not allow destructive actions")

func weakerErr(pattern, how string) error {
	return fmt.Errorf("%w: this weakens the rule %q (%s)", ErrWeaker, pattern, how)
}

// checkBranchRule refuses a caller without the destructive flag that would
// weaken the rules of a repository: by changing rule id, or with a new rule
// (id zero) that takes over branches of a stricter one.
func (e *Engine) checkBranchRule(ctx context.Context, who auth.Principal, repo, id uuid.UUID, in BranchRuleInput, users, teams []uuid.UUID) error {
	if who.AllowsDestructive() {
		return nil
	}
	rows, err := e.q.ListBranchProtections(ctx, repo)
	if err != nil {
		return fmt.Errorf("list branch protections: %w", err)
	}
	for _, old := range rows {
		if old.ID == id && in.Pattern != old.Pattern {
			return weakerErr(old.Pattern, "another pattern")
		}
		if old.ID != id && (!moreSpecific(in.Pattern, old.Pattern) || !overlap(in.Pattern, old.Pattern)) {
			continue
		}
		if how := weakerBranch(old, in, users, teams); how != "" {
			return weakerErr(old.Pattern, how)
		}
	}
	return nil
}

// weakerBranch names the first way in is weaker than old, "" when it is at
// least as strict.
func weakerBranch(old dbgen.BranchProtection, in BranchRuleInput, users, teams []uuid.UUID) string {
	apps := DecodeCheckApps(old.RequiredCheckApps)
	switch {
	case in.RequiredApprovals < int(old.RequiredApprovals):
		return "fewer required approvals"
	case old.RequireCodeOwnerReviews && !in.RequireCodeOwnerReviews:
		return "no code owner reviews"
	case old.DismissStaleReviews && !in.DismissStaleReviews:
		return "stale reviews are kept"
	case slices.ContainsFunc(old.RequiredStatusChecks, func(c string) bool { return !slices.Contains(in.RequiredStatusChecks, c) }):
		return "fewer required status checks"
	case slices.ContainsFunc(old.RequiredStatusChecks, func(c string) bool { return apps[c] != 0 && in.RequiredCheckApps[c] != apps[c] }):
		return "a status check may come from another app"
	case old.StrictStatusChecks && !in.StrictStatusChecks:
		return "branches may be out of date"
	case old.RequireLinearHistory && !in.RequireLinearHistory:
		return "merge commits are allowed"
	case old.RequireSignedCommits && !in.RequireSignedCommits:
		return "unsigned commits are allowed"
	case !old.AllowForcePushes && in.AllowForcePushes:
		return "force pushes are allowed"
	case !old.AllowDeletions && in.AllowDeletions:
		return "deletions are allowed"
	case old.RestrictPushes && (!in.RestrictPushes || !subset(users, old.PushUserIds) || !subset(teams, old.PushTeamIds)):
		return "more people may push"
	case !old.AdminsBypass && in.AdminsBypass:
		return "administrators are exempt"
	}
	return ""
}

// checkTagRule is checkBranchRule for the tag rules.
func (e *Engine) checkTagRule(ctx context.Context, who auth.Principal, repo, id uuid.UUID, in TagRuleInput, users, teams []uuid.UUID) error {
	if who.AllowsDestructive() {
		return nil
	}
	rows, err := e.q.ListTagRules(ctx, repo)
	if err != nil {
		return fmt.Errorf("list tag rules: %w", err)
	}
	for _, old := range rows {
		if old.ID == id && in.Pattern != old.Pattern {
			return weakerErr(old.Pattern, "another pattern")
		}
		if old.ID != id && (!moreSpecific(in.Pattern, old.Pattern) || !overlap(in.Pattern, old.Pattern)) {
			continue
		}
		switch {
		case levelRank(in.Create) < levelRank(old.CreateMin), levelRank(in.Update) < levelRank(old.UpdateMin),
			levelRank(in.Delete) < levelRank(old.DeleteMin):
			return weakerErr(old.Pattern, "a lower permission is enough")
		case !subset(users, old.AllowedUserIds), !subset(teams, old.AllowedTeamIds):
			return weakerErr(old.Pattern, "more people are allowed")
		case !old.AdminsBypass && in.AdminsBypass:
			return weakerErr(old.Pattern, "administrators are exempt")
		}
	}
	return nil
}

func levelRank(level string) int {
	return slices.Index([]string{LevelWrite, LevelMaintain, LevelAdmin, LevelNone}, level)
}

func subset(a, b []uuid.UUID) bool {
	return !slices.ContainsFunc(a, func(id uuid.UUID) bool { return !slices.Contains(b, id) })
}

// Glob tokens other than a literal byte.
const (
	globOne  = -1 // "?": one character of a segment
	globMany = -2 // "*": any characters of a segment
	globAll  = -3 // "**": any characters
)

func globTokens(p string) []int {
	var out []int
	for i := 0; i < len(p); i++ {
		switch {
		case p[i] == '?':
			out = append(out, globOne)
		case p[i] == '*' && i+1 < len(p) && p[i+1] == '*':
			out = append(out, globAll)
			i++
		case p[i] == '*':
			out = append(out, globMany)
		default:
			out = append(out, int(p[i]))
		}
	}
	return out
}

// overlap reports whether some name matches both patterns.
func overlap(a, b string) bool {
	p, q := globTokens(a), globTokens(b)
	type state struct{ i, j int }
	seen := map[state]bool{}
	todo := []state{{}}
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[s] {
			continue
		}
		seen[s] = true
		if s.i == len(p) && s.j == len(q) {
			return true
		}
		// A star may match nothing.
		if s.i < len(p) && p[s.i] <= globMany {
			todo = append(todo, state{s.i + 1, s.j})
		}
		if s.j < len(q) && q[s.j] <= globMany {
			todo = append(todo, state{s.i, s.j + 1})
		}
		if s.i == len(p) || s.j == len(q) || !sameByte(p[s.i], q[s.j]) {
			continue
		}
		next := s
		if p[s.i] > globMany {
			next.i++
		}
		if q[s.j] > globMany {
			next.j++
		}
		todo = append(todo, next)
	}
	return false
}

// sameByte reports whether one byte can match both tokens.
func sameByte(a, b int) bool {
	switch {
	case a >= 0 && b >= 0:
		return a == b
	case a >= 0:
		return a != '/' || b == globAll
	case b >= 0:
		return b != '/' || a == globAll
	}
	return true
}
