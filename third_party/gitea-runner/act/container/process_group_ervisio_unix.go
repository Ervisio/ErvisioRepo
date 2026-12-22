//go:build !windows && !plan9

package container

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"
)

// Ervisio patch (see third_party/gitea-runner/PATCHES.md).

const (
	// stopGrace is how long the programs of a cancelled step may take to end
	// by themselves, waitGrace how long their output may stay open after that:
	// a program that left the process group may keep it.
	stopGrace = 5 * time.Second
	waitGrace = 5 * time.Second
)

// stopGroup asks every process of the group of cmd to end. A step runs in a
// process group of its own (getSysProcAttr).
func stopGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return cmd.Process.Kill()
	}
	return nil
}

// waitGroup waits for cmd. When ctx is cancelled it kills what is left of the
// process group: the shell of a step is not alone, and killing only the shell
// left its programs running.
func waitGroup(ctx context.Context, cmd *exec.Cmd) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return err
	case <-ctx.Done():
	}
	select {
	case err := <-done:
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return err
	case <-time.After(stopGrace):
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	select {
	case err := <-done:
		return err
	case <-time.After(waitGrace):
		return ctx.Err()
	}
}
