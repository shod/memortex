package mcpserver

import (
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// callRaw calls a tool and returns both the result and the protocol error, so a
// test can tell a tool error (isError result) from a JSON-RPC protocol error.
//
// @created-by T032
func callRaw(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, error) {
	t.Helper()
	return cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
}

// requireToolError fails unless the call gave a tool result with isError true
// (contracts/mcp-tools.md: every error is a tool result, not a protocol error).
// It returns the error text.
//
// @created-by T032
func requireToolError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := callRaw(t, cs, name, args)
	if err != nil {
		t.Fatalf("%s %v: protocol error %v; want a tool result with isError", name, args, err)
	}
	if !res.IsError {
		t.Fatalf("%s %v: isError = false; text %q", name, args, resultText(t, res))
	}
	return resultText(t, res)
}

// requireStillWorks checks that a normal search call succeeds after an error.
//
// @created-by T032
func requireStillWorks(t *testing.T, e *searchEnv) {
	t.Helper()
	_, text, ans := e.search(t, map[string]any{"query": "sqlite"})
	if ans.Count == 0 || text == "" {
		t.Fatalf("next call after the error found nothing: %q", text)
	}
}

// TestRobustBadInput checks that bad arguments give tool errors and that the
// next call still works.
//
// @created-by T032
// @spec FR-005
func TestRobustBadInput(t *testing.T) {
	e := newSearchEnv(t, 0)
	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown argument", map[string]any{"query": "sqlite", "bogus": 1}},
		{"wrong type", map[string]any{"query": "sqlite", "limit": "five"}},
		{"query too long", map[string]any{"query": strings.Repeat("a", 1001)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if text := requireToolError(t, e.cs, "search", tc.args); text == "" {
				t.Fatalf("empty error text")
			}
			requireStillWorks(t, e)
		})
	}
}

// TestRobustTypeErrorListsTypes checks that an invalid card type names every
// allowed type.
//
// @created-by T032
// @spec FR-005
func TestRobustTypeErrorListsTypes(t *testing.T) {
	e := newSearchEnv(t, 0)
	text := requireToolError(t, e.cs, "search", map[string]any{"query": "sqlite", "type": "Bogus_Type"})
	for _, ct := range cardTypes {
		if !strings.Contains(text, ct) {
			t.Errorf("error %q does not list type %q", text, ct)
		}
	}
	requireStillWorks(t, e)
}

// TestRobustParallelCalls checks that 20 parallel calls from one client all
// get answers.
//
// @created-by T032
// @spec FR-005
func TestRobustParallelCalls(t *testing.T) {
	e := newSearchEnv(t, 0)
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := callRaw(t, e.cs, "search", map[string]any{"query": "sqlite"})
			switch {
			case err != nil:
				errs <- "protocol error: " + err.Error()
			case res.IsError:
				errs <- "tool error"
			case len(res.Content) == 0:
				errs <- "no content"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
}
