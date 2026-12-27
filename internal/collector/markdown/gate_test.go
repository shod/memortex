package markdown

import (
	"os"
	"sync"
	"testing"
	"time"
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

// gateRoot makes a short temp folder with one note.
func gateRoot(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	writeFile(t, root, "note.md", "# Note\n\nFirst text of the note.\n")
	return root
}

// itemScope reads items.scope of one item with a raw query.
func (e *mdEnv) itemScope(t *testing.T, id int64) string {
	t.Helper()
	var scope string
	if err := e.db.QueryRowContext(t.Context(), `SELECT scope FROM items WHERE id = ?`, id).Scan(&scope); err != nil {
		t.Fatalf("read scope of item %d: %v", id, err)
	}
	return scope
}

// hasSourceFile reports whether the store tracks the file (the read position is kept).
func (e *mdEnv) hasSourceFile(t *testing.T, path string) bool {
	t.Helper()
	files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}
	for _, f := range files {
		if f.Path == path {
			return true
		}
	}
	return false
}

func gateCollector(t *testing.T, env *mdEnv, root string, g ScopeGate) *Collector {
	t.Helper()
	return env.newCollector(t, root, basicConfig(), func(o *Options) { o.Gate = g })
}

// TestGateDeferKeepsPositionAndStoresNothing: defer stores no item and no file row, so the next
// pass reads the file again; after the gate admits, the item appears.
func TestGateDeferKeepsPositionAndStoresNothing(t *testing.T) {
	root := gateRoot(t)
	env := newMDEnv(t)
	g := &countGate{decision: GateDefer}
	c := gateCollector(t, env, root, g)
	syncFull(t, c)

	if g.count() == 0 {
		t.Fatal("the gate was not asked")
	}
	if n := len(env.items(t)); n != 0 {
		t.Fatalf("items after defer = %d, want 0", n)
	}
	if env.hasSourceFile(t, "note.md") {
		t.Fatal("defer stored a source file row; the read position must stay")
	}

	g.set(GateAdmit, "team", "origin")
	syncFull(t, c)
	if it, ok := env.items(t)["note.md"]; !ok {
		t.Fatal("the file was not read after the gate admitted it")
	} else if got := env.itemScope(t, it.ID); got != "team" {
		t.Fatalf("scope = %q, want team", got)
	}
}

// TestGateSkipAdvancesPositionAndStoresNothing: skip stores no item but tracks the file, so the
// file is not read again while it is unchanged.
func TestGateSkipAdvancesPositionAndStoresNothing(t *testing.T) {
	root := gateRoot(t)
	env := newMDEnv(t)
	g := &countGate{decision: GateSkip}
	c := gateCollector(t, env, root, g)
	syncFull(t, c)

	if g.count() == 0 {
		t.Fatal("the gate was not asked")
	}
	if n := len(env.items(t)); n != 0 {
		t.Fatalf("items after skip = %d, want 0", n)
	}
	if !env.hasSourceFile(t, "note.md") {
		t.Fatal("skip did not advance the read position (no source file row)")
	}
	asked := g.count()
	syncFull(t, c)
	if g.count() != asked {
		t.Fatalf("an unchanged skipped file was read again: gate calls %d -> %d", asked, g.count())
	}
}

// TestGateSkipAfterAdmitDropsItem: a skip after an earlier admit of the same file drops the
// stored item and its rows.
func TestGateSkipAfterAdmitDropsItem(t *testing.T) {
	root := gateRoot(t)
	env := newMDEnv(t)
	g := &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	c := gateCollector(t, env, root, g)
	syncFull(t, c)

	it, ok := env.items(t)["note.md"]
	if !ok {
		t.Fatal("admit stored no item")
	}
	if len(env.segments(t, it.ID)) == 0 {
		t.Fatal("admit stored no segments")
	}

	g.set(GateSkip, "", "")
	writeFile(t, root, "note.md", "# Note\n\nChanged and longer text of the note.\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(root+"/note.md", later, later); err != nil {
		t.Fatal(err)
	}
	syncFull(t, c)

	if n := len(env.items(t)); n != 0 {
		t.Fatalf("items after skip = %d, want 0 (DropItem)", n)
	}
	if segs := env.segments(t, it.ID); len(segs) != 0 {
		t.Fatalf("segments of the dropped item = %d, want 0", len(segs))
	}
}

// TestGateAdmitStoresItemAsTeam: admit stores the item with scope team.
func TestGateAdmitStoresItemAsTeam(t *testing.T) {
	root := gateRoot(t)
	env := newMDEnv(t)
	g := &countGate{decision: GateAdmit, scope: "team", rule: "origin"}
	c := gateCollector(t, env, root, g)
	syncFull(t, c)

	it, ok := env.items(t)["note.md"]
	if !ok {
		t.Fatal("admit stored no item")
	}
	if got := env.itemScope(t, it.ID); got != "team" {
		t.Fatalf("scope = %q, want team", got)
	}
}

// TestGateAskedBeforeEveryWrite: a collector must ask the gate before it writes. The gate says
// skip, so a collector that ignores it stores an item and this test fails.
func TestGateAskedBeforeEveryWrite(t *testing.T) {
	root := gateRoot(t)
	writeFile(t, root, "other.md", "# Other\n\nSecond file.\n")
	env := newMDEnv(t)
	g := &countGate{decision: GateSkip}
	c := gateCollector(t, env, root, g)
	syncFull(t, c)

	if g.count() < 2 {
		t.Fatalf("gate calls = %d, want one per file (2)", g.count())
	}
	if items := env.items(t); len(items) != 0 {
		t.Fatalf("a collector wrote without the gate: items %v", itemKeys(items))
	}
}

// TestGateNilKeepsNormalMode: a nil gate keeps the behavior of feature 030.
func TestGateNilKeepsNormalMode(t *testing.T) {
	root := gateRoot(t)
	env := newMDEnv(t)
	c := gateCollector(t, env, root, nil)
	syncFull(t, c)

	it, ok := env.items(t)["note.md"]
	if !ok {
		t.Fatal("a nil gate stored no item")
	}
	if got := env.itemScope(t, it.ID); got != "personal" {
		t.Fatalf("scope = %q, want personal", got)
	}
}
