//go:build windows

package app

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand builds the `cmd /c` command for a command line. It sets the raw
// command line, so Go does not re-quote the quotes of the hook command.
//
// @created-by T018
// @spec FR-001
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /c "` + command + `"`}
	return cmd
}
