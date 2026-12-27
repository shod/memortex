//go:build windows

package platform

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const autostartRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// windowsAutostart stores the autostart record in the per-user Run registry key.
//
// @created-by T039
// @modified-by T040
// @spec FR-019
type windowsAutostart struct{}

// NewAutostart returns the autostart implementation for this platform.
//
// @created-by T039
// @spec FR-019
func NewAutostart() Autostart { return windowsAutostart{} }

// Install writes the command as one string value; an existing value is
// overwritten. The Run key is created when it does not exist.
//
// @created-by T039
// @modified-by T040
// @modified-by T041
// @spec FR-019
// @spec FR-020
func (windowsAutostart) Install(valueName, command string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autostartRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	return k.SetStringValue(valueName, command)
}

// Uninstall deletes the value; a missing value or a missing Run key returns
// ErrNotInstalled.
//
// @created-by T039
// @modified-by T040
// @modified-by T041
// @spec FR-021
func (windowsAutostart) Uninstall(valueName string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRunKey, registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return ErrNotInstalled
		}
		return err
	}
	defer func() { _ = k.Close() }()
	if err := k.DeleteValue(valueName); err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return ErrNotInstalled
		}
		return err
	}
	return nil
}

// Status reads the value. A missing value or a missing Run key is not an
// error: Installed is false.
//
// @created-by T039
// @modified-by T040
// @modified-by T041
// @spec FR-019
func (windowsAutostart) Status(valueName string) (AutostartInfo, error) {
	info := AutostartInfo{Supported: true}
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRunKey, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return info, nil
		}
		return info, err
	}
	defer func() { _ = k.Close() }()
	v, _, err := k.GetStringValue(valueName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return info, nil
		}
		return info, err
	}
	info.Installed = true
	info.Command = v
	if exe := commandExe(v); exe != "" {
		if _, err := os.Stat(exe); err == nil {
			info.TargetExists = true
		}
	}
	return info, nil
}

// commandExe returns the daemon exe path: the second quoted string of the command.
//
// @created-by T040
// @spec FR-019
func commandExe(command string) string {
	parts := strings.Split(command, `"`)
	// parts: [pre, conhost, mid, exe, rest...]
	if len(parts) < 4 {
		return ""
	}
	return parts[3]
}
