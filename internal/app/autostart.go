package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// defaultSystemRoot is used when the SYSTEMROOT variable is not set.
const defaultSystemRoot = `C:\Windows`

// autostartBackend returns the platform autostart of the command environment.
//
// @created-by T041
// @spec FR-019
func (e cmdEnv) autostartBackend() platform.Autostart {
	if e.Autostart != nil {
		return e.Autostart
	}
	return platform.NewAutostart()
}

// executable returns the absolute path of the running program.
//
// @created-by T041
// @spec FR-019
func (e cmdEnv) executable() (string, error) {
	if e.Executable != nil {
		return e.Executable()
	}
	return os.Executable()
}

// givenOverride returns the value of a global flag, or the environment
// variable when the flag is empty. A value from the config file or the default
// does not count: only what was given to the command is copied into the
// autostart command.
//
// @created-by T041
// @spec FR-020
func (e cmdEnv) givenOverride(flagName, envName string) string {
	if e.Flags != nil {
		if f := e.Flags.Lookup(flagName); f != nil && f.Value.String() != "" {
			return f.Value.String()
		}
	}
	if e.Getenv != nil {
		return e.Getenv(envName)
	}
	return ""
}

// autostartTarget returns the autostart value name and the overrides that were
// given. The value name is the plain name only when the resolved data folder
// is the default data folder; any other folder (from a flag, the environment
// or the config file) gets a name with the hash of its absolute path.
//
// @created-by T041
// @spec FR-019
// @spec FR-020
func (e cmdEnv) autostartTarget() (string, platform.Overrides) {
	o := platform.Overrides{
		ConfigPath: e.givenOverride("config", "MEMORTEX_CONFIG"),
		DataDir:    e.givenOverride("data-dir", "MEMORTEX_DATA_DIR"),
	}
	dataDir := absPath(e.Config.DataDir)
	return platform.ValueName(dataDir, e.isDefaultDataDir(dataDir)), o
}

// isDefaultDataDir reports whether the absolute data folder is the default
// data folder of this system. The paths are compared cleaned and absolute, and
// without case on Windows. When the default cannot be found, the folder is not
// the default.
//
// @created-by T041
// @spec FR-019
func (e cmdEnv) isDefaultDataDir(absDataDir string) bool {
	getenv := e.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	home, _ := os.UserHomeDir()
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
// @created-by T041
// @spec FR-020
func absPath(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// unsupported prints the "not supported" line.
//
// @created-by T041
// @spec FR-022
func unsupported(e cmdEnv) int {
	_, _ = fmt.Fprintln(e.Stderr, "autostart: not supported on this platform")
	return ExitFailure
}

// installAutostartCommand registers the daemon to start at user logon.
//
// @created-by T041
// @spec FR-019
// @spec FR-020
// @spec FR-022
func installAutostartCommand(_ context.Context, env cmdEnv, _ []string) int {
	exe, err := env.executable()
	if err != nil {
		fail(env.Stderr, fmt.Errorf("find program path: %w", err))
		return ExitFailure
	}
	name, o := env.autostartTarget()
	o.ConfigPath, o.DataDir = absPath(o.ConfigPath), absPath(o.DataDir)
	systemRoot := defaultSystemRoot
	if env.Getenv != nil && env.Getenv("SYSTEMROOT") != "" {
		systemRoot = env.Getenv("SYSTEMROOT")
	}
	command := platform.Command(systemRoot, absPath(exe), o)
	if err := env.autostartBackend().Install(name, command); err != nil {
		if errors.Is(err, platform.ErrUnsupported) {
			return unsupported(env)
		}
		fail(env.Stderr, fmt.Errorf("install autostart: %w", err))
		return ExitFailure
	}
	_, _ = fmt.Fprintf(env.Stdout, "autostart installed: %s\n", name)
	return ExitOK
}

// uninstallAutostartCommand removes the start at user logon.
//
// @created-by T041
// @spec FR-021
// @spec FR-022
func uninstallAutostartCommand(_ context.Context, env cmdEnv, _ []string) int {
	name, _ := env.autostartTarget()
	err := env.autostartBackend().Uninstall(name)
	switch {
	case err == nil:
		_, _ = fmt.Fprintf(env.Stdout, "autostart removed: %s\n", name)
		return ExitOK
	case errors.Is(err, platform.ErrNotInstalled):
		_, _ = fmt.Fprintln(env.Stdout, "autostart not installed")
		return ExitOK
	case errors.Is(err, platform.ErrUnsupported):
		return unsupported(env)
	default:
		fail(env.Stderr, fmt.Errorf("remove autostart: %w", err))
		return ExitFailure
	}
}

// platformAutostartStatus adapts the platform autostart to AutostartStatus.
//
// @created-by T041
// @spec FR-004
// @spec FR-019
type platformAutostartStatus struct {
	backend   platform.Autostart
	valueName string
}

// Status reads the record. An unsupported platform is a normal answer
// (Supported false), not an error.
//
// @created-by T041
// @spec FR-004
func (a platformAutostartStatus) Status() (AutostartInfo, error) {
	info, err := a.backend.Status(a.valueName)
	if errors.Is(err, platform.ErrUnsupported) {
		return AutostartInfo{}, nil
	}
	if err != nil {
		return AutostartInfo{}, err
	}
	return AutostartInfo{
		Supported:    info.Supported,
		Installed:    info.Installed,
		Command:      info.Command,
		TargetExists: info.TargetExists,
	}, nil
}
