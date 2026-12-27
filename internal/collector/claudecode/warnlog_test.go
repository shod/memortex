package claudecode

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// @created-by T043
// @spec FR-022, FR-023, FR-026

// logEntry is one record kept by logRecorder.
type logEntry struct {
	level slog.Level
	msg   string
	attrs map[string]string
}

// logRecorder is a slog handler that keeps every record with its attributes.
type logRecorder struct {
	mu      *sync.Mutex
	entries *[]logEntry
}

func newLogRecorder() logRecorder {
	return logRecorder{mu: &sync.Mutex{}, entries: &[]logEntry{}}
}

func (h logRecorder) Enabled(context.Context, slog.Level) bool { return true }

func (h logRecorder) Handle(_ context.Context, r slog.Record) error {
	e := logEntry{level: r.Level, msg: r.Message, attrs: map[string]string{}}
	r.Attrs(func(a slog.Attr) bool {
		e.attrs[a.Key] = a.Value.Resolve().String()
		return true
	})
	h.mu.Lock()
	defer h.mu.Unlock()
	*h.entries = append(*h.entries, e)
	return nil
}

func (h logRecorder) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h logRecorder) WithGroup(string) slog.Handler      { return h }

// all returns a copy of the kept records.
func (h logRecorder) all() []logEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]logEntry(nil), *h.entries...)
}

// text returns every message and attribute as one string.
func (h logRecorder) text() string {
	var sb strings.Builder
	for _, e := range h.all() {
		sb.WriteString(e.msg)
		for k, v := range e.attrs {
			sb.WriteString(" " + k + "=" + v)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// warningLogs returns the warn records that report a raised warning of the kind.
func (h logRecorder) warningLogs(kind string) []logEntry {
	var out []logEntry
	for _, e := range h.all() {
		if e.level == slog.LevelWarn && e.attrs["kind"] == kind {
			out = append(out, e)
		}
	}
	return out
}

// recordLogs gives the collector of the env a recording logger.
func (e *collectorEnv) recordLogs() logRecorder {
	rec := newLogRecorder()
	e.c.opts.Logger = slog.New(rec)
	return rec
}

// A raised format warning is written to the log once, with numbers only. A
// later run that keeps the same warning does not log it again; a changed
// message logs it again.
//
// @created-by T043
// @spec FR-023, FR-026
func TestSyncFormatWarningIsLoggedOnceWhenRaised(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.recordLogs()
	e.put(demoFolder, "sess-garbage25.jsonl", readFixture(t, "garbage_25pct.jsonl"))

	e.syncFull()
	logs := rec.warningLogs("format")
	if len(logs) != 1 {
		t.Fatalf("format warning logs = %d, want 1; log:\n%s", len(logs), rec.text())
	}
	if !strings.Contains(logs[0].attrs["message"], "format may have changed") {
		t.Errorf("logged message = %q, want the format warning text", logs[0].attrs["message"])
	}
	for _, leak := range []string{"Question", "Answer", "merge marker", "worker restarted"} {
		if strings.Contains(rec.text(), leak) {
			t.Errorf("log holds collected text %q:\n%s", leak, rec.text())
		}
	}

	e.syncFull() // nothing changed: the warning stays and is not logged again
	if n := len(rec.warningLogs("format")); n != 1 {
		t.Errorf("after a run that keeps the warning: format logs = %d, want 1", n)
	}

	e.put(demoFolder, "sess-garbage25b.jsonl", buildGarbage("sess-garbage25b", 40,
		map[int]bool{1: true, 2: true, 3: true, 5: true, 6: true, 7: true, 9: true, 10: true, 11: true, 13: true, 14: true, 15: true}).bytes()) // 12 of 40, not 10 of 40
	e.syncFull() // a new bad run: the message has other numbers
	if n := len(rec.warningLogs("format")); n != 2 {
		t.Errorf("after a run with a changed message: format logs = %d, want 2", n)
	}
}

// The format warning uses the spec wording (US5 scenario 2).
//
// @created-by T043
// @spec FR-023
func TestSyncFormatWarningSaysFormatMayHaveChanged(t *testing.T) {
	e := newEnv(t, nil)
	e.put(demoFolder, "sess-garbage25.jsonl", readFixture(t, "garbage_25pct.jsonl"))
	e.syncFull()
	e.wantWarning("format", []string{"the Claude Code format may have changed"})
}

// A run with fewer than 20 lines says nothing about the format: an active
// format warning stays.
//
// @created-by T043
// @spec FR-023, FR-024
func TestSyncSmallRunKeepsFormatWarning(t *testing.T) {
	e := newEnv(t, nil)
	e.put(demoFolder, "sess-garbage25.jsonl", readFixture(t, "garbage_25pct.jsonl"))
	e.syncFull()
	if _, ok := e.warning("format"); !ok {
		t.Fatalf("no format warning after the bad run; kinds %v", e.warningKinds())
	}

	small := newSession("sess-small-clean", fixtureCwd, fixtureStart())
	for i := 0; i < 5; i++ {
		small.userText("question").assistantText("answer")
	}
	e.put(demoFolder, "sess-small-clean.jsonl", small.bytes())
	res := e.syncFull()
	if res.LinesTotal != 10 || res.ParseErrors != 0 {
		t.Fatalf("small run: LinesTotal=%d ParseErrors=%d, want 10 and 0", res.LinesTotal, res.ParseErrors)
	}
	if _, ok := e.warning("format"); !ok {
		t.Error("a clean run with fewer than 20 lines cleared the format warning")
	}
}

// A file that fails is logged with its path and an error class, not with the
// full error chain.
//
// @created-by T043
// @spec FR-022, FR-026
func TestSyncFileFailureLogsErrorClass(t *testing.T) {
	e := newEnv(t, nil)
	path := e.put(demoFolder, "sess-a.jsonl", buildDialogShort().bytes())
	failOpen(t, path)
	rec := e.recordLogs()

	res := e.syncFull()
	if !res.Partial {
		t.Fatal("Partial = false, want true")
	}
	var found bool
	for _, l := range rec.all() {
		if l.msg != "claude code file failed" {
			continue
		}
		found = true
		if l.attrs["path"] != path {
			t.Errorf("path = %q, want %q", l.attrs["path"], path)
		}
		if l.attrs["class"] != "open" {
			t.Errorf("class = %q, want open", l.attrs["class"])
		}
	}
	if !found {
		t.Fatalf("no file failure log:\n%s", rec.text())
	}
	if strings.Contains(rec.text(), "simulated") {
		t.Errorf("log holds the error chain:\n%s", rec.text())
	}
}
