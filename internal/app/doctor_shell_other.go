//go:build !windows

package app

import (
	"context"
	"os/exec"
)

// shellCommand builds the `sh -c` command for a command line.
//
// @created-by T018
// @spec FR-001
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", command) //nolint:gosec // the shell is fixed; the hook text comes from the agent settings
}
