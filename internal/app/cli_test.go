package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/version"
)

// runMain calls Main with an empty environment, so the tests do not depend on
// the real machine. MEMORTEX_DATA_DIR points at a temporary folder.
func runMain(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	dataDir := t.TempDir()
	env := func(key string) string {
		if key == "MEMORTEX_DATA_DIR" {
			return dataDir
		}
		return ""
	}
	var out, errOut bytes.Buffer
	code = Main(args, &out, &errOut, env)
	return code, out.String(), errOut.String()
}

func badConfig(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "config", "testdata", "unknown-key.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// @created-by T014
// @spec FR-001
func TestMainUnknownCommand(t *testing.T) {
	code, stdout, stderr := runMain(t, "frobnicate")
	if code != ExitUsage {
		t.Errorf("exit code = %d, want %d", code, ExitUsage)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(strings.ToLower(stderr), "usage") {
		t.Errorf("stderr has no usage text: %q", stderr)
	}
}

// @created-by T014
// @spec FR-001
func TestMainNoCommand(t *testing.T) {
	code, _, stderr := runMain(t)
	if code != ExitUsage {
		t.Errorf("exit code = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(strings.ToLower(stderr), "usage") {
		t.Errorf("stderr has no usage text: %q", stderr)
	}
}

// @created-by T014
// @spec FR-001
func TestMainUnknownFlag(t *testing.T) {
	for _, args := range [][]string{
		{"--bogus", "version"},
		{"version", "--bogus"},
		{"status", "--bogus"},
	} {
		code, _, stderr := runMain(t, args...)
		if code != ExitUsage {
			t.Errorf("%v: exit code = %d, want %d", args, code, ExitUsage)
		}
		if stderr == "" {
			t.Errorf("%v: stderr is empty, want a message", args)
		}
	}
}

// @created-by T014
// @modified-by T001
// @spec FR-001
func TestMainHelp(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		code, stdout, stderr := runMain(t, flag)
		if code != ExitOK {
			t.Errorf("%s: exit code = %d, want %d", flag, code, ExitOK)
		}
		out := strings.ToLower(stdout + stderr)
		for _, cmd := range []string{"usage", "run", "status", "search", "mcp", "version", "install-autostart", "uninstall-autostart"} {
			if !strings.Contains(out, cmd) {
				t.Errorf("%s: help does not mention %q", flag, cmd)
			}
		}
		// The text "stop" is also in other summaries, so look for the command line.
		if !strings.Contains(out, "\n  stop ") {
			t.Errorf("%s: help does not list the command %q", flag, "stop")
		}
	}
}

// @created-by T014
// @modified-by T016
// @spec FR-001
func TestMainVersion(t *testing.T) {
	code, stdout, _ := runMain(t, "version")
	if code != ExitOK {
		t.Errorf("exit code = %d, want %d", code, ExitOK)
	}
	if got, want := strings.TrimSpace(stdout), version.String()+"\nedition: community"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

// @created-by T014
// @spec FR-002
func TestMainGlobalFlagsBeforeAndAfterCommand(t *testing.T) {
	cfgPath := badConfig(t)
	dir := t.TempDir()
	// "version" needs no config, so it must accept the flags and ignore them.
	for _, args := range [][]string{
		{"--config", cfgPath, "--data-dir", dir, "--log-level", "debug", "version"},
		{"version", "--config", cfgPath, "--data-dir", dir, "--log-level", "debug"},
		{"--config=" + cfgPath, "version", "--log-level=debug"},
	} {
		code, stdout, stderr := runMain(t, args...)
		if code != ExitOK {
			t.Errorf("%v: exit code = %d, want %d (stderr %q)", args, code, ExitOK, stderr)
		}
		if got, want := strings.TrimSpace(stdout), version.String()+"\nedition: community"; got != want {
			t.Errorf("%v: stdout = %q, want %q", args, got, want)
		}
	}
}

// @created-by T014
// @spec FR-007
func TestMainBadConfigExitsWithConfigError(t *testing.T) {
	cfgPath := badConfig(t)
	// The dispatcher resolves the config before a command that needs it, and
	// the position of --config must not matter.
	for _, args := range [][]string{
		{"--config", cfgPath, "status"},
		{"status", "--config", cfgPath},
		{"--config=" + cfgPath, "run"},
	} {
		code, stdout, stderr := runMain(t, args...)
		if code != ExitConfig {
			t.Errorf("%v: exit code = %d, want %d", args, code, ExitConfig)
		}
		if !strings.HasPrefix(stderr, "config error: ") {
			t.Errorf("%v: stderr = %q, want prefix %q", args, stderr, "config error: ")
		}
		if !strings.Contains(stderr, "unknown-key.toml") {
			t.Errorf("%v: stderr does not name the config file: %q", args, stderr)
		}
		if stdout != "" {
			t.Errorf("%v: stdout = %q, want empty", args, stdout)
		}
	}
}

// @created-by T014
// @spec FR-007
func TestMainBadLogLevelExitsWithConfigError(t *testing.T) {
	// An explicit --config (a missing file is allowed) keeps the default-path
	// lookup out of the way, so on every OS the log-level check is the failure.
	missing := filepath.Join(t.TempDir(), "missing.toml")
	code, _, stderr := runMain(t, "--config", missing, "status", "--log-level", "loud")
	if code != ExitConfig {
		t.Errorf("exit code = %d, want %d", code, ExitConfig)
	}
	if !strings.HasPrefix(stderr, "config error: ") {
		t.Errorf("stderr = %q, want prefix %q", stderr, "config error: ")
	}
	if !strings.Contains(stderr, "--log-level") || !strings.Contains(stderr, "loud") {
		t.Errorf("stderr = %q, want it to name %q and %q", stderr, "--log-level", "loud")
	}
}

// TestMcpEmptyStdinExitsZero checks that mcp exits 0 when stdin is closed
// (EOF), writes nothing to stdout and stderr, and creates no logs folder (only
// run owns the log file).
//
// @created-by T050
// @modified-by T012
// @spec FR-006
// @spec FR-027
func TestMcpEmptyStdinExitsZero(t *testing.T) {
	dataDir := t.TempDir()
	// An explicit --config (a missing file is allowed) keeps the default-path
	// lookup out of the way on every OS.
	missing := filepath.Join(t.TempDir(), "missing.toml")

	// The SDK transport reads os.Stdin and writes os.Stdout, so swap both.
	stdin, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdout.Close() }()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = stdin, stdout
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()

	var out, errOut bytes.Buffer
	code := Main([]string{"--config", missing, "--data-dir", dataDir, "mcp"}, &out, &errOut, func(string) string { return "" })
	os.Stdin, os.Stdout = oldIn, oldOut

	if code != ExitOK {
		t.Errorf("exit code = %d, want %d; stderr = %q", code, ExitOK, errOut.String())
	}
	if info, err := stdout.Stat(); err != nil || info.Size() != 0 {
		t.Errorf("stdout file = %v (err = %v), want 0 bytes", info, err)
	}
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Errorf("writers not empty: stdout %q, stderr %q", out.String(), errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dataDir, "logs")); !os.IsNotExist(err) {
		t.Errorf("logs folder exists after mcp (err = %v), want it absent", err)
	}
}

// TestMcpExtraArgumentsIsUsageError checks that mcp takes no arguments.
//
// @created-by T012
// @spec FR-006
func TestMcpExtraArgumentsIsUsageError(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.toml")
	code, stdout, stderr := runMain(t, "--config", missing, "mcp", "extra")
	if code != ExitUsage {
		t.Errorf("exit code = %d, want %d", code, ExitUsage)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if stderr == "" {
		t.Error("stderr is empty, want a usage message")
	}
}

// TestMcpBadConfigExitsWithConfigError checks that mcp still resolves the
// configuration first.
//
// @created-by T050
// @spec FR-006
func TestMcpBadConfigExitsWithConfigError(t *testing.T) {
	code, stdout, stderr := runMain(t, "--config", badConfig(t), "mcp")
	if code != ExitConfig {
		t.Errorf("exit code = %d, want %d", code, ExitConfig)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.HasPrefix(stderr, "config error: ") {
		t.Errorf("stderr = %q, want prefix %q", stderr, "config error: ")
	}
}
