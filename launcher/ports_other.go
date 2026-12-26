//go:build !windows

package main

import (
	"errors"
	"syscall"
)

func portBindErrors(err error) (inUse, denied bool) {
	return errors.Is(err, syscall.EADDRINUSE), false
}

func inspectPort(uint16) (portSnapshot, error) { return portSnapshot{}, errNoTCPTable }
func rtssRunning() bool                        { return false }
