package gitbrowse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// Limits of a patch page.
const (
	DefaultPatchBytes = 64 << 10
	MaxPatchBytes     = 1 << 20
	DefaultPatchFiles = 300
	MaxPatchFiles     = 1000
	// MaxPatchPaths bounds the path filter.
	MaxPatchPaths = 100
)

// PatchQuery selects a page of the changes from Base to Head.
type PatchQuery struct {
	// Base is empty for the first parent of Head (nothing for a root
	// commit).
	Base, Head string
	Paths      []string // literal files or directories; none = everything
	// StatOnly lists the files instead of the patch.
	StatOnly bool
	// Cursor is the Next of the previous page.
	Cursor int64
	// Limit is in bytes of patch, or in files with StatOnly.
	Limit int
}

// PatchPage is a page of a unified patch, exactly as git writes it: the
// pages joined are the whole patch.
type PatchPage struct {
	Base, Head string // commit ids; Base is empty for a root commit
	// Files, Additions and Deletions count the whole change (first page and
	// StatOnly).
	Files, Additions, Deletions int
	Items                       []FileChange // StatOnly
	Patch                       []byte
	Next                        int64 // 0 on the last page
}

// Patch returns a page of the changes between two refs. Unlike Diff nothing
// is left out: a page ends at a line and Next continues from there.
func (s *Service) Patch(ctx context.Context, repo Repo, q PatchQuery) (PatchPage, error) {
	var out PatchPage
	if len(q.Paths) > MaxPatchPaths {
		return out, invalidf("give at most %d paths", MaxPatchPaths)
	}
	for _, p := range q.Paths {
		if err := git.ValidateTreePath(p); err != nil {
			return out, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	if q.Cursor < 0 {
		return out, invalidf("invalid cursor")
	}
	err := s.read(ctx, repo, func(rp string) error {
		head, err := s.resolve(ctx, rp, repo, q.Head)
		if err != nil {
			return err
		}
		out.Head = head.Commit
		if q.Base != "" {
			base, err := s.resolve(ctx, rp, repo, q.Base)
			if err != nil {
				return err
			}
			out.Base = base.Commit
		} else if out.Base, err = firstParent(ctx, rp, head.Commit); err != nil {
			return err
		}
		revs := []string{out.Base, out.Head}
		if out.Base == "" {
			revs = []string{"--root", "--no-commit-id", out.Head}
		}
		if len(q.Paths) > 0 {
			revs = append(revs, "--")
			for _, p := range q.Paths {
				revs = append(revs, ":(literal)"+strings.TrimSuffix(p, "/"))
			}
		}
		if q.StatOnly || q.Cursor == 0 {
			files, err := changedFiles(ctx, rp, revs...)
			if err != nil {
				return err
			}
			out.Files = len(files)
			for _, f := range files {
				out.Additions += f.Additions
				out.Deletions += f.Deletions
			}
			if q.StatOnly {
				limit := q.Limit
				if limit <= 0 {
					limit = DefaultPatchFiles
				}
				from := int(min(q.Cursor, int64(len(files))))
				to := min(from+min(limit, MaxPatchFiles), len(files))
				out.Items = files[from:to]
				if to < len(files) {
					out.Next = int64(to)
				}
				return nil
			}
		}
		limit := q.Limit
		if limit <= 0 {
			limit = DefaultPatchBytes
		}
		return out.read(ctx, rp, q.Cursor, min(limit, MaxPatchBytes), revs)
	})
	return out, err
}

// read fills the page of at most limit bytes that starts at cursor.
func (p *PatchPage) read(ctx context.Context, rp string, cursor int64, limit int, revs []string) error {
	args := append([]string{"-c", "core.quotepath=false", "diff-tree", "-r", "-p", "-M", "--no-color"}, revs...)
	st, err := startStream(ctx, rp, readTimeout, args...)
	if err != nil {
		return fmt.Errorf("patch: %w", err)
	}
	_, err = io.CopyN(io.Discard, st, cursor)
	var buf []byte
	if err == nil {
		buf, err = io.ReadAll(io.LimitReader(st, int64(limit)+1))
	}
	if len(buf) > limit {
		_ = st.Close() // git is stopped: the page is full
		cut := bytes.LastIndexByte(buf[:limit], '\n') + 1
		if cut == 0 {
			// One line longer than the page.
			for cut = limit; cut > 1 && !utf8.RuneStart(buf[cut]); cut-- { //nolint:revive // moves to a rune boundary
			}
		}
		p.Patch, p.Next = buf[:cut], cursor+int64(cut)
		return nil
	}
	if cerr := st.Close(); cerr != nil {
		return fmt.Errorf("patch: %w", cerr)
	}
	if errors.Is(err, io.EOF) {
		return invalidf("the cursor is past the end of the patch")
	}
	if err != nil {
		return fmt.Errorf("patch: %w", err)
	}
	p.Patch = buf
	return nil
}

// firstParent returns the first parent of a commit, "" for a root commit.
func firstParent(ctx context.Context, rp, commit string) (string, error) {
	out, err := run(ctx, rp, readTimeout, "rev-parse", "--verify", "--quiet", commit+"^1")
	if exitCode(err) == 1 || exitCode(err) == 128 {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read parent: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
