//go:build !windows

package platform

import "syscall"

// newConsoleAttr returns the process attributes for a console program: a new
// session, so the terminal window outlives the calling process. The program
// opens its window through the terminal emulator, so newConsole is unused.
//
// @created-by T040
// @spec FR-043
func newConsoleAttr(bool) *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
