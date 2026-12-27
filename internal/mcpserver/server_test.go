package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// connect starts the server over in-memory transports and returns a client session.
//
// @created-by T007
func connect(t *testing.T, open Opener, path string) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	srv := New(open, path, "test")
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

// callText calls a tool and returns the IsError flag and the first text block.
func callText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (bool, string) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("CallTool %s: no content", name)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("CallTool %s: first block is %T, want text", name, res.Content[0])
	}
	return res.IsError, tc.Text
}

// TestListToolsExact checks the four tools, their descriptions and input schemas.
//
// @created-by T007
// @spec FR-001
func TestListToolsExact(t *testing.T) {
	cs := connect(t, func(context.Context) (*store.Store, error) { return nil, fs.ErrNotExist }, "x.sqlite")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Description == "" {
			t.Errorf("tool %s: empty description", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %s: no input schema", tool.Name)
		}
	}
	slices.Sort(names)
	want := []string{"about_me", "explain_scope", "find_similar_features", "get_card", "get_decisions", "get_project_summary", "list_due", "list_sources", "rate_card", "recent", "record_note", "record_outcome", "search", "search_context"}
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v; want %v", names, want)
	}
}

// contractToolNames reads the tool names from the "Tool list" section of the tool contract.
//
// @created-by T048
func contractToolNames(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "specs", "018-mcp-agent-tools", "contracts", "mcp-tools.md"))
	if err != nil {
		t.Fatalf("read contract: %v", err)
	}
	_, after, ok := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "## Tool list")
	if !ok {
		t.Fatalf("contract has no Tool list section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	var names []string
	for _, m := range regexp.MustCompile("`([a-z][a-z0-9_]*)`").FindAllStringSubmatch(section, -1) {
		names = append(names, m[1])
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// TestToolListMatchesContract checks the fourteen tool names, descriptions with a work stage,
// input schemas and the match with the contract "Tool list".
//
// @created-by T048
// @modified-by T006
// @modified-by T028
// @modified-by T029
// @spec FR-001
// @spec SC-001
func TestToolListMatchesContract(t *testing.T) {
	cs := connect(t, func(context.Context) (*store.Store, error) { return nil, fs.ErrNotExist }, "x.sqlite")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	exempt := map[string]bool{"search": true, "get_card": true, "recent": true, "about_me": true, "record_note": true, "rate_card": true, "list_due": true, "explain_scope": true, "list_sources": true}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("tool %s: empty description", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %s: no input schema", tool.Name)
		}
		if !exempt[tool.Name] && !strings.HasPrefix(tool.Description, "Spec Kit ") {
			t.Errorf("tool %s: description does not start with a work stage: %q", tool.Name, tool.Description)
		}
	}
	slices.Sort(names)
	if len(names) != 14 {
		t.Errorf("tool count = %d; want 14", len(names))
	}
	// The 018 contract lists nine tools; record_note comes from the 022 contract
	// rate_card from the 028 contract, list_due from the 033 contract the two source tools from 034.
	want := append(contractToolNames(t), "record_note", "rate_card", "list_due", "explain_scope", "list_sources")
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v; contract lists %v", names, want)
	}
}

// TestNoDatabaseError checks the plain-words error for a missing database file.
//
// @created-by T007
// @spec FR-005
func TestNoDatabaseError(t *testing.T) {
	path := filepath.Join("data", "brain.sqlite")
	open := func(context.Context) (*store.Store, error) {
		return nil, fmt.Errorf("open: %w", fs.ErrNotExist)
	}
	cs := connect(t, open, path)
	isErr, text := callText(t, cs, "about_me", nil)
	if !isErr {
		t.Fatalf("isError = false; want true")
	}
	want := "memortex database not found at " + path + "; start the daemon: memortex run"
	if text != want {
		t.Fatalf("text = %q; want %q", text, want)
	}
}

// TestSchemaMismatchError checks that the error names both versions.
//
// @created-by T007
// @spec FR-005
func TestSchemaMismatchError(t *testing.T) {
	open := func(context.Context) (*store.Store, error) {
		return nil, &store.SchemaMismatchError{Found: 2, Want: 3}
	}
	cs := connect(t, open, "brain.sqlite")
	isErr, text := callText(t, cs, "about_me", nil)
	if !isErr {
		t.Fatalf("isError = false; want true")
	}
	want := "memortex database schema is version 2, this memortex needs 3; " +
		"update memortex or start the daemon to migrate"
	if text != want {
		t.Fatalf("text = %q; want %q", text, want)
	}
}

// TestFailedOpenIsRetried checks that a failed open is not cached, a later
// successful open is used, and a successful open is kept.
//
// @created-by T007
// @spec FR-005
func TestFailedOpenIsRetried(t *testing.T) {
	good, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = good.Close() })

	var calls atomic.Int32
	open := func(context.Context) (*store.Store, error) {
		if calls.Add(1) == 1 {
			return nil, errors.Join(errors.New("first try"), fs.ErrNotExist)
		}
		return good, nil
	}
	cs := connect(t, open, "brain.sqlite")

	isErr, text := callText(t, cs, "about_me", nil)
	if !isErr || text == "" {
		t.Fatalf("first call: isError=%v text=%q; want an error", isErr, text)
	}
	notFound := "memortex database not found at brain.sqlite; start the daemon: memortex run"
	if text != notFound {
		t.Fatalf("first call text = %q; want %q", text, notFound)
	}
	// Second call: the open succeeds, so the answer is no longer the missing-database error.
	_, text = callText(t, cs, "about_me", nil)
	if text == notFound {
		t.Fatalf("second call still reports a missing database: %q", text)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("opener calls after retry = %d; want 2", got)
	}
	// Further calls reuse the opened store.
	callText(t, cs, "about_me", nil)
	callText(t, cs, "recent", nil)
	if got := calls.Load(); got != 2 {
		t.Fatalf("opener calls after success = %d; want 2 (store is kept)", got)
	}
}

// TestUnknownErrorIsLogged checks that the cause of an unknown error goes to the
// logger while the agent sees only the fixed text.
func TestUnknownErrorIsLogged(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	open := func(context.Context) (*store.Store, error) { return nil, errors.New("disk exploded") }
	srv := New(open, "brain.sqlite", "test", WithLogger(log), WithProfilePath("profile.md"))
	if srv.profilePath != "profile.md" {
		t.Fatalf("profilePath = %q; want profile.md", srv.profilePath)
	}
	st, ct := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(t.Context(), st) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	isErr, text := callText(t, cs, "about_me", nil)
	if !isErr || text != "memortex database error: could not read the database" {
		t.Fatalf("isError=%v text=%q", isErr, text)
	}
	if !strings.Contains(buf.String(), "disk exploded") {
		t.Fatalf("log = %q; want the cause", buf.String())
	}
}

// TestLimitDaysSchemaOptional checks that limit and days stay optional integers.
func TestLimitDaysSchemaOptional(t *testing.T) {
	cs := connect(t, func(context.Context) (*store.Store, error) { return nil, fs.ErrNotExist }, "x.sqlite")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "search" && tool.Name != "recent" {
			continue
		}
		raw, _ := json.Marshal(tool.InputSchema)
		var sch struct {
			Required   []string                  `json:"required"`
			Properties map[string]map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(raw, &sch); err != nil {
			t.Fatalf("schema: %v", err)
		}
		for _, f := range []string{"limit", "days"} {
			p, ok := sch.Properties[f]
			if !ok {
				continue
			}
			if slices.Contains(sch.Required, f) {
				t.Errorf("%s.%s is required", tool.Name, f)
			}
			if !strings.Contains(fmt.Sprint(p["type"]), "integer") {
				t.Errorf("%s.%s type = %v; want integer", tool.Name, f, p["type"])
			}
		}
	}
}

// TestDataToolDescriptionsMentionScope checks that the data tools explain the scope argument.
//
// @created-by T015
// @spec FR-030
func TestDataToolDescriptionsMentionScope(t *testing.T) {
	cs := connect(t, func(context.Context) (*store.Store, error) { return nil, fs.ErrNotExist }, "x.sqlite")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	descriptions := map[string]string{}
	for _, tool := range res.Tools {
		descriptions[tool.Name] = tool.Description
	}
	for _, name := range []string{"search", "search_context", "get_card", "recent", "about_me", "get_project_summary", "find_similar_features", "get_decisions", "list_due", "explain_scope", "list_sources"} {
		desc, ok := descriptions[name]
		if !ok {
			t.Errorf("tool %s is not listed", name)
			continue
		}
		if !strings.Contains(desc, "scope") {
			t.Errorf("tool %s: description does not mention scope: %q", name, desc)
		}
	}
}
