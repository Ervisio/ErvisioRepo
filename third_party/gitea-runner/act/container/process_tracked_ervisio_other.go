//go:build !linux

package container

import "context"

// Ervisio patch: without /proc only the process group of the running step is
// stopped (Windows: also what runs from the folders of the job).
func killTracked(context.Context, string) {}
