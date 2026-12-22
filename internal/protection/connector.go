package protection

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/githooks"
)

// What an AI connection may do to the refs of a repository. Every write goes
// through the hooks (commits of the API, merges, tags, Git pushes), so this
// is the one place that bounds them all, on top of the rules that apply to
// the user:
//
//   - without the destructive switch: no deletion, no update that is not a
//     fast-forward, no moved tag;
//   - without "Workflow files": no commit that changes a file of WorkflowDirs.
//     What others wrote may be merged, tagged or pushed to another branch;
//     what the connection itself wrote, while it had the permission, may not
//     be merged by it any more. A merge may only have there what Git makes
//     of its parents.

// WorkflowDirs are the directories of the workflow files.
var WorkflowDirs = []string{".github/workflows", ".ervisio/workflows"}

// ProtocolUpdateBranch is the hook session protocol of the base branch
// merged into the head of a pull request: the server writes the commit.
const ProtocolUpdateBranch = "update-branch"

// ProtocolFork is the hook session protocol of the first content of a fork:
// the server copies the branches and tags of the parent.
const ProtocolFork = "fork"

// AskHint ends the refusal of a push with what the agent can do.
const AskHint = "\nThe request_access tool asks the user for it."

const (
	// maxWorkflowCommits bounds the commits with workflow changes looked at
	// in one update.
	maxWorkflowCommits = 5000
	// maxConnectorRefs bounds the refs of one push of a connection.
	maxConnectorRefs = 2000
	maxRefusedLines  = 10
)

// connector refuses the updates the connection of s does not allow: a
// message for the client, "" when all are fine. push is a Git push, whose
// new objects are visible with env.
func (h *Hooks) connector(ctx context.Context, s *githooks.Session, updates []githooks.RefUpdate, env []string, push bool) (string, error) {
	g := s.Caller.Connector
	if g == nil || len(updates) == 0 {
		return "", nil
	}
	if g.Expired() {
		return "error: the connection has expired", nil
	}
	if c := s.Caller.GitCredential; c != nil && h.Engine != nil {
		// The objects of a large push take their time to come in.
		ok, err := h.Engine.q.GitCredentialStands(ctx, c.ID)
		if err != nil {
			return "", fmt.Errorf("get git credential: %w", err)
		}
		if !ok {
			return "error: the connection was changed, revoked or expired during the push", nil
		}
	}
	if s.Protocol == ProtocolFork {
		return "", nil
	}
	if push {
		if len(updates) > maxConnectorRefs {
			return fmt.Sprintf("error: a connection may change at most %d branches and tags in one push", maxConnectorRefs), nil
		}
		for _, u := range updates {
			if refKind(u.Ref) == KindOther {
				return fmt.Sprintf("error: %s: a connection may push branches and tags only", u.Ref), nil
			}
		}
	}
	// A tool ends its refusals with a link; git only shows this.
	hint := ""
	if push {
		hint = AskHint
	}
	if !s.Caller.AllowsDestructive() {
		msg, err := destroys(ctx, s.RepoPath, env, updates)
		if msg != "" || err != nil {
			return msg + hint, err
		}
	}
	if s.Protocol == ProtocolMerge || s.Protocol == ProtocolUpdateBranch {
		return "", nil // see CheckConnectorMerge and CheckMergedWorkflows
	}
	var tips []string
	for _, u := range updates {
		if !githooks.ZeroOID(u.New) {
			tips = append(tips, u.New)
		}
	}
	changes, err := git.NewPathChanges(ctx, s.RepoPath, env, tips, WorkflowDirs, maxWorkflowCommits)
	many := errors.Is(err, git.ErrManyMerges)
	if err != nil && !many {
		return "", fmt.Errorf("list workflow changes: %w", err)
	}
	if !MayChangeWorkflows(s.Caller) {
		if len(changes) > 0 {
			return workflowRefusal(changes, push) + hint, nil
		}
		if many {
			return fmt.Sprintf("error: more than %d merges here bring in workflow files: push them in smaller parts", git.MaxCheckedMerges), nil
		}
		return "", nil
	}
	if len(changes) == 0 || h.Engine == nil {
		return "", nil
	}
	return "", h.Engine.wroteWorkflows(ctx, g.ID, changes)
}

// destroys says which updates delete or rewrite something. The current
// values are read again: a client may lie about them.
func destroys(ctx context.Context, path string, env []string, updates []githooks.RefUpdate) (string, error) {
	cur, err := git.RefTips(ctx, path)
	if err != nil {
		return "", fmt.Errorf("list refs: %w", err)
	}
	var lines []string
	forward := map[[2]string]bool{} // many refs often make the same step
	for _, u := range updates {
		old, exists := cur[u.Ref]
		how := ""
		switch {
		case githooks.ZeroOID(u.New):
			how = "deletes " + u.Ref
		case !exists || old == u.New:
		case refKind(u.Ref) == KindTag:
			how = "moves " + u.Ref
		default:
			step := [2]string{old, u.New}
			ok, known := forward[step]
			if !known {
				if ok, err = git.IsAncestor(ctx, path, env, old, u.New); err != nil {
					return "", fmt.Errorf("check fast-forward: %w", err)
				}
				forward[step] = ok
			}
			if !ok {
				how = "rewrites " + u.Ref + " (not a fast-forward)"
			}
		}
		if how != "" {
			lines = append(lines, "  - this "+how)
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return refusal(auth.DeniedDestructive("").Msg, lines), nil
}

// workflowRefusal names the commits only to who pushed them.
func workflowRefusal(changes []git.PathChange, push bool) string {
	var lines []string
	for _, c := range changes {
		line := "  - this changes " + c.Path
		if push {
			line = fmt.Sprintf("  - commit %.10s changes %s", c.Commit, c.Path)
		}
		lines = append(lines, line)
	}
	return refusal(auth.DeniedPermission(authz.AppWorkflows, authz.AppWrite, "").Msg, lines)
}

func refusal(msg string, lines []string) string {
	if more := len(lines) - maxRefusedLines; more > 0 {
		lines = append(lines[:maxRefusedLines], fmt.Sprintf("  - and %d more", more))
	}
	return "error: " + msg + ":\n" + strings.Join(lines, "\n")
}

// wroteWorkflows remembers the commits with which a connection changed
// workflow files.
func (e *Engine) wroteWorkflows(ctx context.Context, grant uuid.UUID, changes []git.PathChange) error {
	var commits []string
	for _, c := range changes {
		if len(commits) == 0 || commits[len(commits)-1] != c.Commit {
			commits = append(commits, c.Commit)
		}
	}
	if err := e.q.InsertConnectorWorkflowCommits(ctx, dbgen.InsertConnectorWorkflowCommitsParams{GrantID: grant, Commits: commits}); err != nil {
		return fmt.Errorf("record workflow commits: %w", err)
	}
	return nil
}

// MayChangeWorkflows reports whether who may change workflow files, as far
// as an AI connection bounds it.
func MayChangeWorkflows(who auth.Principal) bool {
	return who.ConnectorAllows(authz.AppWorkflows, authz.AppWrite)
}

// CheckConnectorMerge refuses a merge of base..head asked by a connection
// without "Workflow files" when it wrote workflow changes among them itself.
// path is a leased path of the repository. The refusal is an
// *auth.ConnectorDenied.
func (e *Engine) CheckConnectorMerge(ctx context.Context, who auth.Principal, path, base, head string) error {
	if MayChangeWorkflows(who) {
		return nil
	}
	commits, _, err := git.RevList(ctx, path, nil, base, head, 0)
	if err != nil {
		return fmt.Errorf("list commits: %w", err)
	}
	wrote, err := e.q.ConnectorWroteCommit(ctx, dbgen.ConnectorWroteCommitParams{GrantID: who.Connector.ID, Commits: commits})
	if err != nil {
		return fmt.Errorf("get workflow commits: %w", err)
	}
	if wrote {
		return auth.DeniedPermission(authz.AppWorkflows, authz.AppWrite, "it changed workflow files in this pull request itself")
	}
	return nil
}

// CheckMergedWorkflows refuses tree, the merge of the commits ours and
// theirs (from base, when it is not empty), to who may not change workflow
// files when a rename carries there what a side changed elsewhere, or
// .gitattributes settles a conflict there: no check has seen that as such a
// change.
func CheckMergedWorkflows(ctx context.Context, path, tree, ours, theirs, base string) error {
	carried, err := git.CarriedPaths(ctx, path, nil, tree, ours, theirs, base, WorkflowDirs)
	if err != nil {
		return fmt.Errorf("list merged workflows: %w", err)
	}
	if len(carried) > 0 {
		return auth.DeniedPermission(authz.AppWorkflows, authz.AppWrite, "through a rename or .gitattributes, this merge changes "+carried[0])
	}
	return nil
}

// CheckConnectorTag refuses a tag that a connection without "Workflow files"
// puts on a commit with workflow changes that no branch or tag has yet.
func CheckConnectorTag(ctx context.Context, who auth.Principal, path, commit string) error {
	if MayChangeWorkflows(who) {
		return nil
	}
	changes, err := git.NewPathChanges(ctx, path, nil, []string{commit}, WorkflowDirs, 1)
	if err != nil && len(changes) == 0 {
		return fmt.Errorf("list workflow changes: %w", err)
	}
	if len(changes) > 0 {
		return auth.DeniedPermission(authz.AppWorkflows, authz.AppWrite, "the commit changes "+changes[0].Path)
	}
	return nil
}
