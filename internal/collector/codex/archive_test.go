package codex

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// @created-by T026
// @spec FR-011

// archiveDir is the flat folder Codex moves finished sessions to.
const archiveDir = "archived_sessions"

// useClockWithArchive is useClock for a collector that has both roots: the
// day folders and the archive root (useClock keeps only the first root).
func (e *e2eEnv) useClockWithArchive(now time.Time) {
	e.t.Helper()
	b, err := json.Marshal(map[string][]string{
		"roots": {e.root, filepath.Join(e.home, archiveDir)},
	})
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

// archivePathOf returns the path of a session file in the archive root.
func (e *e2eEnv) archivePathOf(id string) string {
	return filepath.Join(e.home, archiveDir, "rollout-2026-11-27T09-00-00-"+id+".jsonl")
}

// putArchive writes a session file into the archive root (depth 0).
func (e *e2eEnv) putArchive(id string, data []byte) string {
	e.t.Helper()
	path := e.archivePathOf(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		e.t.Fatal(err)
	}
	return path
}

// moveToArchive renames a session file from the day folder to the archive root, as Codex
// does when it archives a session.
func (e *e2eEnv) moveToArchive(id string) (from, to string) {
	e.t.Helper()
	from = e.pathOf(incrDateDir, id)
	to = e.archivePathOf(id)
	if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		e.t.Fatal(err)
	}
	return from, to
}

// itemCount returns the number of items of the env source, counted with a
// second connection (the store has no list call for items).
func (e *e2eEnv) itemCount() int {
	e.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(e.home, "brain.sqlite"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(e.t.Context(),
		`SELECT COUNT(*) FROM items WHERE source_id = ?`, e.srcID).Scan(&n); err != nil {
		e.t.Fatalf("count items: %v", err)
	}
	return n
}

// noDuplicateSegs fails when two segments share a sequence number or a content hash.
func noDuplicateSegs(t *testing.T, segs []segView) {
	t.Helper()
	seqs, hashes := map[int]bool{}, map[string]bool{}
	for _, g := range segs {
		if seqs[g.Seq] {
			t.Errorf("duplicate seq %d", g.Seq)
		}
		if hashes[g.ContentHash] {
			t.Errorf("duplicate segment content hash at seq %d", g.Seq)
		}
		seqs[g.Seq], hashes[g.ContentHash] = true, true
	}
}

// A session read under sessions/2026/11/27/ and then moved to the archive root
// keeps one item: the old path is gone, the archive path takes over, and no
// segment is stored twice or lost.
//
// @created-by T026
// @spec FR-011
func TestArchiveMoveKeepsOneItemAndAllSegments(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClockWithArchive(fixtureStart)
	id := uuid(31)
	data := dialogRollout(id, fixtureCwd).all()
	e.put(incrDateDir, id, data)
	e.syncRes()
	item := e.item(id)
	before := viewSegs(e.segments(item))
	if len(before) == 0 {
		t.Fatal("pass 1 made no segments")
	}

	from, to := e.moveToArchive(id)
	e.syncRes()

	if n := e.itemCount(); n != 1 {
		t.Errorf("items = %d after the move, want 1", n)
	}
	if got := e.item(id).ID; got != item.ID {
		t.Errorf("item id = %d after the move, want %d", got, item.ID)
	}
	if got := e.file(from).State; got != "gone" {
		t.Errorf("old path state = %q, want gone", got)
	}
	if got := e.file(to).State; got != "active" {
		t.Errorf("archive path state = %q, want active", got)
	}
	after := viewSegs(e.segments(e.item(id)))
	noDuplicateSegs(t, after)
	if !slices.Equal(after, before) {
		t.Errorf("segments changed by the move:\n got %+v\nwant %+v", after, before)
	}
	if want := oneShot(t, id, data, fixtureStart); !slices.Equal(after, want) {
		t.Errorf("segments differ from one read of the file:\n got %+v\nwant %+v", after, want)
	}

	// A third sync is quiet.
	if res := e.syncRes(); res.ItemsNew != 0 || res.SegmentsNew != 0 {
		t.Errorf("sync after the hand-over added data: %+v", res)
	}
}

// Codex appends a final line before it archives a session: the archive copy
// has more lines than were read before. The new lines reach the database once.
//
// @created-by T026
// @spec FR-011
func TestArchiveMoveWithAppendedLinesReadsOnlyNewData(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClockWithArchive(fixtureStart)
	id := uuid(32)
	r := dialogRollout(id, fixtureCwd)
	full := r.all()
	part := r.bytes(r.count() - 4) // the last turn is not written yet
	e.put(incrDateDir, id, part)
	e.syncRes()
	item := e.item(id)

	from, to := e.moveToArchive(id)
	appendBytes(t, to, full[len(part):])
	e.syncRes()

	if n := e.itemCount(); n != 1 {
		t.Errorf("items = %d, want 1", n)
	}
	if got := e.item(id).ID; got != item.ID {
		t.Errorf("item id = %d, want %d", got, item.ID)
	}
	if got := e.file(from).State; got != "gone" {
		t.Errorf("old path state = %q, want gone", got)
	}
	if got := e.file(to).State; got != "active" {
		t.Errorf("archive path state = %q, want active", got)
	}
	got := viewSegs(e.segments(e.item(id)))
	noDuplicateSegs(t, got)
	if want := oneShot(t, id, full, fixtureStart); !slices.Equal(got, want) {
		t.Errorf("segments differ from one read of the whole file:\n got %+v\nwant %+v", got, want)
	}
}

// A session that exists in both roots at the same time is stored once: the
// second file is a mirror and adds nothing.
//
// @created-by T026
// @spec FR-011
func TestArchiveSessionInBothRootsIsMirror(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClockWithArchive(fixtureStart)
	id := uuid(33)
	data := dialogRollout(id, fixtureCwd).all()
	active := e.pathOf(incrDateDir, id)
	e.put(incrDateDir, id, data)
	e.syncRes()
	item := e.item(id)
	before := viewSegs(e.segments(item))

	archive := e.putArchive(id, data)
	res := e.syncRes()

	if res.ItemsNew != 0 || res.SegmentsNew != 0 {
		t.Errorf("the mirror added data: %+v", res)
	}
	if n := e.itemCount(); n != 1 {
		t.Errorf("items = %d, want 1", n)
	}
	if got := e.item(id).ID; got != item.ID {
		t.Errorf("item id = %d, want %d", got, item.ID)
	}
	after := viewSegs(e.segments(e.item(id)))
	noDuplicateSegs(t, after)
	if !slices.Equal(after, before) {
		t.Errorf("segments changed by the mirror:\n got %+v\nwant %+v", after, before)
	}
	if got := e.file(active).State; got != "active" {
		t.Errorf("primary state = %q, want active", got)
	}
	if f := e.file(archive); f.State == "gone" {
		t.Errorf("mirror state = %q, want a file that is still on disk", f.State)
	}

	// Another sync with both files stays quiet.
	if res := e.syncRes(); res.ItemsNew != 0 || res.SegmentsNew != 0 {
		t.Errorf("second sync added data: %+v", res)
	}
}

// The mirror is also quiet when both files exist from the first sync.
//
// @created-by T026
// @spec FR-011
func TestArchiveSessionInBothRootsFromTheStart(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClockWithArchive(fixtureStart)
	id := uuid(34)
	data := dialogRollout(id, fixtureCwd).all()
	e.put(incrDateDir, id, data)
	e.putArchive(id, data)

	res := e.syncRes()

	if res.ItemsNew != 1 {
		t.Errorf("ItemsNew = %d, want 1", res.ItemsNew)
	}
	got := viewSegs(e.segments(e.item(id)))
	noDuplicateSegs(t, got)
	if want := oneShot(t, id, data, fixtureStart); !slices.Equal(got, want) {
		t.Errorf("segments differ from one read of the file:\n got %+v\nwant %+v", got, want)
	}
}

// On the first start, sessions that exist only in the archive root are imported
// together with the sessions of the day folders: one item per session, the same
// segments as one read of the file, and the progress counts every file (N of N).
//
// @created-by T026
// @spec FR-011
// @spec FR-012
func TestArchiveOnlySessionsAreImportedOnFirstSync(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClockWithArchive(fixtureStart)
	const dayCount, archiveCount = 4, 3
	data := map[string][]byte{}
	var dayIDs, archiveIDs []string
	for i := 0; i < dayCount; i++ {
		id := uuid(41 + i)
		data[id] = dialogRollout(id, fixtureCwd).all()
		e.put(backfillDays[i%len(backfillDays)], id, data[id])
		dayIDs = append(dayIDs, id)
	}
	for i := 0; i < archiveCount; i++ {
		id := uuid(51 + i)
		data[id] = dialogRollout(id, fixtureCwd).all()
		e.putArchive(id, data[id])
		archiveIDs = append(archiveIDs, id)
	}
	const total = dayCount + archiveCount

	res := e.syncRes()

	if res.Partial {
		t.Errorf("sync is partial, want every file processed: %+v", res)
	}
	if res.ItemsNew != total {
		t.Errorf("ItemsNew = %d, want %d", res.ItemsNew, total)
	}
	if n := e.itemCount(); n != total {
		t.Errorf("items = %d, want %d", n, total)
	}
	for _, id := range append(slices.Clone(dayIDs), archiveIDs...) {
		got := viewSegs(e.segments(e.item(id)))
		if len(got) == 0 {
			t.Errorf("session %s has no segments", id)
		}
		noDuplicateSegs(t, got)
		if want := oneShot(t, id, data[id], fixtureStart); !slices.Equal(got, want) {
			t.Errorf("session %s: segments differ from one read of the file:\n got %+v\nwant %+v", id, got, want)
		}
	}
	for _, id := range archiveIDs {
		if got := e.file(e.archivePathOf(id)).State; got != "active" {
			t.Errorf("archive-only file %s state = %q, want active", id, got)
		}
	}
	if p := e.progress(); p.Total != total || p.Processed != total {
		t.Errorf("progress = %+v, want %d of %d", p, total, total)
	}
}
