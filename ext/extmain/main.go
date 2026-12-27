// Package extmain is the entry point of an extended memortex build. A module
// repository calls Main from its own main package and passes its modules.
//
// Stability: experimental v0, like package ext.
//
// @created-by T016
// @spec FR-019b
package extmain

import (
	"io"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/app"
)

// Main runs memortex with the given modules and returns the exit code. With no
// module it is the open-source build.
//
// @created-by T016
// @spec FR-019b
func Main(args []string, stdout, stderr io.Writer, getenv func(string) string, modules ...ext.Module) int {
	return app.MainWith(args, stdout, stderr, getenv, modules)
}
