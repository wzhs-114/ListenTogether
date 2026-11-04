//go:build !windows

package main

import "os/exec"

func preparePlayerProcess(cmd *exec.Cmd) {}
