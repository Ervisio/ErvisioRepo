//go:build unix

package pluginapi

import (
	"io/fs"
	"os"
	"syscall"
)

// keepOwner gives f the owner and group of the file it replaces. Only root
// can: `sudo ervisio-repo caddy setup` must leave the configuration readable
// by the user the server runs as. Others already write files as themselves.
func keepOwner(f *os.File, old fs.FileInfo) {
	if st, ok := old.Sys().(*syscall.Stat_t); ok {
		_ = f.Chown(int(st.Uid), int(st.Gid))
	}
}
