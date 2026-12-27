package app_test

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T069
// @spec SC-002

// ossSurface is the fixed surface of the open-source build (testdata/oss-surface.json).
//
// @created-by T069
type ossSurface struct {
	// Tools are the exact MCP tool names.
	Tools []string `json:"tools"`
	// Commands are the exact command names of the help list.
	Commands []string `json:"commands"`
	// Routes are the exact core routes ("METHOD /pattern").
	Routes []string `json:"routes"`
	// Events are the exact core event names.
	Events []string `json:"events"`
	// Tables are the exact table and view names of a new database (no sqlite_ internals).
	Tables []string `json:"tables"`
	// Forbidden holds the names that must not be in any list above.
	Forbidden ossForbidden `json:"forbidden"`
}

// ossForbidden are the names of the Enterprise surface.
//
// @created-by T069
type ossForbidden struct {
	Tools         []string `json:"tools"`
	Commands      []string `json:"commands"`
	RoutePrefix   string   `json:"route_prefix"`
	Events        []string `json:"events"`
	Tables        []string `json:"tables"`
	StatusLines   []string `json:"status_lines"`
	StatusJSONKey string   `json:"status_json_key"`
}

// TestOpenSourceSurface starts the daemon with no module on a new data folder and compares
// every surface with the fixed lists (SC-002).
//
// @created-by T069
// @spec SC-002
func TestOpenSourceSurface(t *testing.T) {
	raw, err := os.ReadFile("testdata/oss-surface.json")
	if err != nil {
		t.Fatalf("read the fixed lists: %v", err)
	}
	var want ossSurface
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode the fixed lists: %v", err)
	}
	k := exttest.Start(t, exttest.Options{})

	t.Run("tools", func(t *testing.T) {
		got := k.ToolNames()
		sameSet(t, "MCP tools", got, want.Tools)
		noneOf(t, "MCP tools", got, want.Forbidden.Tools)
		if len(got) != 14 {
			t.Errorf("MCP tool count = %d, want 14", len(got))
		}
	})

	t.Run("commands", func(t *testing.T) {
		res := k.CLI("--help")
		if res.Code != 0 {
			t.Fatalf("help exit code = %d, stderr %q", res.Code, res.Stderr)
		}
		got := helpCommandNames(res.Stdout)
		sameSet(t, "commands", got, want.Commands)
		noneOf(t, "commands", got, want.Forbidden.Commands)
		for _, name := range want.Forbidden.Commands {
			res := k.CLI(name, "status", "1")
			if res.Code != 2 || !strings.Contains(res.Stderr, "unknown command") {
				t.Errorf("command %q: code %d, stderr %q; want the unknown command text and code 2", name, res.Code, res.Stderr)
			}
		}
	})

	t.Run("routes", func(t *testing.T) {
		var got []string
		for _, r := range api.CoreRoutes() {
			got = append(got, r.Method+" "+r.Pattern)
		}
		sameSet(t, "routes", got, want.Routes)
		for _, r := range got {
			_, pattern, _ := strings.Cut(r, " ")
			if pattern == want.Forbidden.RoutePrefix || strings.HasPrefix(pattern, want.Forbidden.RoutePrefix+"/") {
				t.Errorf("route %q is under %s", r, want.Forbidden.RoutePrefix)
			}
		}
		// The real daemon answers the forbidden prefix as an unknown route.
		var apiErr *apiproto.APIError
		err := k.API().Do(t.Context(), "GET", want.Forbidden.RoutePrefix, nil, nil, nil)
		if !errors.As(err, &apiErr) || apiErr.Status != 404 || apiErr.Code != apiproto.CodeNotFound {
			t.Errorf("GET %s = %v, want 404 %s", want.Forbidden.RoutePrefix, err, apiproto.CodeNotFound)
		}
	})

	t.Run("events", func(t *testing.T) {
		got := eventNames(t)
		sameSet(t, "events", got, want.Events)
		noneOf(t, "events", got, want.Forbidden.Events)
	})

	t.Run("tables", func(t *testing.T) {
		var got []string
		for _, row := range k.Query(`SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`) {
			got = append(got, row[0].(string))
		}
		sameSet(t, "tables and views", got, want.Tables)
		noneOf(t, "tables and views", got, want.Forbidden.Tables)
	})

	t.Run("status", func(t *testing.T) {
		text := k.CLI("status")
		if text.Code != 0 {
			t.Fatalf("status exit code = %d, stderr %q", text.Code, text.Stderr)
		}
		for _, line := range strings.Split(text.Stdout, "\n") {
			for _, name := range want.Forbidden.StatusLines {
				if strings.HasPrefix(strings.TrimSpace(line), name) {
					t.Errorf("status has a %q line: %q", name, line)
				}
			}
		}
		js := k.CLI("status", "--json")
		if js.Code != 0 {
			t.Fatalf("status --json exit code = %d, stderr %q", js.Code, js.Stderr)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(js.Stdout), &obj); err != nil {
			t.Fatalf("decode status --json: %v", err)
		}
		if _, found := obj[want.Forbidden.StatusJSONKey]; found {
			t.Errorf("status --json has the key %q", want.Forbidden.StatusJSONKey)
		}
	})
}

// helpCommandNames reads the command names from the "Commands:" block of the help text.
func helpCommandNames(help string) []string {
	var names []string
	in := false
	for _, line := range strings.Split(help, "\n") {
		switch {
		case strings.HasPrefix(line, "Commands:"):
			in = true
		case in && strings.HasPrefix(line, "  "):
			if f := strings.Fields(line); len(f) > 0 {
				names = append(names, f[0])
			}
		case in:
			return names
		}
	}
	return names
}

// eventNames returns the values of the Event* constants of pkg/apiproto/events.go.
func eventNames(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../../pkg/apiproto/events.go", nil, 0)
	if err != nil {
		t.Fatalf("parse events.go: %v", err)
	}
	var names []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, id := range vs.Names {
				if !strings.HasPrefix(id.Name, "Event") || i >= len(vs.Values) {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok {
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatalf("event %s: %v", id.Name, err)
					}
					names = append(names, s)
				}
			}
		}
	}
	return names
}

// sameSet fails when got and want hold different items; it names each extra and missing item.
func sameSet(t *testing.T, what string, got, want []string) {
	t.Helper()
	g, w := slices.Clone(got), slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	for _, x := range g {
		if !slices.Contains(w, x) {
			t.Errorf("%s: %q is not in the fixed list", what, x)
		}
	}
	for _, x := range w {
		if !slices.Contains(g, x) {
			t.Errorf("%s: %q is in the fixed list but missing", what, x)
		}
	}
}

// noneOf fails when got holds one of the forbidden names.
func noneOf(t *testing.T, what string, got, forbidden []string) {
	t.Helper()
	for _, x := range forbidden {
		if slices.Contains(got, x) {
			t.Errorf("%s: forbidden name %q is present", what, x)
		}
	}
}
