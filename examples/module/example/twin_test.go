package example_test

import (
	"context"
	"embed"
	"encoding/json"
	"net/http"

	"github.com/shod/memortex/ext"
)

// twinMigrations is an empty file system. The twin module has no SQL files.
var twinMigrations embed.FS

// twin is a small test module. Each field adds one item that the example module owns too.
//
// @created-by T033
type twin struct {
	name  string
	tool  string
	route string
	// method is the method of the route; empty means POST.
	method string
	// noMethod registers the route with no method.
	noMethod bool
	cmd      string
	table    string
	// folder is a bundle folder.
	folder string
}

// Name returns the module name.
//
// @created-by T033
func (t twin) Name() string { return t.name }

// Register adds the chosen items to the registry.
//
// @created-by T033
func (t twin) Register(r *ext.Registry) error {
	if t.tool != "" {
		r.Tool(ext.Tool{
			Name:        t.tool,
			Description: "Twin tool.",
			InputSchema: json.RawMessage(`{"type":"object"}`),
			Handler: func(context.Context, ext.ToolContext, json.RawMessage) (ext.ToolResult, error) {
				return ext.ToolResult{}, nil
			},
		})
	}
	if t.route != "" {
		method := t.method
		if method == "" {
			method = http.MethodPost
		}
		if t.noMethod {
			method = ""
		}
		r.Route(ext.Route{Method: method, Pattern: t.route, Handler: http.NotFoundHandler()})
	}
	if t.cmd != "" {
		r.Command(ext.Command{
			Name: t.cmd, Summary: "Twin command.", Usage: t.cmd,
			Run: func(context.Context, ext.CommandContext, []string) int { return ext.ExitOK },
		})
	}
	if t.folder != "" {
		r.BundleSection(ext.BundleSection{
			Folder: t.folder,
			Load:   func(context.Context, ext.Daemon, ext.BundleLoad) error { return nil },
		})
	}
	if t.table != "" {
		r.Migrations(ext.MigrationTrack{FS: twinMigrations, Dir: ".", Tables: []string{t.table}})
	}
	return nil
}
