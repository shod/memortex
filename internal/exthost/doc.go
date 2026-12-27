// Package exthost is the host side of the extension API (feature 044).
//
// It builds the list of enabled modules, calls Register of each module and
// runs the start checks of data-model.md section 3 (FR-018). The app, the CLI
// and the MCP process use the result to wire the items of the modules.
//
// @created-by T014
package exthost
