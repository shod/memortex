// Package exttest is the test kit for memortex modules. It starts the real daemon in the
// test process, with a fake clock, a missing Claude command and an API on a free loopback
// port, and gives the test a CLI, an API client, an event channel and a read-only query.
//
// Stability: this API is experimental. It has version v0, and a release may change it
// (FR-019b). No exported signature has a type from internal/.
//
// @created-by T017
// @spec FR-019b
package exttest
