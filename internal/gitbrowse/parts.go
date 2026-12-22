package gitbrowse

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"unicode/utf8"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// MaxPartFiles bounds the files of BlobParts.
const MaxPartFiles = 50

// partInline is the largest blob BlobParts loads in memory; larger ones are
// streamed.
const partInline = 8 << 20

// PartRequest is a file to read, whole or some lines of it.
type PartRequest struct {
	Path string
	// From and To are the first and last line, from 1; 0 leaves that side
	// open.
	From, To int
}

// BlobPart is the content of a PartRequest.
type BlobPart struct {
	Path        string
	OID         string
	Size        int64
	Binary      bool
	LFS         *LFSPointer
	ContentType string
	// Content is the text of the lines StartLine to EndLine; nil for a
	// binary file or when no line is returned.
	Content            []byte
	StartLine, EndLine int
	TotalLines         int
	// NextLine is where to go on, 0 when the range is complete.
	NextLine int
	// LineCut: the last line did not fit in the page and was cut.
	LineCut bool
	// Err is why the path could not be read.
	Err error
}

// BlobParts reads several files of ref with one cat-file process, at most
// maxBytes of content in all. A path that cannot be read sets Err on its
// part; the error returned is about the repository or the ref.
func (s *Service) BlobParts(ctx context.Context, repo Repo, ref string, reqs []PartRequest, maxBytes int) (Resolved, []BlobPart, error) {
	var r Resolved
	if len(reqs) == 0 || len(reqs) > MaxPartFiles {
		return r, nil, invalidf("give 1 to %d paths", MaxPartFiles)
	}
	out := make([]BlobPart, 0, len(reqs))
	err := s.read(ctx, repo, func(rp string) error {
		var err error
		if r, err = s.resolve(ctx, rp, repo, ref); err != nil {
			return err
		}
		batch, err := s.cat.Get(rp)
		if err != nil {
			return fmt.Errorf("read files: %w", err)
		}
		defer s.cat.Put(batch)
		left := maxBytes
		share := s.fairShare(ctx, batch, r.Commit, reqs, maxBytes)
		for _, q := range reqs {
			p, err := s.blobPart(ctx, rp, batch, r.Commit, q, min(share, left), left >= share)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			p.Err = err
			left -= len(p.Content)
			out = append(out, p)
		}
		return nil
	})
	return r, out, err
}

// fairShare is the most one file may take so that a large one does not
// starve the others: the whole page when every file fits.
func (s *Service) fairShare(ctx context.Context, batch *git.Batch, commit string, reqs []PartRequest, maxBytes int) int {
	sizes := make([]int, 0, len(reqs))
	total := 0
	for _, q := range reqs {
		if q.Path == "" || git.ValidateTreePath(q.Path) != nil {
			continue
		}
		if info, err := batch.Info(ctx, commit+":"+q.Path); err == nil && info.Type == "blob" {
			n := int(min(info.Size, int64(maxBytes)))
			sizes = append(sizes, n)
			total += n
		}
	}
	if total <= maxBytes {
		return maxBytes
	}
	slices.Sort(sizes)
	left := maxBytes
	for i, n := range sizes {
		if share := left / (len(sizes) - i); n > share {
			return share
		}
		left -= n
	}
	return maxBytes
}

// blobPart reads one file, at most limit bytes of it. Only a file that has
// its whole share may cut a line that is longer than that.
func (s *Service) blobPart(ctx context.Context, rp string, batch *git.Batch, commit string, q PartRequest, limit int, whole bool) (BlobPart, error) {
	p := BlobPart{Path: q.Path}
	if q.Path == "" {
		return p, invalidf("path is required")
	}
	if err := git.ValidateTreePath(q.Path); err != nil {
		return p, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if q.From < 0 || q.To < 0 || q.To > 0 && q.From > q.To {
		return p, invalidf("invalid line range")
	}
	info, err := batch.Info(ctx, commit+":"+q.Path)
	if errors.Is(err, git.ErrObjectNotFound) {
		return p, notFoundf("path %q", q.Path)
	}
	if err != nil {
		return p, fmt.Errorf("read object: %w", err)
	}
	if info.Type != "blob" {
		return p, invalidf("%q is a directory", q.Path)
	}
	p.OID, p.Size = info.OID, info.Size
	var src io.Reader
	if info.Size <= partInline {
		_, data, err := batch.Object(ctx, info.OID, 0)
		if err != nil {
			return p, fmt.Errorf("read blob: %w", err)
		}
		p.LFS, _ = ParseLFSPointer(data)
		src = bytes.NewReader(data)
	} else {
		st, err := startStream(ctx, rp, readTimeout, "cat-file", "blob", info.OID)
		if err != nil {
			return p, fmt.Errorf("read blob: %w", err)
		}
		defer func() { _ = st.Close() }() // stops git when the file is binary
		src = st
	}
	br := bufio.NewReaderSize(src, 64<<10)
	head, err := br.Peek(binarySniff)
	if err != nil && !errors.Is(err, io.EOF) {
		return p, fmt.Errorf("read blob: %w", err)
	}
	p.Binary = IsBinary(head)
	kind := Blob{Path: q.Path, Binary: p.Binary, LFS: p.LFS}
	kind.setPreviewType()
	p.ContentType = kind.ContentType
	if p.Binary {
		return p, nil
	}
	if err := p.cut(br, max(q.From, 1), q.To, limit, whole); err != nil {
		return p, fmt.Errorf("read blob: %w", err)
	}
	return p, nil
}

// cut keeps the lines from..to of the text (to 0 = the end) that fit in
// limit bytes, and counts all of them.
func (p *BlobPart) cut(br *bufio.Reader, from, to, limit int, whole bool) error {
	var buf bytes.Buffer
	line, lineStart, atStart, full := 0, 0, true, false
	for {
		frag, err := br.ReadSlice('\n')
		if len(frag) > 0 {
			if atStart {
				line++
				lineStart = buf.Len()
			}
			atStart = frag[len(frag)-1] == '\n'
			if line >= from && (to == 0 || line <= to) && !full {
				switch {
				case buf.Len()+len(frag) <= limit:
					buf.Write(frag)
					p.EndLine = line
				case lineStart == 0 && whole:
					room := limit - buf.Len()
					for room > 0 && !utf8.RuneStart(frag[room]) {
						room--
					}
					buf.Write(frag[:room])
					p.EndLine, p.LineCut, full = line, true, true
					p.NextLine = line + 1
				default:
					buf.Truncate(lineStart)
					p.EndLine, full = line-1, true
					p.NextLine = line
				}
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	p.TotalLines = line
	if p.NextLine > line || to > 0 && p.NextLine > to {
		p.NextLine = 0
	}
	if p.EndLine < from {
		p.EndLine = 0
		return nil
	}
	p.StartLine, p.Content = from, buf.Bytes()
	return nil
}
