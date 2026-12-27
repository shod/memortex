// Package apiclient is the shared client of the local API.
//
// memortex-tui, memortex-tray and memortex-panel use it instead of talking to the
// daemon directly. It depends only on pkg/apiproto and the config package, never
// on the store.
//
// The contract is in specs/007-local-api/contracts/client.md.
//
// The package is public and stable. A breaking change to the exported API
// needs a new major version of the package (FR-019b).
package apiclient
