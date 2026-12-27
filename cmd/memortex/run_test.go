package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, to write a store file in the test
)

// readyTimeout is the limit for the daemon to log "ready" (SC-001).
//
// @created-by T018
const readyTimeout = 3 * time.Second

// statusField returns the value of a "key: value" line of the text status
// output. Spacing around the colon is flexible because the report is aligned.
//
// @created-by T018
func statusField(out, key string) (string, bool) {
	re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(key) + `\s*:\s*(.*?)\s*$`)
	m := re.FindStringSubmatch(out)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// TestRunStatusLifecycle starts the daemon on a data folder that does not
// exist yet and follows it through status while running, graceful stop, and
// status after the stop.
//
// @created-by T018
// @spec FR-003
// @spec FR-004
// @spec FR-012
func TestRunStatusLifecycle(t *testing.T) {
	env := testEnv(t)
	dataDir := filepath.Join(t.TempDir(), "data dir", "tést")
	env["MEMORTEX_DATA_DIR"] = dataDir

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	for _, rel := range []string{"", "memortex.db", filepath.Join("logs", "memortex.log")} {
		if _, err := os.Stat(filepath.Join(dataDir, rel)); err != nil {
			t.Errorf("run did not create %q: %v", rel, err)
		}
	}

	stdout, stderr, code := runBin(t, env, "status")
	if code != 0 {
		t.Fatalf("status while running: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if v, ok := statusField(stdout, "running"); !ok || v != "true" {
		t.Errorf("status running = %q (found %v), want true\nstdout: %s", v, ok, stdout)
	}
	wantPID := strconv.Itoa(p.Cmd.Process.Pid)
	if v, ok := statusField(stdout, "pid"); !ok || v != wantPID {
		t.Errorf("status pid = %q (found %v), want %s\nstdout: %s", v, ok, wantPID, stdout)
	}

	stdout, stderr, code = runBin(t, env, "status", "--json")
	if code != 0 {
		t.Fatalf("status --json while running: exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	var rep map[string]any
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("status --json is not valid JSON: %v\n%s", err, stdout)
	}
	if rep["running"] != true {
		t.Errorf("json running = %v, want true", rep["running"])
	}
	if rep["pid"] != float64(p.Cmd.Process.Pid) {
		t.Errorf("json pid = %v, want %s", rep["pid"], wantPID)
	}

	if code := p.Stop(t, runTimeout); code != 0 {
		t.Fatalf("graceful stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
	if rec := findLogLine(p.logPath, "stopped"); rec == nil {
		t.Errorf("log has no msg=\"stopped\" line after graceful stop")
	} else if rec["reason"] != "signal" {
		t.Errorf("stopped reason = %v, want signal", rec["reason"])
	}

	stdout, stderr, code = runBin(t, env, "status")
	if code != 5 {
		t.Fatalf("status after stop: exit code = %d, want 5\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if v, ok := statusField(stdout, "running"); !ok || v != "false" {
		t.Errorf("status after stop running = %q (found %v), want false\nstdout: %s", v, ok, stdout)
	}
	if strings.Contains(stdout, "running: true") {
		t.Errorf("status after stop still reports running: true")
	}
}

// writeNewerStore creates a store file whose schema version is newer than any
// this program knows.
//
// @created-by T022
// @spec FR-003
func writeNewerStore(t *testing.T, path string, version int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), "PRAGMA user_version = "+strconv.Itoa(version)); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
}

// userVersion reads PRAGMA user_version of the store file at path.
//
// @created-by T022
// @spec FR-003
func userVersion(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	var v int
	if err := db.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&v); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	return v
}

// TestStoreSchemaNewer checks that run and status refuse a store with a newer
// schema version: exit 1, a clear message, no daemon start, file unchanged.
//
// @created-by T022
// @spec FR-003
// @spec FR-004
func TestStoreSchemaNewer(t *testing.T) {
	const newer = 99
	const want = "store schema version 99 is newer than this program"

	for _, cmd := range []string{"run", "status"} {
		t.Run(cmd, func(t *testing.T) {
			env := testEnv(t)
			dataDir := env["MEMORTEX_DATA_DIR"]
			storePath := filepath.Join(dataDir, "memortex.db")
			writeNewerStore(t, storePath, newer)

			stdout, stderr, code := runBin(t, env, cmd)
			if code != 1 {
				t.Fatalf("%s: exit code = %d, want 1\nstdout: %s\nstderr: %s", cmd, code, stdout, stderr)
			}
			if !strings.Contains(stderr, want) {
				t.Errorf("%s: stderr = %q, want it to contain %q", cmd, stderr, want)
			}
			if findLogLine(filepath.Join(dataDir, "logs", "memortex.log"), "ready") != nil {
				t.Errorf("%s: log has a ready line, the daemon must not start", cmd)
			}
			if _, err := os.Stat(filepath.Join(dataDir, "run.json")); err == nil {
				t.Errorf("%s: run.json was left behind", cmd)
			}
			if v := userVersion(t, storePath); v != newer {
				t.Errorf("%s: user_version = %d after the command, want %d (file must stay unchanged)", cmd, v, newer)
			}
		})
	}
}
