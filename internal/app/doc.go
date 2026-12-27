// Package app implements the commands of memortex behind a thin main
// function: the run lifecycle (lock, store, requeue, scheduler, wait, stop),
// the status report, the search, the MCP server, the manual note command, the
// memory read commands (decisions, recent, card) and the autostart install and
// uninstall commands. The commands, flags and exit codes are described in
// specs/002-daemon-runtime/contracts/cli.md and
// specs/022-manual-notes-cli/contracts/cli.md.
//
// @created-by T003
package app
