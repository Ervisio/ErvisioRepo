package gittransport

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// The cold path answers git-upload-pack on a repository that is not hot
// from its journal, without hydrating it or renewing its stay in the hot
// tier: ref advertisements (v0, v1, v2 ls-refs) from the ref snapshot of
// the manifest seq, and v2 fetches of clients a few pushes behind from
// the journal segments (coldfetch.go). Anything it cannot answer exactly
// as git would goes to the hot path, before a byte is written.

const (
	// coldRequestLimit bounds a v2 request read by the cold path; a larger
	// one is replayed to git (HTTP) or refused (SSH).
	coldRequestLimit = 4 << 20
	snapCacheBytes   = 64 << 20
	zeroOID          = "0000000000000000000000000000000000000000"
)

// hiddenRefs are never advertised nor fetched by tip (uploadpack.hideRefs,
// see Server.args): the upstream refs of a repository that follows an
// external one.
var hiddenRefs = []string{"refs/upstream"}

// refHidden mirrors git's ref_is_hidden for hiddenRefs.
func refHidden(name string) bool {
	for _, p := range hiddenRefs {
		if rest, ok := strings.CutPrefix(name, p); ok && (rest == "" || rest[0] == '/') {
			return true
		}
	}
	return false
}

// coldPath holds the state of the cold path of a Server.
type coldPath struct {
	s     *Server
	store *gitstore.Store
	q     *dbgen.Queries
	caps  capsCache
	snaps snapCache
}

func newColdPath(s *Server) *coldPath {
	c := &coldPath{s: s, store: s.o.Tier.Store(), q: dbgen.New(s.o.Pool), snaps: snapCache{m: map[snapKey]*list.Element{}, l: list.New()}}
	c.caps = capsCache{s: s, root: s.o.Tier.HotRoot()}
	return c
}

// coldRepo is a repository whose refs are read from its journal.
type coldRepo struct {
	id     uuid.UUID
	snap   *gitstore.RefsSnapshot
	peeled map[string]string
	caps   *advertCaps
	names  []string // advertised refs, sorted
}

// open returns the cold state of repo, or false when the request must take
// the hot path: hot or degraded repository, pushes not yet journaled, ref
// snapshot or peeled tags unknown, capabilities unavailable.
func (c *coldPath) open(ctx context.Context, repo repos.Repo) (*coldRepo, bool) {
	if repo.StorageState == gitstore.StateHot {
		return nil, false
	}
	row, err := c.q.GetRepoJournal(ctx, repo.ID)
	if err != nil {
		return nil, false
	}
	switch row.StorageState {
	case gitstore.StateCold, gitstore.StateEvicting, gitstore.StateHydrating:
	default:
		return nil, false
	}
	if row.JournalDirtySince.Valid || row.ManifestSeq <= 0 {
		return nil, false
	}
	snap, err := c.snapshot(ctx, repo.ID, row.ManifestSeq)
	if err != nil {
		c.s.o.Log.WarnContext(ctx, "git cold path: load ref snapshot", "repo", repo.FullName(), "error", err)
		return nil, false
	}
	if snap.Head == "" || refHidden(snap.Head) {
		return nil, false
	}
	peeled := snap.Peeled
	if peeled == nil {
		if peeled, err = c.storedPeeled(ctx, repo.ID, snap); err != nil {
			return nil, false
		}
	}
	caps := c.caps.get(ctx)
	if caps == nil {
		return nil, false
	}
	r := &coldRepo{id: repo.ID, snap: snap, peeled: peeled, caps: caps}
	for name := range snap.Refs {
		if !refHidden(name) {
			r.names = append(r.names, name)
		}
	}
	slices.Sort(r.names)
	return r, true
}

// storedPeeled returns the peeled tags recorded at eviction for a snapshot
// written before snapshots held them.
func (c *coldPath) storedPeeled(ctx context.Context, repo uuid.UUID, snap *gitstore.RefsSnapshot) (map[string]string, error) {
	tags := false
	for name := range snap.Refs {
		if strings.HasPrefix(name, "refs/tags/") {
			tags = true
			break
		}
	}
	if !tags {
		return map[string]string{}, nil
	}
	b, err := c.q.GetRefsPeeled(ctx, dbgen.GetRefsPeeledParams{RepoID: repo, Seq: snap.Seq})
	if err != nil {
		return nil, fmt.Errorf("peeled refs: %w", err)
	}
	peeled := map[string]string{}
	if err := json.Unmarshal(b, &peeled); err != nil {
		return nil, fmt.Errorf("peeled refs: %w", err)
	}
	for name := range peeled {
		if _, ok := snap.Refs[name]; !ok {
			return nil, errors.New("peeled refs do not match the snapshot")
		}
	}
	return peeled, nil
}

func (c *coldPath) snapshot(ctx context.Context, repo uuid.UUID, seq int64) (*gitstore.RefsSnapshot, error) {
	key := snapKey{repo: repo, seq: seq}
	if s, ok := c.snaps.get(key); ok {
		return s, nil
	}
	s, err := c.store.LoadRefs(ctx, repo, seq)
	if err != nil {
		return nil, err
	}
	c.snaps.put(key, s)
	return s, nil
}

// advertiseV0 is the v0 (or v1) ref advertisement of upload-pack.
func (r *coldRepo) advertiseV0(version int) []byte {
	var b pktBuf
	if version == 1 {
		b.line("version 1\n")
	}
	headOID := r.snap.Refs[r.snap.Head]
	caps := r.caps.v0("")
	if headOID != "" {
		caps = r.caps.v0(r.snap.Head)
	}
	first := true
	ref := func(oid, name, peeled string) {
		if first {
			b.line(oid + " " + name + "\x00" + caps + "\n")
			first = false
		} else {
			b.line(oid + " " + name + "\n")
		}
		if peeled != "" {
			b.line(peeled + " " + name + "^{}\n")
		}
	}
	if headOID != "" {
		ref(headOID, "HEAD", r.peeled[r.snap.Head])
	}
	for _, name := range r.names {
		ref(r.snap.Refs[name], name, r.peeled[name])
	}
	if first {
		b.line(zeroOID + " capabilities^{}\x00" + caps + "\n")
	}
	b.flush()
	return b.Bytes()
}

// maxPrefixes is git's TOO_MANY_PREFIXES: past it ls-refs ignores them.
const maxPrefixes = 65536

// lsRefs answers the v2 ls-refs command; false for an argument git would
// refuse.
func (r *coldRepo) lsRefs(args []string) ([]byte, bool) {
	var peel, symrefs, unborn bool
	var prefixes []string
	for _, a := range args {
		switch {
		case a == "peel":
			peel = true
		case a == "symrefs":
			symrefs = true
		case a == "unborn":
			unborn = r.caps.unborn
		case strings.HasPrefix(a, "ref-prefix "):
			if len(prefixes) < maxPrefixes {
				prefixes = append(prefixes, strings.TrimPrefix(a, "ref-prefix "))
			}
		default:
			return nil, false
		}
	}
	if len(prefixes) >= maxPrefixes {
		prefixes = nil
	}
	match := func(name string) bool {
		if len(prefixes) == 0 {
			return true
		}
		for _, p := range prefixes {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
		return false
	}
	var b pktBuf
	line := func(oid, name, target, peeled string) {
		s := oid + " " + name
		if symrefs && target != "" {
			s += " symref-target:" + target
		}
		if peel && peeled != "" {
			s += " peeled:" + peeled
		}
		b.line(s + "\n")
	}
	if match("HEAD") {
		if oid := r.snap.Refs[r.snap.Head]; oid != "" {
			line(oid, "HEAD", r.snap.Head, r.peeled[r.snap.Head])
		} else if unborn && symrefs {
			b.line("unborn HEAD symref-target:" + r.snap.Head + "\n")
		}
	}
	for _, name := range r.names {
		if match(name) {
			line(r.snap.Refs[name], name, "", r.peeled[name])
		}
	}
	b.flush()
	return b.Bytes(), true
}

// v2Request is one protocol v2 command.
type v2Request struct {
	command string
	args    []string
	end     bool // a lone flush: the client ends the session
}

// readRequest reads a v2 request. ok is false for anything the cold path
// leaves to git: unknown capability, other object format, no command.
func readRequest(p *pktReader) (req v2Request, ok bool, err error) {
	first := true
	for {
		kind, data, err := p.next()
		if err != nil {
			if first && err == io.EOF {
				return req, false, io.EOF
			}
			return req, false, err
		}
		switch kind {
		case pktFlush:
			if first {
				req.end = true
				return req, true, nil
			}
			return req, req.command != "", nil
		case pktDelim:
			if req.command == "" {
				return req, false, nil
			}
			return readArgs(p, req)
		case pktEnd:
			return req, false, nil
		}
		first = false
		line := strings.TrimSuffix(string(data), "\n")
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "command":
			if req.command != "" {
				return req, false, nil
			}
			req.command = value
		case "object-format":
			if value != "sha1" {
				return req, false, nil
			}
		case "agent", "session-id", "server-option":
		default:
			return req, false, nil
		}
	}
}

func readArgs(p *pktReader, req v2Request) (v2Request, bool, error) {
	for {
		kind, data, err := p.next()
		if err != nil {
			return req, false, err
		}
		switch kind {
		case pktFlush:
			return req, true, nil
		case pktData:
			req.args = append(req.args, strings.TrimSuffix(string(data), "\n"))
		default:
			return req, false, nil
		}
	}
}

// protocolVersion is the protocol a sanitized GIT_PROTOCOL selects: the
// highest version=N that git knows (0, 1 or 2).
func protocolVersion(protocol string) int {
	v := 0
	for f := range strings.SplitSeq(protocol, ":") {
		switch f {
		case "version=1":
			v = max(v, 1)
		case "version=2":
			v = 2
		}
	}
	return v
}

// CanServeCold reports whether an advertisement of req would be answered by
// the cold path (an HTTP HEAD needs no body).
func (s *Server) CanServeCold(ctx context.Context, req *Request) bool {
	if s.cold == nil || req.Service != UploadPack || !req.AdvertiseRefs {
		return false
	}
	_, ok := s.cold.open(ctx, req.Repo)
	return ok
}

// TryCold answers a Smart HTTP upload-pack request of a repository that is
// not hot from its journal. It returns false, having written nothing, when
// the request needs the hot repository; req.Stdin then still yields the
// whole request. The error reports a failure after the response started.
func (s *Server) TryCold(ctx context.Context, req *Request) (bool, error) {
	c := s.cold
	if c == nil || req.Service != UploadPack || !req.StatelessRPC {
		return false, nil
	}
	version := protocolVersion(SanitizeProtocol(req.Protocol))
	if !req.AdvertiseRefs && (version != 2 || req.Stdin == nil) {
		return false, nil
	}
	r, ok := c.open(ctx, req.Repo)
	if !ok {
		return false, nil
	}
	ctx, w, stop := s.guard(ctx, req)
	defer stop()
	if req.AdvertiseRefs {
		out := r.caps.v2
		if version != 2 {
			out = r.advertiseV0(version)
		}
		_, err := w.Write(out)
		return true, err
	}
	p := newPktReader(activityReader{r: req.Stdin, act: w.act}, coldRequestLimit)
	rq, ok, err := readRequest(p)
	if err == nil && ok && !rq.end {
		switch rq.command {
		case "ls-refs":
			if out, ok := r.lsRefs(rq.args); ok {
				_, err := w.Write(out)
				return true, err
			}
		case "fetch":
			if served, err := c.fetch(ctx, r, rq.args, w); served {
				return true, err
			}
		}
	}
	req.Stdin = p.replay()
	return false, nil
}

// ServeColdSession runs a protocol v2 upload-pack session of an SSH client
// on a repository that is not hot: ls-refs and the fetches it can serve
// from the journal, every other request through git on the hydrated
// repository. It returns false, having read and written nothing, when the
// whole session must take the hot path. A non-nil error comes with exit
// code 1.
func (s *Server) ServeColdSession(ctx context.Context, req *Request) (bool, int, error) {
	c := s.cold
	if c == nil || req.Service != UploadPack || req.StatelessRPC || req.Stdin == nil ||
		protocolVersion(SanitizeProtocol(req.Protocol)) != 2 {
		return false, 0, nil
	}
	r, ok := c.open(ctx, req.Repo)
	if !ok {
		return false, 0, nil
	}
	ctx, w, stop := s.guard(ctx, req)
	defer stop()
	if _, err := w.Write(r.caps.v2); err != nil {
		return true, 1, fmt.Errorf("write capabilities: %w", err)
	}
	var lease *gitstore.Lease
	defer func() { lease.Release() }()
	p := newPktReader(activityReader{r: req.Stdin, act: w.act}, coldRequestLimit)
	for {
		p.reset()
		rq, ok, err := readRequest(p)
		switch {
		case errors.Is(err, io.EOF), err == nil && ok && rq.end:
			return true, 0, nil
		case errors.Is(err, errRequestSize):
			return true, 1, err
		case err != nil:
			if cause := context.Cause(ctx); cause != nil {
				return true, 1, cause
			}
			return true, 1, fmt.Errorf("read request: %w", err)
		}
		if lease == nil && ok {
			served, err := s.coldRequest(ctx, req.Repo, rq, w)
			if err != nil {
				return true, 1, err
			}
			if served {
				continue
			}
		}
		if lease == nil {
			if lease, err = s.Acquire(ctx, req); err != nil {
				return true, 1, err
			}
		}
		// One request per git run (--stateless-rpc): the capabilities are
		// already out. Its output goes through w, which keeps the session
		// alive for the idle watch.
		sub := *req
		sub.StatelessRPC, sub.AdvertiseRefs, sub.Protocol = true, false, "version=2"
		sub.Stdin, sub.Stdout = bytes.NewReader(p.seen.Bytes()), w
		if code, err := s.Run(ctx, lease, &sub); err != nil || code != 0 {
			return true, max(code, 1), err
		}
	}
}

// coldRequest answers one request of a cold SSH session if the repository
// is still cold.
func (s *Server) coldRequest(ctx context.Context, repo repos.Repo, rq v2Request, w io.Writer) (bool, error) {
	r, ok := s.cold.open(ctx, repo)
	if !ok {
		return false, nil
	}
	switch rq.command {
	case "ls-refs":
		if out, ok := r.lsRefs(rq.args); ok {
			_, err := w.Write(out)
			return true, err
		}
	case "fetch":
		return s.cold.fetch(ctx, r, rq.args, w)
	}
	return false, nil
}

// guardedWriter is the output of a cold response, watched like a git
// process: idle and duration limits, flushed after every write.
type guardedWriter struct {
	flushWriter
}

// guard applies the transfer limits to a cold response; stop ends them.
func (s *Server) guard(ctx context.Context, req *Request) (context.Context, guardedWriter, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	ctx, stopTimer := context.WithTimeoutCause(ctx, s.o.MaxDuration, ErrTooLong)
	act := &activity{}
	act.touch()
	done := make(chan struct{})
	go s.watch(ctx, act, cancel, req.Abort, done)
	return ctx, guardedWriter{flushWriter{w: req.Stdout, act: act}}, func() {
		close(done)
		stopTimer()
		cancel(nil)
	}
}

// snapCache keeps recently read ref snapshots, bounded in bytes. A
// snapshot never changes once written, so entries never go stale.
type snapCache struct {
	mu    sync.Mutex
	m     map[snapKey]*list.Element
	l     *list.List
	bytes int64
}

type snapKey struct {
	repo uuid.UUID
	seq  int64
}

type snapEntry struct {
	key  snapKey
	snap *gitstore.RefsSnapshot
	size int64
}

func (c *snapCache) get(k snapKey) (*gitstore.RefsSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok {
		return nil, false
	}
	c.l.MoveToFront(e)
	return e.Value.(*snapEntry).snap, true //nolint:forcetypeassert // only snapEntry values
}

func (c *snapCache) put(k snapKey, s *gitstore.RefsSnapshot) {
	size := int64(256)
	for name := range s.Refs {
		size += int64(len(name)) + 96
	}
	size += int64(len(s.Peeled)) * 96
	if s.Fetch != nil {
		size += int64(len(s.Fetch.Frontier)) * 56
	}
	if size > snapCacheBytes/4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[k]; ok {
		return
	}
	c.m[k] = c.l.PushFront(&snapEntry{key: k, snap: s, size: size})
	c.bytes += size
	for c.bytes > snapCacheBytes {
		e := c.l.Back()
		ent := e.Value.(*snapEntry) //nolint:forcetypeassert // only snapEntry values
		c.l.Remove(e)
		delete(c.m, ent.key)
		c.bytes -= ent.size
	}
}
