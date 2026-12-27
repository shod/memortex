package example_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// statusFailModule is a module whose status function fails. It has the name "example".
type statusFailModule struct{ panics bool }

// Name returns the module name.
func (statusFailModule) Name() string { return "example" }

// Register adds a status function that returns an error or panics.
func (m statusFailModule) Register(r *ext.Registry) error {
	fail := func(context.Context, ext.StatusContext) (any, error) {
		if m.panics {
			panic("secret panic text")
		}
		return nil, errors.New("secret error text")
	}
	r.Status(ext.Status{
		Lines: func(ctx context.Context, c ext.StatusContext) ([]string, error) {
			_, err := fail(ctx, c)
			return nil, err
		},
		JSON: fail,
	})
	return nil
}

// TestStatusShowsModuleLineAndJSON checks that `status` has the module line after the core
// lines, and that `status --json` and GET /status have modules.example.
//
// @created-by T029
// @spec FR-008
func TestStatusShowsModuleLineAndJSON(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	for _, text := range []string{"one", "two"} {
		if ans := kit.CallTool("example_add", map[string]any{"card_id": ids[0], "text": text}); ans.IsError {
			t.Fatalf("example_add: %s", ans.Text)
		}
	}

	res := kit.CLI("status")
	lines := strings.Split(strings.TrimRight(res.Stdout, "\n"), "\n")
	last := lines[len(lines)-1]
	if last != "example: 2 notes" {
		t.Fatalf("last status line = %q, want %q; stdout:\n%s\nstderr: %s", last, "example: 2 notes", res.Stdout, res.Stderr)
	}
	if !strings.HasPrefix(lines[0], "running:") {
		t.Fatalf("first status line = %q, want a core line", lines[0])
	}

	res = kit.CLI("status", "--json")
	var cli struct {
		Modules map[string]json.RawMessage `json:"modules"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &cli); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, res.Stdout)
	}
	assertNotesBlock(t, "status --json", cli.Modules["example"])

	st, err := kit.API().Status(t.Context())
	if err != nil {
		t.Fatalf("GET /status: %v", err)
	}
	assertNotesBlock(t, "GET /status", st.Modules["example"])
}

// assertNotesBlock checks the JSON block of the example module.
func assertNotesBlock(t *testing.T, where string, raw json.RawMessage) {
	t.Helper()
	var block struct {
		Notes int `json:"notes"`
	}
	if err := json.Unmarshal(raw, &block); err != nil || block.Notes != 2 {
		t.Fatalf("%s modules.example = %s (err %v), want notes 2", where, raw, err)
	}
}

// TestStatusFunctionFailureGivesFixedLine checks that a status function that returns an error
// or panics gives the line "example: status not available", no JSON block and no error text.
//
// @created-by T029
// @spec FR-008
func TestStatusFunctionFailureGivesFixedLine(t *testing.T) {
	for name, m := range map[string]statusFailModule{"error": {}, "panic": {panics: true}} {
		t.Run(name, func(t *testing.T) {
			kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{m}})

			res := kit.CLI("status")
			lines := strings.Split(strings.TrimRight(res.Stdout, "\n"), "\n")
			if last := lines[len(lines)-1]; last != "example: status not available" {
				t.Fatalf("last status line = %q, want the fixed line; stdout:\n%s", last, res.Stdout)
			}
			if strings.Contains(res.Stdout+res.Stderr, "secret") {
				t.Fatalf("status output has the error text:\n%s\n%s", res.Stdout, res.Stderr)
			}

			res = kit.CLI("status", "--json")
			if strings.Contains(res.Stdout, `"modules"`) || strings.Contains(res.Stdout, "secret") {
				t.Fatalf("status --json has a module block or the error text:\n%s", res.Stdout)
			}
			st, err := kit.API().Status(context.Background())
			if err != nil {
				t.Fatalf("GET /status: %v", err)
			}
			if _, ok := st.Modules["example"]; ok {
				t.Fatalf("GET /status has modules.example: %s", st.Modules["example"])
			}
		})
	}
}
