// Package ext is the extension API of memortex.
//
// A module is a Go value that implements [Module]. It declares tools, routes,
// commands, jobs, migrations and other items in a [Registry]. The host builds
// the daemon, the CLI and the MCP process from the core items and the module
// items.
//
// Stability: this API is experimental. It has version v0, and a release may
// change it (FR-019b). No exported signature has a type from internal/.
//
// The package imports only the standard library, pkg/apiclient and pkg/apiproto.
//
// @created-by T009
// @spec FR-019b
package ext
