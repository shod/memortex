// Package version holds build metadata injected at link time.
package version

// Values are overridden with -ldflags "-X github.com/shod/memortex/internal/version.Version=...".
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

// String returns a human-readable version line.
func String() string {
	return "memortex " + Version + " (" + Commit + ", " + BuildDate + ")"
}
