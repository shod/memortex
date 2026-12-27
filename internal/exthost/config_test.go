package exthost

import (
	"slices"
	"testing"

	"github.com/shod/memortex/internal/config"
)

// TestUnknownTables checks that only the tables that no module owns are reported, sorted,
// and that a table of a disabled module is not unknown.
//
// @created-by T030
// @spec FR-018
func TestUnknownTables(t *testing.T) {
	cfg := config.Config{Modules: map[string]map[string]any{
		"example": {"enabled": false},
		"zeta":    {"a": 1},
		"other":   {"b": 2},
	}}
	got := UnknownTables(cfg, []string{"example"})
	if want := []string{"other", "zeta"}; !slices.Equal(got, want) {
		t.Fatalf("UnknownTables = %v, want %v", got, want)
	}
	if got := UnknownTables(config.Config{}, []string{"example"}); len(got) != 0 {
		t.Fatalf("UnknownTables of an empty config = %v", got)
	}
	want := `modules.other: this build has no module "other"; the table is skipped`
	if got := UnknownTableWarning("other"); got != want {
		t.Fatalf("UnknownTableWarning = %q, want %q", got, want)
	}
}
