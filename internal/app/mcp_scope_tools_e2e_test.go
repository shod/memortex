package app

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
)

// mcpRawReply is the whole reply of one tool call, with the error flag.
//
// @created-by T049
type mcpRawReply struct {
	isError bool
	whole   string
}

// mcpServerCallRaw calls the tool name of srv through an in-memory transport. Unlike
// mcpServerCall it accepts a tool error and returns it as data.
//
// @created-by T049
// @spec SC-001
func mcpServerCallRaw(t *testing.T, srv *mcpserver.Server, name string, args map[string]any) mcpRawReply {
	t.Helper()
	ctx := t.Context()
	st, ct := mcp.NewInMemoryTransports()
	srvCtx, stopSrv := context.WithCancel(ctx)
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		_ = srv.Run(srvCtx, st)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		stopSrv()
		<-srvDone
		t.Fatalf("connect: %v", err)
	}
	defer func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	}()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	whole, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("encode result: %v", err)
	}
	return mcpRawReply{isError: res.IsError, whole: string(whole)}
}

// mcpProfileServer builds the server of the mcp command for a real config.toml that defines the
// profile docs-writer (ceiling team) and the data folder of dataDir.
//
// @created-by T049
func mcpProfileServer(t *testing.T, dataDir string, args ...string) *mcpserver.Server {
	t.Helper()
	cfgDir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })
	cfgPath := filepath.Join(cfgDir, "config.toml")
	toml := "[mcp.profiles.docs-writer]\nmax_scope = 'team'\ndefault_scope = 'team'\n"
	if err := os.WriteFile(cfgPath, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Resolve(config.Overrides{ConfigPath: cfgPath, DataDir: dataDir},
		func(string) string { return "" }, runtime.GOOS, cfgDir)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	registerMCPFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	srv, msg := newMCPCommandServer(cmdEnv{Stdout: io.Discard, Stderr: io.Discard, Config: cfg, Flags: fs})
	if msg != "" {
		t.Fatalf("mcp %v: %s", args, msg)
	}
	return srv
}

// TestMCPScopeTeamAllDataToolsControlSet is the end-to-end test of quickstart Scenario 1 and 2
// over the control set (config, collector, carder with a fake provider, store, scope runner).
// Every data tool is called with the scope team: no reply names the personal card. The cards of
// the tools that return cards (search, search_context, recent, get_card) hold the team marker, so
// the empty personal result is not an accident. get_card for the personal id gives the same reply
// as for a missing id. Under the profile docs-writer, scope all is team and scope personal gives
// the scope_outside_ceiling error.
//
// @created-by T049
// @spec SC-001
// @spec SC-002
// @spec FR-013
func TestMCPScopeTeamAllDataToolsControlSet(t *testing.T) {
	cards := mcpScopeFixture(t)
	srv := newMCPServer(cards.cfg)
	const personalMarker = "zqpersonal1"

	type call struct {
		tool       string
		args       map[string]any
		wantTeamID bool // the reply must name a team card
	}
	calls := []call{
		{"search", map[string]any{"query": mdControlWord, "limit": 50}, true},
		{"search_context", map[string]any{"query": mdControlWord}, true},
		{"recent", map[string]any{"days": 365, "limit": 50}, true},
		{"get_card", map[string]any{"id": cards.repo}, true},
		{"get_card", map[string]any{"id": cards.folder}, true},
		{"about_me", map[string]any{}, false},
		{"get_project_summary", map[string]any{"project": "no-such-project"}, false},
		{"get_decisions", map[string]any{"project": "no-such-project"}, false},
		{"find_similar_features", map[string]any{"query": mdControlWord, "exclude_project": "no-such-project"}, false},
		{"list_due", map[string]any{"days": 30}, false},
	}
	for _, c := range calls {
		args := map[string]any{"scope": "team"}
		for k, v := range c.args {
			args[k] = v
		}
		r := mcpServerCallRaw(t, srv, c.tool, args)
		if strings.Contains(r.whole, personalMarker) {
			t.Errorf("%s scope team names the personal card: %s", c.tool, r.whole)
		}
		if c.wantTeamID {
			if r.isError {
				t.Errorf("%s scope team returned a tool error: %s", c.tool, r.whole)
			}
			if !strings.Contains(r.whole, "zqrepo1") && !strings.Contains(r.whole, "zqfolder1") {
				t.Errorf("%s scope team holds no team card: %s", c.tool, r.whole)
			}
		}
	}

	// Scenario 1, steps 4-5: a personal id looks like a missing id.
	hidden := mcpServerCallRaw(t, srv, "get_card", map[string]any{"id": cards.personal, "scope": "team"})
	missing := mcpServerCallRaw(t, srv, "get_card", map[string]any{"id": 987654321, "scope": "team"})
	if !hidden.isError || !missing.isError {
		t.Fatalf("get_card hidden/missing: isError %v/%v, want both errors", hidden.isError, missing.isError)
	}
	norm := func(s string, id int64) string {
		return strings.ReplaceAll(s, "card not found: "+strconv.FormatInt(id, 10), "card not found: ID")
	}
	if got, want := norm(hidden.whole, cards.personal), norm(missing.whole, 987654321); got != want {
		t.Errorf("get_card personal id differs from a missing id:\nhidden:  %s\nmissing: %s", got, want)
	}

	// Scenario 2, steps 3-4 through the config and the real command setup.
	prof := mcpProfileServer(t, cards.cfg.DataDir, "--profile", "docs-writer")
	all := mcpServerCallRaw(t, prof, "search", map[string]any{"query": mdControlWord, "scope": "all", "limit": 50})
	if all.isError || strings.Contains(all.whole, personalMarker) {
		t.Errorf("docs-writer scope all: isError %v, reply %s; want team cards only", all.isError, all.whole)
	}
	out := mcpServerCallRaw(t, prof, "search", map[string]any{"query": mdControlWord, "scope": "personal"})
	if !out.isError || !strings.Contains(out.whole, "scope personal is outside the ceiling team of this client") {
		t.Errorf("docs-writer scope personal: %+v, want the scope_outside_ceiling error", out)
	}
}
