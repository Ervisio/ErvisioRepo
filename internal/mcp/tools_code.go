package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/url"
	pathpkg "path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Limits of the code tools.
const (
	maxReadFiles   = 20
	treePage       = 1500
	defaultMatches = 100
	maxMatches     = 200
	statPage       = 300
	listedCommits  = 100
)

// Tools that read code.
func codeTools() []*tool {
	patchProps := map[string]any{
		"paths":     pStrs("Only these files or directories"),
		"stat_only": pBool("List the files with line counts only"),
		"cursor":    pStr("next_cursor of the previous page (same other arguments)"),
	}
	return []*tool{
		{name: "list_tree", title: "List files", method: http.MethodGet, route: "/repos/{owner}/{name}/tree",
			desc: "Files of a directory; with recursive, glob or depth, every matching file below it as a list of paths.",
			props: props(repoProps, map[string]any{"ref": propRef, "path": pStr("Directory (default: the root)"),
				"recursive": pBool("All levels"), "glob": pStr(`e.g. "*.{ts,tsx}", "src/**/*.go,!vendor" (implies recursive)`),
				"depth": pInt("Levels to list; deeper directories show their file count"), "page": propPage}),
			required: []string{"repo"}, run: listTree},
		{name: "read_file", title: "Read a file", method: http.MethodGet, route: "/repos/{owner}/{name}/blob",
			desc: "Text of a file, or of some lines of it, with the sha needed to change it. Large files come in pages " +
				"(next: start_line). Images are returned as images.",
			props: props(repoProps, map[string]any{"ref": propRef, "path": pStr(""),
				"start_line": pInt("First line, from 1"), "end_line": pInt("Last line")}),
			required: []string{"repo", "path"}, fix: fixLineLimit, run: readFile},
		{name: "read_files", title: "Read several files", method: http.MethodGet, route: "/repos/{owner}/{name}/blobs",
			desc: "Text of up to 20 files or line ranges in one call.",
			props: props(repoProps, map[string]any{"ref": propRef,
				"paths": pStrs(`File paths, each optionally with lines: "main.go", "lib/a.go:10-80"`)}),
			required: []string{"repo", "paths"}, run: readFiles},
		{name: "search_code", title: "Search code", method: http.MethodGet, route: "/repos/{owner}/{name}/search/code",
			desc: "Search the files of a repository, or of every one the connection covers, for a text or a regular expression.",
			props: props(map[string]any{"repo": pStr("owner/name; all repositories if omitted"),
				"owner": pStr("Without repo: only those of this user or organization"), "query": pStr("Text to find"), "ref": propRef,
				"path": pStr("Only under this directory"), "glob": pStr(`Only these files, e.g. "*.go,!*_test.go"`),
				"regexp": pBool("query is an extended regular expression"), "ignore_case": pBool(""),
				"context": pInt("Lines around each match (0-10)"), "limit": pInt("Matches per page, up to 200 (default 100)"),
				"offset": pInt("Matches to skip; without repo, repositories to skip")}),
			required: []string{"query"}, fix: joinOwner, run: searchCode},
		{name: "repo_overview", title: "Repository overview", method: http.MethodGet, route: "/repos/{owner}/{name}/tree/files",
			desc: "First look at a repository in one call: details, languages, directories, README, agent instructions, " +
				"latest runs and release.",
			props: props(repoProps, map[string]any{"ref": propRef}), required: []string{"repo"}, run: repoOverview},
		{name: "list_commits", title: "List commits", method: http.MethodGet, route: "/repos/{owner}/{name}/commits",
			desc:     "History of a ref, newest first.",
			props:    props(repoProps, pageProps, map[string]any{"ref": propRef, "path": pStr("Only commits that touch this path")}),
			required: []string{"repo"}, run: listCommits},
		{name: "get_commit", title: "Get a commit", method: http.MethodGet, route: "/repos/{owner}/{name}/commits/{sha}",
			desc:     "A commit with its message and unified patch, in pages.",
			props:    props(repoProps, patchProps, map[string]any{"sha": pStr("Commit SHA, branch or tag")}),
			required: []string{"repo", "sha"}, run: getCommit},
		{name: "compare", title: "Compare refs", method: http.MethodGet, route: "/repos/{owner}/{name}/compare",
			desc: "Commits of head missing from base and the unified patch from their merge base, in pages.",
			props: props(repoProps, patchProps, map[string]any{"base": pStr("Branch, tag or SHA"),
				"head": pStr("Branch, tag or SHA")}),
			required: []string{"repo", "base", "head"}, run: compareRefs},
	}
}

// fixLineLimit turns the offset/limit pair other file tools use into lines.
func fixLineLimit(a args) {
	if !a.has("limit") || a.has("end_line") {
		return
	}
	n, err := a.int("limit", 0)
	if err != nil || n <= 0 {
		return
	}
	first := int64(1)
	for _, k := range []string{"start_line", "offset", "startLine"} {
		if v, err := a.int(k, 0); err == nil && v > 0 {
			first = v
			break
		}
	}
	delete(a, "limit")
	if v, err := a.int("offset", -1); err == nil && v == 0 {
		delete(a, "offset")
	}
	a["end_line"] = json.Number(strconv.FormatInt(first+n-1, 10))
}

// treePath is a path as people and models write it ("/src/", "./src", "."),
// in the form of the API: "" is the root.
func treePath(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimLeft(p[2:], "/")
	}
	if p == "." {
		return ""
	}
	return p
}

// setPath copies the path argument into a query.
func setPath(q url.Values, a args) {
	if p := treePath(a.str("path")); p != "" {
		q.Set("path", p)
	}
}

func listTree(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	setq(q, a, "ref")
	setPath(q, a)
	if a.str("recursive") == "true" || a.str("glob") != "" || a.has("depth") {
		setq(q, a, "glob", "depth")
		return c.fileList(a, owner, name, q)
	}
	r, err := c.do(http.MethodGet, path("repos", owner, name, "tree"), q, nil)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	if err != nil {
		return nil, err
	}
	m := asMap(v)
	entries, _ := m["entries"].([]any)
	out := map[string]any{"path": m["path"], "ref": refName(m["ref"]),
		"entries": pick(entries, "name", "path", "type", "size")}
	if m["truncated"] == true {
		out["truncated"] = true
		out["notice"] = "more entries than shown; use recursive or glob, which have pages"
	}
	return out, nil
}

// fileListPage is the answer of GET /tree/files.
type fileListPage struct {
	Ref struct {
		Name   string `json:"name"`
		Commit string `json:"commit"`
	} `json:"ref"`
	Items []struct {
		Path  string `json:"path"`
		Type  string `json:"type"`
		Files int    `json:"files"`
	} `json:"items"`
	Total   int  `json:"total"`
	HasMore bool `json:"hasMore"`
}

func (p *fileListPage) lines() string {
	var b strings.Builder
	for _, e := range p.Items {
		b.WriteString(e.Path)
		switch e.Type {
		case "tree":
			fmt.Fprintf(&b, "/ (%d files)", e.Files)
		case "symlink", "submodule":
			b.WriteString(" (" + e.Type + ")")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (c *call) fileList(a args, owner, name string, q url.Values) (any, error) {
	page, err := a.int("page", 1)
	if err != nil {
		return nil, err
	}
	page = max(page, 1)
	q.Set("offset", strconv.FormatInt((page-1)*treePage, 10))
	q.Set("limit", strconv.Itoa(treePage))
	var list fileListPage
	if err := c.get(path("repos", owner, name, "tree", "files"), q, &list); err != nil {
		return nil, err
	}
	h := (&header{}).add("ref", shortRef(list.Ref.Name)).add("commit", list.Ref.Commit)
	h.line("entries: %d of %d", len(list.Items), list.Total)
	if list.HasMore {
		h.line("next: page=%d", page+1)
	}
	o := &output{}
	o.text(h.String())
	o.text(list.lines())
	return o, nil
}

func refName(v any) any {
	if m, ok := v.(map[string]any); ok {
		return pick(m, "name", "commit")
	}
	return v
}

// shortRef drops refs/heads/ and refs/tags/.
func shortRef(name string) string {
	return strings.TrimPrefix(strings.TrimPrefix(name, "refs/heads/"), "refs/tags/")
}

// ---- files ----

// blobPart is a file of GET /blobs.
type blobPart struct {
	Path        string          `json:"path"`
	Oid         string          `json:"oid"`
	Size        int64           `json:"size"`
	Binary      bool            `json:"binary"`
	ContentType string          `json:"contentType"`
	Lfs         json.RawMessage `json:"lfs"`
	Content     *string         `json:"content"`
	StartLine   int             `json:"startLine"`
	EndLine     int             `json:"endLine"`
	TotalLines  int             `json:"totalLines"`
	NextLine    int             `json:"nextLine"`
	LineCut     bool            `json:"lineCut"`
	Error       string          `json:"error"`
}

func (p *blobPart) isLFS() bool { return len(p.Lfs) > 0 && string(p.Lfs) != "null" }

// describe writes the lines of p that say what follows.
func (p *blobPart) describe(h *header, next func(line int) string) {
	h.add("sha", p.Oid)
	switch {
	case p.isLFS():
		h.line("size: %d (Git LFS pointer; the content is not in Git)", p.Size)
	case p.Binary:
		h.line("size: %d (binary, %s; content not shown)", p.Size, p.ContentType)
	case p.TotalLines == 0:
		h.line("lines: 0 (empty file)")
	case p.StartLine == 0 && p.NextLine == 0:
		h.line("lines: none in this range; the file has %d", p.TotalLines)
	case p.StartLine == 0:
		h.line("lines: 0 of %d (the page is full)", p.TotalLines)
	default:
		h.line("lines: %d-%d of %d", p.StartLine, p.EndLine, p.TotalLines)
	}
	if p.LineCut {
		h.line("notice: line %d is too long and was cut", p.EndLine)
	}
	if p.NextLine > 0 {
		h.add("next", next(p.NextLine))
	}
}

// blobs reads file parts; lines[i] is the range of paths[i].
func (c *call) blobs(owner, name, ref string, paths, lines []string, maxBytes int) (commit, refName string, files []blobPart, err error) {
	q := url.Values{"path": paths, "lines": lines, "maxBytes": {strconv.Itoa(maxBytes)}}
	if ref != "" {
		q.Set("ref", ref)
	}
	var out struct {
		Ref struct {
			Name   string `json:"name"`
			Commit string `json:"commit"`
		} `json:"ref"`
		Files []blobPart `json:"files"`
	}
	if err := c.get(path("repos", owner, name, "blobs"), q, &out); err != nil {
		return "", "", nil, err
	}
	if len(out.Files) != len(paths) {
		return "", "", nil, errors.New("the API answered fewer files than asked for")
	}
	return out.Ref.Commit, shortRef(out.Ref.Name), out.Files, nil
}

func readFile(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	p, err := a.need("path")
	if err != nil {
		return nil, err
	}
	p = treePath(p)
	from, err := a.int("start_line", 0)
	if err != nil {
		return nil, err
	}
	to, err := a.int("end_line", 0)
	if err != nil {
		return nil, err
	}
	if from < 0 || to < 0 || to > 0 && from > to {
		return nil, errors.New("start_line and end_line must be positive, in this order")
	}
	commit, ref, files, err := c.blobs(owner, name, a.str("ref"), []string{p}, []string{lineRange(from, to)}, pageBytes)
	if err != nil {
		return nil, err
	}
	f := &files[0]
	if f.Error != "" {
		return nil, errors.New(f.Error)
	}
	h := (&header{}).add("path", f.Path).add("ref", ref).add("commit", commit)
	o := &output{}
	if mime := imageType(f.Path); mime != "" && (f.Binary || f.isLFS()) {
		return c.readImage(o, h, f, mime, owner, name, commit)
	}
	f.describe(h, func(line int) string {
		if to > 0 {
			return fmt.Sprintf("start_line=%d, end_line=%d", line, to)
		}
		return fmt.Sprintf("start_line=%d", line)
	})
	o.text(h.String())
	if f.Content != nil {
		o.text(*f.Content)
	}
	return o, nil
}

func lineRange(from, to int64) string {
	if from == 0 && to == 0 {
		return ""
	}
	s := strconv.FormatInt(max(from, 1), 10) + "-"
	if to > 0 {
		s += strconv.FormatInt(to, 10)
	}
	return s
}

// imageTypes are the images models can look at.
var imageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// imageType is the one the name of a file suggests, "" for the others.
func imageType(p string) string {
	switch strings.ToLower(pathpkg.Ext(p)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// readImage adds the image f (resolved through Git LFS) to the answer.
func (c *call) readImage(o *output, h *header, f *blobPart, mime, owner, name, commit string) (any, error) {
	size := f.Size
	if f.isLFS() {
		var ptr struct {
			Size int64 `json:"size"`
		}
		if err := json.Unmarshal(f.Lfs, &ptr); err == nil {
			size = ptr.Size
		}
	}
	h.add("sha", f.Oid)
	if size > maxImageBytes {
		h.line("size: %d (%s; images above %d bytes are not shown)", size, mime, maxImageBytes)
		o.text(h.String())
		return o, nil
	}
	r, err := c.do(http.MethodGet, path("repos", owner, name, "raw"),
		url.Values{"ref": {commit}, "path": {f.Path}, "preview": {"1"}}, nil)
	if err != nil {
		return nil, err
	}
	// The name says nothing sure about the content, and an image that its
	// type does not describe makes some clients refuse the whole
	// conversation.
	mime, _, _ = strings.Cut(http.DetectContentType(r.body), ";")
	if len(r.body) > maxImageBytes || !slices.Contains(imageTypes, mime) {
		h.line("size: %d (binary, not a PNG, JPEG, GIF or WebP image; content not shown)", len(r.body))
		o.text(h.String())
		return o, nil
	}
	h.line("size: %d (%s)", len(r.body), mime)
	o.text(h.String())
	o.image(r.body, mime)
	return o, nil
}

// pathLines splits "path:10-80", "path:10-" and "path:10".
var pathLines = regexp.MustCompile(`^(.+):(\d+(?:-\d*)?)$`)

func readFiles(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	list, _ := a["paths"].([]any)
	if len(list) == 0 || len(list) > maxReadFiles {
		return nil, fmt.Errorf("give 1 to %d paths", maxReadFiles)
	}
	paths, lines := make([]string, len(list)), make([]string, len(list))
	for i, v := range list {
		p, _ := v.(string)
		p = treePath(p)
		if p == "" {
			return nil, fmt.Errorf("paths[%d] is empty", i)
		}
		if m := pathLines.FindStringSubmatch(p); m != nil {
			p, lines[i] = m[1], m[2]
		}
		paths[i] = p
	}
	commit, ref, files, err := c.blobs(owner, name, a.str("ref"), paths, lines, multiPageBytes)
	if err != nil {
		return nil, err
	}
	o := &output{}
	o.text((&header{}).add("ref", ref).add("commit", commit).String())
	for i := range files {
		f := &files[i]
		h := (&header{}).add("path", f.Path)
		if f.Error != "" {
			o.text(h.add("error", f.Error).String())
			continue
		}
		f.describe(h, func(line int) string {
			_, to, _ := strings.Cut(lines[i], "-")
			return fmt.Sprintf("%s:%d-%s", f.Path, line, to)
		})
		if imageType(f.Path) != "" && f.Binary {
			h.line("notice: read_file shows images")
		}
		o.text(h.String())
		if f.Content != nil {
			o.text(*f.Content)
		}
	}
	return o, nil
}

// ---- search ----

type codeMatch struct {
	Path   string   `json:"path"`
	Line   int      `json:"line"`
	Text   string   `json:"text"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

type codeMatches struct {
	Ref struct {
		Commit string `json:"commit"`
	} `json:"ref"`
	Matches   []codeMatch `json:"matches"`
	Truncated bool        `json:"truncated"`
}

func searchCode(c *call, a args) (any, error) {
	if a.raw("query") == "" {
		return nil, errMissing("query")
	}
	limit, err := a.int("limit", defaultMatches)
	if err != nil {
		return nil, err
	}
	limit = min(max(limit, 1), maxMatches)
	offset, err := a.int("offset", 0)
	if err != nil {
		return nil, err
	}
	offset = max(offset, 0)
	around, err := a.int("context", 0)
	if err != nil {
		return nil, err
	}
	q := url.Values{"q": {a.raw("query")}, "limit": {strconv.FormatInt(limit, 10)}, "offset": {strconv.FormatInt(offset, 10)},
		"context": {strconv.FormatInt(min(max(around, 0), 10), 10)}}
	setq(q, a, "ref", "glob", "regexp", "ignore_case=ignoreCase")
	setPath(q, a)
	if a.str("repo") == "" {
		q.Del("offset")
		return c.searchAll(a.str("owner"), q, int(limit), int(offset))
	}
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	var res codeMatches
	if err := c.get(path("repos", owner, name, "search", "code"), q, &res); err != nil {
		return nil, err
	}
	text, shown := matchText(res.Matches, pageBytes)
	h := (&header{}).add("commit", res.Ref.Commit)
	h.line("matches: %d", shown)
	if shown < len(res.Matches) || res.Truncated && shown > 0 {
		h.line("next: offset=%d", offset+int64(shown))
	}
	o := &output{}
	o.text(h.String())
	o.text(text)
	return o, nil
}

// matchText lists the matches under the path of their file: "12:" is a
// match, "12-" a line around one and "--" a gap. It stops at limit bytes
// and returns how many matches it wrote.
func matchText(list []codeMatch, limit int) (string, int) {
	hits := map[string]map[int]bool{}
	for _, m := range list {
		if hits[m.Path] == nil {
			hits[m.Path] = map[int]bool{}
		}
		hits[m.Path][m.Line] = true
	}
	var b strings.Builder
	file, last := "", 0
	for i, m := range list {
		if b.Len() > limit {
			return b.String(), i
		}
		if m.Path != file {
			if file != "" {
				b.WriteByte('\n')
			}
			b.WriteString(m.Path + "\n")
			file, last = m.Path, 0
		}
		write := func(n int, text string) {
			if n <= last {
				return // shown with the previous match
			}
			if last > 0 && n > last+1 && (len(m.Before) > 0 || len(m.After) > 0) {
				b.WriteString("--\n")
			}
			sep := "-"
			if hits[m.Path][n] {
				sep = ":"
			}
			b.WriteString(strconv.Itoa(n) + sep + " " + text + "\n")
			last = n
		}
		for j, l := range m.Before {
			write(m.Line-len(m.Before)+j, l)
		}
		write(m.Line, m.Text)
		for j, l := range m.After {
			write(m.Line+1+j, l)
		}
	}
	return b.String(), len(list)
}

// ---- commits and patches ----

func listCommits(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	pg, err := a.paging()
	if err != nil {
		return nil, err
	}
	q := pg.offsetQuery(nil)
	setq(q, a, "ref")
	setPath(q, a)
	r, err := c.do(http.MethodGet, path("repos", owner, name, "commits"), q, nil)
	if err != nil {
		return nil, err
	}
	var page struct {
		HasMore bool `json:"hasMore"`
	}
	if err := r.decode(&page); err != nil {
		return nil, err
	}
	list, err := items(r, "commits")
	if err != nil {
		return nil, err
	}
	return pg.list(commitSummaries(list), page.HasMore), nil
}

// commitSummary keeps the useful fields of a GitCommit.
func commitSummary(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{"sha": m["sha"], "summary": m["summary"]}
	if au, ok := m["author"].(map[string]any); ok {
		out["author"] = au["name"]
		out["date"] = au["date"]
		if u, ok := au["user"].(map[string]any); ok && u["username"] != nil {
			out["author_login"] = u["username"]
		}
	}
	return out
}

func commitSummaries(list []any) []any {
	out := make([]any, len(list))
	for i, e := range list {
		out[i] = commitSummary(e)
	}
	return out
}

// patchCursor is where a page of a patch starts. It names the commits, so
// that a branch that moves between two pages does not mix two patches, and
// what was selected (see patchSelection): an offset means nothing in another
// selection.
type patchCursor struct {
	offset     int64
	base, head string
	selection  string
}

func (p patchCursor) String() string {
	s := strconv.FormatInt(p.offset, 10) + "@" + p.base + ".." + p.head
	if p.selection != "" {
		s += "#" + p.selection
	}
	return s
}

func parseCursor(s string) (patchCursor, error) {
	s, selection, _ := strings.Cut(s, "#")
	n, refs, ok := strings.Cut(s, "@")
	offset, err := strconv.ParseInt(n, 10, 64)
	base, head, ranged := strings.Cut(refs, "..")
	if !ok || !ranged || err != nil || offset < 0 || head == "" {
		return patchCursor{}, errors.New("cursor must be the next_cursor of the previous page")
	}
	return patchCursor{offset: offset, base: base, head: head, selection: selection}, nil
}

// patchSelection is a short form of the arguments that select a part of a
// patch: "" for the whole one.
func patchSelection(paths []string, stat bool) string {
	if len(paths) == 0 && !stat {
		return ""
	}
	sum := fnv.New32a()
	_, _ = fmt.Fprintf(sum, "%t %q", stat, paths)
	return strconv.FormatUint(uint64(sum.Sum32()), 36)
}

// patchPage is the answer of the patch endpoints.
type patchPage struct {
	Base      string `json:"base"`
	Head      string `json:"head"`
	Files     int    `json:"files"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Items     []struct {
		Status    string `json:"status"`
		Path      string `json:"path"`
		OldPath   string `json:"oldPath"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
		Binary    bool   `json:"binary"`
	} `json:"items"`
	Patch string `json:"patch"`
	Next  int64  `json:"next"`
}

// stat lists the files of the page, one per line.
func (p *patchPage) stat() string {
	var b strings.Builder
	for _, f := range p.Items {
		count := fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)
		if f.Binary {
			count = "binary"
		}
		name := f.Path
		if f.OldPath != "" {
			name = f.OldPath + " => " + f.Path
		}
		fmt.Fprintf(&b, "%s %s (%s)\n", f.Status, name, count)
	}
	return b.String()
}

// patch adds a page of the patch served at p to the answer: the patch or,
// with stat_only, its files. The first page of a patch that does not fit
// also lists the files, to pick from with paths.
func (c *call) patch(o *output, h *header, a args, p string, q url.Values, cur patchCursor) (any, error) {
	if q == nil {
		q = url.Values{}
	}
	list, _ := a["paths"].([]any)
	for _, v := range list {
		if s, _ := v.(string); treePath(s) != "" {
			q.Add("path", treePath(s))
		}
	}
	stat := a.str("stat_only") == "true"
	selection := patchSelection(q["path"], stat)
	if cur.head != "" && cur.selection != selection {
		return nil, errors.New("cursor belongs to a page with other paths or stat_only: repeat the arguments of the previous call")
	}
	get := func(stat bool) (*patchPage, error) {
		q.Set("statOnly", strconv.FormatBool(stat))
		q.Set("cursor", strconv.FormatInt(cur.offset, 10))
		q.Set("limit", strconv.Itoa(pageBytes))
		if stat {
			q.Set("limit", strconv.Itoa(statPage))
		}
		var page patchPage
		return &page, c.get(p, q, &page)
	}
	page, err := get(stat)
	if err != nil {
		return nil, err
	}
	if cur.head != "" && page.Head != cur.head {
		return nil, errors.New("the changes moved since the previous page (new commits): start again without cursor")
	}
	if stat || cur.offset == 0 {
		h.line("changes: %d files, +%d -%d", page.Files, page.Additions, page.Deletions)
	}
	files := ""
	switch {
	case stat:
		files = page.stat()
	case page.Next > 0 && cur.offset == 0:
		if list, err := get(true); err == nil {
			files = "Files:\n" + list.stat()
			if list.Next > 0 {
				files += fmt.Sprintf("(the first %d; the others with stat_only)\n", len(list.Items))
			}
		}
	}
	if page.Next > 0 {
		h.add("next_cursor", patchCursor{offset: page.Next, base: page.Base, head: page.Head, selection: selection}.String())
	}
	o.text(h.String())
	o.text(files)
	o.text(page.Patch)
	return o, nil
}

func getCommit(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	o, h := &output{}, &header{}
	base := path("repos", owner, name)
	if s := a.str("cursor"); s != "" {
		cur, err := parseCursor(s)
		if err != nil {
			return nil, err
		}
		return c.patch(o, h, a, base+"/patch", url.Values{"head": {cur.head}}, cur)
	}
	sha, err := a.need("sha")
	if err != nil {
		return nil, err
	}
	var log struct {
		Commits []struct {
			Sha     string   `json:"sha"`
			Parents []string `json:"parents"`
			Message string   `json:"message"`
			Author  struct {
				Name string `json:"name"`
				Date string `json:"date"`
			} `json:"author"`
		} `json:"commits"`
	}
	if err := c.get(base+"/commits", url.Values{"ref": {sha}, "limit": {"1"}}, &log); err != nil {
		return nil, err
	}
	if len(log.Commits) == 0 {
		return nil, errors.New("404 Not Found: no commit " + sha)
	}
	cm := log.Commits[0]
	h.add("commit", cm.Sha).add("parents", strings.Join(cm.Parents, " ")).add("author", cm.Author.Name).
		add("date", cm.Author.Date).add("url", c.link(owner, name, "commit", cm.Sha))
	h.line("message:\n%s\n", strings.TrimSpace(cm.Message))
	return c.patch(o, h, a, base+"/patch", url.Values{"head": {cm.Sha}}, patchCursor{})
}

func compareRefs(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	o, h := &output{}, &header{}
	base := path("repos", owner, name)
	if s := a.str("cursor"); s != "" {
		cur, err := parseCursor(s)
		if err != nil {
			return nil, err
		}
		return c.patch(o, h, a, base+"/patch", url.Values{"base": {cur.base}, "head": {cur.head}}, cur)
	}
	var cmp struct {
		Head struct {
			Commit string `json:"commit"`
		} `json:"head"`
		MergeBase string `json:"mergeBase"`
		Ahead     int    `json:"ahead"`
		Behind    int    `json:"behind"`
		Commits   []struct {
			Sha     string `json:"sha"`
			Summary string `json:"summary"`
			Author  struct {
				Name string `json:"name"`
			} `json:"author"`
		} `json:"commits"`
	}
	q := url.Values{"base": {a.str("base")}, "head": {a.str("head")}, "diff": {"false"}}
	if err := c.get(base+"/compare", q, &cmp); err != nil {
		return nil, err
	}
	h.line("ahead: %d", cmp.Ahead).line("behind: %d", cmp.Behind).add("merge_base", cmp.MergeBase).add("head", cmp.Head.Commit)
	if len(cmp.Commits) > 0 {
		h.line("commits:")
		for _, cm := range cmp.Commits[:min(len(cmp.Commits), listedCommits)] {
			h.line("  %.10s %s (%s)", cm.Sha, cm.Summary, cm.Author.Name)
		}
		if cmp.Ahead > listedCommits {
			h.line("  ... %d more: list_commits", cmp.Ahead-listedCommits)
		}
	}
	return c.patch(o, h, a, base+"/patch", url.Values{"base": {cmp.MergeBase}, "head": {cmp.Head.Commit}}, patchCursor{})
}

// ---- overview ----

// agentFiles are the instructions for agents a repository may hold.
var agentFiles = []string{"AGENTS.md", "CLAUDE.md", ".github/copilot-instructions.md", "CONTRIBUTING.md"}

func repoOverview(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	base := path("repos", owner, name)
	var repo struct {
		FullName      string `json:"fullName"`
		Description   string `json:"description"`
		Visibility    string `json:"visibility"`
		DefaultBranch string `json:"defaultBranch"`
		Permission    string `json:"permission"`
		Issues        int    `json:"openIssuesCount"`
		Pulls         int    `json:"openPullsCount"`
		UpdatedAt     string `json:"updatedAt"`
	}
	if err := c.get(base, nil, &repo); err != nil {
		return nil, err
	}
	h := (&header{}).add("repo", repo.FullName).add("url", c.link(owner, name)).add("description", repo.Description).
		add("visibility", repo.Visibility).add("your permission", repo.Permission).add("default branch", repo.DefaultBranch).
		add("updated", repo.UpdatedAt).line("open issues: %d", repo.Issues).line("open pull requests: %d", repo.Pulls)
	q := url.Values{}
	setq(q, a, "ref")
	// The parts below are optional: an empty repository has no files, and
	// the connection may not cover Actions.
	var langs struct {
		Items []struct {
			Name    string  `json:"name"`
			Percent float64 `json:"percent"`
		} `json:"items"`
	}
	if c.get(base+"/languages", q, &langs) == nil {
		var l []string
		for _, x := range langs.Items[:min(len(langs.Items), 6)] {
			l = append(l, fmt.Sprintf("%s %.0f%%", x.Name, x.Percent))
		}
		h.add("languages", strings.Join(l, ", "))
	}
	var rel struct {
		Tag         string `json:"tag"`
		PublishedAt string `json:"publishedAt"`
	}
	if c.get(base+"/releases/latest", nil, &rel) == nil {
		h.add("latest release", strings.TrimSpace(rel.Tag+" "+rel.PublishedAt))
	}
	var runs struct {
		Runs []struct {
			ID         string `json:"id"`
			Workflow   string `json:"workflowName"`
			Title      string `json:"title"`
			Ref        string `json:"ref"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"runs"`
	}
	if c.get(base+"/actions/runs", url.Values{"perPage": {"5"}}, &runs) == nil && len(runs.Runs) > 0 {
		h.line("latest runs:")
		for _, r := range runs.Runs {
			state := r.Status
			if r.Conclusion != "" {
				state = r.Conclusion
			}
			h.line("  %s %s on %s: %s (run_id %s)", state, r.Workflow, shortRef(r.Ref), r.Title, r.ID)
		}
	}
	c.forgive()
	o := &output{}
	o.text(h.String())

	q.Set("depth", "2")
	q.Set("limit", "400")
	var tree fileListPage
	if err := c.get(base+"/tree/files", q, &tree); err != nil {
		o.text("files: " + err.Error())
		return o, nil
	}
	list := "Files to depth 2:\n" + tree.lines()
	if tree.HasMore {
		list += fmt.Sprintf("(%d more: list_tree)\n", tree.Total-len(tree.Items))
	}
	o.text(list)
	var docs []string
	for _, e := range tree.Items {
		if slices.Contains(agentFiles, e.Path) {
			docs = append(docs, e.Path)
		}
	}
	if len(docs) > 0 {
		o.text("Instructions for contributors and agents, read them before changing anything: " + strings.Join(docs, ", "))
	}
	var readme struct {
		Path    string  `json:"path"`
		Content *string `json:"content"`
	}
	delete(q, "depth")
	delete(q, "limit")
	if c.get(base+"/readme", q, &readme) == nil && readme.Content != nil {
		text, cut := clip(*readme.Content, 4<<10)
		if cut {
			text += "\n(cut: read_file " + readme.Path + ")"
		}
		o.text(readme.Path + ":\n" + text)
	}
	return o, nil
}

// link is the web page of something in a repository, "" without a public
// URL.
func (c *call) link(owner, name string, segs ...string) string {
	if c.web == "" {
		return ""
	}
	return c.web + path(append([]string{owner, name}, segs...)...)
}
