package gittransport

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // the pack format is SHA-1
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
)

// A v2 fetch of a client that has the branches and tags of a recent ref
// snapshot N is served from the journal: the segments of the seqs N+1..M
// hold every object it lacks (RefsFetch.Closed), so their concatenation
// is the pack, without hydrating the repository. Every condition below is
// checked before the first byte is written; when one fails the request
// goes to git on the hydrated repository.
const (
	maxColdPacks   = 16
	maxColdBytes   = 256 << 20
	maxColdWalk    = 64 // snapshots read back from the manifest seq
	maxColdObjects = 2_000_000
	maxColdIdx     = 64 << 20
)

// objOfsDelta is the pack type of an offset delta (gitformat-pack(5)).
const objOfsDelta = 6

// fetchArgs is a v2 fetch request the cold path can serve.
type fetchArgs struct {
	wants, haves []string
	done         bool
	noProgress   bool
	waitForDone  bool
}

// parseFetch accepts plain fetches: no shallow, deepen, filter, want-ref,
// sideband-all or packfile-uris, and offset deltas understood.
func parseFetch(args []string) (fetchArgs, bool) {
	var f fetchArgs
	ofsDelta := false
	for _, a := range args {
		k, v, _ := strings.Cut(a, " ")
		switch {
		case k == "want" && git.ValidateObjectID(v) == nil:
			f.wants = append(f.wants, v)
		case k == "have" && git.ValidateObjectID(v) == nil:
			f.haves = append(f.haves, v)
		case a == "done":
			f.done = true
		case a == "ofs-delta":
			ofsDelta = true
		case a == "no-progress":
			f.noProgress = true
		case a == "wait-for-done":
			f.waitForDone = true
		case a == "thin-pack", a == "include-tag":
			// Segments are never thin and hold the tags they bring.
		default:
			return f, false
		}
	}
	return f, ofsDelta && len(f.wants) > 0
}

// isFetchRef reports whether a ref is a branch or a tag.
func isFetchRef(name string) bool {
	return strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/tags/")
}

// fetchTips returns the objects of the branches and tags of s.
func fetchTips(s *gitstore.RefsSnapshot) map[string]bool {
	out := map[string]bool{}
	for name, oid := range s.Refs {
		if isFetchRef(name) {
			out[oid] = true
		}
	}
	return out
}

// fetch serves a v2 fetch from the journal segments. It returns false,
// having written nothing, when the request must go to git.
func (c *coldPath) fetch(ctx context.Context, r *coldRepo, args []string, w io.Writer) (bool, error) {
	f, ok := parseFetch(args)
	if !ok {
		return false, nil
	}
	m := r.snap
	if m.Fetch == nil || slices.ContainsFunc(m.Complex, isFetchRef) {
		return false, nil
	}
	tipsM := fetchTips(m)
	for _, want := range f.wants {
		if !tipsM[want] {
			return false, nil
		}
	}
	man, err := c.store.LoadManifest(ctx, r.id)
	if err != nil || man.RefsSeq != m.Seq {
		return false, nil
	}
	segs := map[string]gitstore.Segment{}
	for _, s := range man.Segments {
		segs[s.SHA] = s
	}
	haves := map[string]bool{}
	for _, h := range f.haves {
		haves[h] = true
	}
	// known holds the branch and tag commits of the snapshots walked: the
	// haves worth acknowledging.
	known := map[string]bool{}
	note := func(s *gitstore.RefsSnapshot) {
		for name, oid := range s.Refs {
			if isFetchRef(name) {
				if p := s.Peeled[name]; p != "" {
					oid = p
				}
				known[oid] = true
			}
		}
	}
	note(m)

	var packs []gitstore.Segment
	var total int64
	chosen, candidates := int64(-1), 0
	cur := m
	for range maxColdWalk {
		cf := cur.Fetch
		if cf == nil || !cf.Closed {
			break
		}
		if cf.Pack != "" && !slices.ContainsFunc(packs, func(s gitstore.Segment) bool { return s.SHA == cf.Pack }) {
			seg, ok := segs[cf.Pack]
			if !ok {
				break // compacted into the base
			}
			packs = append(packs, seg)
			total += seg.Size
			if len(packs) > maxColdPacks || total > maxColdBytes {
				break
			}
		}
		n := cur.Seq - 1
		if n == 0 {
			// Every object came with the segments: a client with nothing
			// (a clone) can be served.
			if len(f.haves) == 0 {
				chosen = 0
			}
			break
		}
		prev, err := c.snapshot(ctx, r.id, n)
		if err != nil {
			break
		}
		note(prev)
		if pf := prev.Fetch; pf != nil && pf.Frontier != nil && !wantsAny(f.wants, prev) {
			candidates++
			if allIn(pf.Frontier, haves) {
				chosen = n
				break
			}
		}
		cur = prev
	}

	var acks []string
	for _, h := range f.haves {
		if known[h] && !slices.Contains(acks, h) {
			acks = append(acks, h)
		}
	}
	if chosen < 0 {
		if f.done || len(acks) == 0 || candidates == 0 {
			return false, nil
		}
		// Acknowledge what the client has, so that it sends the rest of
		// its branch and tag tips.
		var b pktBuf
		b.line("acknowledgments\n")
		for _, h := range acks {
			b.line("ACK " + h + "\n")
		}
		b.flush()
		_, err := w.Write(b.Bytes())
		return true, err
	}

	slices.SortFunc(packs, func(a, b gitstore.Segment) int { return cmp.Compare(a.Seq, b.Seq) })
	plan, count, err := c.plan(ctx, packs)
	if err != nil {
		c.s.o.Log.WarnContext(ctx, "git cold fetch: journal segments", "repo", r.id, "error", err)
		return false, nil
	}
	var b pktBuf
	if !f.done {
		b.line("acknowledgments\n")
		if len(acks) == 0 {
			b.line("NAK\n")
		}
		for _, h := range acks {
			b.line("ACK " + h + "\n")
		}
		if f.waitForDone {
			b.flush()
			_, err := w.Write(b.Bytes())
			return true, err
		}
		b.line("ready\n")
		b.delim()
	}
	b.line("packfile\n")
	if _, err := w.Write(b.Bytes()); err != nil {
		return true, err
	}
	if err := c.sendPack(ctx, w, plan, count, !f.noProgress); err != nil {
		_, _ = sideband{w: w, band: 3}.Write([]byte("error: " + err.Error() + "\n"))
		return true, err
	}
	return true, nil
}

// wantsAny reports whether a want is a branch or tag object of s: the
// client lacks an object s already had (a tag object of an earlier fetch
// without tags), which no later segment holds.
func wantsAny(wants []string, s *gitstore.RefsSnapshot) bool {
	tips := fetchTips(s)
	for _, w := range wants {
		if tips[w] {
			return true
		}
	}
	return false
}

func allIn(list []string, set map[string]bool) bool {
	for _, x := range list {
		if !set[x] {
			return false
		}
	}
	return true
}

// coldPack is one segment of the response, with its objects in pack order.
type coldPack struct {
	seg   gitstore.Segment
	idx   *git.PackIndex
	order []int32 // object index (ID order) at each pack position
	offs  []int64 // offset at each pack position, increasing
	pos   []int32 // pack position of each object index
	skip  []bool  // per pack position: sent by an earlier segment
	out   []int64 // per pack position: offset in the response pack
}

// plan reads and checks the indexes of the segments and marks the objects
// already sent by an earlier one (index-pack --strict refuses duplicates).
// It returns the number of objects of the response.
func (c *coldPath) plan(ctx context.Context, segs []gitstore.Segment) ([]*coldPack, int, error) {
	var packs []*coldPack
	total, dups := 0, 0
	for _, seg := range segs {
		x, err := c.readIndex(ctx, seg)
		if err != nil {
			return nil, 0, err
		}
		n := x.Len()
		if total += n; total > maxColdObjects {
			return nil, 0, errors.New("too many objects")
		}
		p := &coldPack{seg: seg, idx: x, order: make([]int32, n), offs: make([]int64, n), pos: make([]int32, n),
			skip: make([]bool, n), out: make([]int64, n)}
		for i := range n {
			p.order[i] = int32(i) //nolint:gosec // bounded by maxColdObjects
		}
		sort.Slice(p.order, func(a, b int) bool { return x.Offset(int(p.order[a])) < x.Offset(int(p.order[b])) })
		for j, i := range p.order {
			p.offs[j] = x.Offset(int(i))
			p.pos[i] = int32(j) //nolint:gosec // bounded by maxColdObjects
			if (j == 0 && p.offs[j] != 12) || (j > 0 && p.offs[j] <= p.offs[j-1]) {
				return nil, 0, fmt.Errorf("segment %d: bad object offsets", seg.Seq)
			}
		}
		if n > 0 && p.offs[n-1] >= seg.Size-20 {
			return nil, 0, fmt.Errorf("segment %d: object offset beyond the pack", seg.Seq)
		}
		for i := range n {
			oid := x.OID(i)
			for _, q := range packs {
				if _, ok := q.idx.Find(oid); ok {
					p.skip[p.pos[i]] = true
					dups++
					break
				}
			}
		}
		packs = append(packs, p)
	}
	return packs, total - dups, nil
}

func (c *coldPath) readIndex(ctx context.Context, seg gitstore.Segment) (*git.PackIndex, error) {
	rc, _, err := c.store.OpenObject(ctx, seg.Idx, nil)
	if err != nil {
		return nil, fmt.Errorf("segment %d index: %w", seg.Seq, err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, maxColdIdx+1))
	if err != nil {
		return nil, fmt.Errorf("segment %d index: %w", seg.Seq, err)
	}
	if len(b) > maxColdIdx {
		return nil, fmt.Errorf("segment %d index too large", seg.Seq)
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != seg.IdxSHA256 {
		return nil, fmt.Errorf("segment %d index: digest mismatch", seg.Seq)
	}
	x, err := git.ParsePackIndex(b)
	if err != nil {
		return nil, fmt.Errorf("segment %d index: %w", seg.Seq, err)
	}
	if x.PackChecksum() != seg.SHA {
		return nil, fmt.Errorf("segment %d index: describes pack %s", seg.Seq, x.PackChecksum())
	}
	return x, nil
}

// sendPack streams the concatenation of the segments as one pack on band 1
// of side-band-64k, followed by the flush that ends the response.
func (c *coldPath) sendPack(ctx context.Context, w io.Writer, plan []*coldPack, count int, progress bool) error {
	if progress {
		msg := fmt.Sprintf("Total %d (from %d journal segments)\n", count, len(plan))
		if _, err := (sideband{w: w, band: 2}).Write([]byte(msg)); err != nil {
			return err
		}
	}
	bw := bufio.NewWriterSize(sideband{w: w, band: 1}, sidebandMax)
	h := sha1.New() //nolint:gosec // pack checksum
	out := io.MultiWriter(bw, h)
	var hdr [12]byte
	copy(hdr[:4], "PACK")
	binary.BigEndian.PutUint32(hdr[4:], 2)
	binary.BigEndian.PutUint32(hdr[8:], uint32(count)) //nolint:gosec // bounded by maxColdObjects
	if _, err := out.Write(hdr[:]); err != nil {
		return err
	}
	pos := int64(len(hdr))
	for i, p := range plan {
		if err := copySegment(ctx, c.store, out, plan[:i], p, &pos); err != nil {
			_ = bw.Flush()
			return err
		}
	}
	if _, err := bw.Write(h.Sum(nil)); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	_, err := io.WriteString(w, "0000")
	return err
}

// copySegment writes the objects of p not sent before, rewriting the
// distance of the offset deltas whose base moved; pos is the offset in the
// response pack. The segment is checked against its checksum as it goes.
func copySegment(ctx context.Context, store *gitstore.Store, out io.Writer, earlier []*coldPack, p *coldPack, pos *int64) error {
	rc, obj, err := store.OpenObject(ctx, p.seg.Pack, nil)
	if err != nil {
		return fmt.Errorf("segment %d: %w", p.seg.Seq, err)
	}
	defer func() { _ = rc.Close() }()
	if obj.Size != p.seg.Size {
		return fmt.Errorf("segment %d: size %d, manifest says %d", p.seg.Seq, obj.Size, p.seg.Size)
	}
	sum := sha1.New() //nolint:gosec // pack checksum
	in := bufio.NewReaderSize(io.TeeReader(io.LimitReader(rc, p.seg.Size-20), sum), 64<<10)
	var hdr [12]byte
	if _, err := io.ReadFull(in, hdr[:]); err != nil {
		return fmt.Errorf("segment %d: %w", p.seg.Seq, err)
	}
	if string(hdr[:4]) != "PACK" || binary.BigEndian.Uint32(hdr[4:]) != 2 || int(binary.BigEndian.Uint32(hdr[8:])) != len(p.offs) {
		return fmt.Errorf("segment %d: unexpected pack header", p.seg.Seq)
	}
	bad := func(j int, what string) error {
		return fmt.Errorf("segment %d: object at %d: %s", p.seg.Seq, p.offs[j], what)
	}
	for j, off := range p.offs {
		end := p.seg.Size - 20
		if j+1 < len(p.offs) {
			end = p.offs[j+1]
		}
		if p.skip[j] {
			if _, err := io.CopyN(io.Discard, in, end-off); err != nil {
				return bad(j, err.Error())
			}
			continue
		}
		p.out[j] = *pos
		var head [16]byte
		k := 0
		for {
			b, err := in.ReadByte()
			if err != nil || k == len(head) {
				return bad(j, "bad object header")
			}
			head[k] = b
			k++
			if b&0x80 == 0 {
				break
			}
		}
		used := int64(k)
		if (head[0]>>4)&7 == objOfsDelta {
			dist, n, err := readOfs(in)
			if err != nil {
				return bad(j, err.Error())
			}
			used += int64(n)
			base := off - dist
			bj := sort.Search(len(p.offs), func(i int) bool { return p.offs[i] >= base })
			if dist <= 0 || bj >= j || p.offs[bj] != base {
				return bad(j, "delta base is not an earlier object")
			}
			baseOut := p.out[bj]
			if p.skip[bj] {
				if baseOut, err = firstCopy(earlier, p.idx.OID(int(p.order[bj]))); err != nil {
					return bad(j, err.Error())
				}
			}
			enc := encodeOfs(*pos - baseOut)
			if _, err := out.Write(append(head[:k:k], enc...)); err != nil {
				return err
			}
			*pos += int64(k + len(enc))
		} else {
			if _, err := out.Write(head[:k]); err != nil {
				return err
			}
			*pos += int64(k)
		}
		rest := end - off - used
		if rest < 0 {
			return bad(j, "truncated")
		}
		if _, err := io.CopyN(out, in, rest); err != nil {
			return err
		}
		*pos += rest
	}
	var trailer [20]byte
	if _, err := io.ReadFull(rc, trailer[:]); err != nil {
		return fmt.Errorf("segment %d: %w", p.seg.Seq, err)
	}
	if !bytes.Equal(trailer[:], sum.Sum(nil)) || hex.EncodeToString(trailer[:]) != p.seg.SHA {
		return fmt.Errorf("segment %d: checksum mismatch", p.seg.Seq)
	}
	return nil
}

// firstCopy returns where the object oid went in the response: in the
// first earlier segment that has it.
func firstCopy(earlier []*coldPack, oid []byte) (int64, error) {
	for _, q := range earlier {
		if i, ok := q.idx.Find(oid); ok && !q.skip[q.pos[i]] {
			return q.out[q.pos[i]], nil
		}
	}
	return 0, errors.New("duplicate base not found")
}

// readOfs reads the base distance of an offset delta.
func readOfs(r io.ByteReader) (int64, int, error) {
	c, err := r.ReadByte()
	if err != nil {
		return 0, 0, err
	}
	n := 1
	dist := int64(c & 0x7f)
	for c&0x80 != 0 {
		if dist >= 1<<55 {
			return 0, 0, errors.New("delta offset overflow")
		}
		if c, err = r.ReadByte(); err != nil {
			return 0, 0, err
		}
		n++
		dist = (dist+1)<<7 | int64(c&0x7f)
	}
	return dist, n, nil
}

// encodeOfs encodes a base distance as git does.
func encodeOfs(dist int64) []byte {
	var buf [10]byte
	i := len(buf) - 1
	buf[i] = byte(dist & 0x7f)
	for dist >>= 7; dist != 0; dist >>= 7 {
		dist--
		i--
		buf[i] = 0x80 | byte(dist&0x7f) //nolint:gosec // masked to 7 bits
	}
	return buf[i:]
}
