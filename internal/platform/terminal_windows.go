//go:build windows

package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

// isTerminal succeeds when GetConsoleMode accepts the handle: only a console
// handle does.
//
// Known limit: mintty (Git Bash, MSYS2, Cygwin) connects programs through a
// pipe, not a console, so it is not detected as a terminal. A run started there
// shows no logs on stderr; the log file still has every record.
//
// @created-by T047
// @spec FR-023
func isTerminal(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}
