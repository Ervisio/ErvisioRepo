package git

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // the pack index format is SHA-1
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
)

// ErrBadPackIndex is returned by ParsePackIndex.
var ErrBadPackIndex = errors.New("git: invalid pack index")

// PackIndex is a version 2 pack index (.idx) held in memory.
type PackIndex struct {
	n      int
	fanout []byte // 256 big-endian counts
	oids   []byte // n sorted 20-byte object IDs
	offs   []byte // n big-endian 32-bit offsets
	large  []byte // 64-bit offsets
	pack   []byte // checksum of the pack
}

// ParsePackIndex checks and parses a version 2 index of a SHA-1 pack.
func ParsePackIndex(b []byte) (*PackIndex, error) {
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrBadPackIndex, fmt.Sprintf(format, a...))
	}
	const head = 8 + 256*4
	if len(b) < head+40 || !bytes.Equal(b[:4], []byte{0xff, 't', 'O', 'c'}) || binary.BigEndian.Uint32(b[4:8]) != 2 {
		return nil, bad("not a version 2 index")
	}
	sum := sha1.Sum(b[:len(b)-20]) //nolint:gosec // format checksum
	if !bytes.Equal(sum[:], b[len(b)-20:]) {
		return nil, bad("checksum mismatch")
	}
	x := &PackIndex{fanout: b[8:head]}
	prev := uint32(0)
	for i := range 256 {
		c := binary.BigEndian.Uint32(x.fanout[4*i:])
		if c < prev {
			return nil, bad("fanout not sorted")
		}
		prev = c
	}
	x.n = int(prev)
	rest := b[head : len(b)-40]
	if x.n > len(rest)/28 {
		return nil, bad("truncated")
	}
	x.oids = rest[:20*x.n]
	x.offs = rest[24*x.n : 28*x.n] // after the CRC32 table
	x.large = rest[28*x.n:]
	if len(x.large)%8 != 0 {
		return nil, bad("bad large offset table")
	}
	x.pack = b[len(b)-40 : len(b)-20]
	nLarge := len(x.large) / 8
	for i := range x.n {
		if i > 0 && bytes.Compare(x.oids[20*(i-1):20*i], x.oids[20*i:20*i+20]) >= 0 {
			return nil, bad("object IDs not sorted")
		}
		if o := binary.BigEndian.Uint32(x.offs[4*i:]); o&0x80000000 != 0 && int(o&0x7fffffff) >= nLarge {
			return nil, bad("bad large offset")
		}
	}
	for i := range 256 {
		lo := 0
		if i > 0 {
			lo = int(binary.BigEndian.Uint32(x.fanout[4*(i-1):]))
		}
		hi := int(binary.BigEndian.Uint32(x.fanout[4*i:]))
		if lo < hi && (x.oids[20*lo] != byte(i) || x.oids[20*(hi-1)] != byte(i)) {
			return nil, bad("fanout does not match the object IDs")
		}
	}
	return x, nil
}

// Len is the number of objects.
func (x *PackIndex) Len() int { return x.n }

// OID returns the raw ID of object i (in ID order).
func (x *PackIndex) OID(i int) []byte { return x.oids[20*i : 20*i+20] }

// Offset returns the offset of object i in the pack.
func (x *PackIndex) Offset(i int) int64 {
	o := binary.BigEndian.Uint32(x.offs[4*i:])
	if o&0x80000000 == 0 {
		return int64(o)
	}
	return int64(binary.BigEndian.Uint64(x.large[8*int(o&0x7fffffff):])) //nolint:gosec // pack offsets fit in int64
}

// PackChecksum is the hex checksum of the pack the index describes.
func (x *PackIndex) PackChecksum() string { return hex.EncodeToString(x.pack) }

// Has reports whether the pack holds the object with the hex ID oid.
func (x *PackIndex) Has(oid string) bool {
	raw, err := hex.DecodeString(oid)
	if err != nil {
		return false
	}
	_, ok := x.Find(raw)
	return ok
}

// Find returns the index of the object with the raw ID raw.
func (x *PackIndex) Find(raw []byte) (int, bool) {
	if len(raw) != 20 {
		return 0, false
	}
	lo := 0
	if raw[0] > 0 {
		lo = int(binary.BigEndian.Uint32(x.fanout[4*(int(raw[0])-1):]))
	}
	hi := int(binary.BigEndian.Uint32(x.fanout[4*int(raw[0]):]))
	i := lo + sort.Search(hi-lo, func(k int) bool { return bytes.Compare(x.oids[20*(lo+k):20*(lo+k)+20], raw) >= 0 })
	return i, i < hi && bytes.Equal(x.oids[20*i:20*i+20], raw)
}
