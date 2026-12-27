//go:build windows

package platform

import "syscall"

// createNewConsole is the CREATE_NEW_CONSOLE process creation flag
// (winbase.h). The syscall package does not export it.
const createNewConsole = 0x00000010

// newConsoleAttr returns the process attributes for a console program. The
// program gets a console window of its own when newConsole is true.
//
// @created-by T040
// @spec FR-043
func newConsoleAttr(newConsole bool) *syscall.SysProcAttr {
	if !newConsole {
		return &syscall.SysProcAttr{}
	}
	return &syscall.SysProcAttr{CreationFlags: createNewConsole}
}
