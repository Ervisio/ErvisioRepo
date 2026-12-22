package gitbrowse

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

const (
	// maxFileList bounds the paths of one Files answer.
	maxFileList = 100000
	// fileListCachePaths bounds the paths kept by fileListCache.
	fileListCachePaths = 400000
	// maxRefSegments bounds the path segments a ref name is looked for in.
	maxRefSegments = 32
)

// TypeMissing is the RefPath type of a path the ref does not have.
const TypeMissing = "missing"

// TreeLevels lists the directories from the root down to path: path itself
// when it is a directory, else the deepest directory that leads to it.
func (s *Service) TreeLevels(ctx context.Context, repo Repo, ref, path string) ([]Tree, error) {
	if err := git.ValidateTreePath(path); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	dirs := []string{""}
	if path != "" {
		parts := strings.Split(path, "/")
		for i := range parts {
			dirs = append(dirs, strings.Join(parts[:i+1], "/"))
		}
	}
	if row, cold := s.coldState(ctx, repo); cold {
		levels, err := s.coldLevels(ctx, row, repo, ref, dirs)
		if !errors.Is(err, errColdMiss) {
			return levels, err
		}
	}
	var levels []Tree
	err := s.read(ctx, repo, func(rp string) error {
		r, err := s.resolve(ctx, rp, repo, ref)
		if err != nil {
			return err
		}
		for _, dir := range dirs {
			if dir != "" && !hasDir(levels[len(levels)-1].Entries, dir) {
				return nil
			}
			entries, truncated, oid, err := s.listTree(ctx, rp, r.Commit, dir)
			if err != nil {
				return err
			}
			s.rememberListing(ctx, rp, repo.ID, r, dir, oid, entries, truncated)
			levels = append(levels, Tree{Ref: r, Path: dir, Entries: entries, Truncated: truncated, Readme: readmeOf(entries)})
		}
		return nil
	})
	return levels, err
}

// hasDir reports whether entries has the directory at path.
func hasDir(entries []Entry, path string) bool {
	return slices.ContainsFunc(entries, func(e Entry) bool { return e.Path == path && e.Type == TypeTree })
}

// RefPath is a "ref/path" of a GitHub style URL, split.
type RefPath struct {
	Ref  Resolved
	Path string
	Type string // TypeBlob, TypeTree or TypeMissing
}

// SplitRefPath splits value ("feature/x/docs/a.md") into the ref it starts
// with and the path in it. Ref names may contain slashes: git never has
// both "a" and "a/b" of a kind, so the longest name found is the ref; then
// "HEAD" (the default branch) and a commit id are tried. GitHub also writes
// the full name of the ref ("refs/heads/main/a.md").
func (s *Service) SplitRefPath(ctx context.Context, repo Repo, value string) (RefPath, error) {
	value = strings.Trim(value, "/")
	full := "" // refs/heads/ or refs/tags/ when value starts with it
	for _, kind := range []string{"refs/heads/", "refs/tags/"} {
		if short, ok := strings.CutPrefix(value, kind); ok {
			value, full = short, kind
		}
	}
	parts := strings.Split(value, "/")
	if parts[0] == "" {
		return RefPath{}, invalidf("empty ref")
	}
	var names []string // candidate ref names, the longest first
	for i := min(len(parts), maxRefSegments); i > 0; i-- {
		if n := strings.Join(parts[:i], "/"); git.ValidateBranchName(n) == nil {
			names = append(names, n)
		}
	}
	split := func(known func(ref string) bool) (ref, path string) {
		for _, n := range names {
			path = strings.TrimPrefix(value[len(n):], "/")
			branch, tag := known("refs/heads/"+n), known("refs/tags/"+n)
			switch {
			case full == "refs/tags/" && tag && branch:
				return full + n, path // the short name is the branch
			case branch && full != "refs/tags/", tag && full != "refs/heads/":
				return n, path
			}
		}
		ref = parts[0]
		if full == "" && ref == "HEAD" {
			ref = repo.DefaultBranch
		}
		return full + ref, strings.Join(parts[1:], "/")
	}
	if row, cold := s.coldState(ctx, repo); cold {
		res, err := s.coldSplit(ctx, row, repo, split)
		if !errors.Is(err, errColdMiss) {
			return res, err
		}
	}
	var res RefPath
	err := s.read(ctx, repo, func(rp string) error {
		found := map[string]bool{}
		if len(names) > 0 {
			args := []string{"for-each-ref", "--format=%(refname)"}
			for _, n := range names {
				args = append(args, "refs/heads/"+n, "refs/tags/"+n)
			}
			out, err := git.Run(ctx, rp, args...)
			if err != nil {
				return fmt.Errorf("list refs: %w", err)
			}
			for _, l := range strings.Fields(string(out)) {
				found[l] = true
			}
		}
		ref, path := split(func(n string) bool { return found[n] })
		if err := git.ValidateTreePath(path); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		r, err := s.resolve(ctx, rp, repo, ref)
		if err != nil {
			return err
		}
		res = RefPath{Ref: r, Path: path, Type: TypeTree}
		if path == "" {
			return nil
		}
		info, err := s.object(ctx, rp, r.Commit, path)
		switch {
		case errors.Is(err, ErrNotFound):
			res.Type = TypeMissing
		case err != nil:
			return err
		case info.Type == "blob":
			res.Type = TypeBlob
		case info.Type != "tree":
			res.Type = TypeMissing // a submodule has no page
		}
		return nil
	})
	return res, err
}

// FileList is the paths of every file of a ref.
type FileList struct {
	Ref       Resolved
	Paths     []string
	Truncated bool
}

// Files lists the paths of every file and symlink of ref.
func (s *Service) Files(ctx context.Context, repo Repo, ref string) (FileList, error) {
	var list FileList
	err := s.read(ctx, repo, func(rp string) error {
		r, err := s.resolve(ctx, rp, repo, ref)
		if err != nil {
			return err
		}
		list.Ref = r
		key := fileListKey{repo: repo.ID, commit: r.Commit}
		if c, ok := s.files.get(key); ok {
			list.Paths, list.Truncated = c.Paths, c.Truncated
			return nil
		}
		list.Paths, list.Truncated, err = filePaths(ctx, rp, r.Commit)
		if err == nil {
			s.files.put(key, list)
		}
		return err
	})
	return list, err
}

func filePaths(ctx context.Context, rp, commit string) ([]string, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	st, err := startStream(ctx, rp, readTimeout, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return nil, false, fmt.Errorf("list tree: %w", err)
	}
	var paths []string
	truncated := false
	br := bufio.NewReader(st)
	var rerr error
	for {
		rec, err := br.ReadString(0)
		// <mode> <type> <oid>\t<path>; "commit" is a submodule.
		if meta, name, ok := strings.Cut(strings.TrimSuffix(rec, "\x00"), "\t"); ok && !strings.Contains(meta, " commit ") {
			if len(paths) >= maxFileList {
				truncated = true
				cancel()
				break
			}
			paths = append(paths, name)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				rerr = err
			}
			break
		}
	}
	werr := st.Close()
	if truncated {
		return paths, true, nil
	}
	if err := errors.Join(rerr, werr); err != nil {
		return nil, false, fmt.Errorf("list tree: %w", err)
	}
	return paths, false, nil
}

type fileListKey struct {
	repo   uuid.UUID
	commit string
}

// fileListCache keeps the last file lists, bounded by their total paths;
// commits are immutable, so an entry never goes stale.
type fileListCache struct {
	mu    sync.Mutex
	items map[fileListKey]FileList
	order []fileListKey
	paths int
}

func (c *fileListCache) get(k fileListKey) (FileList, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.items[k]
	return l, ok
}

func (c *fileListCache) put(k fileListKey, l FileList) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[k]; ok {
		return
	}
	if c.items == nil {
		c.items = map[fileListKey]FileList{}
	}
	c.items[k] = l
	c.order = append(c.order, k)
	c.paths += len(l.Paths)
	for c.paths > fileListCachePaths && len(c.order) > 1 {
		c.paths -= len(c.items[c.order[0]].Paths)
		delete(c.items, c.order[0])
		c.order = c.order[1:]
	}
}
