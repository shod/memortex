package tray

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// newAutostart creates the platform autostart. Tests replace it with a fake.
//
// @created-by T043
// @spec FR-054
var newAutostart = platform.NewAutostart

// executable returns the absolute path of the running program. Tests replace
// it.
//
// @created-by T043
// @spec FR-054
var executable = os.Executable

// Autostart subcommand names.
const (
	cmdInstallAutostart   = "install-autostart"
	cmdUninstallAutostart = "uninstall-autostart"
)

// runAutostart runs install-autostart or uninstall-autostart. rest holds the
// arguments after the subcommand; it may carry --config and --data-dir too.
// It does not take the tray lock and does not start the shell.
//
// @created-by T043
// @modified-by T046
// @spec FR-054
func runAutostart(cmd string, o platform.Overrides, rest []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("memortex-tray "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.ConfigPath, "config", o.ConfigPath, "")
	fs.StringVar(&o.DataDir, "data-dir", o.DataDir, "")
	if err := fs.Parse(rest); err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: %v\n\n%s", err, usageText)
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: unexpected argument %q\n\n%s", fs.Arg(0), usageText)
		return 2
	}

	// Only what was given to the command is copied into the autostart command:
	// a flag, or else the environment variable.
	if o.ConfigPath == "" {
		o.ConfigPath = getenv("MEMORTEX_CONFIG")
	}
	if o.DataDir == "" {
		o.DataDir = getenv("MEMORTEX_DATA_DIR")
	}
	given := platform.Overrides{ConfigPath: absPath(o.ConfigPath), DataDir: absPath(o.DataDir)}

	name, err := autostartValueName(config.Overrides{ConfigPath: o.ConfigPath, DataDir: o.DataDir}, getenv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: %v\n", err)
		return 1
	}
	backend := newAutostart()

	if cmd == cmdUninstallAutostart {
		err := backend.Uninstall(name)
		switch {
		case err == nil:
			_, _ = fmt.Fprintf(stdout, "autostart removed: %s\n", name)
			return 0
		case errors.Is(err, platform.ErrNotInstalled):
			_, _ = fmt.Fprintln(stdout, "autostart not installed")
			return 0
		case errors.Is(err, platform.ErrUnsupported):
			return autostartUnsupported(stderr)
		default:
			_, _ = fmt.Fprintf(stderr, "memortex-tray: remove autostart: %v\n", err)
			return 1
		}
	}

	exe, err := executable()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: find program path: %v\n", err)
		return 1
	}
	if err := backend.Install(name, platform.TrayCommand(exe, given)); err != nil {
		if errors.Is(err, platform.ErrUnsupported) {
			return autostartUnsupported(stderr)
		}
		_, _ = fmt.Fprintf(stderr, "memortex-tray: install autostart: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "autostart installed: %s\n", name)
	return 0
}

// autostartUnsupported prints the "not supported" line and returns the exit
// code.
//
// @created-by T046
// @spec FR-054
func autostartUnsupported(stderr io.Writer) int {
	_, _ = fmt.Fprintln(stderr, "autostart: not supported on this platform")
	return 1
}

// autostartValueName resolves the data folder and returns the tray autostart
// value name. The name is the plain one only for the default data folder.
//
// @created-by T046
// @spec FR-054
func autostartValueName(o config.Overrides, getenv func(string) string) (string, error) {
	home, _ := os.UserHomeDir()
	cfg, err := config.Resolve(o, getenv, runtime.GOOS, home)
	var cfgErr *config.Error
	if err != nil && o.DataDir != "" && errors.As(err, &cfgErr) && cfgErr.Path == "default paths" {
		cfg, err = config.Config{DataDir: o.DataDir}, nil
	}
	if err != nil {
		return "", err
	}
	dataDir := absPath(cfg.DataDir)
	return platform.TrayValueName(dataDir, isDefaultDataDir(dataDir, getenv, home)), nil
}

// isDefaultDataDir reports whether the absolute data folder is the default
// data folder of this system (compared without case on Windows). When the
// default cannot be found, the folder is not the default.
//
// @created-by T046
// @spec FR-054
func isDefaultDataDir(absDataDir string, getenv func(string) string, home string) bool {
	_, def, err := config.DefaultPaths(runtime.GOOS, getenv, home)
	if err != nil || def == "" || absDataDir == "" {
		return false
	}
	def = absPath(def)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(def, absDataDir)
	}
	return def == absDataDir
}

// absPath makes a given path absolute, because the logon start has another
// working folder. An empty path stays empty.
//
// @created-by T046
// @spec FR-054
func absPath(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
