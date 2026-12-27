package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// exitConfigError and exitNotRunning are exit codes of contracts/cli.md.
//
// @created-by T042
const (
	exitConfigError = 3
	exitNotRunning  = 5
)

// unknownKeyFixture is the config fixture with an unknown key on line 1.
//
// @created-by T042
const unknownKeyFixture = "../../internal/config/testdata/unknown-key.toml"

// statusPaths runs `status --json` with extra arguments and returns the
// config_path and data_dir values. It expects exit code "not running".
//
// @created-by T042
// @spec FR-009
func statusPaths(t *testing.T, env map[string]string, args ...string) (configPath, dataDir string) {
	t.Helper()
	stdout, stderr, code := runBin(t, env, append([]string{"status", "--json"}, args...)...)
	if code != exitNotRunning {
		t.Fatalf("status --json: exit code = %d, want %d\nstdout: %s\nstderr: %s", code, exitNotRunning, stdout, stderr)
	}
	var rep struct {
		ConfigPath string `json:"config_path"`
		DataDir    string `json:"data_dir"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("status --json output is not JSON: %v\nstdout: %s", err, stdout)
	}
	return rep.ConfigPath, rep.DataDir
}

// samePath reports whether two paths are equal after cleaning; the compare is
// case-insensitive on Windows.
//
// @created-by T042
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// requirePath fails the test when got is not the same path as want.
//
// @created-by T042
func requirePath(t *testing.T, name, got, want string) {
	t.Helper()
	if !samePath(got, want) {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

// requireNotExist fails the test when path exists.
//
// @created-by T042
func requireNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Errorf("%s exists, want it not created", path)
	}
}

// TestConfigStatusShowsEnvPaths checks that MEMORTEX_CONFIG and MEMORTEX_DATA_DIR
// show up in `status --json`.
//
// @created-by T042
// @spec FR-009
func TestConfigStatusShowsEnvPaths(t *testing.T) {
	env := testEnv(t)
	cfg, data := statusPaths(t, env)
	requirePath(t, "config_path", cfg, env["MEMORTEX_CONFIG"])
	requirePath(t, "data_dir", data, env["MEMORTEX_DATA_DIR"])
}

// TestConfigFlagWinsOverEnv checks priority: flag over environment.
//
// @created-by T042
// @spec FR-009
func TestConfigFlagWinsOverEnv(t *testing.T) {
	env := testEnv(t)
	root := t.TempDir()
	flagData := filepath.Join(root, "flag-data")
	flagCfg := filepath.Join(root, "flag-config.toml")

	cfg, data := statusPaths(t, env, "--data-dir", flagData, "--config", flagCfg)
	requirePath(t, "config_path", cfg, flagCfg)
	requirePath(t, "data_dir", data, flagData)
}

// TestConfigFileDataDir checks that data_dir from the file is used when there
// is no flag and no environment value, and that the environment beats the file.
//
// @created-by T042
// @spec FR-009
func TestConfigFileDataDir(t *testing.T) {
	env := testEnv(t)
	root := t.TempDir()
	fileData := filepath.Join(root, "file-data")
	cfgPath := filepath.Join(root, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("data_dir = '"+fileData+"'\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	env["MEMORTEX_CONFIG"] = cfgPath
	t.Run("env beats file", func(t *testing.T) {
		_, data := statusPaths(t, env)
		requirePath(t, "data_dir", data, env["MEMORTEX_DATA_DIR"])
	})

	delete(env, "MEMORTEX_DATA_DIR")
	t.Run("file used", func(t *testing.T) {
		cfg, data := statusPaths(t, env)
		requirePath(t, "config_path", cfg, cfgPath)
		requirePath(t, "data_dir", data, fileData)
	})
}

// TestConfigUnknownKey checks the config error message and exit code, and
// that `run` does not start or create files.
//
// @created-by T042
// @spec FR-010
func TestConfigUnknownKey(t *testing.T) {
	fixture, err := filepath.Abs(unknownKeyFixture)
	if err != nil {
		t.Fatalf("resolve fixture: %v", err)
	}
	env := testEnv(t)
	env["MEMORTEX_CONFIG"] = fixture

	for _, args := range [][]string{{"run"}, {"status", "--json"}} {
		stdout, stderr, code := runBin(t, env, args...)
		if code != exitConfigError {
			t.Errorf("%v: exit code = %d, want %d\nstdout: %s\nstderr: %s", args, code, exitConfigError, stdout, stderr)
		}
		want := "config error: " + fixture + ":1:1: "
		if !strings.HasPrefix(stderr, want) {
			t.Errorf("%v: stderr = %q, want prefix %q", args, stderr, want)
		}
	}

	requireNotExist(t, env["MEMORTEX_DATA_DIR"])
}

// TestConfigMissingFileUsesDefaults checks that a missing file and no
// overrides give the per-user defaults, no error, and no data folder.
//
// @created-by T042
// @spec FR-009
// @spec FR-010
func TestConfigMissingFileUsesDefaults(t *testing.T) {
	env := testEnv(t)
	delete(env, "MEMORTEX_CONFIG")
	delete(env, "MEMORTEX_DATA_DIR")

	var wantCfg, wantData string
	if runtime.GOOS == "windows" {
		wantCfg = filepath.Join(env["APPDATA"], "memortex", "config.toml")
		wantData = filepath.Join(env["LOCALAPPDATA"], "memortex")
	} else {
		delete(env, "XDG_CONFIG_HOME")
		delete(env, "XDG_DATA_HOME")
		wantCfg = filepath.Join(env["HOME"], ".config", "memortex", "config.toml")
		wantData = filepath.Join(env["HOME"], ".local", "share", "memortex")
	}

	cfg, data := statusPaths(t, env)
	requirePath(t, "config_path", cfg, wantCfg)
	requirePath(t, "data_dir", data, wantData)
	requireNotExist(t, wantData)
}
