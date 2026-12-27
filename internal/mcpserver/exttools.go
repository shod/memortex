package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// ErrToolScopeHidden reports that the allowlist is not valid on a team-only instance, so a
// module tool must not read any item. It is the fail-closed answer of ToolCall.ResolveScope.
//
// @created-by T020
// @spec FR-025
var ErrToolScopeHidden = errors.New(scopeWarningAllowlist)

// ToolAnswer is the answer of an extension tool: one text and a failure flag.
//
// @created-by T020
type ToolAnswer struct {
	// Text is the text content of the answer.
	Text string
	// IsError marks an answer that reports a failure of the call.
	IsError bool
}

// ToolScope is the scope that a call may use after the profile ceiling.
//
// @created-by T020
type ToolScope struct {
	// Scope is the effective scope: personal, team or all.
	Scope string
	// Capped is true when the ceiling made the scope narrower than the request.
	Capped bool
}

// ToolCall gives an extension tool handler what it needs from the server of the call: the
// read-only store, the scope rule and the clock. It is a plain value, so the package needs no
// import of the extension API; the app adapts the module tools.
//
// @created-by T020
type ToolCall struct{ s *Server }

// Store returns the read-only store. It opens the store on the first call, like a core tool.
//
// @created-by T020
func (c ToolCall) Store(ctx context.Context) (*store.Store, error) { return c.s.getStore(ctx) }

// ResolveScope applies the effective scope rule of the core to the scope argument of the call:
// the profile default, the ceiling, and the fail-closed rule of a team-only instance. A scope
// outside the ceiling gives ErrScopeOutsideCeiling with the core text.
//
// @created-by T020
// @spec FR-012
func (c ToolCall) ResolveScope(ctx context.Context, requested string) (ToolScope, error) {
	st, err := c.s.getStore(ctx)
	if err != nil {
		return ToolScope{}, err
	}
	res, err := c.s.resolveScope(ctx, st, requested)
	if err != nil {
		return ToolScope{}, err
	}
	if res.HideAll {
		return ToolScope{}, ErrToolScopeHidden
	}
	want := requested
	if want == "" {
		want = c.s.profile().DefaultScope
	}
	return ToolScope{Scope: res.Effective, Capped: want != res.Effective}, nil
}

// Now returns the clock of the server.
//
// @created-by T020
func (c ToolCall) Now() time.Time { return c.s.now() }

// ExtCall returns a ToolCall of this server, for a module CLI command. The command shares the
// store, the scope rule and the clock of the server. The caller closes the server after the
// command.
//
// @created-by T022
// @spec FR-007
func (s *Server) ExtCall() ToolCall { return ToolCall{s: s} }

// Tool is an MCP tool that an extension module adds. It is a plain type; the app converts the
// tools of the modules to it.
//
// @created-by T020
type Tool struct {
	Name, Description string
	// InputSchema is the JSON schema of the arguments. Empty means an object with no property.
	InputSchema json.RawMessage
	// Write marks a tool that changes data. It is not read-only for the client.
	Write bool
	// Handler runs one call. An error becomes an error answer: a scope error keeps its core
	// text, any other error gets the generic text of a core tool.
	Handler func(ctx context.Context, c ToolCall, args json.RawMessage) (ToolAnswer, error)
}

// WithTools adds the tools of extension modules. A tool joins the same list as a core tool, so
// the failure and the usage reports apply to it. A name that a core tool already uses is
// skipped: the core tool wins.
//
// @created-by T020
// @spec FR-006
func WithTools(tools []Tool) Option {
	return func(s *Server) { s.extTools = append(s.extTools, tools...) }
}

// ToolNames returns the sorted names of the registered tools.
//
// @created-by T020
func (s *Server) ToolNames() []string { return append([]string(nil), s.toolNames...) }

// registerExtTools adds the module tools to the MCP server and to the tool list.
//
// @created-by T020
func (s *Server) registerExtTools() {
	for _, t := range s.extTools {
		if t.Name == "" || t.Handler == nil || s.knownTool(t.Name) {
			continue
		}
		schema := map[string]any{"type": "object"}
		if len(t.InputSchema) > 0 {
			if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
				s.log.Error("module tool skipped: schema is not valid JSON", "tool", t.Name)
				continue
			}
		}
		tool := &mcp.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: !t.Write},
		}
		s.toolNames = append(s.toolNames, t.Name)
		s.mcp.AddTool(tool, s.extToolHandler(t))
	}
}

// extToolHandler wraps a module tool handler with the shared flow: run it, map an error to
// plain words, and keep a panic text out of the answer.
//
// @created-by T020
func (s *Server) extToolHandler(t Tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (res *mcp.CallToolResult, err error) {
		defer func() {
			// The panic value may hold text of a collected source, so it is not logged.
			if recover() != nil {
				s.log.Error("module tool panicked", "tool", t.Name)
				res, err = errorResult("the tool failed"), nil
			}
		}()
		var args json.RawMessage
		if req.Params != nil {
			args = req.Params.Arguments
		}
		ans, herr := t.Handler(ctx, ToolCall{s: s}, args)
		if herr != nil {
			if errors.Is(herr, ErrToolScopeHidden) {
				return errorResult(ErrToolScopeHidden.Error()), nil
			}
			return errorResult(s.errorText(herr)), nil
		}
		if ans.IsError {
			return errorResult(ans.Text), nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: ans.Text}}}, nil
	}
}
