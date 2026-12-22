package mcp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// run_artifacts: the files a workflow run uploaded.

// listedArtifactFiles bounds the files listed at once.
const listedArtifactFiles = 500

func runArtifactsTool() *tool {
	return &tool{name: "run_artifacts", title: "Run artifacts", method: http.MethodGet,
		route: "/repos/{owner}/{name}/actions/runs/{id}/artifacts",
		desc: "Artifacts of a workflow run. With artifact, its files and a download link valid for an hour; with path too, the " +
			"text of that file.",
		props: props(repoProps, map[string]any{"run_id": pStr("From list_runs"), "artifact": pStr("Name or id"),
			"path": pStr("File inside the artifact"), "start_line": pInt("First line, from 1")}),
		required: []string{"repo", "run_id"}, run: runArtifacts}
}

type artifact struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Expired   bool   `json:"expired"`
	ExpiresAt string `json:"expiresAt"`
}

func runArtifacts(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	base, err := runPath(a)
	if err != nil {
		return nil, err
	}
	var list []artifact
	if err := c.get(base+"/artifacts", nil, &list); err != nil {
		return nil, err
	}
	want := a.str("artifact")
	if want == "" {
		if a.str("path") != "" && len(list) != 1 {
			return nil, errors.New("say which artifact path is in")
		}
		if a.str("path") == "" {
			out := make([]any, len(list))
			for i, x := range list {
				out[i] = map[string]any{"id": x.ID, "name": x.Name, "size": x.SizeBytes, "expires_at": x.ExpiresAt}
			}
			return map[string]any{"items": out}, nil
		}
		want = list[0].Name
	}
	var found *artifact
	for i := range list {
		if list[i].Name == want || strconv.FormatInt(list[i].ID, 10) == want {
			found = &list[i]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("404 Not Found: no artifact %q in this run (artifacts expire)", want)
	}
	p := path("repos", owner, name, "actions", "artifacts", strconv.FormatInt(found.ID, 10))
	if file := a.str("path"); file != "" {
		return c.artifactFile(a, p, found, file)
	}
	return c.artifactFiles(p, found)
}

func (c *call) artifactFiles(p string, x *artifact) (any, error) {
	h := (&header{}).add("artifact", x.Name).line("size: %d", x.SizeBytes).add("expires", x.ExpiresAt)
	// The endpoint redirects to a signed address, which is the link.
	r, err := c.send(http.MethodGet, p+"/download", nil, nil)
	if err != nil {
		return nil, err
	}
	if loc := r.header.Get("Location"); r.status == http.StatusFound && loc != "" {
		h.add("download", loc).line("notice: the link gives the zip for an hour to whoever has it: keep it private")
	}
	var files struct {
		Files []struct {
			Path string `json:"path"`
			Size int64  `json:"size"`
		} `json:"files"`
		Total int `json:"total"`
	}
	o := &output{}
	if err := c.get(p+"/files", nil, &files); err != nil {
		o.text(h.line("files: %s", err).String())
		return o, nil
	}
	h.line("files: %d", files.Total)
	var b strings.Builder
	for _, f := range files.Files[:min(len(files.Files), listedArtifactFiles)] {
		fmt.Fprintf(&b, "%s (%d)\n", f.Path, f.Size)
	}
	if files.Total > listedArtifactFiles {
		h.line("notice: only the first %d are listed", listedArtifactFiles)
	}
	o.text(h.String())
	o.text(b.String())
	return o, nil
}

func (c *call) artifactFile(a args, p string, x *artifact, file string) (any, error) {
	from, err := a.int("start_line", 1)
	if err != nil {
		return nil, err
	}
	var f struct {
		Path      string `json:"path"`
		Size      int64  `json:"size"`
		Binary    bool   `json:"binary"`
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
	}
	if err := c.get(p+"/file", url.Values{"path": {file}}, &f); err != nil {
		return nil, err
	}
	h := (&header{}).add("artifact", x.Name).add("path", f.Path).line("size: %d", f.Size)
	o := &output{}
	if f.Binary {
		o.text(h.line("notice: a binary file; use the download link of the artifact").String())
		return o, nil
	}
	rows := strings.SplitAfter(f.Content, "\n")
	if rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	first := int(min(max(from, 1)-1, int64(len(rows))))
	var b strings.Builder
	last := first
	for last < len(rows) && (b.Len() == 0 || b.Len()+len(rows[last]) <= pageBytes) {
		b.WriteString(rows[last])
		last++
	}
	text, cut := clip(b.String(), 2*pageBytes)
	h.line("lines: %d-%d of %d", min(first+1, last), last, len(rows))
	if cut {
		h.line("notice: line %d is too long and was cut", last)
	}
	if last < len(rows) {
		h.line("next: start_line=%d", last+1)
	} else if f.Truncated {
		h.line("notice: only the first MiB of the file can be read here; use the download link of the artifact")
	}
	o.text(h.String())
	o.text(text)
	return o, nil
}
