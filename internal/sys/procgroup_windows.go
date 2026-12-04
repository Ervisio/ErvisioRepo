//go:build windows

package sys

import (
	"os"
	"os/exec"
)

// newProcessGroup is a no-op on Windows: there are no POSIX process groups.
func newProcessGroup(*exec.Cmd) {}

// killProcessGroup kills only the process on Windows; children it spawned
// keep running until they exit on their own.
func killProcessGroup(p *os.Process) {
	_ = p.Kill()
}
