package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
)

// schemaKeys collects every property name of a JSON schema, also in nested objects, items and
// combinators.
//
// @created-by T026
func schemaKeys(node any, out map[string]bool) {
	switch v := node.(type) {
	case map[string]any:
		if props, ok := v["properties"].(map[string]any); ok {
			for name := range props {
				out[name] = true
			}
		}
		for _, child := range v {
			schemaKeys(child, out)
		}
	case []any:
		for _, child := range v {
			schemaKeys(child, out)
		}
	}
}

// TestNoToolMovesOrMarksWrong checks that the MCP server offers no way to move a case to
// another workflow version or to mark a rule event as wrong. Both are CLI-only (FR-018). No
// tool name holds "move" or "wrong", and no input schema has a "version" or "wrong" property.
//
// @created-by T026
// @spec FR-018
func TestNoToolMovesOrMarksWrong(t *testing.T) {
	cs := connectWith(t, newStore(t))
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) == 0 {
		t.Fatal("the server lists no tool")
	}
	for _, tool := range res.Tools {
		name := strings.ToLower(tool.Name)
		if strings.Contains(name, "move") || strings.Contains(name, "wrong") {
			t.Errorf("tool %q moves a case or marks wrong; this is CLI-only", tool.Name)
		}
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("tool %q: marshal the schema: %v", tool.Name, err)
		}
		var schema any
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Fatalf("tool %q: decode the schema: %v", tool.Name, err)
		}
		keys := map[string]bool{}
		schemaKeys(schema, keys)
		for _, banned := range []string{"version", "wrong"} {
			if keys[banned] {
				t.Errorf("tool %q has the input property %q; moving and marking wrong are CLI-only", tool.Name, banned)
			}
		}
	}
}
