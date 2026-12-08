//go:build !windows

package runner

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func stopProcessTree(inst *procInstance, cmd *exec.Cmd, pid int) {
	// Kill the entire process group (-pgid) so child servers spawned by sh/pnpm/go run don't orphan.
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		inst.mu.Lock()
		done := inst.status != "running"
		inst.mu.Unlock()
		if done {
			return
		}
		select {
		case <-ctx.Done():
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}
