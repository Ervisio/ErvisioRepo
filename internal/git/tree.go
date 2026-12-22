package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TreeUpdate sets the entry at Path of a tree, or removes it when OID is
// empty.
type TreeUpdate struct {
	Path string
	Mode string // e.g. "100644"
	OID  string
}

// UpdateTree applies updates to the tree base (a tree-ish, "" = empty) and
// returns the id of the new tree. It uses a temporary index inside the
// repository, so the number of git processes does not depend on the number of
// updates. Removals are applied first; empty directories disappear.
func UpdateTree(ctx context.Context, repoPath, base string, updates []TreeUpdate, timeout time.Duration) (string, error) {
	dir, err := os.MkdirTemp(repoPath, "tmp-index-")
	if err != nil {
		return "", fmt.Errorf("create index: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	step := func(stdin []byte, args ...string) (string, error) {
		var out bytes.Buffer
		err := Exec(ctx, Cmd{RepoPath: repoPath, Args: args, Env: env, Stdin: bytes.NewReader(stdin), Stdout: &out, Timeout: timeout})
		return strings.TrimSpace(out.String()), err
	}
	if base != "" {
		if _, err := step(nil, "read-tree", base); err != nil {
			return "", err
		}
	}
	var in bytes.Buffer
	for _, u := range updates {
		if u.OID == "" {
			// The id is ignored, but must be a valid one: it is as long as
			// those of the repository.
			fmt.Fprintf(&in, "0 %s\t%s\x00", strings.Repeat("0", oidLen(updates, base)), u.Path)
		}
	}
	for _, u := range updates {
		if u.OID != "" {
			fmt.Fprintf(&in, "%s %s\t%s\x00", u.Mode, u.OID, u.Path)
		}
	}
	if _, err := step(in.Bytes(), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	return step(nil, "write-tree")
}

// oidLen is the length of the object ids of the repository: 40 unless the
// updates or the base show SHA-256 ids.
func oidLen(updates []TreeUpdate, base string) int {
	for _, u := range updates {
		if len(u.OID) == 64 {
			return 64
		}
	}
	if len(base) >= 64 {
		return 64
	}
	return 40
}
