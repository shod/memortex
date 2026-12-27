// Package logging sets up the structured logger of the daemon: JSON records go
// to a size-rotated log file and, when a console is attached, text records go
// to stderr. A ReplaceAttr guard and the Secret type keep collected text and
// secrets out of the logs. The log settings are described in
// specs/002-daemon-runtime/contracts/config.md.
//
// @created-by T003
package logging
