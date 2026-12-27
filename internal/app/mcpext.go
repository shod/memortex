package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/pkg/apiclient"
)

// notRunningAddr is an endpoint that no server listens on. A tool of a module gets a client for
// it when the daemon is not found, so its call fails with the not-running error of the client.
const notRunningAddr = "127.0.0.1:0"

// toolFailedText is the answer of a module tool that fails with an error that is not safe to show.
const toolFailedText = "the tool failed"

// moduleTools converts the tools of the enabled modules to MCP server tools. A nil host gives
// none. The tool body is the module handler; this adapter adds the store, the scope rule of the
// core, the check of the migration track and the mapping of errors. getenv is the process
// environment, the same one that the command path uses to find the daemon.
//
// @created-by T020
// @spec FR-006
func moduleTools(host *exthost.Host, cfg config.Config, getenv func(string) string) []mcpserver.Tool {
	if host == nil {
		return nil
	}
	var out []mcpserver.Tool
	for _, it := range host.Modules() {
		for _, t := range it.Tools {
			out = append(out, mcpserver.Tool{
				Name: t.Name, Description: t.Description, InputSchema: t.InputSchema, Write: t.Write,
				Handler: moduleToolHandler(host, cfg, getenv, it.Module, t),
			})
		}
	}
	return out
}

// moduleCardTypes returns the card types that the enabled modules register as derived card types.
// A nil host gives none. The type filter of the search tool accepts them.
//
// @created-by T060
// @spec FR-005
func moduleCardTypes(host *exthost.Host) []string {
	if host == nil {
		return nil
	}
	var out []string
	for _, k := range host.DerivedKinds() {
		out = append(out, k.CardType)
	}
	return out
}

// moduleToolHandler returns the server handler of one module tool.
//
// @created-by T020
// @spec FR-026b
func moduleToolHandler(host *exthost.Host, cfg config.Config, getenv func(string) string, module string, t ext.Tool) func(context.Context, mcpserver.ToolCall, json.RawMessage) (mcpserver.ToolAnswer, error) {
	return func(ctx context.Context, call mcpserver.ToolCall, args json.RawMessage) (mcpserver.ToolAnswer, error) {
		st, err := call.Store(ctx)
		if err != nil {
			return mcpserver.ToolAnswer{}, err
		}
		tc, err := host.ToolContext(ctx, module, exthost.ToolDeps{
			Store: st,
			ResolveScope: func(ctx context.Context, requested string) (ext.ScopeDecision, error) {
				s, err := call.ResolveScope(ctx, requested)
				return ext.ScopeDecision{Scope: s.Scope, Capped: s.Capped}, err
			},
			Daemon: func() *apiclient.Client { return moduleDaemonClientEnv(cfg, getenv) },
			Now:    call.Now,
		})
		if errors.Is(err, exthost.ErrStartDaemonFirst) {
			return mcpserver.ToolAnswer{Text: err.Error(), IsError: true}, nil
		}
		if err != nil {
			return mcpserver.ToolAnswer{}, err
		}
		res, err := t.Handler(ctx, tc, args)
		return moduleToolAnswer(res, err)
	}
}

// moduleToolAnswer maps the result of a module handler. A scope error passes on, so the server
// writes the core text. The text of a SafeError is shown; any other error gets a fixed text.
func moduleToolAnswer(res ext.ToolResult, err error) (mcpserver.ToolAnswer, error) {
	switch {
	case err == nil:
		return mcpserver.ToolAnswer{Text: res.Text, IsError: res.IsError}, nil
	case errors.Is(err, mcpserver.ErrScopeOutsideCeiling),
		errors.Is(err, mcpserver.ErrInvalidScope),
		errors.Is(err, mcpserver.ErrToolScopeHidden):
		return mcpserver.ToolAnswer{}, err
	}
	if text, ok := ext.SafeText(err); ok {
		return mcpserver.ToolAnswer{Text: text, IsError: true}, nil
	}
	return mcpserver.ToolAnswer{Text: toolFailedText, IsError: true}, nil
}
