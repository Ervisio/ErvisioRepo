package buildcache

import (
	"io/fs"
	"syscall"
	"time"
)

func accessTime(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(int64(st.Atim.Sec), int64(st.Atim.Nsec)) //nolint:unconvert // 32-bit systems
	}
	return time.Time{}
}

// whiteout reports whether an entry of a layer stands for a deleted file.
func whiteout(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode()&fs.ModeCharDevice != 0 && st.Rdev == 0
}

// opaque reports whether a folder of a layer hides the ones below it.
func opaque(dir string) bool {
	buf := make([]byte, 8)
	for _, name := range []string{"trusted.overlay.opaque", "user.overlay.opaque"} {
		if n, err := syscall.Getxattr(dir, name, buf); err == nil && n > 0 && buf[0] == 'y' {
			return true
		}
	}
	return false
}

// canReadLayers reports whether opaque can be trusted: without the
// capability the kernel hides the attribute.
func canReadLayers(dir string) bool {
	const name = "trusted.ervisio"
	if err := syscall.Setxattr(dir, name, []byte("y"), 0); err != nil {
		return false
	}
	return syscall.Removexattr(dir, name) == nil
}
