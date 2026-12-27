package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// exportWait is the longest real time a test waits for an event. A red test
// fails after it and never hangs.
const exportWait = 2 * time.Second

// exportSettle is a short real pause that lets the Runner goroutine react.
// It is used to prove that something did NOT happen.
const exportSettle = 100 * time.Millisecond

// exportTitleMarker stands for a card title and a note path. No log record
// may hold it.
const exportTitleMarker = "PLANTED-EXPORT-TITLE"

// fakeExportClock is a manual clock. After registers a timer; advance moves
// time forward and fires the due timers in order.
//
// @created-by T019
type fakeExportClock struct {
	mu     sync.Mutex
	cur    time.Time
	timers []*fakeExportTimer
}

type fakeExportTimer struct {
	at    time.Time
	ch    chan time.Time
	fired bool
}

func newFakeExportClock() *fakeExportClock {
	return &fakeExportClock{cur: time.Date(2026, 11, 12, 8, 0, 0, 0, time.UTC)}
}

func (c *fakeExportClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur
}

func (c *fakeExportClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeExportTimer{at: c.cur.Add(d), ch: make(chan time.Time, 1)}
	c.timers = append(c.timers, t)
	return t.ch
}

// pending returns the number of timers that have not fired yet.
func (c *fakeExportClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.fired {
			n++
		}
	}
	return n
}

// advance moves the clock by d. Due timers fire in time order, and Now shows
// the timer time while it fires.
func (c *fakeExportClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := c.cur.Add(d)
	for {
		var next *fakeExportTimer
		for _, t := range c.timers {
			if !t.fired && !t.at.After(end) && (next == nil || t.at.Before(next.at)) {
				next = t
			}
		}
		if next == nil {
			break
		}
		if next.at.After(c.cur) {
			c.cur = next.at
		}
		next.fired = true
		next.ch <- c.cur
	}
	c.cur = end
}

// exportTestError is an error type that carries a path and a title marker in
// its text. The Runner may log only its type name.
type exportTestError struct{ cause string }

func (e *exportTestError) Error() string { return "export failed: " + e.cause }

// exportLogBuffer is a log sink that is safe for the Runner goroutine.
type exportLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *exportLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *exportLogBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// records returns the parsed JSON log records with the message msg.
func (b *exportLogBuffer) records(t *testing.T, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for line := range strings.SplitSeq(b.text(), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		if rec["msg"] == msg {
			out = append(out, rec)
		}
	}
	return out
}

// exportHarness wires an exportRunner to a fake clock, a fake export function
// and a log buffer, and starts Run in a goroutine.
type exportHarness struct {
	t      *testing.T
	clock  *fakeExportClock
	runner *exportRunner
	logs   *exportLogBuffer
	calls  atomic.Int32
	cancel context.CancelFunc
	done   chan error
}

// newExportHarness starts the Runner. fn is called for each run with the
// 1-based call number.
func newExportHarness(t *testing.T, fn func(call int) (obsidian.Report, error)) *exportHarness {
	t.Helper()
	h := &exportHarness{
		t:     t,
		clock: newFakeExportClock(),
		logs:  &exportLogBuffer{},
		done:  make(chan error, 1),
	}
	log := slog.New(slog.NewJSONHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	h.runner = newExportRunner(h.clock, func(context.Context) (obsidian.Report, error) {
		return fn(int(h.calls.Add(1)))
	}, log)
	ctx, cancel := context.WithCancel(t.Context())
	h.cancel = cancel
	go func() { h.done <- h.runner.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-h.done:
			_ = err // a stub or red Runner may return anything; tests check the result
		case <-time.After(exportWait):
		}
	})
	return h
}

// waitCalls waits until the export function was called n times.
func (h *exportHarness) waitCalls(n int) {
	h.t.Helper()
	deadline := time.Now().Add(exportWait)
	for int(h.calls.Load()) < n {
		if time.Now().After(deadline) {
			h.t.Fatalf("export calls = %d after %v, want %d", h.calls.Load(), exportWait, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitTimer waits until the Runner has a timer on the fake clock.
func (h *exportHarness) waitTimer() {
	h.t.Helper()
	deadline := time.Now().Add(exportWait)
	for h.clock.pending() == 0 {
		if time.Now().After(deadline) {
			h.t.Fatalf("Runner set no timer within %v", exportWait)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// assertCalls checks, after a short pause, that the count is exactly n.
func (h *exportHarness) assertCalls(n int) {
	h.t.Helper()
	time.Sleep(exportSettle)
	if got := int(h.calls.Load()); got != n {
		h.t.Fatalf("export calls = %d, want %d", got, n)
	}
}

func okReport(int) (obsidian.Report, error) { return obsidian.Report{}, nil }

// TestExportRunnerRunsOnceAtStart checks that the Runner exports at start
// without a Wake and without time passing (R9).
//
// @created-by T019
// @spec FR-013
func TestExportRunnerRunsOnceAtStart(t *testing.T) {
	h := newExportHarness(t, okReport)
	h.waitCalls(1)
	h.assertCalls(1)
}

// TestExportRunnerWakeDebounce checks that Wake calls inside 30 s give one run
// 30 s after the last call (R9).
//
// @created-by T019
// @spec FR-013
func TestExportRunnerWakeDebounce(t *testing.T) {
	h := newExportHarness(t, okReport)
	h.waitCalls(1)
	h.waitTimer()

	h.runner.Wake()
	time.Sleep(exportSettle)
	h.clock.advance(20 * time.Second)
	h.runner.Wake()
	time.Sleep(exportSettle)
	h.clock.advance(20 * time.Second) // 40 s after the first Wake, 20 s after the last
	h.assertCalls(1)

	h.clock.advance(9 * time.Second) // 29 s after the last Wake
	h.assertCalls(1)

	h.clock.advance(time.Second) // 30 s after the last Wake
	h.waitCalls(2)
	h.assertCalls(2)

	h.clock.advance(exportDebounce) // no new Wake: no new run
	h.assertCalls(2)
}

// TestExportRunnerRunsEveryHour checks that a run starts every 60 min when no
// Wake arrives (R9).
//
// @created-by T019
// @spec FR-013
func TestExportRunnerRunsEveryHour(t *testing.T) {
	h := newExportHarness(t, okReport)
	h.waitCalls(1)
	h.waitTimer()

	h.clock.advance(59 * time.Minute)
	h.assertCalls(1)

	h.clock.advance(time.Minute)
	h.waitCalls(2)
	h.waitTimer()

	h.clock.advance(exportInterval)
	h.waitCalls(3)
	h.assertCalls(3)
}

// TestExportRunnerBusyLockSkipsRun checks that a busy lock skips the run
// without a warning and that the next trigger runs again (R11).
//
// @created-by T019
// @spec FR-013
func TestExportRunnerBusyLockSkipsRun(t *testing.T) {
	h := newExportHarness(t, func(call int) (obsidian.Report, error) {
		if call == 1 {
			return obsidian.Report{}, fmt.Errorf("take lock: %w", platform.ErrLocked)
		}
		return obsidian.Report{Written: 1}, nil
	})
	h.waitCalls(1)
	h.waitTimer()
	time.Sleep(exportSettle)

	if got := h.logs.records(t, "export.failed"); len(got) != 0 {
		t.Errorf("export.failed records = %d for a busy lock, want 0; log:\n%s", len(got), h.logs.text())
	}
	if got := h.logs.records(t, "export.finished"); len(got) != 0 {
		t.Errorf("export.finished records = %d for a skipped run, want 0; log:\n%s", len(got), h.logs.text())
	}

	h.clock.advance(exportInterval)
	h.waitCalls(2)
	time.Sleep(exportSettle)
	if got := h.logs.records(t, "export.finished"); len(got) != 1 {
		t.Errorf("export.finished records = %d after the next run, want 1; log:\n%s", len(got), h.logs.text())
	}
}

// TestExportRunnerErrorLogsOneWarningAndGoesOn checks that a failed run logs
// one export.failed warning with the error class and no error text, and that
// the Runner still runs on the next trigger (R12).
//
// @created-by T019
// @modified-by phase-5-review
// @spec FR-016
func TestExportRunnerErrorLogsOneWarningAndGoesOn(t *testing.T) {
	h := newExportHarness(t, func(call int) (obsidian.Report, error) {
		if call == 1 {
			// Production wraps every error with %w; the class must come from the cause.
			return obsidian.Report{}, fmt.Errorf("export: read snapshot: %w",
				&exportTestError{cause: "/vault/" + exportTitleMarker + ".md"})
		}
		return obsidian.Report{}, nil
	})
	h.waitCalls(1)
	h.waitTimer()
	time.Sleep(exportSettle)

	failed := h.logs.records(t, "export.failed")
	if len(failed) != 1 {
		t.Fatalf("export.failed records = %d, want 1; log:\n%s", len(failed), h.logs.text())
	}
	if failed[0]["level"] != "WARN" {
		t.Errorf("export.failed level = %v, want WARN", failed[0]["level"])
	}
	got, _ := failed[0]["error_class"].(string)
	if got == "*fmt.wrapError" || !strings.Contains(got, "exportTestError") {
		t.Errorf("error_class = %q, want the innermost type *app.exportTestError, not the wrapper", got)
	}
	if got := h.logs.records(t, "export.finished"); len(got) != 0 {
		t.Errorf("export.finished records = %d after a failed run, want 0", len(got))
	}

	h.clock.advance(exportInterval)
	h.waitCalls(2)
	h.assertCalls(2)
	if got := h.logs.records(t, "export.failed"); len(got) != 1 {
		t.Errorf("export.failed records = %d after the second run, want still 1", len(got))
	}
}

// TestExportRunnerFinishedLogsCounts checks that a run logs one info record
// export.finished with the counts of the report (R12).
//
// @created-by T019
// @spec FR-013
func TestExportRunnerFinishedLogsCounts(t *testing.T) {
	h := newExportHarness(t, func(int) (obsidian.Report, error) {
		return obsidian.Report{
			Written: 3, Updated: 2, Removed: 1, Unchanged: 7, Failed: 4,
			Duration: 1500 * time.Millisecond,
		}, nil
	})
	h.waitCalls(1)
	h.waitTimer()
	time.Sleep(exportSettle)

	finished := h.logs.records(t, "export.finished")
	if len(finished) != 1 {
		t.Fatalf("export.finished records = %d, want 1; log:\n%s", len(finished), h.logs.text())
	}
	rec := finished[0]
	if rec["level"] != "INFO" {
		t.Errorf("export.finished level = %v, want INFO", rec["level"])
	}
	want := map[string]float64{"written": 3, "updated": 2, "removed": 1, "unchanged": 7, "failed": 4}
	for key, n := range want {
		if got, ok := rec[key].(float64); !ok || got != n {
			t.Errorf("export.finished %s = %v, want %v", key, rec[key], n)
		}
	}
	if _, ok := rec["duration_ms"]; !ok {
		t.Errorf("export.finished has no duration_ms; record: %v", rec)
	}
}

// TestExportRunnerLogsHoldNoPathOrTitle checks that no log record holds the
// title marker, whether the run works or fails (R12, 002 FR-026).
//
// @created-by T019
// @spec FR-016
func TestExportRunnerLogsHoldNoPathOrTitle(t *testing.T) {
	h := newExportHarness(t, func(call int) (obsidian.Report, error) {
		if call%2 == 1 {
			return obsidian.Report{}, errors.Join(
				&exportTestError{cause: "write /vault/Cards/" + exportTitleMarker + ".md"},
				fmt.Errorf("folder C:\\vault\\%s", exportTitleMarker),
			)
		}
		return obsidian.Report{Written: 1}, nil
	})
	h.waitCalls(1)
	h.waitTimer()
	h.clock.advance(exportInterval)
	h.waitCalls(2)
	time.Sleep(exportSettle)

	out := h.logs.text()
	if strings.TrimSpace(out) == "" {
		t.Fatal("the Runner logged nothing, want export.failed and export.finished")
	}
	for _, banned := range []string{exportTitleMarker, "/vault", "vault\\", ".md"} {
		if strings.Contains(out, banned) {
			t.Errorf("log holds %q; log:\n%s", banned, out)
		}
	}
}

// TestExportRunnerRunReturnsOnContextEnd checks that Run returns without an
// error when the context ends, and that Wait then reports true (R9).
//
// @created-by T019
// @spec FR-013
func TestExportRunnerRunReturnsOnContextEnd(t *testing.T) {
	h := newExportHarness(t, okReport)
	h.waitCalls(1)
	h.waitTimer()

	select {
	case err := <-h.done:
		t.Fatalf("Run returned %v before the context ended", err)
	case <-time.After(exportSettle):
	}

	h.cancel()
	select {
	case err := <-h.done:
		if err != nil {
			t.Errorf("Run error = %v, want nil", err)
		}
	case <-time.After(exportWait):
		t.Fatalf("Run did not return within %v after the context ended", exportWait)
	}
	if !h.runner.Wait(exportWait) {
		t.Error("Wait = false after Run returned, want true")
	}
}

// exportDaemonDeadline is the longest real time a daemon test waits for a
// card or a note. A red test fails after it and never hangs.
const exportDaemonDeadline = 20 * time.Second

// seedExportDaemon prepares a data folder with one closed Claude Code segment
// (a manual sync ran before the daemon starts) and returns the config and the
// carder answer. The daemon's carder turns the segment into one card.
//
// @created-by T021
// @spec FR-001, FR-013
func seedExportDaemon(t *testing.T, obsidianDir string) (config.Config, string) {
	t.Helper()
	ctx := t.Context()
	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info", ObsidianDir: obsidianDir}

	root := filepath.Join(t.TempDir(), "projects")
	fixture, err := os.ReadFile(filepath.Join("..", "collector", "claudecode", "testdata", "dialog_bugfix.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	folder := filepath.Join(root, "C--Projects-demo")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(folder, "sess-bugfix.jsonl"), fixture, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}

	st, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	srcJSON := `{"roots":[` + jsonString(root) + `]}`
	id, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, nil)(store.Source{ID: id, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	return cfg, string(answer)
}

// startExportDaemon runs the daemon in a goroutine. stop cancels it and checks
// the exit code within a deadline; exited gets the exit code if it ends early.
func startExportDaemon(t *testing.T, cfg config.Config, hooks *runHooks) (stop func(), exited <-chan int) {
	t.Helper()
	runCtx, cancel := context.WithCancel(t.Context())
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()
	stop = func() {
		cancel()
		select {
		case code := <-done:
			if code != ExitOK {
				t.Errorf("daemon exit code = %d, want %d", code, ExitOK)
			}
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop within 10s")
		}
	}
	t.Cleanup(cancel)
	return stop, done
}

// waitDaemonCard waits (with a deadline) until the store holds a card and
// returns its title. It stops the daemon and fails the test on a timeout.
func waitDaemonCard(t *testing.T, cfg config.Config, stop func(), exited <-chan int) string {
	t.Helper()
	deadline := time.Now().Add(exportDaemonDeadline)
	for !hasCard(t, cfg.DataDir) {
		if time.Now().After(deadline) {
			stop()
			t.Fatalf("no card within %v", exportDaemonDeadline)
		}
		select {
		case code := <-exited:
			t.Fatalf("daemon ended with %d before the card existed", code)
		case <-time.After(25 * time.Millisecond):
		}
	}
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	cards, err := st.ListCards(t.Context(), store.CardFilter{Limit: 1})
	if err != nil || len(cards) != 1 {
		t.Fatalf("list cards = %v, %v, want one card", cards, err)
	}
	return cards[0].Title
}

// noteFiles returns the .md files under dir that hold needle.
func noteFiles(dir, needle string) []string {
	var found []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".md" {
			return nil //nolint:nilerr // a missing file or one in use counts as "not yet"
		}
		if b, rerr := os.ReadFile(path); rerr == nil && strings.Contains(string(b), needle) {
			found = append(found, path)
		}
		return nil
	})
	return found
}

// TestDaemonExportWritesNoteAfterCardCreated runs the daemon with an export
// folder, a fake carder provider and a fake export clock. The carder creates
// a card; the card.created event wakes the export Runner; the test moves the
// fake clock past the 30 s debounce and the note appears. The API is off, so
// this also proves that the Wake does not depend on the event hub.
//
// @created-by T021
// @spec FR-001, FR-013
func TestDaemonExportWritesNoteAfterCardCreated(t *testing.T) {
	vault := t.TempDir()
	cfg, answer := seedExportDaemon(t, vault)
	clock := newFakeExportClock()
	// The gate holds the card back until the start run is done (its hourly
	// timer is set), so the note can only come from a later, woken run.
	gate := make(chan struct{})
	provider := gatedProvider{answerProvider: answerProvider{text: answer}, gate: gate}
	hooks := &runHooks{tick: 20 * time.Millisecond, provider: provider, exportClock: clock}
	stop, exited := startExportDaemon(t, cfg, hooks)

	startDeadline := time.Now().Add(exportWait)
	for clock.pending() == 0 {
		if time.Now().After(startDeadline) {
			stop()
			t.Fatalf("export Runner set no timer within %v", exportWait)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(gate)
	title := waitDaemonCard(t, cfg, stop, exited)

	// Move the fake clock past the debounce until the note exists. The Wake
	// can arrive after an advance, so the clock moves in a loop.
	// The total stays below the hourly run, so only a Wake can cause the run.
	deadline := time.Now().Add(exportDaemonDeadline)
	for moved := time.Duration(0); len(noteFiles(vault, title)) == 0; moved += exportDebounce {
		if time.Now().After(deadline) || moved+exportDebounce >= exportInterval {
			stop()
			t.Fatalf("no note after %v of fake time and %v of real time", moved, exportDaemonDeadline)
		}
		clock.advance(exportDebounce)
		time.Sleep(20 * time.Millisecond)
	}
	stop()
}

// TestDaemonWithoutObsidianDirWritesNothing runs the same daemon with an empty
// export folder setting. No export Runner starts (it would set a timer on the
// fake clock), no export lock file appears, and the card is still created.
//
// @created-by T021
// @spec FR-001
func TestDaemonWithoutObsidianDirWritesNothing(t *testing.T) {
	cfg, answer := seedExportDaemon(t, "")
	clock := newFakeExportClock()
	hooks := &runHooks{tick: 20 * time.Millisecond, provider: answerProvider{text: answer}, exportClock: clock}
	stop, exited := startExportDaemon(t, cfg, hooks)

	waitDaemonCard(t, cfg, stop, exited)
	time.Sleep(exportSettle)
	clock.advance(2 * exportInterval)
	time.Sleep(exportSettle)
	stop()

	if n := clock.pending(); n != 0 {
		t.Errorf("export clock has %d timers, want 0 (no Runner without obsidian_dir)", n)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, exportLockName)); err == nil {
		t.Error("export lock file exists in the data folder")
	}
}

// TestExportWakeHooksWorkWithoutHub checks that the carder emitter wakes on
// card.created and the scheduler receiver wakes on sync.finished with a nil hub
// (API off), and that other events wake nothing.
//
// @created-by T021
// @spec FR-013
func TestExportWakeHooksWorkWithoutHub(t *testing.T) {
	var wakes atomic.Int32
	wake := func() { wakes.Add(1) }
	log := slog.New(slog.NewJSONHandler(&exportLogBuffer{}, nil))
	emit := carderEmitter(log, nil, wake)
	recv := schedulerEvents(nil, wake)

	emit(apiproto.EventCardCreated, map[string]any{"card_id": 1})
	if got := wakes.Load(); got != 1 {
		t.Fatalf("wakes after card.created = %d, want 1", got)
	}
	recv(scheduler.Event{Name: apiproto.EventSyncFinished, Attrs: map[string]any{"items_new": 1, "items_updated": 0}})
	if got := wakes.Load(); got != 2 {
		t.Fatalf("wakes after sync.finished with new items = %d, want 2", got)
	}
	emit("budget.exhausted", nil)
	recv(scheduler.Event{Name: apiproto.EventSyncStarted})
	if got := wakes.Load(); got != 2 {
		t.Fatalf("wakes after other events = %d, want 2", got)
	}
}

// TestSchedulerEventsSkipEmptySync checks that a sync.finished event with no
// new and no updated items wakes nothing, so an idle watcher does not start
// an export and an exchange every minute. A failed sync wakes nothing either.
func TestSchedulerEventsSkipEmptySync(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]any
		want  int32
	}{
		{"empty sync", map[string]any{"items_new": 0, "items_updated": 0, "status": "ok"}, 0},
		{"no attrs", nil, 0},
		{"new items", map[string]any{"items_new": 2, "items_updated": 0, "status": "ok"}, 1},
		{"updated items", map[string]any{"items_new": 0, "items_updated": 1, "status": "ok"}, 1},
		{"int64 counts", map[string]any{"items_new": int64(1)}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var wakes atomic.Int32
			recv := schedulerEvents(nil, func() { wakes.Add(1) })
			recv(scheduler.Event{Name: apiproto.EventSyncFinished, Attrs: tc.attrs})
			if got := wakes.Load(); got != tc.want {
				t.Fatalf("wakes = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestExportRunnerErrorClassMapsKnownCauses checks the stable class names of
// run errors, also when the error is wrapped (R12).
//
// @created-by phase-5-review
// @spec FR-016
func TestExportRunnerErrorClassMapsKnownCauses(t *testing.T) {
	cases := map[string]error{
		"locked":     fmt.Errorf("export: take lock: %w", platform.ErrLocked),
		"permission": fmt.Errorf("export: create folder: %w", &fs.PathError{Op: "mkdir", Path: "/v", Err: fs.ErrPermission}),
		"not_exist":  fmt.Errorf("export: open store: %w", fs.ErrNotExist),
		"canceled":   fmt.Errorf("export: read snapshot: %w", context.Canceled),
	}
	for want, err := range cases {
		if got := errorClass(err); got != want {
			t.Errorf("errorClass(%v) = %q, want %q", want, got, want)
		}
	}
}

// TestExportRunnerLogsNoteFailures checks that every failed note gives one
// export.note_failed warning with kind, id and error_class, that the log holds
// no path and no title, and that the records are capped (R12, FR-016).
//
// @created-by phase-5-review
// @spec FR-016
func TestExportRunnerLogsNoteFailures(t *testing.T) {
	h := newExportHarness(t, func(int) (obsidian.Report, error) {
		rep := obsidian.Report{Failed: 3 + maxNoteFailureLogs, Written: 1}
		rep.Failures = []obsidian.NoteFailure{
			{Kind: "card", ID: 7, Class: "permission"},
			{Kind: "entity", ID: 8, Class: "unsafe_path"},
			{Kind: "project", ID: 9, Class: "syscall.Errno"},
		}
		for range maxNoteFailureLogs {
			rep.Failures = append(rep.Failures, obsidian.NoteFailure{Kind: "card", ID: 1, Class: "permission"})
		}
		return rep, nil
	})
	h.waitCalls(1)
	h.waitTimer()
	time.Sleep(exportSettle)

	recs := h.logs.records(t, "export.note_failed")
	if len(recs) != maxNoteFailureLogs {
		t.Fatalf("export.note_failed records = %d, want %d; log:\n%s", len(recs), maxNoteFailureLogs, h.logs.text())
	}
	first := recs[0]
	if first["level"] != "WARN" || first["kind"] != "card" || first["id"] != float64(7) || first["error_class"] != "permission" {
		t.Errorf("first record = %v, want WARN kind card id 7 class permission", first)
	}
	if recs[1]["kind"] != "entity" || recs[2]["kind"] != "project" {
		t.Errorf("kinds = %v, %v, want entity, project", recs[1]["kind"], recs[2]["kind"])
	}
	dropped := h.logs.records(t, "export.note_failures_dropped")
	if len(dropped) != 1 || dropped[0]["dropped"] != float64(3) {
		t.Errorf("dropped records = %v, want one with dropped 3", dropped)
	}
	if got := h.logs.records(t, "export.finished"); len(got) != 1 {
		t.Errorf("export.finished records = %d, want 1", len(got))
	}
}

// TestExportRunnerNoteFailureLogHoldsNoPathOrTitle runs a real obsidian.Export
// with a folder where a note fails, feeds its report to the Runner and checks
// that the log holds neither the title marker nor a path.
//
// @created-by phase-5-review
// @spec FR-016
func TestExportRunnerNoteFailureLogHoldsNoPathOrTitle(t *testing.T) {
	dir := t.TempDir()
	// A folder in the place of the note file makes the write fail.
	card := store.ExportCard{Card: store.Card{
		ID: 5, Namespace: "personal", Type: "decision", Title: exportTitleMarker,
		OccurredAt: time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC),
	}}
	snap := store.ExportSnapshot{Cards: []store.ExportCard{card}}
	if _, err := obsidian.Export(t.Context(), snap, dir); err != nil {
		t.Fatalf("first export: %v", err)
	}
	var rel string
	for p := range obsidian.LoadManifest(dir).Notes {
		rel = p
	}
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(full, "keep"), 0o750); err != nil {
		t.Fatal(err)
	}

	h := newExportHarness(t, func(int) (obsidian.Report, error) {
		return obsidian.Export(t.Context(), snap, dir)
	})
	h.waitCalls(1)
	h.waitTimer()
	time.Sleep(exportSettle)

	recs := h.logs.records(t, "export.note_failed")
	if len(recs) != 1 || recs[0]["kind"] != "card" || recs[0]["id"] != float64(5) {
		t.Fatalf("export.note_failed records = %v, want one for card 5; log:\n%s", recs, h.logs.text())
	}
	if c, _ := recs[0]["error_class"].(string); c == "" || c == "*fmt.wrapError" {
		t.Errorf("error_class = %q, want a stable class", c)
	}
	out := h.logs.text()
	for _, banned := range []string{exportTitleMarker, dir, ".md", "cards"} {
		if strings.Contains(out, banned) {
			t.Errorf("log holds %q; log:\n%s", banned, out)
		}
	}
}
