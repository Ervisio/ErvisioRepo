package git

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
)

// PathChange is a path changed by a commit.
type PathChange struct{ Commit, Path string }

// RefTips returns the branches and tags of a repository, by full name, with
// the object each points to.
func RefTips(ctx context.Context, repoPath string) (map[string]string, error) {
	out, err := Output(ctx, Cmd{RepoPath: repoPath, Args: []string{"for-each-ref", "--format=%(objectname) %(refname)",
		"refs/heads/", "refs/tags/"}, Timeout: historyTimeout})
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if oid, ref, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			refs[ref] = oid
		}
	}
	return refs, nil
}

// NewPathChanges lists what the commits reachable from tips, but from no
// branch or tag yet, change below dirs: one entry for each commit and path,
// for at most limit commits, newest first. A merge counts for what differs
// from all its parents: what it takes from one of them was written there.
func NewPathChanges(ctx context.Context, repoPath string, env, tips, dirs []string, limit int) ([]PathChange, error) {
	return pathChanges(ctx, repoPath, env, tips, []string{"--not", "--branches", "--tags"}, dirs, limit)
}

// RangePathChanges is NewPathChanges for the commits of base..head.
func RangePathChanges(ctx context.Context, repoPath string, env []string, base, head string, dirs []string, limit int) ([]PathChange, error) {
	if err := ValidateObjectID(base); err != nil {
		return nil, err
	}
	return pathChanges(ctx, repoPath, env, []string{head}, []string{"^" + base}, dirs, limit)
}

func pathChanges(ctx context.Context, repoPath string, env, tips, exclude, dirs []string, limit int) ([]PathChange, error) {
	if len(tips) == 0 {
		return nil, nil
	}
	var in bytes.Buffer
	for _, t := range tips {
		if err := ValidateObjectID(t); err != nil {
			return nil, err
		}
		in.WriteString(t + "\n")
	}
	// The commits as they are, whatever refs/replace says.
	env = append([]string{"GIT_NO_REPLACE_OBJECTS=1"}, env...)
	args := append([]string{"rev-list", "--full-history", "--max-count=" + strconv.Itoa(limit), "--stdin"}, exclude...)
	args = append(append(args, "--"), dirs...)
	commits, err := Output(ctx, Cmd{RepoPath: repoPath, Env: env, Args: args, Stdin: &in, Timeout: historyTimeout})
	if err != nil || len(bytes.TrimSpace(commits)) == 0 {
		return nil, err
	}
	args = append([]string{"diff-tree", "--stdin", "-r", "-c", "--root", "--no-renames", "--name-only", "-z", "--"}, dirs...)
	out, err := Output(ctx, Cmd{RepoPath: repoPath, Env: env, Args: args, Stdin: bytes.NewReader(commits), Timeout: historyTimeout})
	if err != nil {
		return nil, err
	}
	var list []PathChange
	commit := ""
	for f := range strings.SplitSeq(string(out), "\x00") {
		switch {
		case f == "":
		case ValidateObjectID(f) == nil:
			commit = f
		case commit == "":
			return nil, fmt.Errorf("git diff-tree: unexpected output %q", f)
		default:
			list = append(list, PathChange{Commit: commit, Path: f})
		}
	}
	return list, nil
}
