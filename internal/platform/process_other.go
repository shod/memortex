//go:build !windows

package platform

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

// StartDetached starts argv in a new session with its standard streams set to
// the null device. It returns once the process has started.
//
// @created-by T025
// @modified-by T033
// @spec FR-025
func StartDetached(argv []string) error {
	if len(argv) == 0 {
		return errors.New("empty command")
	}
	cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...) //nolint:gosec // argv is built by DaemonStartCommand from the daemon path
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// Nil stdin, stdout and stderr: os/exec connects them to /dev/null.
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
