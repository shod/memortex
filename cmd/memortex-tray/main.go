// Command memortex-tray is the tray app of the second brain.
//
// @created-by T002
package main

import (
	"os"

	"github.com/shod/memortex/internal/tray"
)

func main() {
	os.Exit(tray.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
