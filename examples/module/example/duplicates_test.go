package example_test

import (
	"strings"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// TestDuplicatesFailStartNamingBothOwners checks that the kit refuses to start when a second
// module registers an item that the example module owns. The error names both owners.
//
// @created-by T033
// @spec FR-019b
func TestDuplicatesFailStartNamingBothOwners(t *testing.T) {
	cases := []struct {
		name string
		twin twin
		want string
	}{
		{"module name", twin{name: "example"}, `module name "example" is already registered by module "example"`},
		{"tool", twin{name: "twin", tool: "example_count"}, `tool "example_count" is already registered by module "example"`},
		{"route", twin{name: "twin", route: "/example/notes"}, `route "POST /example/notes" is already registered by module "example"`},
		{"bundle folder profiles", twin{name: "twin", folder: "profiles"}, `bundle folder "profiles" is already registered by core`},
		{"bundle folder packs", twin{name: "twin", folder: "packs"}, `bundle folder "packs" is already registered by core`},
		{"route overlapping the core", twin{name: "twin", route: "/cards/{x}", method: "GET"}, `route "GET /cards/{x}" overlaps route "GET /cards/{id}" of core`},
		{"route without a method", twin{name: "twin", route: "/status", noMethod: true}, `route "/status" has no method`},
		{"route catch-all", twin{name: "twin", route: "/"}, `route pattern "/" is not allowed`},
		{"command", twin{name: "twin", cmd: "example"}, `command "example" is already registered by module "example"`},
		{"table", twin{name: "twin", table: "example_notes"}, `table "example_notes" is already registered by module "example"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kit, err := exttest.TryStart(t, exttest.Options{Modules: []ext.Module{example.New(), tc.twin}})
			if err == nil {
				kit.Stop()
				t.Fatal("kit started with a duplicate item, want an error")
			}
			owner := `module "` + tc.twin.name + `"`
			for _, want := range []string{owner, tc.want} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}
