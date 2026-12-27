package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// extTool returns a module tool with a handler.
func extTool(name string, write bool, h func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error)) Tool {
	return Tool{
		Name: name, Description: "test tool", Write: write, Handler: h,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"scope":{"type":"string"}}}`),
	}
}

// TestExtToolInListAndAnswers checks that a module tool is listed, gets its raw arguments and
// the read-only hint follows the write flag.
//
// @created-by T020
func TestExtToolInListAndAnswers(t *testing.T) {
	var got json.RawMessage
	cs := connectWith(t, newStore(t), WithTools([]Tool{
		extTool("mod_read", false, func(_ context.Context, _ ToolCall, args json.RawMessage) (ToolAnswer, error) {
			got = args
			return ToolAnswer{Text: "hello"}, nil
		}),
		extTool("mod_write", true, func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error) {
			return ToolAnswer{Text: "written"}, nil
		}),
	}))
	tools := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatalf("Tools: %v", err)
		}
		tools[tool.Name] = tool
	}
	if tools["mod_read"] == nil || tools["mod_write"] == nil || tools["search"] == nil {
		t.Fatalf("tool list = %v, want core and module tools", slices.Collect(func(yield func(string) bool) {
			for n := range tools {
				if !yield(n) {
					return
				}
			}
		}))
	}
	if !tools["mod_read"].Annotations.ReadOnlyHint || tools["mod_write"].Annotations.ReadOnlyHint {
		t.Errorf("read-only hints: read=%v write=%v", tools["mod_read"].Annotations.ReadOnlyHint, tools["mod_write"].Annotations.ReadOnlyHint)
	}
	res := callTool(t, cs, "mod_read", map[string]any{"scope": "team"})
	if res.IsError || resultText(t, res) != "hello" {
		t.Fatalf("answer = %+v", res)
	}
	if string(got) != `{"scope":"team"}` {
		t.Errorf("handler args = %s, want the raw arguments", got)
	}
}

// TestExtToolScopeResolvesThroughProfile checks that ToolCall.ResolveScope uses the core rule:
// a scope above the ceiling is cut, a scope outside it gives the core error.
//
// @created-by T020
// @spec FR-012
func TestExtToolScopeResolvesThroughProfile(t *testing.T) {
	var scope ToolScope
	tool := extTool("mod_scope", false, func(ctx context.Context, c ToolCall, args json.RawMessage) (ToolAnswer, error) {
		var in struct{ Scope string }
		_ = json.Unmarshal(args, &in)
		s, err := c.ResolveScope(ctx, in.Scope)
		scope = s
		return ToolAnswer{Text: "ok"}, err
	})
	cs := connectWith(t, newStore(t), WithTools([]Tool{tool}),
		WithProfile(Profile{Name: "team", MaxScope: scopeTeam, DefaultScope: scopeTeam}))

	if res := callTool(t, cs, "mod_scope", map[string]any{"scope": "all"}); res.IsError {
		t.Fatalf("scope all: %s", resultText(t, res))
	}
	if scope.Scope != scopeTeam || !scope.Capped {
		t.Errorf("scope all under ceiling team = %+v, want team and capped", scope)
	}
	if res := callTool(t, cs, "mod_scope", nil); res.IsError || scope.Scope != scopeTeam || scope.Capped {
		t.Errorf("default scope = %+v, error %v, want team and not capped", scope, res.IsError)
	}
	res := callTool(t, cs, "mod_scope", map[string]any{"scope": "personal"})
	if !res.IsError || resultText(t, res) != "scope personal is outside the ceiling team of this client" {
		t.Errorf("scope personal = %v %q, want the core ceiling error", res.IsError, resultText(t, res))
	}
}

// TestExtToolFailureIsReportedAndPanicIsHidden checks that an error answer and a panic give
// an error result, that the failure middleware sees them, and that a panic text is not shown.
//
// @created-by T020
// @spec FR-052
func TestExtToolFailureIsReportedAndPanicIsHidden(t *testing.T) {
	var stderr strings.Builder
	cs := connectWith(t, newStore(t), WithStderr(&stderr), WithTools([]Tool{
		extTool("mod_fail", false, func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error) {
			return ToolAnswer{Text: "no way", IsError: true}, nil
		}),
		extTool("mod_err", false, func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error) {
			return ToolAnswer{}, errors.New("secret internals")
		}),
		extTool("mod_panic", false, func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error) {
			panic("token=abc123")
		}),
	}))
	if res := callTool(t, cs, "mod_fail", nil); !res.IsError || resultText(t, res) != "no way" {
		t.Errorf("mod_fail = %v %q", res.IsError, resultText(t, res))
	}
	for _, name := range []string{"mod_err", "mod_panic"} {
		res := callTool(t, cs, name, nil)
		text := resultText(t, res)
		if !res.IsError || strings.Contains(text, "secret") || strings.Contains(text, "abc123") {
			t.Errorf("%s = %v %q, want a fixed error text", name, res.IsError, text)
		}
	}
	if !strings.Contains(stderr.String(), "mcp tool failed tool=mod_fail error=no way") {
		t.Errorf("stderr = %q, want the failure line of mod_fail", stderr.String())
	}
}

// TestExtToolCannotReplaceCoreTool checks that a module tool with a core name is skipped.
//
// @created-by T020
func TestExtToolCannotReplaceCoreTool(t *testing.T) {
	called := false
	srv := New(nil, "", "test", WithTools([]Tool{
		extTool("search", false, func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error) {
			called = true
			return ToolAnswer{}, nil
		}),
		{Name: "mod_bad_schema", Handler: func(context.Context, ToolCall, json.RawMessage) (ToolAnswer, error) { return ToolAnswer{}, nil }, InputSchema: json.RawMessage(`{`)},
	}))
	names := srv.ToolNames()
	if n := slices.Index(names, "search"); n < 0 || slices.Index(names[n+1:], "search") >= 0 {
		t.Errorf("tool names = %v, want search once", names)
	}
	if slices.Contains(names, "mod_bad_schema") {
		t.Errorf("a tool with a bad schema is registered: %v", names)
	}
	if called {
		t.Error("the module handler ran")
	}
}
