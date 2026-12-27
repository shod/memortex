//go:build windows

package platform

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

// Process creation flags (winbase.h). The syscall package does not export
// CREATE_NO_WINDOW or DETACHED_PROCESS.
const (
	createNoWindow = 0x08000000
)

// StartDetached starts argv without a console window, detached from the
// calling process, with its standard streams not inherited. A single element
// is used as the raw command line. It returns once the process has started.
//
// The flags are CREATE_NO_WINDOW and CREATE_NEW_PROCESS_GROUP. DETACHED_PROCESS
// is not used: with it the headless conhost in the command line (autostart
// form) does not start the daemon, so the daemon exits at once. Stdio is nil,
// so os/exec connects it to NUL.
//
// @created-by T025
// @modified-by T033
// @spec FR-025
func StartDetached(argv []string) error {
	if len(argv) == 0 {
		return errors.New("empty command")
	}
	var cmd *exec.Cmd
	attr := &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP,
	}
	if len(argv) == 1 {
		// Raw command line, as stored for autostart: pass it unchanged.
		cmd = exec.CommandContext(context.Background(), firstToken(argv[0])) //nolint:gosec // the command line is built by Command from the daemon path
		attr.CmdLine = argv[0]
	} else {
		cmd = exec.CommandContext(context.Background(), argv[0], argv[1:]...) //nolint:gosec // argv is built by DaemonStartCommand from the daemon path
	}
	cmd.SysProcAttr = attr
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// firstToken returns the program path at the start of a raw Windows command
// line: the text inside the first pair of double quotes, or the text up to the
// first space when the line does not start with a quote.
//
// @created-by T033
// @spec FR-025
func firstToken(line string) string {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, `"`) {
		if end := strings.Index(line[1:], `"`); end >= 0 {
			return line[1 : 1+end]
		}
		return line[1:]
	}
	if i := strings.IndexByte(line, ' '); i >= 0 {
		return line[:i]
	}
	return line
}
