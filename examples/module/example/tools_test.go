package example_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// teamCeilingConfig defines a client profile whose scope ceiling is team.
const teamCeilingConfig = "[mcp.profiles.team_only]\nmax_scope = \"team\"\ndefault_scope = \"team\"\n"

// toolCount reads the count that example_count answers.
func toolCount(t *testing.T, ans exttest.ToolAnswer) int {
	t.Helper()
	if ans.IsError {
		t.Fatalf("example_count failed: %s", ans.Text)
	}
	var out struct {
		Count int    `json:"count"`
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal([]byte(ans.Text), &out); err != nil {
		t.Fatalf("example_count answer %q: %v", ans.Text, err)
	}
	return out.Count
}

// TestReadToolAnswersFromReadOnlyDatabase checks that example_count is in the tool list and
// reads the notes that the write tool stored.
//
// @created-by T020
// @spec FR-006
func TestReadToolAnswersFromReadOnlyDatabase(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	names := kit.ToolNames()
	for _, want := range []string{"example_count", "example_add"} {
		if !slices.Contains(names, want) {
			t.Fatalf("tool list = %v, want %q in it", names, want)
		}
	}

	ids := kit.SeedCards(exttest.SeedCard{Title: "first"}, exttest.SeedCard{Title: "second"})
	for i, id := range ids {
		ans := kit.CallTool("example_add", map[string]any{"card_id": id, "text": "note " + string(rune('a'+i))})
		if ans.IsError {
			t.Fatalf("example_add: %s", ans.Text)
		}
	}
	if got := toolCount(t, kit.CallTool("example_count", nil)); got != 2 {
		t.Fatalf("example_count = %d, want 2", got)
	}
}

// TestToolScopeCeiling checks that the tool resolves its scope through the core: a scope
// outside the ceiling gives the core ceiling error, and a wider scope is cut to the ceiling.
//
// @created-by T020
// @spec FR-006
func TestToolScopeCeiling(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{
		Modules: []ext.Module{example.New()}, Config: teamCeilingConfig,
	})
	ids := kit.SeedCards(exttest.SeedCard{Title: "personal card"})
	if ans := kit.CallTool("example_add", map[string]any{"card_id": ids[0], "text": "mine"}); ans.IsError {
		t.Fatalf("example_add: %s", ans.Text)
	}
	prof := exttest.WithProfile("team_only")

	ans := kit.CallTool("example_count", map[string]any{"scope": "personal"}, prof)
	if !ans.IsError || ans.Text != "scope personal is outside the ceiling team of this client" {
		t.Fatalf("scope personal = %+v, want the core ceiling error", ans)
	}
	// A wider scope is cut to the ceiling: the personal card is not counted.
	if got := toolCount(t, kit.CallTool("example_count", map[string]any{"scope": "all"}, prof)); got != 0 {
		t.Fatalf("count under the team ceiling = %d, want 0", got)
	}
	if got := toolCount(t, kit.CallTool("example_count", nil)); got != 1 {
		t.Fatalf("count without a profile = %d, want 1", got)
	}
}

// TestWriteToolWritesThroughModuleRoute checks that example_add reaches the daemon through the
// route of the module and that a bad argument gives a tool error.
//
// @created-by T020
// @spec FR-006
func TestWriteToolWritesThroughModuleRoute(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})

	ans := kit.CallTool("example_add", map[string]any{"card_id": ids[0], "text": "written"})
	if ans.IsError {
		t.Fatalf("example_add: %s", ans.Text)
	}
	rows := kit.Query(`SELECT card_id, text FROM example_notes`)
	if len(rows) != 1 || rows[0][0] != ids[0] || rows[0][1] != "written" {
		t.Fatalf("example_notes = %v, want one row (%d, written)", rows, ids[0])
	}

	bad := kit.CallTool("example_add", map[string]any{"card_id": ids[0]})
	if !bad.IsError {
		t.Fatalf("example_add without text = %+v, want an error", bad)
	}
	if rows := kit.Query(`SELECT 1 FROM example_notes`); len(rows) != 1 {
		t.Fatalf("example_notes rows = %d after a bad call, want 1", len(rows))
	}
}

// oldTrack is the module "example" as an older build: it has the first step only.
type oldTrack struct{}

func (oldTrack) Name() string { return "example" }

func (oldTrack) Register(r *ext.Registry) error {
	files := fstest.MapFS{
		"migrations/0001_notes.sql": &fstest.MapFile{Data: []byte(
			"CREATE TABLE example_notes (id INTEGER PRIMARY KEY, card_id INTEGER NOT NULL, text TEXT NOT NULL);")},
	}
	r.Migrations(ext.MigrationTrack{FS: files, Dir: "migrations", Tables: []string{"example_notes"}})
	return nil
}

// TestToolNeedsDaemonToMigrateFirst checks the fixed error of a tool call while the track of
// the module is not at its last step (the mcp process is newer than the daemon).
//
// @created-by T020
// @spec FR-026b
func TestToolNeedsDaemonToMigrateFirst(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{oldTrack{}}})

	ans := kit.CallTool("example_count", nil, exttest.WithModules(example.New()))
	if !ans.IsError || ans.Text != "start the daemon first" {
		t.Fatalf("answer = %+v, want the error %q", ans, "start the daemon first")
	}
	if strings.Contains(ans.Text, "example_notes") {
		t.Fatalf("the error holds a table name: %q", ans.Text)
	}
}
