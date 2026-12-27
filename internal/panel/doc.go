// Package panel implements the local web panel (memortex-panel).
//
// The panel is a client of the local API: it talks to the daemon only through
// pkg/apiclient and never opens the database. Routes are described in
// specs/009-panel/contracts/routes.md.
package panel
