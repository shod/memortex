// Package platform holds the small OS-specific parts of the daemon behind
// narrow interfaces and build tags: the single-instance lock (Acquire, Probe,
// Release) and the autostart registration for Windows and other systems. The
// commands that use them are described in
// specs/002-daemon-runtime/contracts/cli.md.
//
// @created-by T003
package platform
