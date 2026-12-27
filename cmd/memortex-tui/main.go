// Command memortex-tui is the terminal interface of the second brain.
//
// @created-by T002
package main

import (
	"os"

	"github.com/shod/memortex/internal/tui"
)

func main() {
	os.Exit(tui.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
