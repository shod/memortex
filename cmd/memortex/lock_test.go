package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

// exitAlreadyRunning is the exit code of a second `run` (contracts/cli.md).
//
// @created-by T024
const exitAlreadyRunning = 4

// secondRunLimit is the time limit for a second `run` to refuse to start (SC-002).
//
// @created-by T024
const secondRunLimit = 2 * time.Second

// alreadyRunningRE matches the "already running" message of contracts/cli.md.
//
// @created-by T024
var alreadyRunningRE = regexp.MustCompile(`memortex is already running \(pid (\d+), since (\S+), data (.+)\)`)

// checkAlreadyRunning checks one refused second `run`: exit code, time, and
// the message with the pid of the first daemon.
//
// @created-by T024
// @spec FR-013
// @spec FR-014
func checkAlreadyRunning(t *testing.T, env map[string]string, wantPID int) {
	t.Helper()
	begin := time.Now()
	stdout, stderr, code := runBin(t, env, "run")
	elapsed := time.Since(begin)

	if code != exitAlreadyRunning {
		t.Fatalf("second run: exit code = %d, want %d\nstdout: %s\nstderr: %s", code, exitAlreadyRunning, stdout, stderr)
	}
	if elapsed >= perfslack.Scale(secondRunLimit) {
		t.Errorf("second run took %s, want under %s", elapsed, perfslack.Scale(secondRunLimit))
	}
	m := alreadyRunningRE.FindStringSubmatch(stderr)
	if m == nil {
		t.Fatalf("stderr does not match the already-running message\nstderr: %s", stderr)
	}
	if m[1] != strconv.Itoa(wantPID) {
		t.Errorf("message pid = %s, want %d", m[1], wantPID)
	}
	if _, err := time.Parse(time.RFC3339, m[2]); err != nil {
		t.Errorf("message since = %q is not RFC 3339: %v", m[2], err)
	}
	if got, want := filepath.Clean(strings.TrimSpace(m[3])), filepath.Clean(env["MEMORTEX_DATA_DIR"]); got != want {
		t.Errorf("message data = %q, want %q", got, want)
	}
}

// TestLockSecondRunRefused starts one daemon and checks that a second `run` on
// the same data folder is refused 20 times in a row, each time fast.
//
// @created-by T024
// @spec FR-013
// @spec FR-014
func TestLockSecondRunRefused(t *testing.T) {
	env := testEnv(t)
	first := startBin(t, env, "run")
	first.WaitForLog(t, "ready", readyTimeout)
	pid := first.Cmd.Process.Pid

	for i := 0; i < 20; i++ {
		checkAlreadyRunning(t, env, pid)
		if t.Failed() {
			t.Fatalf("attempt %d failed", i+1)
		}
	}
}

// TestLockRunAfterKill checks that a new `run` starts after the first daemon is
// killed without a clean stop.
//
// @created-by T024
// @spec FR-013
// @spec FR-015
func TestLockRunAfterKill(t *testing.T) {
	env := testEnv(t)
	first := startBin(t, env, "run")
	first.WaitForLog(t, "ready", readyTimeout)
	first.Kill(t)

	// The daemon retries the lock for about 1 s; allow it on top of the usual start time.
	// The log file still holds "ready" of the first daemon, so wait until
	// status reports the pid of the second one.
	second := startBin(t, env, "run")
	waitStatusPID(t, env, second, readyTimeout+2*time.Second)
	// run.json (and so the status pid) is written before the store opens;
	// wait for the second daemon's own "ready" line before the stop.
	waitReadyPID(t, second, readyTimeout)
	if code := second.Stop(t, runTimeout); code != 0 {
		t.Errorf("second daemon stop: exit code = %d, want 0\nstderr: %s", code, second.Stderr.String())
	}
}

// waitStatusPID polls `status` until it reports the pid of p. It fails the
// test after the timeout or when p exits first.
//
// @created-by T024
// @spec FR-015
func waitStatusPID(t *testing.T, env map[string]string, p *daemonProc, timeout time.Duration) {
	t.Helper()
	want := strconv.Itoa(p.Cmd.Process.Pid)
	deadline := time.Now().Add(timeout)
	for {
		stdout, _, code := runBin(t, env, "status")
		if v, ok := statusField(stdout, "pid"); code == 0 && ok && v == want {
			return
		}
		select {
		case <-p.done:
			t.Fatalf("process exited before status showed pid %s\nstderr: %s", want, p.Stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("status did not show pid %s within %s\nstderr: %s", want, timeout, p.Stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// waitReadyPID polls the log until a "ready" line with the pid of p appears.
// It fails the test after the timeout or when p exits first.
//
// @created-by T026
// @spec FR-015
func waitReadyPID(t *testing.T, p *daemonProc, timeout time.Duration) {
	t.Helper()
	want := float64(p.Cmd.Process.Pid)
	deadline := time.Now().Add(timeout)
	for {
		if readyPIDLogged(p.logPath, want) {
			return
		}
		select {
		case <-p.done:
			t.Fatalf("process exited before its ready line\nstderr: %s", p.Stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("ready line with pid %v not seen within %s\nstderr: %s", want, timeout, p.Stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// readyPIDLogged reports whether the log file has a "ready" line with pid.
//
// @created-by T026
func readyPIDLogged(path string, pid float64) bool {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &rec) != nil {
			continue
		}
		if rec["msg"] == "ready" && rec["pid"] == pid {
			return true
		}
	}
	return false
}

// TestLockIgnoredByOtherCommands checks that status, search and mcp never report
// "already running" while `run` is active, and that each ends with its own
// expected result.
//
// @created-by T024
// @modified-by T026
// @modified-by T049
// @modified-by T050
// @spec FR-013
// @spec FR-014
func TestLockIgnoredByOtherCommands(t *testing.T) {
	env := testEnv(t)
	first := startBin(t, env, "run")
	first.WaitForLog(t, "ready", readyTimeout)

	stdout, stderr, code := runBin(t, env, "status")
	if strings.Contains(stderr, "already running") {
		t.Errorf("status reported %q while run is active\nstderr: %s", "already running", stderr)
	}
	if code != 0 {
		t.Errorf("status: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if v, ok := statusField(stdout, "running"); !ok || v != "true" {
		t.Errorf("status running = %q (found %v), want true\nstdout: %s", v, ok, stdout)
	}

	// search works while run is active (US8 scenario 3): an empty store gives
	// an empty result and exit 0.
	stdout, stderr, code = runBin(t, env, "search", "sqlite")
	if strings.Contains(stderr, "already running") {
		t.Errorf("search reported %q while run is active\nstderr: %s", "already running", stderr)
	}
	if code != 0 {
		t.Errorf("search: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}

	// mcp does not take the run lock: with empty stdin it ends at once with
	// exit 0 and empty output.
	stdout, stderr, code = runBin(t, env, "mcp")
	if strings.Contains(stderr, "already running") {
		t.Errorf("mcp reported %q while run is active\nstderr: %s", "already running", stderr)
	}
	if code != 0 {
		t.Errorf("mcp: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
}

// TestStatusMissingDataDir checks that status on a data folder that does not
// exist reports "not running" with exit 5 and does not create the folder: the
// lock probe is read-only.
//
// @created-by T026
// @spec FR-004
// @spec FR-013
func TestStatusMissingDataDir(t *testing.T) {
	env := testEnv(t)
	dataDir := env["MEMORTEX_DATA_DIR"]
	if _, err := os.Stat(dataDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("data folder %s should not exist before the test: %v", dataDir, err)
	}

	stdout, stderr, code := runBin(t, env, "status")
	if code != 5 {
		t.Errorf("status: exit code = %d, want 5\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if v, ok := statusField(stdout, "running"); !ok || v != "false" {
		t.Errorf("status running = %q (found %v), want false\nstdout: %s", v, ok, stdout)
	}
	if _, err := os.Stat(dataDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("status created the data folder %s (stat error = %v), want no folder", dataDir, err)
	}
}

// TestLockDifferentDataDirs checks that two `run` with different data folders
// both start.
//
// @created-by T024
// @spec FR-013
// @spec FR-015
func TestLockDifferentDataDirs(t *testing.T) {
	envA := testEnv(t)
	envB := testEnv(t)

	a := startBin(t, envA, "run")
	a.WaitForLog(t, "ready", readyTimeout)
	b := startBin(t, envB, "run")
	b.WaitForLog(t, "ready", readyTimeout)

	if code := a.Stop(t, runTimeout); code != 0 {
		t.Errorf("daemon A stop: exit code = %d, want 0", code)
	}
	if code := b.Stop(t, runTimeout); code != 0 {
		t.Errorf("daemon B stop: exit code = %d, want 0", code)
	}
}

// TestStatusAfterKillIgnoresStaleRunInfo checks that status reports "not
// running" after the daemon is killed, although run.json is left behind: the
// OS lock decides, not the file.
//
// @created-by T026
// @spec FR-004
// @spec FR-015
func TestStatusAfterKillIgnoresStaleRunInfo(t *testing.T) {
	env := testEnv(t)
	first := startBin(t, env, "run")
	first.WaitForLog(t, "ready", readyTimeout)
	first.Kill(t)

	if _, err := os.Stat(filepath.Join(env["MEMORTEX_DATA_DIR"], "run.json")); err != nil {
		t.Fatalf("run.json should stay after a kill: %v", err)
	}
	stdout, stderr, code := runBin(t, env, "status")
	if code != 5 {
		t.Errorf("status after kill: exit code = %d, want 5\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if v, ok := statusField(stdout, "running"); !ok || v != "false" {
		t.Errorf("status running = %q (found %v), want false\nstdout: %s", v, ok, stdout)
	}
}
