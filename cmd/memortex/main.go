// Command memortex is the background indexer of the second brain:
// it collects records, turns them into cards and serves them over MCP and a local API.
//
// @modified-by T015
// @modified-by T016
package main

import (
	"os"

	"github.com/shod/memortex/ext/extmain"
)

func main() {
	os.Exit(extmain.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}
