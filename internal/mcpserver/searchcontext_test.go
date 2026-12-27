package mcpserver

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newSearchContextClient seeds the agent fixture and connects a client with the fixture clock.
//
// @created-by T013
func newSearchContextClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	st := newStore(t)
	fx := seedAgentFixture(t, st)
	return connectWith(t, st, WithClock(func() time.Time { return fx.Clock }))
}

// structuredJSON returns the structured content of a result as JSON.
//
// @created-by T013
func structuredJSON(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	return string(raw)
}

// TestSearchContextSameAsSearch checks that search_context returns the same
// text and structured content as search for five argument sets.
//
// @created-by T013
// @spec FR-002
func TestSearchContextSameAsSearch(t *testing.T) {
	cs := newSearchContextClient(t)
	cases := []struct {
		name string
		args map[string]any
	}{
		{"query only", map[string]any{"query": "login"}},
		{"project", map[string]any{"query": "login", "project": "scribe"}},
		{"type outcome", map[string]any{"query": "login", "type": "outcome"}},
		{"limit", map[string]any{"query": "login", "limit": 2}},
		{"no searchable words", map[string]any{"query": "(*"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := callTool(t, cs, "search", tc.args)
			if want.IsError {
				t.Fatalf("search %v: isError; text %q", tc.args, resultText(t, want))
			}
			got := callTool(t, cs, "search_context", tc.args)
			if got.IsError {
				t.Fatalf("search_context %v: isError; text %q", tc.args, resultText(t, got))
			}
			if g, w := resultText(t, got), resultText(t, want); g != w {
				t.Errorf("text = %q; want %q", g, w)
			}
			if g, w := structuredJSON(t, got), structuredJSON(t, want); g != w {
				t.Errorf("structured content = %s; want %s", g, w)
			}
		})
	}
}

// TestSearchContextInputErrors checks that a bad limit gives the same error
// as search.
//
// @created-by T013
// @spec FR-002
func TestSearchContextInputErrors(t *testing.T) {
	cs := newSearchContextClient(t)
	for _, limit := range []int{0, 51} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			args := map[string]any{"query": "login", "limit": limit}
			wantErr, wantText := callText(t, cs, "search", args)
			if !wantErr {
				t.Fatalf("search: isError = false; want true (text %q)", wantText)
			}
			gotErr, gotText := callText(t, cs, "search_context", args)
			if !gotErr || gotText != wantText {
				t.Fatalf("search_context: isError = %v, text %q; want true, %q", gotErr, gotText, wantText)
			}
		})
	}
}
