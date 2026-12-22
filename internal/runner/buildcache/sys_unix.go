//go:build unix

package buildcache

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

const errCrossDevice = syscall.EXDEV

type inode struct{ dev, ino uint64 }

// hardLinked returns the identity of a file with more than one name.
func hardLinked(info fs.FileInfo) (inode, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Nlink < 2 {
		return inode{}, false
	}
	return inode{uint64(st.Dev), st.Ino}, true //nolint:gosec,unconvert // its type differs per OS
}

// chown gives a copy the owner of the original, when the runner may.
func chown(p string, info fs.FileInfo) {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
		_ = os.Lchown(p, int(st.Uid), int(st.Gid))
	}
}

// diskSpace returns the free and total bytes of the filesystem of dir.
func diskSpace(dir string) (free, total int64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, 0
	}
	bsize := int64(st.Bsize)                                  //nolint:unconvert // its type differs per OS
	return int64(st.Bavail) * bsize, int64(st.Blocks) * bsize //nolint:gosec,unconvert // disk sizes fit
}

// lockFile holds an exclusive lock on path until the returned function runs.
func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // a path of the store
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX) //nolint:gosec // a descriptor fits
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock: %w", err)
	}
	return func() { _ = f.Close() }, nil
}

// at is the path of name in the open folder dir: the job may have replaced
// the folders above it with links since they were checked.
func at(dir *os.File, name string) string {
	p := fmt.Sprintf("/proc/self/fd/%d", dir.Fd())
	if _, err := os.Stat(p); err != nil {
		return filepath.Join(dir.Name(), name)
	}
	return p + "/" + name
}
