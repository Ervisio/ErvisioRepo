//go:build !windows

package sys

import (
	"os"
	"os/exec"
	"syscall"
)

// newProcessGroup starts the command in its own process group.
func newProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup kills the process and every child in its group.
func killProcessGroup(p *os.Process) {
	_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
}
