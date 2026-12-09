//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

type trayOptions struct {
	Addr        string
	UIURL       string
	DataDir     string
	Version     string
	AutoOpen    bool
	OnQuit      func()
	ServerErrCh <-chan error
}

func attachParentConsole() bool {
	return true
}

func defaultTrayMode() bool {
	return false
}

func acquireSingleInstance(_ string) (release func(), acquired bool) {
	return func() {}, true
}

func showFatalAlert(_, _ string) {}

func runTrayLoop(opts trayOptions) error {
	if opts.AutoOpen {
		openConsoleURL(opts.UIURL, false)
	}
	if opts.ServerErrCh != nil {
		return <-opts.ServerErrCh
	}
	return nil
}

func openConsoleURL(url string, _ bool) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
