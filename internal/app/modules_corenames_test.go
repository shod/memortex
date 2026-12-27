package app

import (
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
)

// TestBuildRefusesCoreNames checks that exthost.Build with the real core lists finds a clash
// with a core table, a core source kind and a core card type. The error names the module and core.
//
// @created-by T016
// @spec FR-018
func TestBuildRefusesCoreNames(t *testing.T) {
	cases := []struct {
		name string
		reg  func(r *ext.Registry)
		want string
	}{
		{"table", func(r *ext.Registry) { r.Migrations(ext.MigrationTrack{Tables: []string{"cards"}}) }, `table "cards"`},
		{"fts shadow table", func(r *ext.Registry) { r.Migrations(ext.MigrationTrack{Tables: []string{"cards_fts"}}) }, `table "cards_fts"`},
		{"source kind", func(r *ext.Registry) {
			r.DerivedKind(ext.DerivedKind{SourceKind: "claude_code", SourceName: "x", CardType: "clashmod-card"})
		}, `source kind "claude_code"`},
		{"item kind", func(r *ext.Registry) {
			r.DerivedKind(ext.DerivedKind{SourceKind: "session", SourceName: "x", CardType: "clashmod-card"})
		}, `source kind "session"`},
		{"card type", func(r *ext.Registry) {
			r.DerivedKind(ext.DerivedKind{SourceKind: "clashmod_kind", SourceName: "x", CardType: "decision"})
		}, `card type "decision"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := testModule{name: "clashmod", reg: func(r *ext.Registry) error { c.reg(r); return nil }}
			_, err := exthost.Build([]ext.Module{m}, config.Config{}, coreNames(commands()))
			if err == nil {
				t.Fatal("Build accepted a core name")
			}
			for _, w := range []string{`module "clashmod"`, c.want, "registered by core"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err.Error(), w)
				}
			}
		})
	}
}

// TestCoreNamesHandedOverTables checks that the core names list none of the workflow tables
// (they belong to the module "workflows" since T063), but every core table stays listed.
//
// @created-by T042
// @modified-by T063, T074
func TestCoreNamesHandedOverTables(t *testing.T) {
	tables := strings.Join(coreNames(commands()).Tables, ",")
	for _, n := range []string{"cases", "case_corrections"} {
		if strings.Contains(","+tables+",", ","+n+",") {
			t.Errorf("core names list the handed-over table %q", n)
		}
	}
	for _, n := range []string{"cards", "items", "module_migrations"} {
		if !strings.Contains(","+tables+",", ","+n+",") {
			t.Errorf("core names miss the table %q", n)
		}
	}
}
