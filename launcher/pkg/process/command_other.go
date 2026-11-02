//go:build !windows

package process

import "os/exec"

func prepareCommand(cmd *exec.Cmd) {}
