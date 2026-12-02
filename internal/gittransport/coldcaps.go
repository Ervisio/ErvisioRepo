package gittransport

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// The capabilities the cold path advertises are those of the local git,
// captured from a probe repository with the same arguments as a real
// upload-pack, so that both paths answer byte for byte the same.
const (
	capsRefresh = time.Hour // a git upgrade changes the agent string
	capsRetry   = time.Minute
	probeSymref = " symref=HEAD:refs/heads/main"
)

// advertCaps is what a cold advertisement needs from the local git.
type advertCaps struct {
	v2 []byte // the whole protocol v2 capability advertisement
	// v0 capabilities of the first ref line, around the symref of HEAD.
	v0Pre, v0Post string
	unborn        bool // ls-refs honours the unborn argument
}

// v0 returns the v0/v1 capabilities for a HEAD pointing at head ("" when
// HEAD does not resolve).
func (c *advertCaps) v0(head string) string {
	if head == "" {
		return c.v0Pre + c.v0Post
	}
	return c.v0Pre + " symref=HEAD:" + head + c.v0Post
}

// capsCache captures the capabilities on first use and refreshes them.
type capsCache struct {
	s    *Server
	root string // where probe repositories are created

	mu     sync.Mutex
	cur    *advertCaps
	at     time.Time
	failed time.Time
}

// get returns the capabilities, or nil when they cannot be captured.
func (c *capsCache) get(ctx context.Context) *advertCaps {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.cur != nil && now.Sub(c.at) < capsRefresh {
		return c.cur
	}
	if !c.failed.IsZero() && now.Sub(c.failed) < capsRetry {
		return nil
	}
	caps, err := c.capture(context.WithoutCancel(ctx))
	if err != nil {
		c.s.o.Log.WarnContext(ctx, "git cold path disabled: capture upload-pack capabilities", "error", err)
		c.cur, c.failed = nil, now
		return nil
	}
	c.cur, c.at, c.failed = caps, now, time.Time{}
	return caps
}

func (c *capsCache) capture(ctx context.Context) (*advertCaps, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	path := filepath.Join(c.root, ".probe", "upload-pack-"+hex.EncodeToString(rnd[:])+".git")
	defer func() { _ = os.RemoveAll(path) }()
	if err := git.InitBare(ctx, path, "main"); err != nil {
		return nil, err
	}
	advertise := func(protocol string) ([]byte, error) {
		req := &Request{Service: UploadPack, StatelessRPC: true, AdvertiseRefs: true}
		var env []string
		if protocol != "" {
			env = []string{"GIT_PROTOCOL=" + protocol}
		}
		var out bytes.Buffer
		err := git.Exec(ctx, git.Cmd{RepoPath: path, Args: c.s.args(req, path), Env: env, Stdout: &out})
		return out.Bytes(), err
	}
	v2, err := advertise("version=2")
	if err != nil {
		return nil, err
	}
	empty, err := advertise("")
	if err != nil {
		return nil, err
	}
	emptyV1, err := advertise("version=1")
	if err != nil {
		return nil, err
	}
	if err := probeCommit(ctx, path); err != nil {
		return nil, err
	}
	full, err := advertise("")
	if err != nil {
		return nil, err
	}

	emptyCaps, err := firstCaps(empty, "capabilities^{}")
	if err != nil {
		return nil, err
	}
	fullCaps, err := firstCaps(full, "HEAD")
	if err != nil {
		return nil, err
	}
	pre, post, ok := strings.Cut(fullCaps, probeSymref)
	switch {
	case !ok || strings.Contains(post, " symref="):
		return nil, fmt.Errorf("unexpected v0 capabilities %q", fullCaps)
	case pre+post != emptyCaps:
		return nil, fmt.Errorf("v0 capabilities %q and %q differ", fullCaps, emptyCaps)
	case strings.Contains(fullCaps, "session-id="), bytes.Contains(v2, []byte("session-id")):
		// A per-process value cannot be replayed.
		return nil, errors.New("session IDs are advertised")
	}
	var want pktBuf
	want.line("version 1\n")
	want.Write(empty)
	if !bytes.Equal(emptyV1, want.Bytes()) {
		return nil, errors.New("unexpected protocol v1 advertisement")
	}
	caps := &advertCaps{v2: v2, v0Pre: pre, v0Post: post}
	if err := checkV2(v2, caps); err != nil {
		return nil, err
	}
	return caps, nil
}

// probeCommit points refs/heads/main of the probe at an empty commit.
func probeCommit(ctx context.Context, path string) error {
	var tree bytes.Buffer
	if err := git.Exec(ctx, git.Cmd{RepoPath: path, Args: []string{"hash-object", "-t", "tree", "-w", "--stdin"},
		Stdin: strings.NewReader(""), Stdout: &tree}); err != nil {
		return err
	}
	body := "tree " + strings.TrimSpace(tree.String()) + "\n" +
		"author probe <probe@localhost> 0 +0000\ncommitter probe <probe@localhost> 0 +0000\n\nprobe\n"
	var commit bytes.Buffer
	if err := git.Exec(ctx, git.Cmd{RepoPath: path, Args: []string{"hash-object", "-t", "commit", "-w", "--stdin"},
		Stdin: strings.NewReader(body), Stdout: &commit}); err != nil {
		return err
	}
	_, err := git.Run(ctx, path, "update-ref", "refs/heads/main", strings.TrimSpace(commit.String()))
	return err
}

// firstCaps returns the capabilities of the first ref line of a v0
// advertisement, checking that the line names ref.
func firstCaps(adv []byte, ref string) (string, error) {
	p := newPktReader(bytes.NewReader(adv), len(adv)+1)
	kind, data, err := p.next()
	if err != nil || kind != pktData {
		return "", fmt.Errorf("unexpected v0 advertisement %q", adv)
	}
	line, caps, ok := strings.Cut(strings.TrimSuffix(string(data), "\n"), "\x00")
	if _, name, _ := strings.Cut(line, " "); !ok || name != ref {
		return "", fmt.Errorf("unexpected v0 advertisement %q", adv)
	}
	return caps, nil
}

// checkV2 reads the v2 advertisement: version line, capabilities, flush.
func checkV2(adv []byte, caps *advertCaps) error {
	p := newPktReader(bytes.NewReader(adv), len(adv)+1)
	kind, data, err := p.next()
	if err != nil || kind != pktData || string(data) != "version 2\n" {
		return fmt.Errorf("unexpected v2 advertisement %q", adv)
	}
	for {
		kind, data, err := p.next()
		switch {
		case err != nil:
			return fmt.Errorf("unexpected v2 advertisement %q", adv)
		case kind == pktFlush:
			if _, _, err := p.next(); err == nil {
				return fmt.Errorf("unexpected v2 advertisement %q", adv)
			}
			return nil
		case kind != pktData:
			return fmt.Errorf("unexpected v2 advertisement %q", adv)
		}
		name, value, _ := strings.Cut(strings.TrimSuffix(string(data), "\n"), "=")
		if name == "ls-refs" && slices.Contains(strings.Fields(value), "unborn") {
			caps.unborn = true
		}
	}
}
