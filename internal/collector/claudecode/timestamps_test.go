package claudecode

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

type modInfo struct {
	os.FileInfo
	mod time.Time
}

func (m modInfo) ModTime() time.Time { return m.mod }

// @created-by T043
// @spec FR-022
func TestFillTimestampsLeavesNoZeroTime(t *testing.T) {
	t1 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	t2 := t1.Add(time.Minute)
	mtime := t2.Add(time.Hour)
	last := t1.Add(-time.Hour)
	late := mtime.Add(time.Hour) // a stored last line time after the mtime

	tests := []struct {
		name   string
		events []Event
		sf     store.SourceFile
		from   int64
		want   []time.Time
	}{
		{"middle takes previous", []Event{{Timestamp: t1}, {}, {Timestamp: t2}}, store.SourceFile{}, 0, []time.Time{t1, t1, t2}},
		{"leading takes next", []Event{{}, {Timestamp: t1}}, store.SourceFile{}, 0, []time.Time{t1, t1}},
		{"leading from 0 ignores last line time", []Event{{}, {Timestamp: t1}}, store.SourceFile{LastLineAt: &last}, 0, []time.Time{t1, t1}},
		{"leading of incremental pass takes last line time", []Event{{}, {Timestamp: t1}}, store.SourceFile{LastLineAt: &last}, 100, []time.Time{last, t1}},
		{"leading of incremental pass without last line time takes next", []Event{{}, {Timestamp: t1}}, store.SourceFile{}, 100, []time.Time{t1, t1}},
		{"none uses mtime, not the old last line time", []Event{{}, {}}, store.SourceFile{LastLineAt: &last}, 100, []time.Time{mtime, mtime}},
		{"none from 0 uses mtime", []Event{{}}, store.SourceFile{LastLineAt: &last}, 0, []time.Time{mtime}},
		{"none uses mtime without last line time", []Event{{}}, store.SourceFile{}, 0, []time.Time{mtime}},
		{"none never goes before the last line time", []Event{{}}, store.SourceFile{LastLineAt: &late}, 100, []time.Time{late}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fillTimestamps(tc.events, tc.sf, modInfo{mod: mtime}, tc.from)
			for i, ev := range tc.events {
				if !ev.Timestamp.Equal(tc.want[i]) {
					t.Errorf("event %d time = %v, want %v", i, ev.Timestamp, tc.want[i])
				}
			}
		})
	}
}

// noTime removes the timestamp of a builder line.
func noTime(m map[string]any) map[string]any {
	delete(m, "timestamp")
	return m
}

// A pass whose lines have no timestamp takes the file mtime as the time of
// its lines. The old last line time would let idle close end a session that
// was written just now.
//
// @created-by T043
// @spec FR-015, FR-022
func TestSyncTimeLessPassDoesNotCloseActiveSegment(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	b := newSession("sess-timeless", fixtureCwd, fixtureStart())
	b.add(noTime(b.user("first question"))).add(noTime(b.assistant(map[string]any{"type": "text", "text": "ok"})))
	path := e.put(demoFolder, "sess-timeless.jsonl", b.snapshotCopy().bytes())
	m1 := fixtureStart()
	if err := os.Chtimes(path, m1, m1); err != nil {
		t.Fatal(err)
	}
	e.setNow(m1)
	e.syncFull()
	id := e.item("sess-timeless").ID
	if segs := e.segments(id); len(segs) != 1 || segs[0].Status != "open" {
		t.Fatalf("pass 1: %+v, want one open segment", viewSegments(segs))
	}

	before := e.file(path)
	b.add(noTime(b.assistant(map[string]any{"type": "text", "text": "more"})))
	appendFile(t, path, b.bytes()[before.ByteOffset:])
	m2 := m1.Add(2 * time.Hour)
	if err := os.Chtimes(path, m2, m2); err != nil {
		t.Fatal(err)
	}
	e.setNow(m2.Add(time.Minute))
	e.syncFull()

	if segs := e.segments(id); len(segs) != 1 || segs[0].Status != "open" {
		t.Errorf("after a time-less pass written a minute ago: %+v, want one open segment", viewSegments(segs))
	}
	if f := e.file(path); f.LastLineAt == nil || !f.LastLineAt.Equal(m2) {
		t.Errorf("last_line_at = %v, want the mtime %v", f.LastLineAt, m2)
	}
}

// A dialog line without a timestamp must not fail the file.
//
// @created-by T043
// @spec FR-022
func TestSyncLineWithoutTimestampDoesNotFailFile(t *testing.T) {
	e := newEnv(t, nil)
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
	b := newSession("sess-notime", fixtureCwd, fixtureStart()).
		rawLine(`{"type":"user","message":{"role":"user","content":"NOTIMEMARK first"}}`).
		assistantText("NOTIMEMARK reply")
	e.put(demoFolder, "sess-notime.jsonl", b.bytes())

	res := e.syncFull()
	if res.Partial {
		t.Error("Partial = true, want false")
	}
	if text := e.allSegmentText("sess-notime"); !strings.Contains(text, "NOTIMEMARK first") {
		t.Errorf("line without a timestamp is lost: %q", text)
	}
}
