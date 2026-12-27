package codex

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/store"
)

// @created-by T021
// @spec FR-006, FR-008, FR-015, FR-018, FR-022, FR-026

const incrDateDir = "2026/11/27"

// segView is what two runs must agree on, without database ids.
type segView struct {
	Seq         int
	Status      string
	SkipReason  string
	FromUUID    string
	ToUUID      string
	ContentHash string
	Text        string
}

func viewSegs(segs []store.Segment) []segView {
	out := make([]segView, len(segs))
	for i, g := range segs {
		out[i] = segView{g.Seq, g.Status, g.SkipReason, g.FromUUID, g.ToUUID, g.ContentHash, g.Text}
	}
	return out
}

// pathOf returns the path that put writes for a session id.
func (e *e2eEnv) pathOf(dateDir, id string) string {
	return filepath.Join(e.root, filepath.FromSlash(dateDir), "rollout-2026-11-27T09-00-00-"+id+".jsonl")
}

// useClock replaces the collector with a new one over the same store and
// the injected clock. The new collector has no memory of the old one, so it
// also models a daemon restart.
func (e *e2eEnv) useClock(now time.Time) {
	e.t.Helper()
	b, err := json.Marshal(map[string][]string{"roots": {e.root}})
	if err != nil {
		e.t.Fatal(err)
	}
	env := map[string]string{"CODEX_HOME": e.home, "USERPROFILE": e.home, "HOME": e.home}
	c, err := New(claudecode.Options{
		SourceID: e.srcID,
		Store:    e.st,
		Now:      func() time.Time { return now },
		Getenv:   func(k string) string { return env[k] },
	}, string(b))
	if err != nil {
		e.t.Fatalf("New: %v", err)
	}
	e.c = c
}

// syncRes runs one full sync and returns its result.
func (e *e2eEnv) syncRes() claudecode.SyncResult {
	e.t.Helper()
	res, err := e.c.Sync(e.t.Context(), claudecode.SyncFull)
	if err != nil {
		e.t.Fatalf("Sync: %v", err)
	}
	return res
}

// file returns the source_files row of a path.
func (e *e2eEnv) file(path string) store.SourceFile {
	e.t.Helper()
	files, err := e.st.ListSourceFiles(e.t.Context(), e.srcID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == path {
			return f
		}
	}
	e.t.Fatalf("no source file %q", path)
	return store.SourceFile{}
}

// queuePending returns the number of queue entries that wait.
func (e *e2eEnv) queuePending() int {
	e.t.Helper()
	s, err := e.st.Status(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	return s.QueuePending
}

// forceSegmentStatus sets a segment status with a second connection, for test
// setup (the store has no API for the states of the carder).
func (e *e2eEnv) forceSegmentStatus(id int64, status string) {
	e.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(e.home, "brain.sqlite"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(e.t.Context(), `UPDATE segments SET status = ? WHERE id = ?`, status, id); err != nil {
		e.t.Fatalf("set segment status: %v", err)
	}
}

// oneShot syncs data once in a fresh env at the clock now and returns the
// segments of the session.
func oneShot(t *testing.T, id string, data []byte, now time.Time) []segView {
	t.Helper()
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(now)
	e.put(incrDateDir, id, data)
	e.syncRes()
	return viewSegs(e.segments(e.item(id)))
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureTestdata, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// appendBytes appends data to a file.
func appendBytes(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// resumeParts returns the file before the resume and the file after it. The
// second fixture holds the whole file, so it must start with the first one.
func resumeParts(t *testing.T) (part, full []byte, id string) {
	t.Helper()
	part = readFixture(t, "codex_resume.jsonl")
	full = readFixture(t, "codex_resume_appended.jsonl")
	if !strings.HasPrefix(string(full), string(part)) {
		t.Fatal("resume fixture: the second file does not start with the first one")
	}
	return part, full, uuid(3)
}

// A resume adds only the new segments with the next sequence numbers; the
// closed segments of the first pass do not change (US2, FR-006, FR-018).
func TestIncrementalResumeAppendsOnlyNewSegments(t *testing.T) {
	part, full, id := resumeParts(t)
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, part)
	e.syncRes()
	before := e.segments(e.item(id))
	if len(before) == 0 {
		t.Fatal("pass 1 made no segments")
	}

	appendBytes(t, e.pathOf(incrDateDir, id), full[len(part):])
	res := e.syncRes()
	if res.LinesTotal == 0 {
		t.Error("the appended lines were not read")
	}
	after := e.segments(e.item(id))
	if len(after) <= len(before) {
		t.Fatalf("segments = %d after the resume, want more than %d", len(after), len(before))
	}
	for i, g := range after {
		if g.Seq != i+1 {
			t.Errorf("segment %d has seq %d, want %d", i, g.Seq, i+1)
		}
	}
	for i, b := range before {
		if b.Status == "open" {
			continue // the open segment may grow; it is checked by the one-shot comparison
		}
		a := after[i]
		if a.ID != b.ID || a.ContentHash != b.ContentHash || a.Text != b.Text || a.Status != b.Status {
			t.Errorf("closed segment %d changed: %+v -> %+v", b.Seq, b, a)
		}
	}
	want := oneShot(t, id, full, fixtureStart)
	if got := viewSegs(after); !slices.Equal(got, want) {
		t.Errorf("incremental segments differ from one read of the whole file:\n got %+v\nwant %+v", got, want)
	}
}

// A segment that has a card never changes after a resume (FR-018).
func TestIncrementalResumeNeverChangesCardedSegment(t *testing.T) {
	part, full, id := resumeParts(t)
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, part)
	e.syncRes()
	first := e.segments(e.item(id))[0]
	e.forceSegmentStatus(first.ID, "carded")

	appendBytes(t, e.pathOf(incrDateDir, id), full[len(part):])
	e.syncRes()
	segs := e.segments(e.item(id))
	if len(segs) < 2 {
		t.Fatalf("segments = %d, want at least 2", len(segs))
	}
	g := segs[0]
	if g.ID != first.ID || g.Status != "carded" || g.ContentHash != first.ContentHash || g.Text != first.Text {
		t.Errorf("carded segment changed: %+v -> %+v", first, g)
	}
}

// An unchanged second sync makes no segment, no item and no queue entry (SC-003).
func TestIncrementalUnchangedResyncAddsNothing(t *testing.T) {
	_, full, id := resumeParts(t)
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, full)
	e.syncRes()
	path := e.pathOf(incrDateDir, id)
	before := e.segments(e.item(id))
	queue := e.queuePending()
	fileBefore := e.file(path)

	res := e.syncRes()
	if res.SegmentsNew != 0 || res.SegmentsSkipped != 0 || res.ItemsNew != 0 {
		t.Errorf("second sync = %+v, want 0 new segments, 0 skipped and 0 new items", res)
	}
	if q := e.queuePending(); q != queue {
		t.Errorf("queue = %d, want %d (no new queue entries)", q, queue)
	}
	after := e.segments(e.item(id))
	if !slices.Equal(viewSegs(after), viewSegs(before)) {
		t.Errorf("segments changed:\n got %+v\nwant %+v", viewSegs(after), viewSegs(before))
	}
	for i := range before {
		if after[i].ID != before[i].ID {
			t.Errorf("segment %d was rewritten: id %d -> %d", before[i].Seq, before[i].ID, after[i].ID)
		}
	}
	if f := e.file(path); f.ByteOffset != fileBefore.ByteOffset || f.OpenOffset != fileBefore.OpenOffset {
		t.Errorf("positions changed: %+v -> %+v", fileBefore, f)
	}
}

// A cut last line is no error. The offset stays before it, and the line is
// read in full after it is completed (FR-022).
func TestIncrementalPartialLineIsReadAfterItIsComplete(t *testing.T) {
	cutData := readFixture(t, "codex_partial_line.jsonl")
	// The same session, complete: the fixture is the dialog rollout cut in its last line.
	full := dialogRollout(uuid(5), fixtureCwd).all()
	if !strings.HasPrefix(string(full), string(cutData)) {
		t.Fatal("partial fixture is not a prefix of the complete dialog")
	}
	complete := int64(strings.LastIndexByte(string(cutData), '\n') + 1)
	id := uuid(5)

	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, cutData)
	path := e.pathOf(incrDateDir, id)
	res := e.syncRes()
	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors = %d, want 0 for a cut last line", res.ParseErrors)
	}
	if f := e.file(path); f.ByteOffset != complete {
		t.Errorf("byte_offset = %d, want %d (before the cut line)", f.ByteOffset, complete)
	}

	appendBytes(t, path, full[len(cutData):])
	res = e.syncRes()
	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors after the line is complete = %d, want 0", res.ParseErrors)
	}
	if f := e.file(path); f.ByteOffset != int64(len(full)) {
		t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(full))
	}
	got := viewSegs(e.segments(e.item(id)))
	if want := oneShot(t, id, full, fixtureStart); !slices.Equal(got, want) {
		t.Errorf("segments differ from one read:\n got %+v\nwant %+v", got, want)
	}
}

// A file cut below byte_offset is read again from 0. Only the pending
// segments are rebuilt; a segment with a card stays (FR-008, FR-018).
func TestIncrementalTruncatedFileIsReadAgainFromZero(t *testing.T) {
	part, full, id := resumeParts(t)
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, full)
	path := e.pathOf(incrDateDir, id)
	e.syncRes()
	item := e.item(id)
	before := e.segments(item)
	if len(before) < 2 {
		t.Fatalf("pass 1 segments = %d, want at least 2", len(before))
	}
	e.forceSegmentStatus(before[0].ID, "carded")
	if err := os.WriteFile(path, part, 0o600); err != nil {
		t.Fatal(err)
	}

	res := e.syncRes()
	if res.LinesTotal == 0 {
		t.Error("the truncated file was not read again")
	}
	if f := e.file(path); f.ByteOffset != int64(len(part)) {
		t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(part))
	}
	after := e.segments(item)
	if len(after) == 0 || after[0].ID != before[0].ID || after[0].Status != "carded" || after[0].Text != before[0].Text {
		t.Errorf("the carded segment changed: %+v -> %+v", viewSegs(before[:1]), viewSegs(after))
	}
	for i, g := range after {
		if g.Seq != i+1 {
			t.Errorf("segment %d has seq %d, want %d", i, g.Seq, i+1)
		}
	}
	// The rebuilt tail equals one read of the shorter file.
	want := oneShot(t, id, part, fixtureStart)
	if len(after) != len(want) {
		t.Fatalf("segments after the cut = %d, want %d", len(after), len(want))
	}
	for i := 1; i < len(after); i++ {
		if got := viewSegs(after[i : i+1])[0]; got != want[i] {
			t.Errorf("segment %d = %+v, want %+v", i+1, got, want[i])
		}
	}
}

// An open segment that the idle time closes is read again from open_offset.
// The text equals a pass from offset 0, so the parser seed (session id, cwd,
// version, item stream) reaches the idle re-read (research R5).
func TestIncrementalIdleRereadGivesTheTextOfAPassFromZero(t *testing.T) {
	part, full, id := resumeParts(t)
	for name, tc := range map[string]struct {
		first, rest []byte
	}{
		"first pass only": {first: full},
		"after a resume":  {first: part, rest: full[len(part):]},
	} {
		t.Run(name, func(t *testing.T) {
			e := newE2EEnv(t, "")
			e.lowThresholds()
			e.useClock(fixtureStart) // before the last line: the last segment stays open
			e.put(incrDateDir, id, tc.first)
			path := e.pathOf(incrDateDir, id)
			e.syncRes()
			if len(tc.rest) > 0 {
				appendBytes(t, path, tc.rest)
				e.syncRes()
			}
			segs := e.segments(e.item(id))
			if len(segs) == 0 || segs[len(segs)-1].Status != "open" {
				t.Fatalf("before idle: %+v, want the last segment open", viewSegs(segs))
			}
			last := e.file(path).LastLineAt
			if last == nil {
				t.Fatal("source file has no last_line_at")
			}

			late := last.Add(31 * time.Minute) // the default cc.idle_minutes is 30
			e.useClock(late)
			e.syncRes()
			got := viewSegs(e.segments(e.item(id)))
			if got[len(got)-1].Status != "pending" {
				t.Fatalf("after idle: %+v, want the last segment pending", got)
			}
			want := oneShot(t, id, full, late)
			if !slices.Equal(got, want) {
				t.Errorf("idle re-read differs from a pass from offset 0:\n got %+v\nwant %+v", got, want)
			}
		})
	}
}

// A new collector over the same store adds nothing: no segment, no queue entry,
// no change of the saved positions. After an append it reads only the new lines
// (FR-006, FR-026).
func TestIncrementalDaemonRestartAddsNothing(t *testing.T) {
	part, full, id := resumeParts(t)
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, part)
	path := e.pathOf(incrDateDir, id)
	e.syncRes()
	saved := e.file(path)
	before := viewSegs(e.segments(e.item(id)))
	queue := e.queuePending()

	e.useClock(fixtureStart) // the restart: a new Collector, the same store
	res := e.syncRes()
	if res.SegmentsNew != 0 || res.ItemsNew != 0 || res.LinesTotal != 0 {
		t.Errorf("sync after restart = %+v, want nothing new and no line read", res)
	}
	if q := e.queuePending(); q != queue {
		t.Errorf("queue = %d, want %d", q, queue)
	}
	if f := e.file(path); f.ByteOffset != saved.ByteOffset || f.OpenOffset != saved.OpenOffset {
		t.Errorf("positions after restart = %+v, want %+v", f, saved)
	}
	if got := viewSegs(e.segments(e.item(id))); !slices.Equal(got, before) {
		t.Errorf("segments changed by a restart:\n got %+v\nwant %+v", got, before)
	}

	appendBytes(t, path, full[len(part):])
	e.syncRes()
	got := viewSegs(e.segments(e.item(id)))
	if want := oneShot(t, id, full, fixtureStart); !slices.Equal(got, want) {
		t.Errorf("segments after restart and append differ from one read:\n got %+v\nwant %+v", got, want)
	}
}

// TestSyncResultCountersOfDialogFixture pins the counters that the scheduler stores in
// sync_runs for a codex source (FR-022): the exact numbers of one sync of the dialog fixture,
// and zero new work on the second sync.
//
// @created-by T036
// @spec FR-022
func TestSyncResultCountersOfDialogFixture(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.putFixture(incrDateDir, uuid(1), "codex_dialog.jsonl")
	res := e.syncRes()
	want := claudecode.SyncResult{ItemsSeen: 1, ItemsNew: 1, SegmentsNew: 3, LinesTotal: 32}
	if res != want {
		t.Errorf("first sync = %+v, want %+v", res, want)
	}
	again := e.syncRes()
	if again.ItemsNew != 0 || again.ItemsUpdated != 0 || again.SegmentsNew != 0 || again.SegmentsSkipped != 0 || again.ParseErrors != 0 {
		t.Errorf("second sync = %+v, want no new, updated or skipped work and no bad lines", again)
	}
}
