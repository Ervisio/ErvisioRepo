//go:build unix && !linux

package buildcache

import (
	"io/fs"
	"time"
)

// accessTime is not used here: units are dropped by their age.
func accessTime(fs.FileInfo) time.Time { return time.Time{} }

func whiteout(fs.FileInfo) bool { return false }

func opaque(string) bool { return false }

func canReadLayers(string) bool { return false }
