package app

import (
	"errors"
	"net/http"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/exthost"
	"github.com/shod/memortex/internal/mcpserver"
)

type wireModule struct{}

func (wireModule) Name() string { return "wiremod" }

func (wireModule) Register(r *ext.Registry) error {
	r.Tool(ext.Tool{Name: "wire_tool", Description: "d", Write: true})
	r.Route(ext.Route{Method: http.MethodGet, Pattern: "/wire/x", Handler: http.NotFoundHandler()})
	return nil
}

// @created-by T020
// @spec FR-006
func TestModuleToolsAndRoutesComeFromHost(t *testing.T) {
	if moduleTools(nil, config.Config{}, noEnv) != nil || moduleRoutes(nil) != nil {
		t.Fatal("a nil host gave tools or routes")
	}
	host, err := exthost.Build([]ext.Module{wireModule{}}, config.Config{}, coreNames(commands()))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	tools := moduleTools(host, config.Config{}, noEnv)
	if len(tools) != 1 || tools[0].Name != "wire_tool" || !tools[0].Write || tools[0].Handler == nil {
		t.Fatalf("tools = %+v, want wire_tool with a handler", tools)
	}
	routes := moduleRoutes(host)
	if len(routes) != 1 || routes[0].Method != http.MethodGet || routes[0].Pattern != "/wire/x" {
		t.Fatalf("routes = %+v, want GET /wire/x", routes)
	}
}

// @created-by T020
func TestCoreNamesHoldCoreTools(t *testing.T) {
	found := false
	for _, n := range coreNames(commands()).Tools {
		found = found || n == "search"
	}
	if !found {
		t.Fatal("core tool names do not hold search")
	}
}

// @created-by T020
func TestModuleToolAnswerMapsErrors(t *testing.T) {
	if a, err := moduleToolAnswer(ext.ToolResult{Text: "t"}, nil); err != nil || a.Text != "t" || a.IsError {
		t.Errorf("ok = %+v, %v", a, err)
	}
	if _, err := moduleToolAnswer(ext.ToolResult{}, mcpserver.ErrScopeOutsideCeiling); !errors.Is(err, mcpserver.ErrScopeOutsideCeiling) {
		t.Errorf("a scope error did not pass on: %v", err)
	}
	safe := &ext.SafeError{Text: "fixed text", Err: errors.New("secret")}
	if a, err := moduleToolAnswer(ext.ToolResult{}, safe); err != nil || a.Text != "fixed text" || !a.IsError {
		t.Errorf("safe error = %+v, %v", a, err)
	}
	if a, err := moduleToolAnswer(ext.ToolResult{}, errors.New("secret")); err != nil || a.Text != toolFailedText || !a.IsError {
		t.Errorf("plain error = %+v, %v", a, err)
	}
}
