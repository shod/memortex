package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, to seed and read the store file
)

// defaultShutdownTimeout is the shutdown_timeout default (10 s, contracts/config.md).
//
// @created-by T028
const defaultShutdownTimeout = 10 * time.Second

// killRounds is the number of kill-and-restart rounds of TestStopKillRecoversProcessing (SC-003).
//
// @created-by T028
const killRounds = 20

// exitSecondSignal is the exit code of a second stop signal during a stop.
//
// @created-by T028
const exitSecondSignal = 130

// openRawDB opens the store file of the data folder with plain SQL. The
// architecture rules do not let cmd import internal/store, and run_test.go
// already uses the SQLite driver the same way. The busy timeout lets a read
// wait for a write of the running daemon.
//
// @created-by T028
func openRawDB(t *testing.T, dataDir string) *sql.DB {
	t.Helper()
	dsn := "file:" + filepath.ToSlash(filepath.Join(dataDir, "memortex.db")) + "?_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// initStore runs the daemon once and stops it cleanly, so that the store file
// exists with its schema and the test can seed it with plain SQL.
//
// @created-by T028
func initStore(t *testing.T, env map[string]string) {
	t.Helper()
	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)
	if code := p.Stop(t, runTimeout); code != 0 {
		t.Fatalf("init store: stop exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
}

// seedProcessing writes one item with one segment into the store file of the
// data folder, with the given status and attempts. The daemon must not run and
// the store must already have its schema (a first daemon start creates it).
// It returns the segment ID.
//
// @created-by T028
// @spec FR-016
func seedProcessing(t *testing.T, dataDir, externalID, status string, attempts int) int64 {
	t.Helper()
	ctx := context.Background()
	db := openRawDB(t, dataDir)
	defer func() { _ = db.Close() }()

	const at = "2026-01-01T00:00:00Z"
	if _, err := db.ExecContext(ctx,
		`INSERT OR IGNORE INTO sources(kind, name) VALUES ('manual', 'stop-test')`); err != nil {
		t.Fatalf("seed source: %v", err)
	}
	var srcID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM sources WHERE name = 'stop-test'`).Scan(&srcID); err != nil {
		t.Fatalf("read source: %v", err)
	}
	res, err := db.ExecContext(ctx,
		`INSERT INTO items(source_id, external_id, kind, occurred_at) VALUES (?, ?, 'note', ?)`,
		srcID, externalID, at)
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}
	itemID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("seed item id: %v", err)
	}
	text := "text " + externalID
	res, err = db.ExecContext(ctx,
		`INSERT INTO segments(item_id, seq, started_at, ended_at, text, text_chars, content_hash, status, attempts)
		 VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?)`,
		itemID, at, at, text, len(text), "hash-"+externalID, status, attempts)
	if err != nil {
		t.Fatalf("seed segment: %v", err)
	}
	segID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("seed segment id: %v", err)
	}
	return segID
}

// segmentState holds the queue fields of one segment.
//
// @created-by T028
type segmentState struct {
	Status   string
	Attempts int
}

// readSegment reads the queue state of a segment while the daemon may run (WAL).
//
// @created-by T028
// @spec FR-016
func readSegment(t *testing.T, dataDir string, id int64) segmentState {
	t.Helper()
	db := openRawDB(t, dataDir)
	var g segmentState
	err := db.QueryRowContext(context.Background(),
		`SELECT status, attempts FROM segments WHERE id = ?`, id).Scan(&g.Status, &g.Attempts)
	if err != nil {
		t.Fatalf("read segment %d: %v", id, err)
	}
	return g
}

// lastLogRecord returns the last JSON line of the log file.
//
// @created-by T028
// @spec FR-017
func lastLogRecord(t *testing.T, path string) map[string]any {
	t.Helper()
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer func() { _ = f.Close() }()
	var last map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var rec map[string]any
		if json.Unmarshal(sc.Bytes(), &rec) == nil {
			last = rec
		}
	}
	if last == nil {
		t.Fatalf("log %s has no JSON line", path)
	}
	return last
}

// TestStopRequeuesProcessingOnStart checks that segments left in "processing"
// are "pending" after ready, with their attempts kept.
//
// @created-by T028
// @modified-by T030
// @spec FR-016
func TestStopRequeuesProcessingOnStart(t *testing.T) {
	env := testEnv(t)
	dataDir := env["MEMORTEX_DATA_DIR"]
	initStore(t, env)
	ids := []int64{
		seedProcessing(t, dataDir, "a", "processing", 2),
		seedProcessing(t, dataDir, "b", "processing", 2),
	}

	p := startBin(t, env, "run")
	// The log already has the ready line of initStore: wait for the ready line
	// of this process.
	waitReadyPID(t, p, readyTimeout)

	for _, id := range ids {
		g := readSegment(t, dataDir, id)
		if g.Status != "pending" {
			t.Errorf("segment %d status = %q after ready, want pending", id, g.Status)
		}
		if g.Attempts != 2 {
			t.Errorf("segment %d attempts = %d, want 2 (recovery must not change it)", id, g.Attempts)
		}
	}
	if code := p.Stop(t, runTimeout); code != 0 {
		t.Errorf("stop: exit code = %d, want 0", code)
	}
}

// stopDumpPath returns the path of the goroutine dump of the stop watchdog in
// the data folder.
//
// @created-by T004
func stopDumpPath(dataDir string) string {
	return filepath.Join(dataDir, "logs", "memortex-stop-dump.txt")
}

// TestStopCleanSignal checks a clean stop: exit 0 within shutdown_timeout + 2 s,
// the last log record is "stopped" with reason=signal (SC-004), and the stop
// watchdog writes no dump.
//
// @created-by T028
// @modified-by T004
// @spec FR-017
// @spec FR-018
func TestStopCleanSignal(t *testing.T) {
	env := testEnv(t)
	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	begin := time.Now()
	code := p.Stop(t, defaultShutdownTimeout+2*time.Second)
	elapsed := time.Since(begin)
	if code != 0 {
		t.Fatalf("stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
	if elapsed > defaultShutdownTimeout+2*time.Second {
		t.Errorf("stop took %s, want at most %s", elapsed, defaultShutdownTimeout+2*time.Second)
	}
	last := lastLogRecord(t, p.logPath)
	if last["msg"] != "stopped" {
		t.Errorf("last log record msg = %v, want stopped: %v", last["msg"], last)
	}
	if last["reason"] != "signal" {
		t.Errorf("last log record reason = %v, want signal: %v", last["reason"], last)
	}
	if _, err := os.Stat(stopDumpPath(env["MEMORTEX_DATA_DIR"])); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stop dump after a clean stop: stat err = %v, want not exist", err)
	}
}

// TestStopLimitExitsWithFailure checks the stop watchdog with the real program:
// a stop that is slower than the limit ends the process with exit code 1, logs
// the error line, writes the goroutine dump, removes run.json and leaves the
// run lock free for the next daemon.
//
// @created-by T004
func TestStopLimitExitsWithFailure(t *testing.T) {
	env := testEnv(t)
	dataDir := env["MEMORTEX_DATA_DIR"]
	// A free port: the API runs as in production and does not use the default port.
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	env["MEMORTEX_TEST_SLOW_STOP"] = "30s"
	env["MEMORTEX_TEST_STOP_LIMIT"] = "500ms"

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	// One stop signal only: a second one would give the forced stop. The wait is
	// far shorter than the slow stop, so only the watchdog can end the process.
	if code := p.Stop(t, 10*time.Second); code != 1 {
		t.Fatalf("stop over the limit: exit code = %d, want 1\nstderr: %s", code, p.Stderr.String())
	}

	const msg = "stop did not end in time, exiting"
	if rec := findLogLine(p.logPath, msg); rec == nil {
		t.Errorf("log has no record %q", msg)
	} else if step, ok := rec["step"].(string); !ok || step != "" {
		// The test-only delay runs before the first step, so no step is set.
		t.Errorf(`log record %q step = %v, want "": %v`, msg, rec["step"], rec)
	}
	dump, err := os.ReadFile(filepath.Clean(stopDumpPath(dataDir)))
	if err != nil {
		t.Errorf("read stop dump: %v", err)
	} else if !strings.Contains(string(dump), "goroutine") {
		t.Errorf("stop dump of %d bytes has no %q", len(dump), "goroutine")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "run.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("run.json after the stop limit: stat err = %v, want not exist", err)
	}

	// The next daemon on the same data folder gets the run lock.
	delete(env, "MEMORTEX_TEST_SLOW_STOP")
	delete(env, "MEMORTEX_TEST_STOP_LIMIT")
	next := startBin(t, env, "run")
	// The log already has the ready line of the first process. The hard exit
	// leaves a WAL file, and its recovery can be slow on CI.
	waitReadyPID(t, next, runTimeout)
	if code := next.Stop(t, runTimeout); code != 0 {
		t.Errorf("stop of the next daemon: exit code = %d, want 0\nstderr: %s", code, next.Stderr.String())
	}
}

// TestStopSecondSignalExits130 checks that a second stop signal during a slow
// stop ends the process at once with exit code 130. The slow stop uses the
// test-only variable MEMORTEX_TEST_SLOW_STOP (a duration): the stop sequence
// sleeps that long. T030 must implement it. The process also prints and logs
// "forced stop".
//
// @created-by T028
// @modified-by T030
// @spec FR-018
func TestStopSecondSignalExits130(t *testing.T) {
	env := testEnv(t)
	env["MEMORTEX_TEST_SLOW_STOP"] = "30s"
	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	if err := interrupt(p.Cmd.Process); err != nil {
		t.Fatalf("send first signal: %v", err)
	}
	// Let the stop sequence start and reach its slow step.
	time.Sleep(500 * time.Millisecond)
	select {
	case <-p.done:
		t.Fatalf("process exited after the first signal despite MEMORTEX_TEST_SLOW_STOP\nstderr: %s", p.Stderr.String())
	default:
	}

	begin := time.Now()
	if err := interrupt(p.Cmd.Process); err != nil {
		t.Fatalf("send second signal: %v", err)
	}
	code := p.WaitExit(t, 5*time.Second)
	if code != exitSecondSignal {
		t.Errorf("exit code after second signal = %d, want %d\nstderr: %s", code, exitSecondSignal, p.Stderr.String())
	}
	if elapsed := time.Since(begin); elapsed > 5*time.Second {
		t.Errorf("second signal took %s to end the process", elapsed)
	}
	if !strings.Contains(p.Stderr.String(), "forced stop") {
		t.Errorf("stderr = %q, want a line with %q", p.Stderr.String(), "forced stop")
	}
	// The log was open (ready was logged), so the forced stop is logged too.
	if last := lastLogRecord(t, p.logPath); last["msg"] != "forced stop" {
		t.Errorf("last log record msg = %v, want forced stop: %v", last["msg"], last)
	}
}

// TestStopKillRecoversProcessing checks that after a hard kill and a restart no
// segment stays in "processing" (SC-003). Each round seeds one "processing"
// segment, starts the daemon, waits for its own ready line, checks the count,
// and kills the daemon without a clean stop.
//
// @created-by T028
// @spec FR-016
// @spec FR-017
func TestStopKillRecoversProcessing(t *testing.T) {
	env := testEnv(t)
	dataDir := env["MEMORTEX_DATA_DIR"]

	initStore(t, env)
	var ids []int64
	for i := 1; i <= killRounds; i++ {
		ids = append(ids, seedProcessing(t, dataDir, fmt.Sprintf("kill-%d", i), "processing", 1))

		p := startBin(t, env, "run")
		// The daemon retries the lock for about 1 s after a kill.
		waitReadyPID(t, p, readyTimeout+2*time.Second)
		for _, id := range ids {
			if g := readSegment(t, dataDir, id); g.Status == "processing" {
				t.Fatalf("round %d: segment %d is still processing after ready", i, id)
			}
		}
		p.Kill(t)
	}
}
