//go:build !unix

package pluginapi

import (
	"io/fs"
	"os"
)

func keepOwner(*os.File, fs.FileInfo) {}
