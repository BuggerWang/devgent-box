//go:build !windows

package procutil

import (
	"os/exec"
	"syscall"
	"time"
)

// ConfigureGroup places cmd into its own Unix process group so wrapper launchers
// (npx, uvx, sh -c, pnpm, poetry) and all their descendant children can be reaped together.
func ConfigureGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// KillTree terminates the entire process group (-pgid) gracefully via SIGTERM,
// escalating to SIGKILL if any child remains alive after grace (when grace > 0),
// and waits for cmd to release OS zombie descriptors.
func KillTree(cmd *exec.Cmd, grace time.Duration) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid <= 0 {
		return
	}
	if grace <= 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return
	}

	_ = syscall.Kill(-pid, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		<-done
	}
}

// SignalGroupGraceful sends SIGTERM to process group (-pid), polls isDone up to grace,
// and escalates to SIGKILL without calling cmd.Wait (for processes waited on elsewhere).
func SignalGroupGraceful(pid int, grace time.Duration, isDone func() bool) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	if grace <= 0 || isDone == nil {
		return
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if isDone() {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
	if !isDone() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
