package buildcache

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// copyWorkers copies that many files at once: a build folder is made of
// thousands of files, most of them small.
const copyWorkers = 6

// copyTree copies the folder src to dst, which must not exist, with modes,
// owners, times and hard links. The copy shares the blocks of the original
// where the filesystem can (XFS, Btrfs). Sockets and devices are left out.
// The access time of every copy is set back, so that the first use of a
// file shows (see cargo.go).
func copyTree(ctx context.Context, src, dst string) (Size, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type job struct {
		from, to string
		info     fs.FileInfo
	}
	var (
		wg    sync.WaitGroup
		once  sync.Once
		first error
		jobs  = make(chan job, 256)
		dirs  []job
		links [][2]string
		seen  = map[inode]string{}
		size  Size
	)
	fail := func(err error) { once.Do(func() { first = err; cancel() }) }
	for range copyWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					continue
				}
				if err := copyFile(j.from, j.to, j.info); err != nil {
					fail(err)
				}
			}
		}()
	}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch mode := info.Mode(); {
		case mode.IsDir():
			if err := os.Mkdir(to, 0o700); err != nil {
				return err
			}
			dirs = append(dirs, job{to: to, info: info})
		case mode&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, to); err != nil { //nolint:gosec // links are copied, never followed, into a folder only the runner sees
				return err
			}
			chown(to, info)
		case mode.IsRegular():
			size.Files++
			size.Bytes += info.Size()
			if id, ok := hardLinked(info); ok {
				if have := seen[id]; have != "" {
					links = append(links, [2]string{have, to})
					size.Bytes -= info.Size()
					return nil
				}
				seen[id] = to
			}
			jobs <- job{from: p, to: to, info: info}
		case mode&(fs.ModeSocket|fs.ModeNamedPipe|fs.ModeDevice) != 0:
		default:
			// A Windows junction, for one: it cannot be copied faithfully.
			return fmt.Errorf("%s is neither a file, a folder nor a link", p)
		}
		return nil
	})
	close(jobs)
	wg.Wait()
	if first != nil {
		return size, first
	}
	if err != nil {
		return size, err
	}
	for _, l := range links {
		if err := os.Link(l[0], l[1]); err != nil {
			return size, err
		}
	}
	// Last and from the deepest: writing into a folder changes its time.
	for i := len(dirs) - 1; i >= 0; i-- {
		d := dirs[i]
		chown(d.to, d.info)
		if err := os.Chmod(d.to, d.info.Mode().Perm()); err != nil {
			return size, err
		}
		if err := os.Chtimes(d.to, longAgo, d.info.ModTime()); err != nil {
			return size, err
		}
	}
	return size, nil
}

// longAgo is the access time of the copies.
var longAgo = time.Unix(1e9, 0)

func copyFile(from, to string, info fs.FileInfo) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // a path of the store
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in) // copy_file_range on Linux
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	chown(to, info)
	if err := os.Chmod(to, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(to, longAgo, info.ModTime())
}

// Size is what a folder holds.
type Size struct {
	Bytes int64 `json:"bytes"`
	Files int64 `json:"files"`
}

// sizeOf adds up the files below dir; a hard link counts once. Deleted
// entries of a layer (whiteouts) count as files.
func sizeOf(dir string) (Size, error) {
	var s Size
	seen := map[inode]bool{}
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		s.Files++
		if !info.Mode().IsRegular() {
			return nil
		}
		if id, ok := hardLinked(info); ok {
			if seen[id] {
				return nil
			}
			seen[id] = true
		}
		s.Bytes += info.Size()
		return nil
	})
	return s, err
}

// removeTree deletes a folder, also one that denies writing (the Go module
// cache).
func removeTree(dir string) error {
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700) //nolint:gosec // about to be deleted
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// listIn and removeIn work below root on what a job left there: links cannot
// lead them to other folders.

func listIn(root *os.Root, dir string) ([]fs.DirEntry, error) {
	f, err := root.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.ReadDir(-1)
}

// removeIn is removeTree below root.
func removeIn(root *os.Root, p string) error {
	if root.RemoveAll(p) == nil {
		return nil
	}
	_ = fs.WalkDir(root.FS(), p, func(q string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = root.Chmod(q, 0o700) //nolint:gosec // about to be deleted
		}
		return nil
	})
	return root.RemoveAll(p)
}

// move renames a folder, or copies it when dst is on another filesystem.
func move(ctx context.Context, src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if !errors.Is(err, errCrossDevice) {
		return err
	}
	if _, err := copyTree(ctx, src, dst); err != nil {
		_ = removeTree(dst)
		return err
	}
	return removeTree(src)
}
