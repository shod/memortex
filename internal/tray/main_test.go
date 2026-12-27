package tray

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/version"
)

// @created-by T008
// @spec FR-001
// @spec FR-003
// @spec FR-007

// noEnv is a getenv with an empty environment.
func noEnv(string) string { return "" }

// stubShell replaces runShell for one test and counts the calls.
func stubShell(t *testing.T, err error) *int {
	t.Helper()
	old := runShell
	calls := 0
	runShell = func(ctx context.Context, c *Controller) error {
		calls++
		return err
	}
	t.Cleanup(func() { runShell = old })
	return &calls
}

// runTray runs Main with captured output.
func runTray(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Main(args, &out, &errb, noEnv)
	return code, out.String(), errb.String()
}

func TestMainVersion(t *testing.T) {
	oldV, oldC, oldD := version.Version, version.Commit, version.BuildDate
	version.Version, version.Commit, version.BuildDate = "1.2.3", "abc123", "2026-11-04T10:00:00Z"
	t.Cleanup(func() { version.Version, version.Commit, version.BuildDate = oldV, oldC, oldD })
	calls := stubShell(t, nil)

	code, stdout, _ := runTray("--version")

	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	want := "memortex-tray 1.2.3 (abc123, 2026-11-04T10:00:00Z)"
	if got := strings.TrimSpace(stdout); got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if *calls != 0 {
		t.Error("--version started the shell")
	}
}

func TestMainHelp(t *testing.T) {
	calls := stubShell(t, nil)

	for _, flag := range []string{"--help", "-h"} {
		code, stdout, stderr := runTray(flag)
		if code != 0 {
			t.Errorf("%s: code = %d, want 0", flag, code)
		}
		text := stdout + stderr
		for _, want := range []string{"--config", "--data-dir"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: help does not list %s:\n%s", flag, want, text)
			}
		}
	}
	if *calls != 0 {
		t.Error("--help started the shell")
	}
}

func TestMainUsageErrors(t *testing.T) {
	tests := map[string][]string{
		"unknown flag":    {"--bogus"},
		"unknown command": {"frobnicate"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			calls := stubShell(t, nil)

			code, _, stderr := runTray(args...)

			if code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			if strings.TrimSpace(stderr) == "" {
				t.Error("stderr is empty, want a usage line")
			}
			if *calls != 0 {
				t.Error("a usage error started the shell")
			}
		})
	}
}

func TestMainAlreadyRunning(t *testing.T) {
	dir := t.TempDir()
	lock, err := platform.AcquireLock(config.TrayLockPath(dir))
	if err != nil {
		t.Fatalf("take the lock: %v", err)
	}
	t.Cleanup(func() { _ = lock.Release() })
	calls := stubShell(t, nil)

	code, _, stderr := runTray("--data-dir", dir)

	if code != 0 {
		t.Errorf("code = %d, want 0", code)
	}
	if !strings.Contains(stderr, "memortex-tray is already running") {
		t.Errorf("stderr = %q, want the already-running line", stderr)
	}
	if *calls != 0 {
		t.Error("a second copy started the shell")
	}
}

func TestMainRunsShell(t *testing.T) {
	calls := stubShell(t, nil)

	code, _, stderr := runTray("--data-dir", t.TempDir())

	if code != 0 {
		t.Errorf("code = %d, want 0; stderr: %s", code, stderr)
	}
	if *calls != 1 {
		t.Errorf("shell started %d times, want 1", *calls)
	}
}

// TestMainMissingDaemon checks that a data folder without run.json does not
// stop the tray: it must reach the shell and show "daemon not running".
func TestMainMissingDaemon(t *testing.T) {
	calls := stubShell(t, nil)
	dir := t.TempDir() // no run.json inside

	code, _, stderr := runTray("--data-dir", dir)

	if code != 0 {
		t.Errorf("code = %d, want 0; stderr: %s", code, stderr)
	}
	if *calls != 1 {
		t.Errorf("shell started %d times, want 1 (a missing daemon must not stop Main)", *calls)
	}
}

// TestMainSetsRestartWait checks that the configured shutdown_timeout reaches
// the controller as its restart wait.
//
// @created-by T001
func TestMainSetsRestartWait(t *testing.T) {
	old := runShell
	var got time.Duration
	runShell = func(_ context.Context, c *Controller) error {
		got = c.restartWait
		return nil
	}
	t.Cleanup(func() { runShell = old })
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("shutdown_timeout = \"20s\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := runTray("--config", cfgPath, "--data-dir", dir)

	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr: %s", code, stderr)
	}
	if want := 85 * time.Second; got != want {
		t.Errorf("restart wait = %v, want %v", got, want)
	}
}
