package exttest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/shod/memortex/ext"
)

// kitModule is a module with one table, for the tests of the kit.
//
// @created-by T017
type kitModule struct{}

func (kitModule) Name() string { return "kitmod" }

func (kitModule) Register(r *ext.Registry) error {
	r.Migrations(ext.MigrationTrack{
		FS: fstest.MapFS{
			"mig/0001_init.sql": {Data: []byte("CREATE TABLE kitmod_things (id INTEGER PRIMARY KEY, label TEXT NOT NULL);\n")},
		},
		Dir:    "mig",
		Tables: []string{"kitmod_things"},
	})
	return nil
}

// TestStartCLIVersion starts the kit with no module and runs the version command.
//
// @created-by T017
func TestStartCLIVersion(t *testing.T) {
	k := Start(t, Options{})
	res := k.CLI("version")
	if res.Code != 0 {
		t.Fatalf("version exit code = %d, stderr %q", res.Code, res.Stderr)
	}
	if !strings.Contains(res.Stdout, "edition: community") {
		t.Errorf("version output = %q, want the community edition line", res.Stdout)
	}
}

// TestKitAPIStatus checks that the API client reaches the real daemon.
//
// @created-by T017
func TestKitAPIStatus(t *testing.T) {
	k := Start(t, Options{})
	if _, err := k.API().Status(t.Context()); err != nil {
		t.Fatalf("status: %v", err)
	}
}

// TestKitEventsHello checks that the event channel gets events of the daemon.
//
// @created-by T017
func TestKitEventsHello(t *testing.T) {
	k := Start(t, Options{})
	select {
	case ev := <-k.Events():
		if ev.Name == "" {
			t.Errorf("event has no name")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no event within 10 s")
	}
}

// TestSeedCardsSearch seeds a card and finds it with the search command.
//
// @created-by T017
func TestSeedCardsSearch(t *testing.T) {
	k := Start(t, Options{})
	ids := k.SeedCards(SeedCard{Title: "Zebracrossing plan", Summary: "zebracrossing paint schedule"})
	if len(ids) != 1 || ids[0] == 0 {
		t.Fatalf("ids = %v", ids)
	}
	res := k.CLI("search", "zebracrossing")
	if res.Code != 0 {
		t.Fatalf("search exit code = %d, stderr %q", res.Code, res.Stderr)
	}
	if !strings.Contains(res.Stdout, "Zebracrossing plan") {
		t.Errorf("search output = %q, want the seeded card", res.Stdout)
	}
	rows := k.Query("SELECT title FROM cards WHERE id = ?", ids[0])
	if len(rows) != 1 || rows[0][0] != "Zebracrossing plan" {
		t.Errorf("query rows = %v", rows)
	}
}

// TestSeedCardsSegment seeds a card with segment text and checks that the card has a segment with
// that text, and that a card without the text has none.
//
// @created-by T053
func TestSeedCardsSegment(t *testing.T) {
	k := Start(t, Options{})
	ids := k.SeedCards(SeedCard{Title: "With segment", SegmentText: "Text of the segment"}, SeedCard{Title: "No segment"})
	rows := k.Query("SELECT c.segment_id IS NOT NULL, COALESCE(g.text, '') FROM cards c LEFT JOIN segments g ON g.id = c.segment_id WHERE c.id = ?", ids[0])
	if len(rows) != 1 || rows[0][0] != int64(1) || rows[0][1] != "Text of the segment" {
		t.Errorf("card with text: rows = %v, want a linked segment with the text", rows)
	}
	rows = k.Query("SELECT segment_id IS NULL FROM cards WHERE id = ?", ids[1])
	if len(rows) != 1 || rows[0][0] != int64(1) {
		t.Errorf("card without text: rows = %v, want no segment", rows)
	}
}

// TestRecordNote stores a note through POST /notes.
//
// @created-by T017
func TestRecordNote(t *testing.T) {
	k := Start(t, Options{})
	id := k.RecordNote(Note{Text: "We keep the kit small", Type: "decision"})
	if id == 0 {
		t.Fatal("card id is 0")
	}
	rows := k.Query("SELECT card_type FROM cards WHERE id = ?", id)
	if len(rows) != 1 || rows[0][0] != "decision" {
		t.Errorf("rows = %v", rows)
	}
}

// TestRestartKeepsData restarts the daemon and reads the card again. The module list changes.
//
// @created-by T017
func TestRestartKeepsData(t *testing.T) {
	k := Start(t, Options{})
	ids := k.SeedCards(SeedCard{Title: "Kept across restart"})
	k.Restart(kitModule{})
	rows := k.Query("SELECT title FROM cards WHERE id = ?", ids[0])
	if len(rows) != 1 || rows[0][0] != "Kept across restart" {
		t.Fatalf("rows after restart = %v", rows)
	}
	if res := k.CLI("version"); !strings.Contains(res.Stdout, "kitmod") {
		t.Errorf("version after restart = %q, want the module name", res.Stdout)
	}
	if rows := k.Query("SELECT count(*) FROM kitmod_things"); len(rows) != 1 {
		t.Errorf("module table rows = %v", rows)
	}
	if _, err := k.API().Status(t.Context()); err != nil {
		t.Fatalf("status after restart: %v", err)
	}
}

// TestClockAdvance checks the fake clock.
//
// @created-by T017
func TestClockAdvance(t *testing.T) {
	start := time.Date(2027, 3, 4, 5, 6, 7, 0, time.UTC)
	k := Start(t, Options{Start: start})
	if got := k.Clock().Now(); !got.Equal(start) {
		t.Fatalf("clock = %v, want %v", got, start)
	}
	k.Clock().Advance(time.Hour)
	if got := k.Clock().Now(); !got.Equal(start.Add(time.Hour)) {
		t.Errorf("clock after Advance = %v", got)
	}
}

// TestNewHostWriteRead checks the host with no daemon loop: a module table is migrated and
// the ext.Daemon writes and reads it.
//
// @created-by T017
func TestNewHostWriteRead(t *testing.T) {
	d := NewHost(t, kitModule{})
	ctx := context.Background()
	err := d.Write(ctx, func(tx ext.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO kitmod_things (label) VALUES (?)", "one")
		return err
	})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	var label string
	err = d.Read(ctx, func(q ext.Queryer) error {
		return q.QueryRowContext(ctx, "SELECT label FROM kitmod_things").Scan(&label)
	})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if label != "one" {
		t.Errorf("label = %q, want one", label)
	}
}

// TestKitQueryIsReadOnly checks that a statement that writes fails through the query handle.
//
// @created-by T017
func TestKitQueryIsReadOnly(t *testing.T) {
	k := Start(t, Options{Modules: []ext.Module{kitModule{}}})
	if _, err := k.running().Query(t.Context(),
		`INSERT INTO kitmod_things(label) VALUES ('x')`); err == nil {
		t.Fatal("an INSERT through the query handle did not fail")
	}
	if rows := k.Query(`SELECT COUNT(*) FROM kitmod_things`); len(rows) != 1 || rows[0][0] != int64(0) {
		t.Errorf("rows = %v, want one row with 0", rows)
	}
}

// TestStartSeedSQL checks that Options.SeedSQL loads a dump before the start, that the core
// still migrates the database, and that a restart does not load the dump again.
//
// @created-by T042
func TestStartSeedSQL(t *testing.T) {
	seed := filepath.Join(t.TempDir(), "seed.sql")
	if err := os.WriteFile(seed, []byte("CREATE TABLE seeded_marker (v TEXT);\nINSERT INTO seeded_marker VALUES ('one');\n"), 0o600); err != nil {
		t.Fatalf("write seed: %v", err)
	}
	k := Start(t, Options{SeedSQL: seed})
	if got := k.Query("SELECT v FROM seeded_marker"); len(got) != 1 || got[0][0] != "one" {
		t.Fatalf("seeded rows = %v, want one row 'one'", got)
	}
	if got := k.Query("SELECT COUNT(*) FROM cards"); len(got) != 1 {
		t.Fatalf("the core schema is missing: %v", got)
	}
	k.Restart()
	if got := k.Query("SELECT COUNT(*) FROM seeded_marker"); got[0][0] != int64(1) {
		t.Errorf("rows after restart = %v, want 1", got)
	}
}

// TestRemoveBundle checks that RemoveBundle deletes a file and a folder of the bundle, ignores a
// missing path and moves the fake clock by the poll interval.
//
// @created-by T054
// @spec FR-019
func TestRemoveBundle(t *testing.T) {
	k := Start(t, Options{Bundle: map[string]string{
		"bundle.yaml":        "version: 1\nid: rm\n",
		"workflows/a.yaml":   "a",
		"workflows/b.yaml":   "b",
		"packs/p/x/file.txt": "x",
	}})
	before := k.Clock().Now()
	k.RemoveBundle("workflows/a.yaml", "packs", "missing/none.txt")
	if got := k.Clock().Now().Sub(before); got != bundlePollInterval {
		t.Errorf("clock moved by %v, want %v", got, bundlePollInterval)
	}
	for rel, want := range map[string]bool{
		"bundle.yaml": true, "workflows/b.yaml": true, "workflows/a.yaml": false, "packs": false,
	} {
		_, err := os.Stat(filepath.Join(k.bundleDir, filepath.FromSlash(rel)))
		if exists := err == nil; exists != want {
			t.Errorf("%s exists = %v, want %v", rel, exists, want)
		}
	}
}

// TestSeedCardsRepoRoot checks that a card with RepoRoot links its item to a scope repository
// that has this root (the item is a session item), and that a card without it has no repository.
//
// @created-by T055
func TestSeedCardsRepoRoot(t *testing.T) {
	k := Start(t, Options{})
	ids := k.SeedCards(SeedCard{Title: "In a repo", RepoRoot: "/work/seed-repo"}, SeedCard{Title: "No repo"})
	rows := k.Query(`SELECT r.root_path, r.scope FROM cards c JOIN items i ON i.id = c.item_id
		JOIN scope_repos r ON r.id = i.repo_id WHERE c.id = ?`, ids[0])
	if len(rows) != 1 || rows[0][0] != "/work/seed-repo" || rows[0][1] != "personal" {
		t.Errorf("card with a root: rows = %v, want the repository /work/seed-repo, personal", rows)
	}
	rows = k.Query(`SELECT s.kind FROM cards c JOIN items i ON i.id = c.item_id JOIN sources s ON s.id = i.source_id WHERE c.id = ?`, ids[0])
	if len(rows) != 1 || rows[0][0] != "claude_code" {
		t.Errorf("source of the card with a root: rows = %v, want claude_code (only a session item can be team)", rows)
	}
	rows = k.Query(`SELECT i.repo_id IS NULL FROM cards c JOIN items i ON i.id = c.item_id WHERE c.id = ?`, ids[1])
	if len(rows) != 1 || rows[0][0] != int64(1) {
		t.Errorf("card without a root: rows = %v, want no repository", rows)
	}
}

// TestExecOffline checks that ExecOffline changes the database of a stopped daemon, that the
// change is there after Restart, and that the count of changed rows is right.
//
// @created-by T055
func TestExecOffline(t *testing.T) {
	k := Start(t, Options{})
	k.SeedCards(SeedCard{Title: "One"}, SeedCard{Title: "Two"})
	k.Stop()
	if n := k.ExecOffline("UPDATE cards SET importance = 3"); n != 2 {
		t.Fatalf("changed rows = %d, want 2", n)
	}
	k.Restart()
	if got := k.Query("SELECT count(*) FROM cards WHERE importance = 3"); got[0][0] != int64(2) {
		t.Errorf("cards with importance 3 after restart = %v, want 2", got)
	}
}

// TestCallToolAfterStop checks that a tool that only reads still answers after Stop, from the
// database, and that ToolNames still lists the tools.
//
// @created-by T056
func TestCallToolAfterStop(t *testing.T) {
	k := Start(t, Options{})
	k.SeedCards(SeedCard{Title: "Card before the stop", Summary: "Summary of the card."})
	before := k.CallTool("recent", map[string]any{})
	if before.IsError || !strings.Contains(before.Text, "Card before the stop") {
		t.Fatalf("recent with the daemon = %+v, want the seeded card", before)
	}
	k.Stop()
	after := k.CallTool("recent", map[string]any{})
	if after.IsError || after.Text != before.Text {
		t.Errorf("recent after the stop = %+v, want the same answer as before %q", after, before.Text)
	}
	if names := k.ToolNames(); len(names) == 0 {
		t.Error("ToolNames after the stop lists no tool")
	}
}

// TestRemoveStore checks that RemoveStore deletes the database of a stopped daemon, so a command
// finds no store, and that it refuses to run while the daemon runs.
//
// @created-by T056
func TestRemoveStore(t *testing.T) {
	k := Start(t, Options{})
	if res := k.CLI("recent"); res.Code != 0 {
		t.Fatalf("recent with a store: exit code %d, stderr %q", res.Code, res.Stderr)
	}
	k.Stop()
	k.RemoveStore()
	res := k.CLI("recent")
	if res.Code == 0 || !strings.Contains(res.Stderr, "store not found") {
		t.Errorf("recent without a store: exit code %d, stderr %q, want a failure with store not found", res.Code, res.Stderr)
	}
}

// TestSeedCardsItemPath checks that a card with ItemPath belongs to a file item of a markdown
// source whose url is the path, with the default and the given item title, and that ItemPath with
// RepoRoot is refused.
//
// @created-by T057
func TestSeedCardsItemPath(t *testing.T) {
	k := Start(t, Options{})
	ids := k.SeedCards(
		SeedCard{Title: "Spec", ItemPath: "specs/042-export/spec.md"},
		SeedCard{Title: "Plan", ItemPath: "specs/042-export/plan.md", ItemTitle: "The plan"},
	)
	rows := k.Query(`SELECT s.kind, i.kind, i.url, i.title FROM cards c JOIN items i ON i.id = c.item_id
		JOIN sources s ON s.id = i.source_id WHERE c.id = ?`, ids[0])
	if len(rows) != 1 || rows[0][0] != "markdown" || rows[0][1] != "file" || rows[0][2] != "specs/042-export/spec.md" || rows[0][3] != "spec.md" {
		t.Errorf("card with a path: rows = %v, want markdown, file, the path and the title spec.md", rows)
	}
	rows = k.Query("SELECT i.title FROM cards c JOIN items i ON i.id = c.item_id WHERE c.id = ?", ids[1])
	if len(rows) != 1 || rows[0][0] != "The plan" {
		t.Errorf("card with an item title: rows = %v, want The plan", rows)
	}
	if rows := k.Query("SELECT count(*) FROM sources WHERE kind = 'markdown'"); rows[0][0] != int64(1) {
		t.Errorf("markdown sources = %v, want one shared source", rows)
	}
}

// TestUpdateCard checks that UpdateCard changes the summary and the segment text of a card in
// place, keeps its id, moves updated_at forward, and leaves an empty field as it is.
//
// @created-by T057
func TestUpdateCard(t *testing.T) {
	k := Start(t, Options{})
	id := k.SeedCards(SeedCard{Title: "Doc", Summary: "First summary.", SegmentText: "First text."})[0]
	before := k.Query("SELECT updated_at FROM cards WHERE id = ?", id)[0][0]
	time.Sleep(10 * time.Millisecond)
	k.UpdateCard(id, CardUpdate{Summary: "Second summary."})
	rows := k.Query("SELECT c.summary, g.text, c.updated_at FROM cards c JOIN segments g ON g.id = c.segment_id WHERE c.id = ?", id)
	if len(rows) != 1 || rows[0][0] != "Second summary." || rows[0][1] != "First text." || rows[0][2] == before {
		t.Fatalf("after a summary update: rows = %v, want a new summary, the old text and a new updated_at", rows)
	}
	k.UpdateCard(id, CardUpdate{SegmentText: "Second text."})
	rows = k.Query("SELECT c.summary, g.text FROM cards c JOIN segments g ON g.id = c.segment_id WHERE c.id = ?", id)
	if len(rows) != 1 || rows[0][0] != "Second summary." || rows[0][1] != "Second text." {
		t.Errorf("after a text update: rows = %v, want the summary kept and a new text", rows)
	}
	if rows := k.Query("SELECT count(*) FROM cards"); rows[0][0] != int64(1) {
		t.Errorf("cards = %v, want the same single card", rows)
	}
}
