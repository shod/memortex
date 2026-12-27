//go:build !windows

package platform

import (
	"fmt"
	"os"
)

// attachParentConsole does nothing: other systems have no console to attach.
//
// @created-by T037
// @spec FR-003
func attachParentConsole() {}

// messageBox writes one line to stderr. Linux has no message box (research R10).
//
// @created-by T037
// @spec FR-010
var messageBox = func(title, text string) {
	_, _ = fmt.Fprintf(os.Stderr, "%s: %s\n", title, text)
}
