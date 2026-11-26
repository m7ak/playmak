//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

func openPath(p string) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", p)
	cmd.Start()
}
