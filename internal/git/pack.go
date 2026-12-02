package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrChecksum is returned when a pack or pack index does not match the
// checksum it was announced with.
var ErrChecksum = errors.New("git: checksum mismatch")

// indexPackTimeout bounds the index-pack fallback of one pack.
const indexPackTimeout = 2 * time.Hour

// StagedPack is a pack written into objects/pack under a temporary name,
// waiting for its index. Nothing in the repository sees it until Install
// (or IndexPack) gives it its final name; Discard removes what is left.
type StagedPack struct {
	dir     string // <repo>/objects/pack
	sha     string // git pack checksum, lowercase hex
	hashLen int
	pack    string // temporary pack file
	idx     string // temporary index file, once AddIndex succeeded
}

// StagePack copies the pack read from r into objects/pack of the bare
// repository at repoPath under a temporary name. It checks the sha256 of
// the bytes against sha256Hex and the pack trailer against sha, the git
// checksum the pack is named after; a mismatch is ErrChecksum.
func StagePack(repoPath, sha string, r io.Reader, sha256Hex string) (*StagedPack, error) {
	if !filepath.IsAbs(repoPath) {
		return nil, ErrNotRepoPath
	}
	if err := ValidateObjectID(sha); err != nil {
		return nil, err
	}
	p := &StagedPack{dir: filepath.Join(repoPath, "objects", "pack"), sha: sha, hashLen: len(sha) / 2}
	path, err := p.write("tmp_pack_*", r, sha256Hex, func(f *os.File, size int64) error {
		if size < 12+int64(p.hashLen) {
			return fmt.Errorf("%w: pack %s is %d bytes", ErrChecksum, sha, size)
		}
		trailer := make([]byte, p.hashLen)
		if _, err := f.ReadAt(trailer, size-int64(p.hashLen)); err != nil {
			return fmt.Errorf("read pack trailer: %w", err)
		}
		if got := hex.EncodeToString(trailer); got != sha {
			return fmt.Errorf("%w: pack trailer is %s, expected %s", ErrChecksum, got, sha)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	p.pack = path
	return p, nil
}

// AddIndex copies the pack index read from r next to the staged pack and
// checks its sha256 against sha256Hex, its header and that it indexes this
// very pack. On error the pack stays staged, ready for IndexPack.
func (p *StagedPack) AddIndex(r io.Reader, sha256Hex string) error {
	if p.pack == "" {
		return errors.New("git: pack not staged")
	}
	path, err := p.write("tmp_idx_*", r, sha256Hex, func(f *os.File, size int64) error {
		// v2 header, fan-out table, then the pack and index checksums.
		if size < 8+256*4+2*int64(p.hashLen) {
			return fmt.Errorf("%w: index of %s is %d bytes", ErrChecksum, p.sha, size)
		}
		head := make([]byte, 8)
		if _, err := f.ReadAt(head, 0); err != nil {
			return fmt.Errorf("read index header: %w", err)
		}
		if !bytes.Equal(head, []byte{0xff, 't', 'O', 'c', 0, 0, 0, 2}) {
			return fmt.Errorf("%w: index of %s is not a version 2 pack index", ErrChecksum, p.sha)
		}
		packSum := make([]byte, p.hashLen)
		if _, err := f.ReadAt(packSum, size-2*int64(p.hashLen)); err != nil {
			return fmt.Errorf("read index trailer: %w", err)
		}
		if got := hex.EncodeToString(packSum); got != p.sha {
			return fmt.Errorf("%w: index is for pack %s, expected %s", ErrChecksum, got, p.sha)
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.idx = path
	return nil
}

// Install gives the staged pack and index their final names: the pack
// first, the index last, since git only looks at packs through their index.
func (p *StagedPack) Install() error {
	if p.pack == "" || p.idx == "" {
		return errors.New("git: pack and index must both be staged")
	}
	base := filepath.Join(p.dir, "pack-"+p.sha)
	if err := os.Rename(p.pack, base+".pack"); err != nil {
		return fmt.Errorf("install pack %s: %w", p.sha, err)
	}
	p.pack = ""
	if err := os.Rename(p.idx, base+".idx"); err != nil {
		return fmt.Errorf("install index of %s: %w", p.sha, err)
	}
	p.idx = ""
	return nil
}

// IndexPack builds the index of the staged pack with git index-pack, for
// when no usable index came with it, and installs both.
func (p *StagedPack) IndexPack(ctx context.Context) error {
	if p.pack == "" {
		return errors.New("git: pack not staged")
	}
	f, err := os.Open(p.pack)
	if err != nil {
		return fmt.Errorf("open staged pack: %w", err)
	}
	defer func() { _ = f.Close() }()
	repoPath := filepath.Dir(filepath.Dir(p.dir))
	var out bytes.Buffer
	if err := Exec(ctx, Cmd{
		RepoPath: repoPath, Args: []string{"index-pack", "--stdin"}, Stdin: f, Stdout: &out, Timeout: indexPackTimeout,
	}); err != nil {
		return fmt.Errorf("index pack %s: %w", p.sha, err)
	}
	kind, sha, _ := strings.Cut(strings.TrimSpace(out.String()), "\t")
	if (kind != "pack" && kind != "keep") || sha != p.sha {
		return fmt.Errorf("%w: index-pack reports pack %q, expected %s", ErrChecksum, sha, p.sha)
	}
	p.Discard()
	return nil
}

// Discard removes the temporary files still staged. It is safe to call
// after Install or IndexPack.
func (p *StagedPack) Discard() {
	for _, path := range []*string{&p.pack, &p.idx} {
		if *path != "" {
			_ = os.Remove(*path)
			*path = ""
		}
	}
}

// write copies r into a new temporary file of the pack directory, checks
// its sha256 and runs check on it, then makes it read-only and durable. It
// returns the file path; on any error the file is gone.
func (p *StagedPack) write(pattern string, r io.Reader, sha256Hex string, check func(*os.File, int64) error) (path string, err error) {
	f, err := os.CreateTemp(p.dir, pattern)
	if err != nil {
		return "", fmt.Errorf("create staging file: %w", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close staging file: %w", cerr)
		}
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), r)
	if err != nil {
		return "", fmt.Errorf("copy into staging file: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); sha256Hex != "" && got != sha256Hex {
		return "", fmt.Errorf("%w: sha256 is %s, expected %s", ErrChecksum, got, sha256Hex)
	}
	if err := check(f, size); err != nil {
		return "", err
	}
	if err := f.Chmod(0o444); err != nil {
		return "", fmt.Errorf("chmod staging file: %w", err)
	}
	if err := f.Sync(); err != nil {
		return "", fmt.Errorf("sync staging file: %w", err)
	}
	return f.Name(), nil
}
