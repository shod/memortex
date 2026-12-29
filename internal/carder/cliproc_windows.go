//go:build windows

package carder

import (
	"context"
	"os/exec"
	"strconv"
)

// SetProcessGroup does nothing on Windows: KillTree finds the child processes
// with taskkill.
//
// @created-by T011
func SetProcessGroup(_ *exec.Cmd) {}

// KillTree stops the process and its child processes.
//
// @created-by T001
// @modified-by T011
func KillTree(ctx context.Context, cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	kill := exec.CommandContext(context.WithoutCancel(ctx), "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)) //nolint:gosec // pid is our own child
	_ = kill.Run()
	return cmd.Process.Kill()
}
