// Command memortex-panel is the local web panel of the second brain.
//
// @created-by T002
package main

import (
	"os"

	"github.com/shod/memortex/internal/panel"
)

func main() {
	os.Exit(panel.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
