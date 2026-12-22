package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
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

// MaxCheckedMerges bounds the merges NewPathChanges compares one by one.
const MaxCheckedMerges = 500

// ErrManyMerges comes with the changes found so far when more merges than
// MaxCheckedMerges need a comparison.
var ErrManyMerges = errors.New("too many merges to compare")

// NewPathChanges lists what the commits reachable from tips, but from no
// branch or tag yet, change below dirs: one entry for each commit and path,
// for at most limit commits. A merge counts for what differs from the merge
// Git makes of its parents, so what it takes from them as they are is left
// out, and a file it drops or brings back from an old commit is not.
func NewPathChanges(ctx context.Context, repoPath string, env, tips, dirs []string, limit int) ([]PathChange, error) {
	if len(tips) == 0 {
		return nil, nil
	}
	var in strings.Builder
	for _, t := range tips {
		if err := ValidateObjectID(t); err != nil {
			return nil, err
		}
		in.WriteString(t + "\n")
	}
	// The commits as they are, whatever refs/replace says.
	env = append([]string{"GIT_NO_REPLACE_OBJECTS=1"}, env...)
	revList := func(args ...string) ([]byte, error) {
		return Output(ctx, Cmd{RepoPath: repoPath, Env: env, Args: append([]string{"rev-list"}, args...),
			Stdin: strings.NewReader(in.String()), Timeout: historyTimeout})
	}
	commits, err := revList(append([]string{"--max-parents=1", "--full-history", "--max-count=" + strconv.Itoa(limit), "--stdin",
		"--not", "--branches", "--tags", "--"}, dirs...)...)
	if err != nil {
		return nil, err
	}
	list, err := commitPaths(ctx, repoPath, env, commits, dirs)
	if err != nil {
		return nil, err
	}
	merges, err := revList("--min-parents=2", "--parents", "--stdin", "--not", "--branches", "--tags")
	if err != nil {
		return nil, err
	}
	changed, err := mergeChanges(ctx, repoPath, env, merges, dirs)
	return append(list, changed...), err
}

// commitPaths lists the paths below dirs that commits (one for each line,
// with one parent at most) change.
func commitPaths(ctx context.Context, repoPath string, env []string, commits []byte, dirs []string) ([]PathChange, error) {
	if len(bytes.TrimSpace(commits)) == 0 {
		return nil, nil
	}
	args := append([]string{"diff-tree", "--stdin", "-r", "--root", "--no-renames", "--name-only", "-z", "--"}, dirs...)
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

// mergeChanges is commitPaths for merges, each line of which has the parents
// after the commit.
func mergeChanges(ctx context.Context, repoPath string, env []string, merges []byte, dirs []string) ([]PathChange, error) {
	var rows [][]string
	for line := range strings.Lines(string(merges)) {
		rows = append(rows, strings.Fields(line))
	}
	var list []PathChange
	checked := 0
	for chunk := range slices.Chunk(rows, 1000) {
		same, err := sameDirs(ctx, repoPath, env, chunk, dirs)
		if err != nil {
			return nil, err
		}
		for i, row := range chunk {
			if same[i] { // most merges: no side has changed anything there
				continue
			}
			if checked += len(row) - 2; checked > MaxCheckedMerges { // one for each parent after the first
				return list, ErrManyMerges
			}
			paths, err := mergePaths(ctx, repoPath, env, row[0], row[1:], dirs)
			if err != nil {
				return nil, err
			}
			for _, p := range paths {
				list = append(list, PathChange{Commit: row[0], Path: p})
			}
		}
	}
	return list, nil
}

// sameDirs says for which rows every commit has the same dirs.
func sameDirs(ctx context.Context, repoPath string, env []string, rows [][]string, dirs []string) ([]bool, error) {
	var in strings.Builder
	for _, row := range rows {
		for _, d := range dirs {
			for _, id := range row {
				in.WriteString(id + ":" + d + "\n")
			}
		}
	}
	out, err := Output(ctx, Cmd{RepoPath: repoPath, Env: env, Args: []string{"cat-file", "--batch-check=%(objectname)"},
		Stdin: strings.NewReader(in.String()), Timeout: historyTimeout})
	if err != nil {
		return nil, err
	}
	ids := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	same := make([]bool, len(rows))
	for i, row := range rows {
		same[i] = true
		for range dirs {
			if len(ids) < len(row) {
				return nil, errors.New("git cat-file: output cut short")
			}
			for j := range row {
				if strings.HasSuffix(ids[j], " missing") {
					ids[j] = ""
				}
				same[i] = same[i] && ids[j] == ids[0]
			}
			ids = ids[len(row):]
		}
	}
	return same, nil
}

// mergePaths lists what a merge commit has below dirs that the merge Git
// makes of its parents does not. More than two are merged one after the other,
// in their order: compared with the first alone, an old commit in its place
// would bring back its files.
func mergePaths(ctx context.Context, repoPath string, env []string, commit string, parents, dirs []string) ([]string, error) {
	ours, last := parents[0], len(parents)-1
	for i, theirs := range parents[1:] {
		res, err := plainMerge(ctx, repoPath, env, ours, theirs, "", "--allow-unrelated-histories")
		if err != nil {
			return nil, err
		}
		if i+1 == last {
			return strayPaths(ctx, repoPath, env, commit, res.Tree, ours, theirs, res.Conflicts, dirs)
		}
		stray, err := strayPaths(ctx, repoPath, env, res.Tree, res.Tree, ours, theirs, res.Conflicts, dirs)
		if err != nil || len(stray) > 0 {
			return stray, err
		}
		if ours, err = CommitTree(ctx, repoPath, append([]string{"GIT_AUTHOR_NAME=check", "GIT_AUTHOR_EMAIL=check", "GIT_COMMITTER_NAME=check",
			"GIT_COMMITTER_EMAIL=check"}, env...), res.Tree, []string{ours, theirs}, "check"); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// plainMerge is mergeTree without the .gitattributes of the repository. A line
// there has Git take one side of a conflict, or both, and call it a merge.
func plainMerge(ctx context.Context, repoPath string, env []string, ours, theirs, base string, flags ...string) (MergeResult, error) {
	const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	return mergeTree(ctx, repoPath, append([]string{"GIT_ATTR_SOURCE=" + emptyTree}, env...), ours, theirs, base, flags...)
}

// CarriedPaths lists the files below dirs that tree, the merge Git made of
// the commits ours and theirs (from base, when it is not empty), has from
// neither side as they are at their path: following a rename made by one side,
// Git carries there what the other changed elsewhere. A file both sides have
// may mix their changes, if they do not conflict.
func CarriedPaths(ctx context.Context, repoPath string, env []string, tree, ours, theirs, base string, dirs []string) ([]string, error) {
	res, err := plainMerge(ctx, repoPath, env, ours, theirs, base)
	if err != nil {
		return nil, err
	}
	return strayPaths(ctx, repoPath, env, tree, res.Tree, ours, theirs, res.Conflicts, dirs)
}

// strayPaths lists the files below dirs that tree has not as merged, that
// merged has from neither of the sides, or that are among conflicts: there Git
// leaves its marks or one of the versions, and somebody has to choose. A file
// may mix the sides otherwise.
func strayPaths(ctx context.Context, repoPath string, env []string, tree, merged, ours, theirs string, conflicts, dirs []string) ([]string, error) {
	files := map[string]map[string]string{}
	paths := map[string]bool{}
	for _, t := range []string{tree, merged, ours, theirs} {
		if files[t] != nil {
			continue
		}
		if err := ValidateObjectID(t); err != nil {
			return nil, err
		}
		out, err := Output(ctx, Cmd{RepoPath: repoPath, Env: env, Args: append([]string{"ls-tree", "-r", "-z", t, "--"}, dirs...),
			Timeout: historyTimeout})
		if err != nil {
			return nil, err
		}
		files[t] = map[string]string{}
		for line := range strings.SplitSeq(string(out), "\x00") {
			if entry, p, ok := strings.Cut(line, "\t"); ok {
				files[t][p], paths[p] = entry, true
			}
		}
	}
	var stray []string
	for p := range paths {
		m, a, b := files[merged][p], files[ours][p], files[theirs][p]
		conflict := slices.Contains(conflicts, p) || len(conflicts) >= MaxConflictFiles && a != b
		if files[tree][p] != m || conflict || m != a && m != b && (a == "" || b == "") {
			stray = append(stray, p)
		}
	}
	slices.Sort(stray)
	return stray, nil
}
