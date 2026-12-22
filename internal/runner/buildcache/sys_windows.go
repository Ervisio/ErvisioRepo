package buildcache

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

// errCrossDevice is ERROR_NOT_SAME_DEVICE.
const errCrossDevice = syscall.Errno(17)

type inode struct{}

func hardLinked(fs.FileInfo) (inode, bool) { return inode{}, false }

func chown(string, fs.FileInfo) {}

var getDiskFreeSpace = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func diskSpace(dir string) (free, total int64) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0
	}
	var avail, all uint64
	r, _, _ := getDiskFreeSpace.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&all)), 0) //nolint:gosec // Win32 call
	if r == 0 {
		return 0, 0
	}
	return int64(avail), int64(all) //nolint:gosec // disk sizes fit
}

// lockFile: on Windows only the runner itself uses the store.
func lockFile(string) (func(), error) { return func() {}, nil }

func at(dir *os.File, name string) string { return filepath.Join(dir.Name(), name) }

func accessTime(info fs.FileInfo) time.Time {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.LastAccessTime.Nanoseconds())
	}
	return time.Time{}
}

func whiteout(fs.FileInfo) bool { return false }

func opaque(string) bool { return false }

func canReadLayers(string) bool { return false }
