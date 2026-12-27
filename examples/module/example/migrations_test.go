package example_test

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// indexModule is a test module whose only step creates an index on a core table.
type indexModule struct{}

func (indexModule) Name() string { return "badindex" }

func (indexModule) Register(r *ext.Registry) error {
	files := fstest.MapFS{
		"steps/0001_cards_index.sql": &fstest.MapFile{Data: []byte("CREATE INDEX bad_cards_idx ON cards(title);")},
	}
	r.Migrations(ext.MigrationTrack{FS: files, Dir: "steps"})
	return nil
}

// TestMigrationTrackAppliesOnceAndSurvivesRestart checks that the two steps create the table
// and that a restart runs no step again.
//
// @created-by T019
// @spec FR-026b
func TestMigrationTrackAppliesOnceAndSurvivesRestart(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})

	tables := kit.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'example_notes'`)
	if len(tables) != 1 {
		t.Fatalf("example_notes tables = %v, want 1", tables)
	}
	fks := kit.Query(`SELECT "table" FROM pragma_foreign_key_list('example_notes')`)
	if len(fks) != 1 || fks[0][0] != "cards" {
		t.Fatalf("example_notes foreign keys = %v, want one to cards", fks)
	}
	const q = `SELECT version, name, applied_at FROM module_migrations WHERE module = 'example' ORDER BY version`
	before := kit.Query(q)
	if len(before) != 2 {
		t.Fatalf("module_migrations rows = %v, want 2", before)
	}

	kit.Restart(example.New())

	after := kit.Query(q)
	if len(after) != 2 {
		t.Fatalf("module_migrations rows after restart = %v, want 2", after)
	}
	for i := range before {
		for j := range before[i] {
			if before[i][j] != after[i][j] {
				t.Fatalf("row %d changed on restart: %v -> %v", i, before[i], after[i])
			}
		}
	}
}

// TestMigrationStepOnCoreTableStopsStart checks that a step that changes a core table stops
// the start, and that the error names the module and the step.
//
// @created-by T019
// @spec FR-026b
func TestMigrationStepOnCoreTableStopsStart(t *testing.T) {
	kit, err := exttest.TryStart(t, exttest.Options{Modules: []ext.Module{indexModule{}}})
	if err == nil {
		t.Fatalf("start succeeded (kit %v), want an error", kit)
	}
	for _, want := range []string{"badindex", "0001_cards_index.sql"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}
}
