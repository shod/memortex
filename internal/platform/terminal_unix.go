//go:build linux

package platform

import (
	"os"

	"golang.org/x/sys/unix"
)

// isTerminal succeeds when the TCGETS ioctl accepts the descriptor: only a tty
// does.
//
// @created-by T047
// @spec FR-023
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
