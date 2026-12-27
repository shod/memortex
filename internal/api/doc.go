// Package api serves the local REST and SSE API of the daemon.
//
// The server listens on the loopback interface only and requires a bearer
// token on every request. The tray, the TUI and the panel use it to read
// status and to control the daemon.
//
// The contract is in specs/007-local-api/contracts/http-api.md.
package api
