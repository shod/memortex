// Package scheduler runs the background jobs of the daemon. It provides the
// Job interface, the Registry where later features add their jobs, the Clock
// abstraction for tests and the manual and timer triggers. Each run is
// recorded in sync_runs. The contract is described in
// specs/002-daemon-runtime/contracts/scheduler.md.
//
// @created-by T003
package scheduler
