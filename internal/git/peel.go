package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// PeelInfo describes the object a ref points to.
type PeelInfo struct {
	Type string // commit, tag, tree or blob
	// Peeled is the object a tag finally points to after every level of
	// tags; empty for other objects.
	Peeled string
	// Complex is set for anything but a commit or a tag of a commit: a
	// tree, a blob, a tag of one of them or a tag of a tag.
	Complex bool
}

// Peel returns the PeelInfo of every object of oids in the repository at
// repoPath. A missing object is an error.
func Peel(ctx context.Context, repoPath string, oids []string) (map[string]PeelInfo, error) {
	out := make(map[string]PeelInfo, len(oids))
	if len(oids) == 0 {
		return out, nil
	}
	var in strings.Builder
	for _, oid := range oids {
		if err := ValidateObjectID(oid); err != nil {
			return nil, err
		}
		in.WriteString(oid + "\n" + oid + "^{}\n")
	}
	var buf bytes.Buffer
	if err := Exec(ctx, Cmd{RepoPath: repoPath, Args: []string{"cat-file", "--batch-check=%(objectname) %(objecttype)"},
		Stdin: strings.NewReader(in.String()), Stdout: &buf}); err != nil {
		return nil, fmt.Errorf("peel: %w", err)
	}
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 2*len(oids) {
		return nil, fmt.Errorf("peel: %d answers for %d objects", len(lines), len(oids))
	}
	var tags []string
	for i, oid := range oids {
		name, typ, _ := strings.Cut(lines[2*i], " ")
		pname, ptyp, _ := strings.Cut(lines[2*i+1], " ")
		if name != oid || typ == "missing" || ptyp == "missing" || ValidateObjectID(pname) != nil {
			return nil, fmt.Errorf("peel: object %s is missing", oid)
		}
		info := PeelInfo{Type: typ, Complex: ptyp != "commit"}
		if typ == "tag" {
			info.Peeled = pname
			if !info.Complex {
				tags = append(tags, oid)
			}
		}
		out[oid] = info
	}
	if len(tags) == 0 {
		return out, nil
	}
	// A tag of a commit is simple only if it names the commit itself.
	targets, err := tagTargets(ctx, repoPath, tags)
	if err != nil {
		return nil, err
	}
	for _, oid := range tags {
		if info := out[oid]; targets[oid] != info.Peeled {
			info.Complex = true
			out[oid] = info
		}
	}
	return out, nil
}

// maxTagSize bounds the tag objects read by tagTargets.
const maxTagSize = 1 << 20

// tagTargets reads the "object" header of each tag.
func tagTargets(ctx context.Context, repoPath string, tags []string) (map[string]string, error) {
	pr, pw := io.Pipe()
	proc, err := Start(ctx, Cmd{RepoPath: repoPath, Args: []string{"cat-file", "--batch"},
		Stdin: strings.NewReader(strings.Join(tags, "\n") + "\n"), Stdout: pw})
	if err != nil {
		return nil, fmt.Errorf("read tags: %w", err)
	}
	waitErr := make(chan error, 1)
	go func() {
		err := proc.Wait()
		_ = pw.CloseWithError(err)
		waitErr <- err
	}()
	out, readErr := readTagTargets(bufio.NewReader(pr), len(tags))
	if readErr != nil {
		proc.Kill()
	}
	_, _ = io.Copy(io.Discard, pr)
	if err := errors.Join(readErr, <-waitErr); err != nil {
		return nil, fmt.Errorf("read tags: %w", err)
	}
	return out, nil
}

func readTagTargets(r *bufio.Reader, n int) (map[string]string, error) {
	out := make(map[string]string, n)
	for range n {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		f := strings.Fields(hdr)
		if len(f) != 3 || f[1] != "tag" {
			return nil, fmt.Errorf("unexpected header %q", strings.TrimSpace(hdr))
		}
		size, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil || size < 0 || size > maxTagSize {
			return nil, fmt.Errorf("tag %s: size %q", f[0], f[2])
		}
		body := make([]byte, size+1)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, err
		}
		first, _, _ := bytes.Cut(body, []byte("\n"))
		target, ok := bytes.CutPrefix(first, []byte("object "))
		if !ok {
			return nil, fmt.Errorf("tag %s: no object header", f[0])
		}
		out[f[0]] = string(target)
	}
	return out, nil
}
