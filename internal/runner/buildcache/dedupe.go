package buildcache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// dropUnchanged removes from a layer the files that are the same below it.
// Tools write such files all the time: actions/cache restores what is there
// already, and Go refreshes the time of every compiled package it uses. The
// time does matter to the clean-up of these tools, so the file below gets it:
// that and nothing else of a stored layer ever changes.
func dropUnchanged(ctx context.Context, upper string, lower []string) error {
	type pair struct {
		up, low string
		info    fs.FileInfo
	}
	jobs := make(chan pair, 256)
	var wg sync.WaitGroup
	for range copyWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				if ctx.Err() != nil || !sameContent(p.up, p.low) {
					continue
				}
				// Best effort: a file that stays only takes space.
				if os.Chtimes(p.low, longAgo, p.info.ModTime()) == nil {
					_ = os.Remove(p.up)
				}
			}
		}()
	}
	// below are the folders of the lower layers that show through at dir,
	// the newest first.
	var walk func(dir string, below []string) error
	walk = func(dir string, below []string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			info, err := e.Info()
			if err != nil {
				return err
			}
			if !info.IsDir() && !info.Mode().IsRegular() {
				continue
			}
			var dirs []string
			for _, b := range below {
				q := filepath.Join(b, e.Name())
				st, err := os.Lstat(q)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return err
				}
				if info.IsDir() && st.IsDir() {
					dirs = append(dirs, q)
					if !opaque(q) {
						continue
					}
				} else if info.Mode().IsRegular() && st.Mode() == info.Mode() && st.Size() == info.Size() {
					jobs <- pair{up: p, low: q, info: info}
				}
				break
			}
			if len(dirs) > 0 && !opaque(p) {
				if err := walk(p, dirs); err != nil {
					return err
				}
			}
		}
		return ctx.Err()
	}
	var err error
	if canReadLayers(upper) && !opaque(upper) {
		err = walk(upper, lower)
	}
	close(jobs)
	wg.Wait()
	return err
}

func sameContent(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer func() { _ = fa.Close() }()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer func() { _ = fb.Close() }()
	x, y := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, errA := io.ReadFull(fa, x)
		m, errB := io.ReadFull(fb, y)
		if n != m || !bytes.Equal(x[:n], y[:m]) {
			return false
		}
		endA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		endB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		if endA || endB {
			return endA && endB
		}
		if errA != nil || errB != nil {
			return false
		}
	}
}
