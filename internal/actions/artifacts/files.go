package artifacts

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/storage/blob"
	"github.com/Ervisio/ErvisioRepo/internal/storage/tier"
)

// Reading inside an artifact without downloading it: the zip directory and
// the file asked for are read with range requests.

const (
	// maxFiles bounds a listing, maxText the text of a file.
	maxFiles = 5000
	maxText  = 1 << 20
	// rangeChunk is what one read of the storage brings. maxDirectory bounds
	// the bytes read for the list of files, which is kept in memory, and
	// maxContent those read for one file.
	rangeChunk   = 512 << 10
	maxDirectory = 8 << 20
	maxContent   = 64 << 20
)

// Errors of the files of an artifact.
var (
	ErrNotZip = errors.New("the artifact is not a zip that can be listed; download it")
	ErrNoFile = errors.New("no such file in the artifact")
)

// File is an entry of an artifact.
type File struct {
	Path string
	Size int64
}

// FileContent is the start of a file of an artifact.
type FileContent struct {
	File
	Text              string
	Binary, Truncated bool
}

// Files lists the files of an artifact by path, at most maxFiles, and says
// how many there are.
func (s *Service) Files(ctx context.Context, repoID uuid.UUID, id int64) ([]File, int, error) {
	z, err := s.openZip(ctx, repoID, id)
	if err != nil {
		return nil, 0, err
	}
	var out []File
	for _, f := range z.File {
		if !f.FileInfo().IsDir() {
			out = append(out, File{Path: f.Name, Size: int64(f.UncompressedSize64)}) //nolint:gosec // shown only
		}
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	total := len(out)
	return out[:min(total, maxFiles)], total, nil
}

// File returns the first maxText bytes of a file of an artifact.
func (s *Service) File(ctx context.Context, repoID uuid.UUID, id int64, path string) (FileContent, error) {
	z, err := s.openZip(ctx, repoID, id)
	if err != nil {
		return FileContent{}, err
	}
	i := slices.IndexFunc(z.File, func(f *zip.File) bool { return f.Name == path && !f.FileInfo().IsDir() })
	if i < 0 {
		return FileContent{}, ErrNoFile
	}
	f := z.File[i]
	rc, err := f.Open()
	if err != nil {
		return FileContent{}, fmt.Errorf("%w: %w", ErrNotZip, err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, maxText+1))
	if err != nil {
		return FileContent{}, fmt.Errorf("read artifact file: %w", err)
	}
	out := FileContent{File: File{Path: f.Name, Size: int64(f.UncompressedSize64)}} //nolint:gosec // shown only
	if out.Truncated = len(data) > maxText; out.Truncated {
		data = data[:maxText]
		for len(data) > 0 && !utf8.RuneStart(data[len(data)-1]) {
			data = data[:len(data)-1]
		}
		if len(data) > 0 && data[len(data)-1] >= utf8.RuneSelf {
			data = data[:len(data)-1]
		}
	}
	if out.Binary = bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data); !out.Binary {
		out.Text = string(data)
	}
	return out, nil
}

func (s *Service) openZip(ctx context.Context, repoID uuid.UUID, id int64) (*zip.Reader, error) {
	a, err := s.load(ctx, repoID, id)
	if err != nil {
		return nil, err
	}
	if artifactFrom(a, time.Now()).Expired {
		return nil, ErrNotFound
	}
	if a.StorageKey == "" || a.Size <= 0 {
		return nil, ErrNotZip
	}
	r := &rangeReader{ctx: ctx, class: s.class, a: a, left: maxDirectory}
	z, err := zip.NewReader(r, a.Size)
	if errors.Is(err, zip.ErrFormat) || errors.Is(err, errTooMuch) {
		return nil, ErrNotZip
	}
	if err != nil {
		return nil, fmt.Errorf("open artifact: %w", err)
	}
	r.left = maxContent
	return z, nil
}

var errTooMuch = errors.New("the artifact needs too many reads")

// rangeReader reads a stored artifact in chunks and keeps the last one: the
// zip reader makes many small reads close to each other.
type rangeReader struct {
	ctx   context.Context //nolint:containedctx // lives for one request
	class *tier.Class
	a     dbgen.ActionsArtifact
	left  int64
	start int64
	chunk []byte
}

func (r *rangeReader) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at >= r.a.Size {
			return n, io.EOF
		}
		if at < r.start || at >= r.start+int64(len(r.chunk)) {
			if err := r.fill(at); err != nil {
				return n, err
			}
		}
		n += copy(p[n:], r.chunk[at-r.start:])
	}
	return n, nil
}

func (r *rangeReader) fill(at int64) error {
	size := min(int64(rangeChunk), r.a.Size-at)
	if r.left -= size; r.left < 0 {
		return errTooMuch
	}
	rc, _, err := r.class.Get(r.ctx, r.a.StorageKey, &blob.Range{Offset: at, Length: size})
	if err != nil {
		return fmt.Errorf("read artifact: %w", err)
	}
	defer func() { _ = rc.Close() }()
	buf := make([]byte, size)
	if _, err := io.ReadFull(rc, buf); err != nil {
		return fmt.Errorf("read artifact: %w", err)
	}
	r.start, r.chunk = at, buf
	return nil
}
