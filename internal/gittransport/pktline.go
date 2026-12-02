package gittransport

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// pkt-line framing (gitprotocol-common(5)).
const (
	pktMax     = 65520
	pktDataMax = pktMax - 4
	// sidebandMax is the payload of one side-band-64k packet.
	sidebandMax = pktDataMax - 1
)

// Packet kinds returned by pktReader.next.
const (
	pktData = iota
	pktFlush
	pktDelim
	pktEnd // response end (0002), never valid in a request
)

var (
	errPktFormat   = errors.New("malformed pkt-line")
	errRequestSize = errors.New("request too large")
)

// pktReader reads pkt-lines and keeps a copy of every byte read, so that a
// request the cold path cannot answer is replayed to git untouched.
type pktReader struct {
	r     *bufio.Reader
	seen  bytes.Buffer
	limit int
}

func newPktReader(r io.Reader, limit int) *pktReader {
	return &pktReader{r: bufio.NewReaderSize(r, 64<<10), limit: limit}
}

// next returns the kind and payload of the next packet. io.EOF means the
// input ended cleanly between packets.
func (p *pktReader) next() (int, []byte, error) {
	var hdr [4]byte
	n, err := io.ReadFull(p.r, hdr[:])
	p.seen.Write(hdr[:n])
	if err != nil {
		if err == io.ErrUnexpectedEOF {
			return 0, nil, errPktFormat
		}
		return 0, nil, err
	}
	size, err := strconv.ParseUint(string(hdr[:]), 16, 16)
	if err != nil {
		return 0, nil, errPktFormat
	}
	switch {
	case size == 0:
		return pktFlush, nil, nil
	case size == 1:
		return pktDelim, nil, nil
	case size == 2:
		return pktEnd, nil, nil
	case size < 4:
		return 0, nil, errPktFormat
	}
	if p.seen.Len()+int(size) > p.limit {
		return 0, nil, errRequestSize
	}
	data := make([]byte, size-4)
	n, err = io.ReadFull(p.r, data)
	p.seen.Write(data[:n])
	if err != nil {
		return 0, nil, errPktFormat
	}
	return pktData, data, nil
}

// reset forgets the bytes read so far (next request of a session).
func (p *pktReader) reset() { p.seen.Reset() }

// replay returns the bytes read so far followed by the rest of src.
func (p *pktReader) replay() io.Reader {
	return io.MultiReader(bytes.NewReader(p.seen.Bytes()), p.r)
}

// writePkt writes one data packet.
func writePkt(w io.Writer, s string) error {
	if len(s) > pktDataMax {
		return fmt.Errorf("pkt-line of %d bytes", len(s))
	}
	_, err := fmt.Fprintf(w, "%04x%s", len(s)+4, s)
	return err
}

// pktBuf accumulates a response before it is written at once.
type pktBuf struct{ bytes.Buffer }

func (b *pktBuf) line(s string) { _ = writePkt(&b.Buffer, s) }
func (b *pktBuf) flush()        { b.WriteString("0000") }
func (b *pktBuf) delim()        { b.WriteString("0001") }

// sideband frames writes as side-band-64k packets of one band.
type sideband struct {
	w    io.Writer
	band byte
}

// Write sends p in packets of at most sidebandMax bytes, one write each.
func (s sideband) Write(p []byte) (int, error) {
	n := 0
	buf := make([]byte, 0, 5+min(len(p), sidebandMax))
	for len(p) > 0 {
		chunk := p[:min(len(p), sidebandMax)]
		buf = fmt.Appendf(buf[:0], "%04x", len(chunk)+5)
		buf = append(append(buf, s.band), chunk...)
		if _, err := s.w.Write(buf); err != nil {
			return n, err
		}
		n += len(chunk)
		p = p[len(chunk):]
	}
	return n, nil
}
