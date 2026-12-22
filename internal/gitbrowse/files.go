package gitbrowse

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// MaxFileList bounds a page of FileList.
const MaxFileList = 10000

// FileListQuery selects the files of FileList.
type FileListQuery struct {
	Ref  string
	Path string // directory; empty = the root
	Glob string // see pathGlob, relative to Path
	// Depth, when set, lists the directories at that depth instead of what
	// they contain (left out with a glob).
	Depth         int
	Offset, Limit int
}

// FileListEntry is a file, or a directory at the depth limit.
type FileListEntry struct {
	Path string
	Type string
	Size int64 // blobs and symlinks only; -1 otherwise
	// Files is how many files a directory contains.
	Files int
}

// FileList is a flat listing of a tree.
type FileList struct {
	Ref     Resolved
	Path    string
	Items   []FileListEntry
	Total   int
	HasMore bool
}

// FileList lists the files of a ref at any depth, in path order.
func (s *Service) FileList(ctx context.Context, repo Repo, q FileListQuery) (FileList, error) {
	out := FileList{Path: q.Path}
	if err := git.ValidateTreePath(q.Path); err != nil {
		return out, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	glob, err := parseGlob(q.Glob)
	if err != nil {
		return out, err
	}
	match := glob.matcher()
	offset, limit := max(q.Offset, 0), q.Limit
	if limit <= 0 || limit > MaxFileList {
		limit = MaxFileList
	}
	err = s.read(ctx, repo, func(rp string) error {
		r, err := s.resolve(ctx, rp, repo, q.Ref)
		if err != nil {
			return err
		}
		out.Ref = r
		info, err := s.object(ctx, rp, r.Commit, q.Path)
		if err != nil {
			return err
		}
		if info.Type != "tree" {
			return invalidf("%q is not a directory", q.Path)
		}
		st, err := startStream(ctx, rp, readTimeout, "ls-tree", "-r", "-z", "--long", info.OID)
		if err != nil {
			return fmt.Errorf("list files: %w", err)
		}
		prefix := ""
		if q.Path != "" {
			prefix = q.Path + "/"
		}
		// add returns the index of the new item, -1 outside the page.
		add := func(e FileListEntry) int {
			out.Total++
			if out.Total <= offset || len(out.Items) >= limit {
				return -1
			}
			e.Path = prefix + e.Path
			out.Items = append(out.Items, e)
			return len(out.Items) - 1
		}
		dir, dirItem := "", -1 // directory at the depth limit being counted
		sc := bufio.NewScanner(st)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		sc.Split(splitNUL)
		for sc.Scan() {
			e, ok := parseLongEntry(sc.Text())
			if !ok {
				continue
			}
			if q.Depth > 0 {
				if d, deep := cutDepth(e.Path, q.Depth); deep {
					switch {
					case !glob.empty():
					case d != dir:
						dir, dirItem = d, add(FileListEntry{Path: d, Type: TypeTree, Size: -1, Files: 1})
					case dirItem >= 0:
						out.Items[dirItem].Files++
					}
					continue
				}
			}
			if match(e.Path) {
				add(e)
			}
		}
		serr := sc.Err()
		if err := st.Close(); err != nil && serr == nil {
			serr = err
		}
		if serr != nil {
			return fmt.Errorf("list files: %w", serr)
		}
		out.HasMore = out.Total > offset+len(out.Items)
		return nil
	})
	return out, err
}

// cutDepth returns the directory at depth levels that contains p, and
// whether p is below it.
func cutDepth(p string, depth int) (string, bool) {
	for i := range len(p) {
		if p[i] != '/' {
			continue
		}
		if depth--; depth == 0 {
			return p[:i], true
		}
	}
	return p, false
}

// parseLongEntry parses "<mode> <type> <oid> <size>\t<path>".
func parseLongEntry(rec string) (FileListEntry, bool) {
	meta, name, ok := strings.Cut(rec, "\t")
	f := strings.Fields(meta)
	if !ok || len(f) != 4 {
		return FileListEntry{}, false
	}
	e := FileListEntry{Path: name, Type: TypeBlob, Size: -1}
	switch {
	case f[1] == "commit":
		e.Type = TypeSubmodule
	case f[1] == "tree":
		e.Type = TypeTree
	case f[0] == "120000":
		e.Type = TypeSymlink
	}
	if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
		e.Size = n
	}
	return e, true
}
