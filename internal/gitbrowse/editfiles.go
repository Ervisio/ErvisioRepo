package gitbrowse

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// MaxTextEdits bounds the replacements of one file.
const MaxTextEdits = 200

// TextEdit replaces Old, which must occur once in the text unless All is
// set, with New.
type TextEdit struct {
	Old, New string
	All      bool
}

// prepareChanges checks every change against the parent commit and works out
// the content to store. OpWrite becomes OpCreate or OpUpdate.
func (s *Service) prepareChanges(ctx context.Context, rp, parent string, changes []FileEdit) error {
	entries, err := entriesAt(ctx, rp, parent, changes)
	if err != nil {
		return err
	}
	written, gone := map[string]bool{}, map[string]bool{}
	for i := range changes {
		switch c := &changes[i]; c.Op {
		case OpDelete:
			gone[c.Path] = true
		case OpMove:
			gone[c.From] = true
			written[c.Path] = true
		default:
			written[c.Path] = true
		}
	}
	for i := range changes {
		c := &changes[i]
		c.cur = entries[c.source()]
		if dir := movedAbove(c.source(), changes, entries); dir != "" && c.cur.oid != "" {
			return invalidf("%q moves with %q: change it in another commit", c.source(), dir)
		}
		if c.Op == OpWrite {
			c.Op = OpUpdate
			if c.cur.oid == "" {
				c.Op = OpCreate
			}
		}
		if err := checkEntry(c, entries, gone); err != nil {
			return err
		}
		if c.Op != OpDelete {
			if err := checkParents(c.Path, entries, written, gone); err != nil {
				return err
			}
		}
		if err := s.fillBlob(ctx, rp, c); err != nil {
			return err
		}
	}
	return nil
}

// entriesAt returns the entries of the paths of changes and of the
// directories that lead to them, by path, with one ls-tree.
func entriesAt(ctx context.Context, rp, parent string, changes []FileEdit) (map[string]treeEntry, error) {
	out := map[string]treeEntry{}
	if parent == "" {
		return out, nil
	}
	args := []string{"ls-tree", "-t", "-z", parent, "--"}
	seen := map[string]bool{}
	add := func(p string) {
		for p != "" && !seen[p] {
			seen[p] = true
			args = append(args, p)
			p = p[:max(strings.LastIndexByte(p, '/'), 0)]
		}
	}
	for i := range changes {
		add(changes[i].Path)
		add(changes[i].source())
	}
	list, err := run(ctx, rp, editTimeout, args...)
	if err != nil {
		return nil, fmt.Errorf("read tree: %w", err)
	}
	for _, line := range strings.Split(string(list), "\x00") {
		if e, ok := parseTreeLine(line); ok {
			out[e.name] = e
		}
	}
	return out, nil
}

// checkEntry checks the current state of what the change starts from, and
// that the path it creates is free.
func checkEntry(c *FileEdit, entries map[string]treeEntry, gone map[string]bool) error {
	if c.Op == OpCreate || c.Op == OpMove {
		if entries[c.Path].oid != "" && !gone[c.Path] {
			return fmt.Errorf("%w: %q already exists", ErrConflict, c.Path)
		}
	}
	if c.Op == OpCreate {
		c.cur = treeEntry{mode: "100644"}
		return nil
	}
	if c.cur.oid == "" {
		return notFoundf("path %q", c.source())
	}
	if c.ExpectedOID != "" && c.ExpectedOID != c.cur.oid {
		return fmt.Errorf("%w: %q changed since it was opened", ErrConflict, c.source())
	}
	regular := c.cur.typ == "blob" && (c.cur.mode == "100644" || c.cur.mode == "100755")
	switch {
	case regular:
	case c.Op == OpDelete && c.cur.typ == "blob": // a symlink
	case c.Op == OpMove && len(c.Edits) == 0: // a symlink, a submodule or a directory
	default:
		return invalidf("%q is not a regular file", c.source())
	}
	return nil
}

// movedAbove returns the directory above p that one of changes moves, ""
// when none does.
func movedAbove(p string, changes []FileEdit, entries map[string]treeEntry) string {
	for i := range changes {
		if c := &changes[i]; c.Op == OpMove && strings.HasPrefix(p, c.From+"/") && entries[c.From].typ == "tree" {
			return c.From
		}
	}
	return ""
}

// checkParents refuses a path below something that is, or becomes, a file.
func checkParents(p string, entries map[string]treeEntry, written, gone map[string]bool) error {
	for i := strings.LastIndexByte(p, '/'); i > 0; i = strings.LastIndexByte(p[:i], '/') {
		dir := p[:i]
		if e := entries[dir]; written[dir] || e.oid != "" && e.typ != "tree" && !gone[dir] {
			return invalidf("%q is not a directory", dir)
		}
	}
	return nil
}

// fillBlob sets the content the change stores.
func (s *Service) fillBlob(ctx context.Context, rp string, c *FileEdit) error {
	switch {
	case c.Op == OpCreate, c.Op == OpUpdate:
		c.blob = c.Content
		if c.blob == nil {
			c.blob = []byte{}
		}
		return nil
	case len(c.Edits) == 0:
		return nil
	}
	_, data, err := s.cat.Object(ctx, rp, c.cur.oid, s.o.MaxEditSize)
	if errors.Is(err, git.ErrObjectTooLarge) {
		return fmt.Errorf("%w: %q exceeds %d bytes; use git", ErrTooLarge, c.source(), s.o.MaxEditSize)
	}
	if err != nil {
		return fmt.Errorf("read blob: %w", err)
	}
	if IsBinary(data) {
		return invalidf("%q is a binary file", c.source())
	}
	text, err := applyEdits(c.source(), string(data), c.Edits)
	if err != nil {
		return err
	}
	if int64(len(text)) > s.o.MaxEditSize {
		return fmt.Errorf("%w: %q would exceed %d bytes; use git or Git LFS", ErrTooLarge, c.Path, s.o.MaxEditSize)
	}
	c.blob = []byte(text)
	return nil
}

// treeUpdates stores the new blobs and returns the tree changes.
func (s *Service) treeUpdates(ctx context.Context, rp, parent string, changes []FileEdit) ([]git.TreeUpdate, error) {
	if err := writeBlobs(ctx, rp, changes); err != nil {
		return nil, err
	}
	var out []git.TreeUpdate
	for i := range changes {
		c := &changes[i]
		switch {
		case c.Op == OpDelete:
			out = append(out, git.TreeUpdate{Path: c.Path})
		case c.Op == OpMove && c.cur.typ == "tree":
			moved, err := moveDir(ctx, rp, parent, c.From, c.Path)
			if err != nil {
				return nil, err
			}
			out = append(out, moved...)
		default:
			if c.Op == OpMove {
				out = append(out, git.TreeUpdate{Path: c.From})
			}
			if c.oid == "" {
				c.oid = c.cur.oid // moved as it is
			}
			out = append(out, git.TreeUpdate{Path: c.Path, Mode: c.cur.mode, OID: c.oid})
		}
	}
	return out, nil
}

// writeBlobs stores the blobs of changes, a few at once, and sets their ids.
func writeBlobs(ctx context.Context, rp string, changes []FileEdit) error {
	errs := make([]error, len(changes))
	slots := make(chan struct{}, blobWriters)
	var wg sync.WaitGroup
	for i := range changes {
		if changes[i].blob == nil {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			changes[i].oid, errs[i] = gitIn(ctx, rp, changes[i].blob, nil, "hash-object", "-w", "--stdin")
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("write blob: %w", err)
	}
	return nil
}

// moveDir returns the changes that move every file of a directory.
func moveDir(ctx context.Context, rp, parent, from, to string) ([]git.TreeUpdate, error) {
	list, err := run(ctx, rp, editTimeout, "ls-tree", "-r", "-z", parent+":"+from)
	if err != nil {
		return nil, fmt.Errorf("read tree: %w", err)
	}
	var out []git.TreeUpdate
	for _, line := range strings.Split(string(list), "\x00") {
		e, ok := parseTreeLine(line)
		if !ok {
			continue
		}
		if len(out) >= 2*maxMoveFiles {
			return nil, fmt.Errorf("%w: %q has more than %d files; use git", ErrTooLarge, from, maxMoveFiles)
		}
		out = append(out, git.TreeUpdate{Path: from + "/" + e.name},
			git.TreeUpdate{Path: to + "/" + e.name, Mode: e.mode, OID: e.oid})
	}
	return out, nil
}

// applyEdits applies the edits in order to the text of path.
func applyEdits(path, text string, edits []TextEdit) (string, error) {
	if len(edits) > MaxTextEdits {
		return "", invalidf("%q: at most %d edits per file", path, MaxTextEdits)
	}
	crlf := strings.Contains(text, "\r\n")
	for i, e := range edits {
		if e.Old == "" {
			return "", invalidf("%q: edit %d has no old text", path, i+1)
		}
		n := strings.Count(text, e.Old)
		if n == 0 && crlf && !strings.Contains(e.Old, "\r") {
			// The caller sees plain line breaks: match those of the file.
			e.Old = strings.ReplaceAll(e.Old, "\n", "\r\n")
			e.New = strings.ReplaceAll(strings.ReplaceAll(e.New, "\r\n", "\n"), "\n", "\r\n")
			n = strings.Count(text, e.Old)
		}
		switch {
		case n == 0:
			return "", invalidf("%q: the old text of edit %d was not found%s", path, i+1, nearHint(text, e.Old))
		case n > 1 && !e.All:
			return "", invalidf("%q: the old text of edit %d occurs %d times (lines %s); add lines around it or replace all",
				path, i+1, n, occurrences(text, e.Old))
		}
		text = strings.ReplaceAll(text, e.Old, e.New)
	}
	return text, nil
}

// nearHint says where the first line of old is, ignoring the indentation.
func nearHint(text, old string) string {
	want := ""
	for l := range strings.Lines(old) {
		if want = strings.TrimSpace(l); want != "" {
			break
		}
	}
	if want == "" {
		return ""
	}
	n := 0
	for l := range strings.Lines(text) {
		n++
		if strings.TrimSpace(l) == want {
			return fmt.Sprintf("; its first line is similar to line %d: check the spaces and the lines after it", n)
		}
	}
	return ""
}

// occurrences lists the first lines where old starts.
func occurrences(text, old string) string {
	var out []string
	pos, line := 0, 1
	for len(out) < 5 {
		i := strings.Index(text[pos:], old)
		if i < 0 {
			return strings.Join(out, ", ")
		}
		line += strings.Count(text[pos:pos+i], "\n")
		out = append(out, strconv.Itoa(line))
		line += strings.Count(old, "\n")
		pos += i + len(old)
	}
	return strings.Join(append(out, "..."), ", ")
}
