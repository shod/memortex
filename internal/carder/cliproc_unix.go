//go:build !windows

package carder

import (
	"context"
	"os/exec"
	"syscall"
)

// SetProcessGroup makes the command the leader of its own process group, so
// that KillTree can stop its child processes too. Call it before Start.
//
// @created-by T011
func SetProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// KillTree stops the process group of the command. Without a group of its own
// it stops the process only.
//
// @created-by T001
// @modified-by T011
func KillTree(_ context.Context, cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
