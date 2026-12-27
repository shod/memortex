//go:build !windows && !linux

package platform

import "os"

// isTerminal is not implemented on this platform: it reports false, so the
// daemon logs to the file only.
//
// @created-by T047
// @spec FR-023
func isTerminal(*os.File) bool { return false }
