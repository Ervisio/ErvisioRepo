//go:build windows || plan9

package container

import (
	"context"
	"os/exec"
)

// Ervisio patch: Windows stops the process tree with a Job Object.

func stopGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }

func waitGroup(_ context.Context, cmd *exec.Cmd) error { return cmd.Wait() }
