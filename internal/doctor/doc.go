// Package doctor runs the checks of `memortex doctor`. It owns the check list, the
// time limits, the report and its text and JSON output. All dependencies are injected,
// so the engine works without a daemon and without a database.
package doctor
