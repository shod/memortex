package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// schedTick is the test-only scheduler tick (MEMORTEX_TEST_TICK).
//
// @created-by T037
// @spec FR-028
const schedTick = 200 * time.Millisecond

// schedWait is the time that covers more than three ticks.
//
// @created-by T037
// @spec FR-028
const schedWait = 1200 * time.Millisecond

// unknownKindMsg is the warning for a source kind without a job factory.
//
// @created-by T037
// @spec FR-034
const unknownKindMsg = "scheduler: no job factory for source kind; source skipped"

// warnTimeout bounds the wait for an expected warning; a slow machine needs
// more than one tick.
//
// @created-by T037
const warnTimeout = 10 * time.Second

// strField returns a string field of a log record, or "" when it is missing or
// not a string.
//
// @created-by T037
func strField(rec map[string]any, key string) string {
	v, ok := rec[key].(string)
	if !ok {
		return ""
	}
	return v
}

// readAllLog returns every JSON record of the log file.
//
// @created-by T037
// @spec FR-034
func readAllLog(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer func() { _ = f.Close() }()
	var recs []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var rec map[string]any
		if json.Unmarshal(sc.Bytes(), &rec) == nil {
			recs = append(recs, rec)
		}
	}
	return recs
}

// TestSchedulerIdleWithoutSources checks that with no sources the daemon stays
// healthy for more than three ticks and logs no error except the one
// "provider not ready" record of the carder (spec US4 scenario 7, FR-017).
// The test uses a free api_port: a running daemon on the default port would
// otherwise add a "port_in_use" error record.
//
// @created-by T037
// @modified-by T048
// @spec FR-028
// @spec FR-034
// @spec FR-017
func TestSchedulerIdleWithoutSources(t *testing.T) {
	env := testEnv(t)
	env["MEMORTEX_TEST_TICK"] = schedTick.String()
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	p := startBin(t, env, "run")
	waitReadyPID(t, p, readyTimeout)

	time.Sleep(schedWait)
	select {
	case <-p.done:
		t.Fatalf("process exited while idle\nstderr: %s", p.Stderr.String())
	default:
	}
	stdout, stderr, code := runBin(t, env, "status")
	if code != 0 {
		t.Errorf("status exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	if v, ok := statusField(stdout, "running"); !ok || v != "true" {
		t.Errorf("status running = %q (found %v), want true\nstdout: %s", v, ok, stdout)
	}

	if code := p.Stop(t, runTimeout); code != 0 {
		t.Fatalf("stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
	// testEnv points the carder at a missing claude command, so FR-017 requires
	// exactly one "provider not ready" error record. Any other error is a failure.
	recs := readAllLog(t, p.logPath)
	notReady := 0
	for _, rec := range recs {
		if strField(rec, "msg") == "carder: provider not ready" {
			notReady++
			continue
		}
		if strings.EqualFold(strField(rec, "level"), "ERROR") || strField(rec, "msg") == "runner failed" {
			t.Errorf("unexpected error record in the log: %v", rec)
		}
	}
	if notReady != 1 {
		t.Errorf("provider not ready records = %d, want 1 (FR-017: one clear error)", notReady)
	}
	last := lastLogRecord(t, p.logPath)
	if last["msg"] != "stopped" || last["reason"] != "signal" {
		t.Errorf("last log record = %v, want stopped with reason signal", last)
	}
}

// TestSchedulerUnknownKindWarnsOnce checks that a source of a kind without a
// job factory gets one warning, whatever the number of ticks, and no run.
//
// @created-by T037
// @spec FR-034
func TestSchedulerUnknownKindWarnsOnce(t *testing.T) {
	env := testEnv(t)
	dataDir := env["MEMORTEX_DATA_DIR"]
	initStore(t, env)
	db := openRawDB(t, dataDir)
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO sources(kind, name) VALUES ('no-such-kind', 'sched-test')`); err != nil {
		t.Fatalf("seed source: %v", err)
	}
	_ = db.Close()

	env["MEMORTEX_TEST_TICK"] = schedTick.String()
	p := startBin(t, env, "run")
	waitReadyPID(t, p, readyTimeout)
	// Poll for the warning instead of a fixed sleep, then let more ticks pass:
	// a second warning would show up in that time.
	p.WaitForLog(t, unknownKindMsg, warnTimeout)
	time.Sleep(schedWait)
	if code := p.Stop(t, runTimeout); code != 0 {
		t.Fatalf("stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}

	warns := 0
	for _, rec := range readAllLog(t, p.logPath) {
		if strings.EqualFold(strField(rec, "level"), "WARN") &&
			strings.Contains(strField(rec, "msg"), "no job factory") {
			warns++
		}
	}
	if warns != 1 {
		t.Errorf("unknown-kind warnings = %d, want 1", warns)
	}
	var runs int
	row := openRawDB(t, dataDir).QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sync_runs WHERE source_id IN (SELECT id FROM sources WHERE name = 'sched-test')`)
	if err := row.Scan(&runs); err != nil {
		t.Fatalf("count sync_runs: %v", err)
	}
	if runs != 0 {
		t.Errorf("sync_runs rows = %d, want 0", runs)
	}
}

// TestSchedulerTestTickBelowMinimumIgnored checks that a MEMORTEX_TEST_TICK below
// 10 ms is ignored with a warning, and the daemon keeps running.
//
// @created-by T037
// @spec FR-028
func TestSchedulerTestTickBelowMinimumIgnored(t *testing.T) {
	env := testEnv(t)
	env["MEMORTEX_TEST_TICK"] = "1ms"
	p := startBin(t, env, "run")
	waitReadyPID(t, p, readyTimeout)

	rec := p.WaitForLog(t, "test tick below the minimum; default tick used", warnTimeout)
	if !strings.EqualFold(strField(rec, "level"), "WARN") || strField(rec, "value") != "1ms" {
		t.Errorf("tick warning = %v, want level WARN and value 1ms", rec)
	}
	if code := p.Stop(t, runTimeout); code != 0 {
		t.Fatalf("stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
}
