//go:build windows

package runner

import (
	"os/exec"
	"strconv"
)

func configureProcessGroup(_ *exec.Cmd) {}

func stopProcessTree(_ *procInstance, cmd *exec.Cmd, pid int) {
	// Kill the full child process tree on Windows so commands launched via `cmd /C` don't orphan.
	if err := exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run(); err != nil && cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
