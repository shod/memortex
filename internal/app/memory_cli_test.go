package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
)

// Tests of the decisions, recent and card commands (contracts/cli.md). The
// commands print the answer of the MCP server over the same store (SC-002).
//
// @created-by T019
// @spec FR-020
// @spec FR-023
// @spec FR-024

// memoryCfg returns a config for a data folder.
func memoryCfg(dataDir string) config.Config {
	return config.Config{DataDir: dataDir, ConfigPath: filepath.Join(dataDir, "config.toml")}
}

// runMemoryCLI runs one command func with parsed flags and a fixed working folder.
// name is "decisions", "recent" or "card"; args are the flags and the arguments.
func runMemoryCLI(t *testing.T, cfg config.Config, cwd, name string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	old := memoryGetwd
	memoryGetwd = func() (string, error) { return cwd, nil }
	t.Cleanup(func() { memoryGetwd = old })

	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	var run func(context.Context, cmdEnv, []string) int
	switch name {
	case "decisions":
		registerDecisionsFlags(fs)
		run = decisionsCommand
	case "recent":
		registerRecentFlags(fs)
		run = recentCommand
	case "card":
		registerCardFlags(fs)
		run = cardCommand
	default:
		t.Fatalf("unknown command %q", name)
	}
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags %v: %v", args, err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	code = run(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}

// mcpClient connects an MCP client to a server over the config's store.
func mcpClient(t *testing.T, cfg config.Config) *mcp.ClientSession {
	t.Helper()
	srv := newMCPServer(cfg)
	ctx := t.Context()
	st, ct := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(ctx, st) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// mcpAnswer calls an MCP tool, requires success and returns the text and the
// structured answer as JSON.
func mcpAnswer(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (text string, structured []byte) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s %v: %v", tool, args, err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("%s %v: error result %+v", tool, args, res)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: first block is %T", tool, res.Content[0])
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	return tc.Text, raw
}

// answerIDs returns the card ids of a structured answer in order.
func answerIDs(t *testing.T, tool string, raw []byte) []int64 {
	t.Helper()
	var ids []int64
	switch tool {
	case "get_decisions":
		var a mcpserver.DecisionsAnswer
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatalf("decode decisions answer %q: %v", raw, err)
		}
		for _, it := range a.Items {
			ids = append(ids, it.CardID)
		}
	case "recent":
		var a mcpserver.RecentAnswer
		if err := json.Unmarshal(raw, &a); err != nil {
			t.Fatalf("decode recent answer %q: %v", raw, err)
		}
		for _, c := range a.Cards {
			ids = append(ids, c.ID)
		}
	case "get_card":
		var c mcpserver.FullCard
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("decode card answer %q: %v", raw, err)
		}
		ids = append(ids, c.ID)
	}
	return ids
}

// memoryCase is one argument set: the CLI command and flags, and the same
// arguments for the MCP tool.
type memoryCase struct {
	cmd  string
	cli  []string
	tool string
	mcp  map[string]any
}

// memoryCases returns 20 argument sets over the three commands.
func memoryCases(cardIDs []string) []memoryCase {
	var cases []memoryCase
	for _, p := range []string{"acme-store", "acme", "infra", "chat-bot"} {
		cases = append(cases, memoryCase{"decisions", []string{"--project", p}, "get_decisions", map[string]any{"project": p}})
	}
	cases = append(cases,
		memoryCase{"decisions", []string{"--project", "acme-store", "--limit", "1"}, "get_decisions", map[string]any{"project": "acme-store", "limit": 1}},
		memoryCase{"decisions", []string{"--project", "acme-store", "--limit", "50"}, "get_decisions", map[string]any{"project": "acme-store", "limit": 50}},
		memoryCase{"decisions", []string{"--project", "acme", "--limit", "3"}, "get_decisions", map[string]any{"project": "acme", "limit": 3}},
		memoryCase{"decisions", []string{"--project", "acme-store", "--module", "store"}, "get_decisions", map[string]any{"project": "acme-store", "module": "store"}},
		memoryCase{"decisions", []string{"--project", "infra", "--module", "nginx"}, "get_decisions", map[string]any{"project": "infra", "module": "nginx"}},
		memoryCase{"recent", nil, "recent", map[string]any{}},
		memoryCase{"recent", []string{"--project", "acme-store"}, "recent", map[string]any{"project": "acme-store"}},
		memoryCase{"recent", []string{"--project", "acme", "--days", "30"}, "recent", map[string]any{"project": "acme", "days": 30}},
		memoryCase{"recent", []string{"--days", "365"}, "recent", map[string]any{"days": 365}},
		memoryCase{"recent", []string{"--days", "1", "--limit", "2"}, "recent", map[string]any{"days": 1, "limit": 2}},
		memoryCase{"recent", []string{"--limit", "50"}, "recent", map[string]any{"limit": 50}},
	)
	for _, id := range cardIDs {
		n, _ := strconv.ParseInt(id, 10, 64)
		cases = append(cases, memoryCase{"card", []string{id}, "get_card", map[string]any{"id": n}})
	}
	return cases
}

// seedMemoryCards seeds the search fixture and returns the config and five
// card ids as strings.
func seedMemoryCards(t *testing.T) (config.Config, []string) {
	t.Helper()
	e := seedSearchEnv(t)
	keys := make([]string, 0, len(e.byKey))
	for k := range e.byKey {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	ids := []string{strconv.FormatInt(e.byKey["brain-fts-decision"].ID, 10)}
	for _, k := range keys {
		id := strconv.FormatInt(e.byKey[k].ID, 10)
		if len(ids) < 5 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return memoryCfg(e.dataDir), ids
}

// TestMemoryCLIMatchesMCP checks that for 20 argument sets the plain output is
// the MCP text plus a newline and the --json output has the same card ids in
// the same order as the MCP structured answer (SC-002).
//
// @created-by T019
// @spec FR-020
// @spec FR-023
func TestMemoryCLIMatchesMCP(t *testing.T) {
	cfg, ids := seedMemoryCards(t)
	cs := mcpClient(t, cfg)
	cases := memoryCases(ids)
	if len(cases) != 20 {
		t.Fatalf("argument sets = %d; want 20", len(cases))
	}
	for _, tc := range cases {
		name := tc.cmd + " " + strings.Join(tc.cli, " ")
		t.Run(name, func(t *testing.T) {
			wantText, wantStruct := mcpAnswer(t, cs, tc.tool, tc.mcp)
			wantIDs := answerIDs(t, tc.tool, wantStruct)

			code, stdout, stderr := runMemoryCLI(t, cfg, "", tc.cmd, tc.cli...)
			if code != ExitOK || stderr != "" {
				t.Fatalf("plain: exit = %d, stderr %q; want 0 and empty", code, stderr)
			}
			if stdout != wantText+"\n" {
				t.Errorf("plain stdout = %q; want the MCP text plus a newline %q", stdout, wantText+"\n")
			}

			code, stdout, stderr = runMemoryCLI(t, cfg, "", tc.cmd, append([]string{"--json"}, tc.cli...)...)
			if code != ExitOK || stderr != "" {
				t.Fatalf("json: exit = %d, stderr %q; want 0 and empty", code, stderr)
			}
			if !strings.HasSuffix(stdout, "\n") || !json.Valid([]byte(stdout)) {
				t.Fatalf("json stdout is not one JSON value with a newline: %q", stdout)
			}
			if gotIDs := answerIDs(t, tc.tool, []byte(stdout)); !slices.Equal(gotIDs, wantIDs) {
				t.Errorf("json card ids = %v; want %v", gotIDs, wantIDs)
			}
		})
	}
}

// TestDecisionsDefaultsToWorkingFolderProject checks that decisions without
// --project uses the project of the working folder.
//
// @created-by T019
// @spec FR-020
func TestDecisionsDefaultsToWorkingFolderProject(t *testing.T) {
	cfg, _ := seedMemoryCards(t)
	cs := mcpClient(t, cfg)
	wantText, _ := mcpAnswer(t, cs, "get_decisions", map[string]any{"project": "acme-store"})

	code, stdout, stderr := runMemoryCLI(t, cfg, `C:\Projects\acme-store`, "decisions")
	if code != ExitOK || stderr != "" {
		t.Fatalf("exit = %d, stderr %q; want 0", code, stderr)
	}
	if stdout != wantText+"\n" {
		t.Errorf("stdout = %q; want %q", stdout, wantText+"\n")
	}
}

// TestDecisionsNoProject checks the usage error of decisions in a folder
// without a project.
//
// @created-by T019
// @spec FR-020
func TestDecisionsNoProject(t *testing.T) {
	cfg, _ := seedMemoryCards(t)
	code, stdout, stderr := runMemoryCLI(t, cfg, "", "decisions")
	if code != ExitUsage {
		t.Errorf("exit = %d; want 2", code)
	}
	if strings.TrimSpace(stderr) != "decisions: no project; use --project <slug>" {
		t.Errorf("stderr = %q", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q; want empty", stdout)
	}
}

// TestMemoryCLIErrors checks exit codes and that stdout stays empty on errors.
//
// @created-by T019
// @spec FR-020
func TestMemoryCLIErrors(t *testing.T) {
	cfg, _ := seedMemoryCards(t)
	missing := memoryCfg(filepath.Join(t.TempDir(), "none"))
	storeMsg := "store not found: " + config.StorePath(missing.DataDir)

	tests := []struct {
		name     string
		cfg      config.Config
		cmd      string
		args     []string
		wantCode int
		wantErr  string // substring of stderr
	}{
		{"card not a number", cfg, "card", []string{"abc"}, ExitUsage, "card"},
		{"card no argument", cfg, "card", nil, ExitUsage, "card"},
		{"card zero", cfg, "card", []string{"0"}, ExitUsage, "card"},
		{"card unknown", cfg, "card", []string{"999999"}, ExitFailure, "card not found: 999999"},
		{"decisions bad limit", cfg, "decisions", []string{"--project", "acme-store", "--limit", "99"}, ExitFailure, "invalid limit"},
		{"recent bad days", cfg, "recent", []string{"--days", "999"}, ExitFailure, "invalid days"},
		{"decisions limit 0", cfg, "decisions", []string{"--project", "acme-store", "--limit", "0"}, ExitFailure, "invalid limit"},
		{"recent limit 0", cfg, "recent", []string{"--limit", "0"}, ExitFailure, "invalid limit"},
		{"recent days 0", cfg, "recent", []string{"--days", "0"}, ExitFailure, "invalid days"},
		{"decisions missing store", missing, "decisions", []string{"--project", "acme-store"}, ExitFailure, storeMsg},
		{"recent missing store", missing, "recent", nil, ExitFailure, storeMsg},
		{"card missing store", missing, "card", []string{"1"}, ExitFailure, storeMsg},
	}
	for _, tc := range tests {
		for _, asJSON := range []bool{false, true} {
			args := tc.args
			if asJSON {
				args = append([]string{"--json"}, tc.args...)
			}
			t.Run(tc.name+" json="+strconv.FormatBool(asJSON), func(t *testing.T) {
				code, stdout, stderr := runMemoryCLI(t, tc.cfg, "", tc.cmd, args...)
				if code != tc.wantCode {
					t.Errorf("exit = %d; want %d; stderr %q", code, tc.wantCode, stderr)
				}
				if !strings.Contains(stderr, tc.wantErr) {
					t.Errorf("stderr = %q; want it to contain %q", stderr, tc.wantErr)
				}
				if stdout != "" {
					t.Errorf("stdout = %q; want empty", stdout)
				}
			})
		}
	}
}

// TestMemoryCLINoDaemon checks that the read commands work while no daemon
// runs: the test data folder has no daemon, and the answers still come from the store.
//
// @created-by T019
// @spec FR-024
func TestMemoryCLINoDaemon(t *testing.T) {
	cfg, ids := seedMemoryCards(t)
	for _, tc := range []struct {
		cmd  string
		args []string
	}{
		{"decisions", []string{"--project", "acme-store"}},
		{"recent", nil},
		{"card", []string{ids[0]}},
	} {
		code, stdout, stderr := runMemoryCLI(t, cfg, "", tc.cmd, tc.args...)
		if code != ExitOK || stdout == "" || stderr != "" {
			t.Errorf("%s: exit = %d, stdout %q, stderr %q; want 0, an answer, no error", tc.cmd, code, stdout, stderr)
		}
	}
}
