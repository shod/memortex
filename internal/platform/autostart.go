package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
)

// ErrNotInstalled reports that no autostart record exists for the value name.
//
// @created-by T038
// @spec FR-019
var ErrNotInstalled = errors.New("autostart is not installed")

// ErrUnsupported reports that this operating system has no autostart support.
//
// @created-by T038
// @spec FR-019
var ErrUnsupported = errors.New("autostart is not supported on this platform")

// Overrides holds the optional paths that install-autostart copies into the
// registered command. An empty value means the flag was not given.
//
// @created-by T038
// @spec FR-020
type Overrides struct {
	ConfigPath string
	DataDir    string
}

// AutostartInfo describes the current autostart registration.
//
// @created-by T038
// @spec FR-019
type AutostartInfo struct {
	Supported    bool
	Installed    bool
	Command      string
	TargetExists bool
}

// Autostart registers, removes and inspects the per-user autostart record.
//
// @created-by T038
// @spec FR-019
type Autostart interface {
	Install(valueName, command string) error
	Uninstall(valueName string) error
	Status(valueName string) (AutostartInfo, error)
}

// ValueName returns the autostart value name: "memortex" for the default
// data folder, otherwise "memortex-" plus the first 8 hex characters of the
// SHA-256 of the cleaned, lower-cased data folder path (Windows paths are
// case-insensitive).
//
// @created-by T038
// @modified-by T040
// @spec FR-019
func ValueName(dataDir string, isDefault bool) string {
	return valueNameWithBase("memortex", dataDir, isDefault)
}

// valueNameWithBase returns base for the default data folder, otherwise base
// plus "-" and the first 8 hex characters of the SHA-256 of the cleaned,
// lower-cased data folder path.
//
// @created-by T045
// @spec FR-054
func valueNameWithBase(base, dataDir string, isDefault bool) string {
	if isDefault {
		return base
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(dataDir))))
	return base + "-" + hex.EncodeToString(sum[:])[:8]
}

// Command builds the registry value data:
// "<systemRoot>\System32\conhost.exe" --headless "<exe>" run [--config "<p>"] [--data-dir "<p>"].
// Every path is quoted. Overrides are written only when not empty.
//
// @created-by T038
// @modified-by T040
// @spec FR-019
// @spec FR-020
func Command(systemRoot, exe string, o Overrides) string {
	return quote(systemRoot+`\System32\conhost.exe`) + ` --headless ` + quote(exe) + ` run` + overrideArgs(o)
}

// overrideArgs renders the optional --config and --data-dir arguments, each
// with a leading space. Empty overrides are omitted.
//
// @created-by T045
// @spec FR-020
func overrideArgs(o Overrides) string {
	var sb strings.Builder
	if o.ConfigPath != "" {
		sb.WriteString(` --config ` + quote(o.ConfigPath))
	}
	if o.DataDir != "" {
		sb.WriteString(` --data-dir ` + quote(o.DataDir))
	}
	return sb.String()
}

// quote wraps a path in double quotes. Trailing backslashes are doubled, as
// syscall.EscapeArg does, so that a path such as `D:\` does not escape the
// closing quote under the Windows command-line rules. A Windows path cannot
// contain a double quote, so no other escaping is needed.
//
// @created-by T041
// @spec FR-020
func quote(p string) string {
	trailing := len(p) - len(strings.TrimRight(p, `\`))
	return `"` + p + strings.Repeat(`\`, trailing) + `"`
}

// TrayValueName returns the tray autostart value name: "shod-memortex-tray" for
// the default data folder, otherwise "shod-memortex-tray-" plus the same 8 hex
// characters as ValueName. It never equals the daemon value name.
//
// @created-by T042
// @modified-by T045
// @spec FR-054
func TrayValueName(dataDir string, isDefault bool) string {
	return valueNameWithBase("shod-memortex-tray", dataDir, isDefault)
}

// TrayCommand builds the tray registry value data: "<exe>" [--config "<p>"]
// [--data-dir "<p>"]. Paths are quoted like Command; there is no conhost
// because the tray is a GUI-subsystem program.
//
// @created-by T042
// @modified-by T045
// @spec FR-054
func TrayCommand(exe string, o Overrides) string {
	return quote(exe) + overrideArgs(o)
}
