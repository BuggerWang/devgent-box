//go:build windows

package procutil

import (
	"os/exec"
	"strconv"
	"time"
)

// ConfigureGroup is a no-op on Windows where taskkill /T traverses the child tree by PID.
func ConfigureGroup(_ *exec.Cmd) {}

// KillTree terminates the full child process tree on Windows via taskkill /F /T.
func KillTree(cmd *exec.Cmd, _ time.Duration) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		if err := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run(); err != nil {
			_ = cmd.Process.Kill()
		}
	}
	_ = cmd.Wait()
}

// SignalGroupGraceful terminates the child process tree by PID without calling cmd.Wait.
func SignalGroupGraceful(pid int, _ time.Duration, _ func() bool) {
	if pid <= 0 {
		return
	}
	_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
}
