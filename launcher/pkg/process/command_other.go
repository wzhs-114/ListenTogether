//go:build !windows

package process

import (
	"context"
	"os/exec"
)

func startManaged(_ context.Context, cmd *exec.Cmd, _ func(error)) (startedChild, error) {
	if err := cmd.Start(); err != nil {
		return startedChild{}, err
	}
	return startedChild{uint32(cmd.Process.Pid), func() int {
		cmd.Wait()
		return cmd.ProcessState.ExitCode()
	}}, nil
}
