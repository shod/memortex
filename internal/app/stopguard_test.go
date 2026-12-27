package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	stopTimeoutMsg = "stop did not end in time, exiting"
	stopDumpName   = "memortex-stop-dump.txt"
	// guardShortLimit is a limit that ends at once in a test.
	guardShortLimit = 20 * time.Millisecond
	// guardWait is how long a test waits for the exit call.
	guardWait = time.Second
)

// guardFixture is a watchdog with a fake exit and a JSON log in a file.
//
// @created-by T001
type guardFixture struct {
	guard    *stopGuard
	logPath  string
	dumpPath string
	exits    chan int
	removed  chan struct{}
}

// newGuardFixture builds a fixture in a short temp dir. An empty dumpPath means
// the usual dump file in the logs folder. removeErr is the result of the fake
// run.json removal.
//
// @created-by T001
func newGuardFixture(t *testing.T, limit time.Duration, dumpPath string, removeErr error) *guardFixture {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatalf("mkdir logs: %v", err)
	}
	if dumpPath == "" {
		dumpPath = filepath.Join(logs, stopDumpName)
	}
	f := &guardFixture{
		logPath:  filepath.Join(logs, "test.log"),
		dumpPath: dumpPath,
		exits:    make(chan int, 4),
		removed:  make(chan struct{}, 4),
	}
	logFile, err := os.Create(f.logPath)
	if err != nil {
		t.Fatalf("create log: %v", err)
	}
	t.Cleanup(func() { _ = logFile.Close() })
	f.guard = newStopGuard(slog.New(slog.NewJSONHandler(logFile, nil)), limit, f.dumpPath,
		func() error {
			f.removed <- struct{}{}
			return removeErr
		},
		func(code int) { f.exits <- code })
	return f
}

// waitExit waits for the exit call and returns its code.
//
// @created-by T001
func (f *guardFixture) waitExit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-f.exits:
		return code
	case <-time.After(guardWait):
		t.Fatalf("exit was not called within %s", guardWait)
		return 0
	}
}

// assertNoExit fails when exit is called within d.
//
// @created-by T001
func (f *guardFixture) assertNoExit(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case code := <-f.exits:
		t.Fatalf("exit was called with code %d, want no call", code)
	case <-time.After(d):
	}
}

// timeoutRecords returns the log records with the stop timeout message.
//
// @created-by T001
func timeoutRecords(records []map[string]any) []map[string]any {
	var out []map[string]any
	for _, rec := range records {
		if rec["msg"] == stopTimeoutMsg {
			out = append(out, rec)
		}
	}
	return out
}

// TestStopGuardLimitEnds checks the whole reaction to a stop that takes longer
// than the limit: error line, dump file, run.json removal and exit code 1.
//
// @created-by T001
func TestStopGuardLimitEnds(t *testing.T) {
	const limit = 50 * time.Millisecond
	f := newGuardFixture(t, limit, "", nil)
	if err := os.WriteFile(f.dumpPath, []byte("stale dump"), 0o600); err != nil {
		t.Fatalf("write stale dump: %v", err)
	}

	// Both steps come before start, so a paused test goroutine cannot change
	// the step that the watchdog reads.
	f.guard.step("api")
	f.guard.step("watchers")
	f.guard.start()

	if code := f.waitExit(t); code != ExitFailure {
		t.Errorf("exit code = %d, want %d", code, ExitFailure)
	}
	f.assertNoExit(t, 3*limit)

	if got := len(f.removed); got != 1 {
		t.Errorf("run.json removal calls = %d, want 1", got)
	}

	records := logRecords(t, f.logPath)
	lines := timeoutRecords(records)
	if len(lines) != 1 {
		t.Fatalf("%q records = %d, want 1: %v", stopTimeoutMsg, len(lines), records)
	}
	if lines[0]["level"] != "ERROR" {
		t.Errorf("level = %v, want ERROR", lines[0]["level"])
	}
	if lines[0]["step"] != "watchers" {
		t.Errorf("step = %v, want watchers (the last step)", lines[0]["step"])
	}
	// The JSON handler writes a duration as nanoseconds.
	if lines[0]["limit"] != float64(limit) {
		t.Errorf("limit = %v, want %d", lines[0]["limit"], limit)
	}

	named := false
	for _, rec := range records {
		for _, v := range rec {
			if s, ok := v.(string); ok && strings.Contains(s, stopDumpName) {
				named = true
			}
		}
	}
	if !named {
		t.Errorf("no log record holds the dump file name: %v", records)
	}

	dump, err := os.ReadFile(f.dumpPath)
	if err != nil {
		t.Fatalf("read dump: %v", err)
	}
	if !strings.Contains(string(dump), "goroutine") {
		t.Errorf("dump holds no goroutine stack: %q", dump)
	}
	if strings.Contains(string(dump), "stale dump") {
		t.Error("the old dump file was not replaced")
	}
	if len(dump) > 1<<20 {
		t.Errorf("dump size = %d, want at most 1 MiB", len(dump))
	}
}

// TestStopGuardLogHoldsNoStacks checks that the stacks go only to the dump file.
//
// @created-by T001
func TestStopGuardLogHoldsNoStacks(t *testing.T) {
	f := newGuardFixture(t, guardShortLimit, "", nil)

	f.guard.start()
	f.guard.step("lifecycle")
	f.waitExit(t)

	data, err := os.ReadFile(f.logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if regexp.MustCompile(`goroutine \d+|\.go:\d+`).Match(data) {
		t.Errorf("the log holds stack text: %s", data)
	}
}

// TestStopGuardDoneInTime checks that a stop that ends in time gives no exit,
// no log line, no dump file and no run.json removal.
//
// @created-by T001
func TestStopGuardDoneInTime(t *testing.T) {
	const limit = 100 * time.Millisecond
	f := newGuardFixture(t, limit, "", nil)

	f.guard.start()
	f.guard.step("api")
	f.guard.done()

	f.assertNoExit(t, 3*limit)
	data, err := os.ReadFile(f.logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if len(data) != 0 {
		t.Errorf("log = %s, want empty", data)
	}
	if _, err := os.Stat(f.dumpPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dump file exists after a stop in time (err = %v)", err)
	}
	if got := len(f.removed); got != 0 {
		t.Errorf("run.json removal calls = %d, want 0", got)
	}
}

// TestStopGuardDumpWriteError checks that a dump that cannot be written and a
// run.json removal that fails do not stop the exit.
//
// @created-by T001
func TestStopGuardDumpWriteError(t *testing.T) {
	// A folder cannot be written as a file.
	f := newGuardFixture(t, guardShortLimit, t.TempDir(), errors.New("remove failed"))

	f.guard.start()
	f.guard.step("run_info")

	if code := f.waitExit(t); code != ExitFailure {
		t.Errorf("exit code = %d, want %d", code, ExitFailure)
	}
	records := logRecords(t, f.logPath)
	logged := false
	for _, rec := range records {
		msg, _ := rec["msg"].(string)
		if strings.Contains(msg, "stop dump") && (rec["level"] == "ERROR" || rec["level"] == "WARN") {
			logged = true
		}
	}
	if !logged {
		t.Errorf(`no error or warning record with "stop dump": %v`, records)
	}
}

// TestStopGuardRepeatedCalls checks that done twice and step after done do not
// panic and give no exit.
//
// @created-by T001
func TestStopGuardRepeatedCalls(t *testing.T) {
	const limit = 100 * time.Millisecond
	f := newGuardFixture(t, limit, "", nil)

	f.guard.start()
	for range 2 {
		if f.guard.done() {
			t.Error("done before the limit = true, want false")
		}
	}
	f.guard.step("lifecycle")

	f.assertNoExit(t, 2*limit)
}

// blockingHandler is a slog handler whose Handle blocks until release closes,
// like a stuck console or disk.
type blockingHandler struct{ release chan struct{} }

func (h blockingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h blockingHandler) Handle(context.Context, slog.Record) error {
	<-h.release
	return nil
}

func (h blockingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h blockingHandler) WithGroup(string) slog.Handler { return h }

// TestStopGuardBlockedLoggerStillExits checks that a log call that blocks
// forever does not stop the exit, and that done does not block and reports the
// expired limit.
//
// @created-by T001
func TestStopGuardBlockedLoggerStillExits(t *testing.T) {
	f := newGuardFixture(t, guardShortLimit, "", nil)
	release := make(chan struct{})
	f.guard.logger = slog.New(blockingHandler{release: release})
	f.guard.grace = 20 * time.Millisecond
	// Runs before the removal of the temp dir: it frees the helper goroutine
	// and waits for its last step.
	t.Cleanup(func() {
		close(release)
		select {
		case <-f.removed:
		case <-time.After(guardWait):
			t.Error("the helper goroutine did not end after the release")
		}
	})

	f.guard.start()

	if code := f.waitExit(t); code != ExitFailure {
		t.Errorf("exit code = %d, want %d", code, ExitFailure)
	}
	if !f.guard.done() {
		t.Error("done after the limit = false, want true")
	}
	if !f.guard.done() {
		t.Error("second done after the limit = false, want true")
	}
	f.assertNoExit(t, 3*guardShortLimit)
}

// TestStopLimit checks the limit: 3 x shutdown_timeout + 15 s.
//
// @created-by T001
func TestStopLimit(t *testing.T) {
	cases := []struct {
		shutdownTimeout, want time.Duration
	}{
		{10 * time.Second, 45 * time.Second},
		{time.Second, 18 * time.Second},
	}
	for _, tc := range cases {
		if got := stopLimit(tc.shutdownTimeout); got != tc.want {
			t.Errorf("stopLimit(%s) = %s, want %s", tc.shutdownTimeout, got, tc.want)
		}
	}
}
