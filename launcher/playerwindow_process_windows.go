//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// preparePlayerProcess keeps the player window a GUI process: it must never
// flash a console window or attach to the launcher's console.
func preparePlayerProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
