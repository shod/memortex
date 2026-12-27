package claudecode

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T024
// @spec FR-020, FR-021, FR-022

// countGate is a ScopeGate that returns a fixed answer and counts the calls.
type countGate struct {
	mu       sync.Mutex
	decision GateDecision
	scope    string
	rule     string
	calls    int
}

func (g *countGate) Decide(GateFacts) (GateDecision, string, string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	return g.decision, g.scope, g.rule
}

func (g *countGate) set(d GateDecision, scope, rule string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.decision, g.scope, g.rule = d, scope, rule
}

func (g *countGate) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

const gateSession = "sess-gate"

// gateEnv is a collector env with a gate and a short session file.
func gateEnv(t *testing.T, g ScopeGate) (*collectorEnv, string, *sessionBuilder) {
	t.Helper()
	env := newEnv(t, nil)
	env.c.opts.Gate = g
	b := newSession(gateSession, fixtureCwd, fixtureStart()).
		userText("start the gate work").
		assistantText("I will start the gate work now.")
	path := env.put(demoFolder, gateSession+".jsonl", b.bytes())
	return env, path, b
}

// findFile returns the source file row of path, when the store tracks it.
func (e *collectorEnv) findFile(path string) (store.SourceFile, bool) {
	e.t.Helper()
	files, err := e.store.ListSourceFiles(e.t.Context(), e.srcID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == path {
			return f, true
		}
	}
	return store.SourceFile{}, false
}

// hasItem reports whether the session item is stored.
func (e *collectorEnv) hasItem(externalID string) (store.Item, bool) {
	e.t.Helper()
	it, err := e.store.GetItemByExternalID(e.t.Context(), e.srcID, externalID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Item{}, false
	}
	if err != nil {
		e.t.Fatalf("item %q: %v", externalID, err)
	}
	return it, true
}

// itemScope reads items.scope of one item with a raw query.
func (e *collectorEnv) itemScope(id int64) string {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var scope string
	if err := db.QueryRowContext(e.t.Context(), `SELECT scope FROM items WHERE id = ?`, id).Scan(&scope); err != nil {
		e.t.Fatalf("read scope of item %d: %v", id, err)
	}
	return scope
}

// TestGateDeferKeepsPositionAndStoresNothing: defer keeps the read position at 0 and stores
// nothing; after the gate admits, the same session is read from the start.
func TestGateDeferKeepsPositionAndStoresNothing(t *testing.T) {
	g := &countGate{decision: GateDefer}
	env, path, _ := gateEnv(t, g)
	env.syncFull()

	if g.count() == 0 {
		t.Fatal("the gate was not asked")
	}
	if _, ok := env.hasItem(gateSession); ok {
		t.Fatal("defer stored an item")
	}
	if f, ok := env.findFile(path); ok && f.ByteOffset != 0 {
		t.Fatalf("defer moved the read position to %d, want 0", f.ByteOffset)
	}

	g.set(GateAdmit, "team", "origin")
	env.syncFull()
	it, ok := env.hasItem(gateSession)
	if !ok {
		t.Fatal("the session was not read after the gate admitted it")
	}
	if got := env.itemScope(it.ID); got != "team" {
		t.Fatalf("scope = %q, want team", got)
	}
}

// TestGateSkipAdvancesPositionAndStoresNothing: skip moves the read position to the end of the
// file and stores no item, no segment.
func TestGateSkipAdvancesPositionAndStoresNothing(t *testing.T) {
	g := &countGate{decision: GateSkip}
	env, path, b := gateEnv(t, g)
	env.syncFull()

	if g.count() == 0 {
		t.Fatal("the gate was not asked")
	}
	if _, ok := env.hasItem(gateSession); ok {
		t.Fatal("skip stored an item")
	}
	f, ok := env.findFile(path)
	if !ok {
		t.Fatal("skip did not track the file: the read position was not advanced")
	}
	if want := int64(len(b.bytes())); f.ByteOffset != want {
		t.Fatalf("read position = %d, want %d (end of file)", f.ByteOffset, want)
	}
}

// TestGateSkipAfterAdmitDropsItem: a skip after an earlier admit of the same session drops the
// stored item and its rows.
func TestGateSkipAfterAdmitDropsItem(t *testing.T) {
	g := &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	env, path, b := gateEnv(t, g)
	env.syncFull()

	it, ok := env.hasItem(gateSession)
	if !ok {
		t.Fatal("admit stored no item")
	}
	if len(env.segments(it.ID)) == 0 {
		t.Fatal("admit stored no segments")
	}

	g.set(GateSkip, "", "")
	b.userText("more work after the allowlist changed").assistantText("Done with the second part.")
	if err := writeFile(path, b.bytes()); err != nil {
		t.Fatal(err)
	}
	env.syncFull()

	if _, ok := env.hasItem(gateSession); ok {
		t.Fatal("the item stayed after a skip (DropItem)")
	}
	if segs := env.segments(it.ID); len(segs) != 0 {
		t.Fatalf("segments of the dropped item = %d, want 0", len(segs))
	}
	if f, ok := env.findFile(path); !ok || f.ByteOffset != int64(len(b.bytes())) {
		t.Fatalf("after the drop the read position = %+v (tracked %v), want the end of file", f.ByteOffset, ok)
	}
}

// TestGateAdmitStoresItemAsTeam: admit stores the item with scope team.
func TestGateAdmitStoresItemAsTeam(t *testing.T) {
	g := &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	env, _, _ := gateEnv(t, g)
	env.syncFull()

	it, ok := env.hasItem(gateSession)
	if !ok {
		t.Fatal("admit stored no item")
	}
	if got := env.itemScope(it.ID); got != "team" {
		t.Fatalf("scope = %q, want team", got)
	}
}

// TestGateAskedBeforeEveryWrite: a collector must ask the gate before it writes. The gate says
// skip, so a collector that ignores it stores an item and this test fails.
func TestGateAskedBeforeEveryWrite(t *testing.T) {
	g := &countGate{decision: GateSkip}
	env, _, _ := gateEnv(t, g)
	env.put(demoFolder, "sess-gate-2.jsonl", newSession("sess-gate-2", fixtureCwd, fixtureStart()).
		userText("second session").assistantText("Second answer.").bytes())
	env.syncFull()

	if g.count() < 2 {
		t.Fatalf("gate calls = %d, want one per session (2)", g.count())
	}
	for _, id := range []string{gateSession, "sess-gate-2"} {
		if _, ok := env.hasItem(id); ok {
			t.Fatalf("a collector wrote %q without the gate", id)
		}
	}
}

// TestGateNilKeepsNormalMode: a nil gate keeps the behavior of feature 030.
func TestGateNilKeepsNormalMode(t *testing.T) {
	env, _, _ := gateEnv(t, nil)
	env.syncFull()

	it, ok := env.hasItem(gateSession)
	if !ok {
		t.Fatal("a nil gate stored no item")
	}
	if got := env.itemScope(it.ID); got != "personal" {
		t.Fatalf("scope = %q, want personal", got)
	}
}

// TestGateSkippedSessionStaysSkipped: pass 1 is skipped (personal repository); pass 2 has only
// team facts and the gate admits. The session must not become a team item, and the gate is
// not asked again while the skipped mark is set (FR-019, research R6).
//
// @created-by phase-5-review
func TestGateSkippedSessionStaysSkipped(t *testing.T) {
	g := &countGate{decision: GateSkip}
	env, path, b := gateEnv(t, g)
	env.syncFull()
	asked := g.count()
	if asked == 0 {
		t.Fatal("the gate was not asked on pass 1")
	}
	if f, ok := env.findFile(path); !ok || f.State != store.SourceFileSkipped {
		t.Fatalf("file row after the skip = %+v (tracked %v), want state %q", f, ok, store.SourceFileSkipped)
	}

	g.set(GateAdmit, "team", "origin")
	b.userText("later work in the team repository").assistantText("Done in the team repository.")
	if err := writeFile(path, b.bytes()); err != nil {
		t.Fatal(err)
	}
	env.syncFull()

	if _, ok := env.hasItem(gateSession); ok {
		t.Fatal("a skipped session was admitted on a later pass")
	}
	if g.count() != asked {
		t.Fatalf("gate calls = %d, want %d: the skipped mark must stop the question", g.count(), asked)
	}
}

// TestGateAdmitSkipAdmitStaysSkipped: admit, then skip (the item is dropped), then admit again.
// The session stays skipped.
//
// @created-by phase-5-review
func TestGateAdmitSkipAdmitStaysSkipped(t *testing.T) {
	g := &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	env, path, b := gateEnv(t, g)
	env.syncFull()
	if _, ok := env.hasItem(gateSession); !ok {
		t.Fatal("admit stored no item")
	}

	g.set(GateSkip, "", "")
	b.userText("work after the allowlist changed").assistantText("Second part done.")
	if err := writeFile(path, b.bytes()); err != nil {
		t.Fatal(err)
	}
	env.syncFull()
	if _, ok := env.hasItem(gateSession); ok {
		t.Fatal("the item stayed after the skip")
	}

	g.set(GateAdmit, "team", "origin")
	b.userText("third part in a team repository").assistantText("Third part done.")
	if err := writeFile(path, b.bytes()); err != nil {
		t.Fatal(err)
	}
	env.syncFull()
	if _, ok := env.hasItem(gateSession); ok {
		t.Fatal("a dropped session was admitted again")
	}
}

// mirrorGateEnv has the same session in two roots (primary and copy), admitted by the gate.
func mirrorGateEnv(t *testing.T) (e *collectorEnv, g *countGate, p1, p2 string, b *sessionBuilder) {
	t.Helper()
	second := filepath.Join(t.TempDir(), "projects2")
	g = &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	e = newEnv(t, func(c *Config) { c.Roots = append(c.Roots, second) })
	e.c.opts.Gate = g
	b = newSession(gateSession, fixtureCwd, fixtureStart()).
		userText("start the gate work").
		assistantText("I will start the gate work now.")
	p1 = e.put(demoFolder, gateSession+".jsonl", b.bytes())
	p2 = filepath.Join(second, demoFolder, gateSession+".jsonl")
	if err := writeFile(p2, b.bytes()); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if _, ok := e.hasItem(gateSession); !ok {
		t.Fatal("setup: admit stored no item")
	}
	if f1, f2 := e.file(p1), e.file(p2); f1.ID > f2.ID {
		t.Fatalf("setup: the first root file must be the primary: ids %d, %d", f1.ID, f2.ID)
	}
	return e, g, p1, p2, b
}

// TestGateSkipMarksMirrorCopy: admit, then skip on the primary file. The copy in the second root
// gets the skipped mark too. Later team-only lines in the copy must not admit the session again.
//
// @created-by phase-5-review
// @spec FR-019, FR-021
func TestGateSkipMarksMirrorCopy(t *testing.T) {
	e, g, p1, p2, b := mirrorGateEnv(t)

	g.set(GateSkip, "", "")
	b.userText("work after the allowlist changed").assistantText("Second part done.")
	if err := writeFile(p1, b.bytes()); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if _, ok := e.hasItem(gateSession); ok {
		t.Fatal("the item stayed after the skip")
	}
	if got := e.file(p2).State; got != store.SourceFileSkipped {
		t.Fatalf("copy state = %q, want %q", got, store.SourceFileSkipped)
	}

	g.set(GateAdmit, "team", "origin")
	asked := g.count()
	if err := writeFile(p2, b.userText("team-only lines in the copy").assistantText("Done.").bytes()); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if _, ok := e.hasItem(gateSession); ok {
		t.Fatal("the copy admitted a skipped session on its team-only lines")
	}
	if g.count() != asked {
		t.Fatalf("gate calls = %d, want %d: the skipped mark must stop the question", g.count(), asked)
	}
}

// TestGateSkippedSessionBlocksNewFile: after a skip, a new file with the same session ID (here
// in a second root, starting in the middle of the dialog) is skipped without asking the gate.
//
// @created-by phase-5-review
// @spec FR-019
func TestGateSkippedSessionBlocksNewFile(t *testing.T) {
	second := filepath.Join(t.TempDir(), "projects2")
	g := &countGate{decision: GateSkip}
	e := newEnv(t, func(c *Config) { c.Roots = append(c.Roots, second) })
	e.c.opts.Gate = g
	b := newSession(gateSession, fixtureCwd, fixtureStart()).
		userText("start the gate work").assistantText("I will start the gate work now.")
	e.put(demoFolder, gateSession+".jsonl", b.bytes())
	e.syncFull()
	asked := g.count()
	if asked == 0 {
		t.Fatal("the gate was not asked")
	}

	g.set(GateAdmit, "team", "origin")
	p2 := filepath.Join(second, demoFolder, gateSession+".jsonl")
	late := newSession(gateSession, fixtureCwd, fixtureStart()).
		userText("late lines in a team repository").assistantText("Done.")
	if err := writeFile(p2, late.bytes()); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if _, ok := e.hasItem(gateSession); ok {
		t.Fatal("a new file of a skipped session was admitted")
	}
	if g.count() != asked {
		t.Fatalf("gate calls = %d, want %d: the skipped session must stop the question", g.count(), asked)
	}
}

// TestDropQueuedCloses: the closes of a dropped item leave the list; the others stay in order.
//
// @created-by phase-5-review
func TestDropQueuedCloses(t *testing.T) {
	closes := []store.SegmentClose{{SegmentID: 1}, {SegmentID: 2}, {SegmentID: 3}}
	got, items := dropQueuedCloses(closes, []int64{10, 20, 10}, 10)
	if len(got) != 1 || got[0].SegmentID != 2 || len(items) != 1 || items[0] != 20 {
		t.Fatalf("closes = %+v, items = %v, want only segment 2 of item 20", got, items)
	}
}

// idleRunEnv stores the night run under an admitting gate and returns the env, the gate, the
// item and the time at which the idle close is due.
func idleRunEnv(t *testing.T) (*collectorEnv, *countGate, store.Item, time.Time) {
	t.Helper()
	g := &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	e := newEnv(t, nil)
	e.c.opts.Gate = g
	e.lowFilter()
	path := e.put(demoFolder, "sess-night.jsonl", readFixture(t, "run_night.jsonl"))
	e.setNow(runStart()) // before the last line: no idle close in the first pass
	e.syncFull()
	it := e.item("sess-night")
	if segs := e.segments(it.ID); len(segs) != 1 || segs[0].Status != "open" {
		t.Fatalf("setup: segments = %+v, want one open segment", viewSegments(segs))
	}
	last := e.file(path).LastLineAt
	if last == nil {
		t.Fatal("source file has no last_line_at")
	}
	return e, g, it, last.Add(31 * time.Minute)
}

// TestGateIdleRunAsksGate: the idle close of a run segment asks the gate. Defer writes nothing
// and keeps the segment open; skip drops the item and marks the file; admit writes the run.
//
// @created-by phase-5-review
// @spec FR-020, FR-021
func TestGateIdleRunAsksGate(t *testing.T) {
	t.Run("defer keeps the segment open", func(t *testing.T) {
		e, g, it, idleAt := idleRunEnv(t)
		g.set(GateDefer, "", "")
		before := g.count()
		e.setNow(idleAt)
		e.syncFull()
		if g.count() == before {
			t.Fatal("the idle close did not ask the gate")
		}
		segs := e.segments(it.ID)
		if len(segs) != 1 || segs[0].Status != "open" || segs[0].Kind == kindRun {
			t.Fatalf("segments after defer = %+v, want the same open segment", viewSegments(segs))
		}
	})
	t.Run("skip drops the item and marks the file", func(t *testing.T) {
		e, g, it, idleAt := idleRunEnv(t)
		g.set(GateSkip, "", "")
		e.setNow(idleAt)
		e.syncFull()
		if _, ok := e.hasItem("sess-night"); ok {
			t.Fatal("the item stayed after a skip at the idle close")
		}
		if segs := e.segments(it.ID); len(segs) != 0 {
			t.Fatalf("segments after skip = %+v, want none", viewSegments(segs))
		}
		var marked bool
		files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			marked = marked || f.State == store.SourceFileSkipped
		}
		if !marked {
			t.Fatal("no file row has the skipped mark")
		}
	})
	t.Run("admit writes the run as team", func(t *testing.T) {
		e, g, it, idleAt := idleRunEnv(t)
		before := g.count()
		e.setNow(idleAt)
		e.syncFull()
		if g.count() == before {
			t.Fatal("the idle close did not ask the gate")
		}
		segs := e.segments(it.ID)
		if len(segs) != 1 || segs[0].Kind != kindRun || segs[0].Status != "pending" {
			t.Fatalf("segments after admit = %+v, want one pending run", viewSegments(segs))
		}
		if got := e.itemScope(it.ID); got != "team" {
			t.Fatalf("scope = %q, want team", got)
		}
	})
}
