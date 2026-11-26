//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func hideWindow(cmd *exec.Cmd) {}

func openPath(p string) {
	if runtime.GOOS == "darwin" {
		exec.Command("open", p).Start()
	} else {
		exec.Command("xdg-open", p).Start()
	}
}
