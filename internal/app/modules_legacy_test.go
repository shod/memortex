package app

import (
	"testing"

	"github.com/shod/memortex/internal/config"
)

// TestModuleProblemTextsWarnsForCasesTable checks that a build with no workflows module gives
// the warning for the old [cases] table, and that the real core has no case command (T052;
// the tool and event lists are checked by TestOpenSourceSurface).
//
// @created-by T052
// @modified-by T074
func TestModuleProblemTextsWarnsForCasesTable(t *testing.T) {
	cfg := config.Config{Legacy: map[string]map[string]any{"cases": {"timer_interval": "30s"}}}
	got := moduleProblemTexts(cfg, nil, nil)
	want := `cases: this build has no module "workflows"; the table is skipped`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("moduleProblemTexts = %q, want [%q]", got, want)
	}
	if got := moduleProblemTexts(config.Config{}, nil, nil); len(got) != 0 {
		t.Fatalf("no table: %q, want none", got)
	}

	// The exact tool, event and table lists of the open-source build are checked by
	// TestOpenSourceSurface, so only the command name stays here.
	names := coreNames(commands())
	for _, c := range names.Commands {
		if c == "case" {
			t.Error("core command list has case")
		}
	}
}
