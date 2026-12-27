package config

import (
	"errors"
	"path/filepath"
	"strings"
)

const appDirName = "memortex"

// DefaultPaths returns the default configuration file path and data folder for
// the given operating system.
//
// On Windows it uses APPDATA for the config and LOCALAPPDATA for the data; if
// one is missing or empty it returns an error (the home folder is no fallback).
// On every other system it uses XDG_CONFIG_HOME and XDG_DATA_HOME, and falls
// back per variable to home/.config and home/.local/share when one is unset or
// empty. If a fallback is needed and home is empty, it returns an error
// instead of a root-level path. The result uses the separator of the target
// system, not of the host, and base folders are used as given (no cleaning).
//
// @created-by T005
// @modified-by T006
// @spec FR-008
func DefaultPaths(goos string, env func(string) string, home string) (configPath, dataDir string, err error) {
	if goos == "windows" {
		appData := env("APPDATA")
		localAppData := env("LOCALAPPDATA")
		if appData == "" {
			return "", "", errors.New("APPDATA is not set")
		}
		if localAppData == "" {
			return "", "", errors.New("LOCALAPPDATA is not set")
		}
		return joinFor(goos, appData, appDirName, "config.toml"),
			joinFor(goos, localAppData, appDirName), nil
	}

	configBase := env("XDG_CONFIG_HOME")
	dataBase := env("XDG_DATA_HOME")
	if (configBase == "" || dataBase == "") && home == "" {
		// Without a home folder the fallback would be a root-level path.
		return "", "", errors.New("HOME is not set")
	}
	if configBase == "" {
		configBase = joinFor(goos, home, ".config")
	}
	if dataBase == "" {
		dataBase = joinFor(goos, home, ".local", "share")
	}
	return joinFor(goos, configBase, appDirName, "config.toml"),
		joinFor(goos, dataBase, appDirName), nil
}

// joinFor joins parts with the separator of the target system: a backslash for
// "windows", a forward slash for anything else. It does not clean the result.
//
// @created-by T006
// @spec FR-008
func joinFor(goos string, parts ...string) string {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	return strings.Join(parts, sep)
}

// StorePath returns the path of the SQLite store inside dataDir.
//
// @created-by T006
// @spec FR-008
func StorePath(dataDir string) string { return filepath.Join(dataDir, "memortex.db") }

// LogPath returns the path of the daemon log file inside dataDir.
//
// @created-by T006
// @spec FR-008
func LogPath(dataDir string) string {
	return filepath.Join(dataDir, "logs", "memortex.log")
}

// LockPath returns the path of the single-instance lock file inside dataDir.
//
// @created-by T006
// @spec FR-008
func LockPath(dataDir string) string { return filepath.Join(dataDir, "run.lock") }

// RunInfoPath returns the path of the run info file inside dataDir.
//
// @created-by T006
// @spec FR-008
func RunInfoPath(dataDir string) string { return filepath.Join(dataDir, "run.json") }

// LLMWorkDir returns the working folder for the LLM subprocess inside dataDir.
// The collector always excludes sessions that run in this folder.
//
// @created-by T007
func LLMWorkDir(dataDir string) string { return filepath.Join(dataDir, "llm-workdir") }

// DefaultProfilePath returns the default profile file path: profile.md in the
// folder of the config file.
//
// @created-by T002
func DefaultProfilePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "profile.md")
}

// ResolveProfilePath resolves the profile.path setting. An empty setting gives
// the default path, a relative path is resolved against the config folder, and
// an absolute path is kept as it is.
//
// @created-by T002
func ResolveProfilePath(setting, configPath string) string {
	if setting == "" {
		return DefaultProfilePath(configPath)
	}
	if filepath.IsAbs(setting) {
		return setting
	}
	return filepath.Join(filepath.Dir(configPath), setting)
}

// TokenPath returns the path of the API token file: api.token in the folder of
// the config file.
//
// @created-by T003
func TokenPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "api.token")
}

// TrayLockPath returns the path of the tray app single-instance lock file
// inside dataDir.
//
// @created-by T004
// @modified-by T005
func TrayLockPath(dataDir string) string { return filepath.Join(dataDir, "tray.lock") }

// TrayLogPath returns the path of the tray app log file inside dataDir.
//
// @created-by T004
// @modified-by T005
func TrayLogPath(dataDir string) string {
	return filepath.Join(dataDir, "logs", "memortex-tray.log")
}

// PanelLockPath returns the path of the panel single-instance lock file inside
// dataDir.
//
// @created-by T005
// @modified-by T006
// @spec FR-004
func PanelLockPath(dataDir string) string { return filepath.Join(dataDir, "panel.lock") }

// PanelInfoPath returns the path of the panel info file (panel.json) inside
// dataDir.
//
// @created-by T005
// @modified-by T006
// @spec FR-004
func PanelInfoPath(dataDir string) string { return filepath.Join(dataDir, "panel.json") }

// PanelSecretPath returns the path of the panel secret file (panel.secret)
// inside dataDir.
//
// @created-by T005
// @modified-by T006
// @spec FR-004
func PanelSecretPath(dataDir string) string { return filepath.Join(dataDir, "panel.secret") }

// PanelLogPath returns the path of the panel log file (logs/memortex-panel.log)
// inside dataDir.
//
// @created-by T005
// @modified-by T006
// @spec FR-004
func PanelLogPath(dataDir string) string { return filepath.Join(dataDir, "logs", "memortex-panel.log") }
