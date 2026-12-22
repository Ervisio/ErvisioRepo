package container

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"gitea.com/gitea/runner/act/common"
)

// Ervisio patch (see third_party/gitea-runner/PATCHES.md).

// killTracked kills the processes that inherited RUNNER_TRACKING_ID=id from
// a cancelled job: the background programs of its earlier steps, and the ones
// that left the process group. A step that wants a program to survive empties
// the variable, as on GitHub's runner.
func killTracked(ctx context.Context, id string) {
	if id == "" {
		return
	}
	mark := []byte("RUNNER_TRACKING_ID=" + id)
	self := os.Getpid()
	// Again, for the ones started meanwhile.
	for range 5 {
		dirs, _ := filepath.Glob("/proc/[0-9]*")
		n := 0
		for _, dir := range dirs {
			pid, err := strconv.Atoi(filepath.Base(dir))
			if err != nil || pid == self {
				continue
			}
			env, err := os.ReadFile(filepath.Join(dir, "environ"))
			if err != nil || !hasVar(env, mark) {
				continue
			}
			if syscall.Kill(pid, syscall.SIGKILL) == nil {
				n++
			}
		}
		if n == 0 {
			return
		}
		common.Logger(ctx).Infof("Stopped %d processes the cancelled job left running", n)
		time.Sleep(100 * time.Millisecond)
	}
}

func hasVar(env, want []byte) bool {
	for _, v := range bytes.Split(env, []byte{0}) {
		if bytes.Equal(v, want) {
			return true
		}
	}
	return false
}
