package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// TestMCPNotFoundNamesDatabasePath checks that the not-found error names the
// database file and not the profile file.
//
// @created-by T050
// @spec FR-005
func TestMCPNotFoundNamesDatabasePath(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, ConfigPath: filepath.Join(dir, "config.toml")}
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

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "about_me"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError || len(res.Content) == 0 {
		t.Fatalf("want an error result, got %+v", res)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	want := "memortex database not found at " + config.StorePath(dir) + "; start the daemon: memortex run"
	if text != want {
		t.Fatalf("text = %q; want %q", text, want)
	}
	if profile := config.ResolveProfilePath("", cfg.ConfigPath); strings.Contains(text, profile) {
		t.Fatalf("text names the profile path %q", profile)
	}
}

// TestProfilePathFromStore checks that the profile.path setting wins when it
// is set and the default file is used when it is not.
//
// @created-by T022
// @spec FR-004
func TestProfilePathFromStore(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	cases := []struct {
		name    string
		setting string
		want    string
	}{
		{"absent", "", config.ResolveProfilePath("", cfgPath)},
		{"relative", "me/profile.md", filepath.Join(filepath.Dir(cfgPath), "me", "profile.md")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			t.Cleanup(func() { _ = st.Close() })
			if tc.setting != "" {
				if err := st.SetSetting(t.Context(), profilePathSetting, tc.setting); err != nil {
					t.Fatalf("SetSetting: %v", err)
				}
			}
			if got := profilePathFromStore(t.Context(), st, cfgPath); got != tc.want {
				t.Fatalf("path = %q; want %q", got, tc.want)
			}
		})
	}
}

// TestCurrentProjectSlug checks the project slug of the working folder of the
// mcp command (research R11). Windows paths are plain strings here, so the
// test gives the same result on every OS.
//
// @created-by T015
// @spec FR-032
func TestCurrentProjectSlug(t *testing.T) {
	const home = `C:\Users\alex`
	// Built at run time from parts, never as one literal (secret scanner).
	secret := "sk-" + "ant-" + strings.Repeat("A1b2", 6)

	tests := []struct {
		name string
		cwd  string
		want string
	}{
		{"last folder", `C:\Projects\stargazer\lib`, "lib"},
		{"project folder", `C:\Projects\stargazer`, "stargazer"},
		{"claude worktree", `C:\Projects\stargazer\.claude\worktrees\infinite-loader-815539`, "stargazer"},
		{"home folder", home, ""},
		{"empty cwd", "", ""},
		// The secret is masked before the rules run. The masked worktree name
		// still maps to the repo; a masked last folder gives no project.
		{"masked worktree name", `C:\Projects\stargazer\.claude\worktrees\` + secret, "stargazer"},
		{"masked last folder", `C:\Projects\` + secret, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := currentProjectSlug(tc.cwd, config.Config{}, home)
			if got != tc.want {
				t.Errorf("currentProjectSlug(%q) = %q; want %q", tc.cwd, got, tc.want)
			}
			if strings.Contains(got, strings.ToLower(secret)) {
				t.Errorf("slug %q holds the secret", got)
			}
		})
	}
}

// TestMCPGetCardOwnCardHasNoOrigin checks that get_card on an own card prints
// no "Origin:" line. The MCP server opens its own read-only store, so it must
// load the instance id from instance.json (FR-017).
//
// @spec FR-017
func TestMCPGetCardOwnCardHasNoOrigin(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, ConfigPath: filepath.Join(dir, "config.toml"), InstanceName: "home"}

	_, instOpt, err := loadInstance(cfg)
	if err != nil {
		t.Fatalf("loadInstance: %v", err)
	}
	rw, err := store.Open(ctx, config.StorePath(dir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	cards := storetest.SeedCards(t, rw, []store.Card{{
		Type: "note", Title: "Own card", Summary: "Own summary", AtomsJSON: "[]", Importance: 2,
	}})
	if cards[0].Origin == "" {
		t.Fatal("the seeded card has no origin; the test needs an own card with an origin")
	}

	srv := newMCPServer(cfg)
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
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	})

	text, isErr := callText(t, cs, "get_card", map[string]any{"id": cards[0].ID})
	if isErr {
		t.Fatalf("get_card failed: %q", text)
	}
	if !strings.Contains(text, "Own card") {
		t.Fatalf("get_card text has no card title: %q", text)
	}
	if strings.Contains(text, "Origin:") {
		t.Errorf("get_card text of an own card has an Origin line: %q", text)
	}
}

// TestMCPListDueUsesConfigDateField checks that the [due] settings of the config reach the
// list_due tool: with date_field = "due", the tool reads the "due" key and ignores the
// default "next_action_date" key.
//
// @created-by T017
// @spec FR-002
func TestMCPListDueUsesConfigDateField(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, ConfigPath: filepath.Join(dir, "config.toml"), InstanceName: "home"}
	cfg.Due = config.Due{
		DateField:       "due",
		OwnerField:      config.DefaultDueOwnerField,
		NextActionField: config.DefaultDueNextActionField,
		StatusField:     config.DefaultDueStatusField,
		ClosedStatuses:  config.DefaultDueClosedStatuses(),
		Days:            config.DefaultDueDays,
		StallDays:       config.DefaultDueStallDays,
	}

	_, instOpt, err := loadInstance(cfg)
	if err != nil {
		t.Fatalf("loadInstance: %v", err)
	}
	rw, err := store.Open(ctx, config.StorePath(dir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })

	today := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	// The "due" key is 3 days late. The default key is far away, so only a server that reads
	// "due" shows the note as overdue.
	meta, err := json.Marshal(map[string]any{"frontmatter": map[string]any{
		"due":              "2026-06-07",
		"next_action_date": "2027-06-07",
	}})
	if err != nil {
		t.Fatalf("encode frontmatter: %v", err)
	}
	srcID, err := rw.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	_, err = rw.ApplyDocUpdate(ctx, store.DocUpdate{
		SourceID: srcID, Path: "late.md", Title: "Late note", MetaJSON: string(meta), OccurredAt: today,
		File: store.SourceFile{
			SourceID: srcID, Path: "late.md", SizeBytes: 64, State: "active", FileHash: "sha256:late",
		},
		Parts: []store.DocPart{{Text: "Body", Heading: "Doc", Part: 1, Parts: 1}},
	})
	if err != nil {
		t.Fatalf("ApplyDocUpdate: %v", err)
	}

	srv := newMCPServer(cfg, mcpserver.WithClock(func() time.Time { return today }))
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
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	})

	text, isErr := callText(t, cs, "list_due", map[string]any{"scope": "all"})
	if isErr {
		t.Fatalf("list_due failed: %q", text)
	}
	if !strings.Contains(text, "OVERDUE 3d") || !strings.Contains(text, "late.md") {
		t.Errorf("list_due text does not show late.md as overdue by the \"due\" key: %q", text)
	}
}

// TestDueDefaultsMatchConfig checks that the default due settings of the MCP server equal the
// settings built from the config defaults, so the two copies of the defaults cannot drift.
//
// @created-by T017
// @spec FR-006
func TestDueDefaultsMatchConfig(t *testing.T) {
	defaults := config.Due{
		DateField:       config.DefaultDueDateField,
		OwnerField:      config.DefaultDueOwnerField,
		NextActionField: config.DefaultDueNextActionField,
		StatusField:     config.DefaultDueStatusField,
		ClosedStatuses:  config.DefaultDueClosedStatuses(),
		Days:            config.DefaultDueDays,
		StallDays:       config.DefaultDueStallDays,
	}
	if got, want := dueSettings(defaults), mcpserver.DefaultDueSettings(); !reflect.DeepEqual(got, want) {
		t.Errorf("config defaults = %+v; mcpserver defaults = %+v", got, want)
	}
}
