package app

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/search"
)

// Fixture values of the explain end-to-end test.
const (
	mcpExplainTeamOrigin     = "github.com/acme/team-kb"
	mcpExplainPersonalOrigin = "github.com/jdoe/private-notes"
	mcpExplainPersonalName   = "personal-sandbox-2024-private-notes-x"
)

// mcpToolReply is the reply of one tool call: the structured answer and the whole result
// (text and structured parts) as JSON, for a scan for leaks.
//
// @created-by T040
type mcpToolReply struct {
	structured []byte
	whole      string
}

// decode reads the structured answer into v.
//
// @created-by T040
func (r mcpToolReply) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.structured, v); err != nil {
		t.Fatalf("decode structured answer: %v; %s", err, r.structured)
	}
}

// mcpServerCall calls the tool name of srv through an in-memory transport.
//
// @created-by T040
// @spec FR-026
func mcpServerCall(t *testing.T, srv *mcpserver.Server, name string, args map[string]any) mcpToolReply {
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
	if res.IsError {
		t.Fatalf("%s returned a tool error: %+v", name, res.Content)
	}
	structured, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("encode structured content: %v", err)
	}
	whole, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("encode result: %v", err)
	}
	return mcpToolReply{structured: structured, whole: string(whole)}
}

// mcpExplainFixture builds two collected repositories: a team repository (its origin matches
// the bundle) and a personal repository (its origin does not). It collects a markdown file of
// each, recomputes the scope and writes a real config.toml with the profile docs-writer.
//
// @created-by T040
// @spec SC-005
func mcpExplainFixture(t *testing.T) (cfg config.Config, teamRoot, personalRoot string) {
	t.Helper()
	cfg, teamRoot, personalRoot, _, _ = mcpExplainBuild(t, false)
	return cfg, teamRoot, personalRoot
}

// mcpExplainBuild is the body of mcpExplainFixture. With withFolders it also collects two
// markdown folders that are not in a git repository: teamFolder (mapped by the allowlist folder
// name) and personalFolder (not mapped).
//
// @created-by T049
// @spec SC-005
func mcpExplainBuild(t *testing.T, withFolders bool) (cfg config.Config, teamRoot, personalRoot, teamFolder, personalFolder string) {
	t.Helper()
	st, base := openCollectorsStore(t)
	clk := &mdLifeClock{now: time.Now().UTC().Truncate(time.Second)}
	prov := &mdLifeProvider{}
	env := &mdLifeEnv{
		st: st, clk: clk, prov: prov,
		card:  carder.New(st, prov, carder.WithClock(clk)),
		srch:  search.New(st, search.WithClock(clk.Now)),
		calls: func() int { return int(prov.calls.Load()) },
	}

	teamRoot = makeGitRepo(t, mdControlLongName, "https://"+mcpExplainTeamOrigin+".git")
	personalRoot = makeGitRepo(t, mcpExplainPersonalName, "https://"+mcpExplainPersonalOrigin+".git")
	mdLifeWrite(t, filepath.Join(teamRoot, "docs"), "team.md", "zqteamrepo1")
	mdLifeWrite(t, filepath.Join(personalRoot, "docs"), "mine.md", "zqpersonalrepo1")

	sources := map[string]string{
		"team":     filepath.Join(teamRoot, "docs"),
		"personal": filepath.Join(personalRoot, "docs"),
	}
	names := []string{"team", "personal"}
	var folderMap map[string]string
	if withFolders {
		teamFolder, personalFolder = mdControlLongDir(t), mdLifeRoot(t)
		mdLifeWrite(t, teamFolder, "folder.md", "zqteamfolder1")
		mdLifeWrite(t, personalFolder, "mine.md", "zqpersonalfolder1")
		sources["tfolder"], sources["pfolder"] = teamFolder, personalFolder
		names = append(names, "tfolder", "pfolder")
		folderMap = map[string]string{folderTeamName: teamFolder}
	}
	raw := mdLifeConfig(t, sources)
	raw.DataDir = base.DataDir
	rows := env.start(t, raw)
	for _, name := range names {
		env.run(t, env.job(t, raw, rows[name]))
	}
	env.drain(t)

	bundleDir := filepath.Join(t.TempDir(), "bundle")
	mdControlWriteBundle(t, bundleDir, withFolders)
	runner := newScopeRunner(newFakeExportClock(), env.st, bundleDir, folderMap, discardLog())
	runner.recompute(t.Context())

	// A real config.toml with the profile; the loader reads it like the mcp command does.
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
	cfg, err = config.Resolve(config.Overrides{ConfigPath: cfgPath, DataDir: base.DataDir},
		func(string) string { return "" }, runtime.GOOS, cfgDir)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if _, ok := cfg.MCPProfiles["docs-writer"]; !ok {
		t.Fatalf("config holds no docs-writer profile: %+v", cfg.MCPProfiles)
	}
	cfg.BundlePath = bundleDir
	return cfg, teamRoot, personalRoot, teamFolder, personalFolder
}

// mcpExplainServer builds the server the way the mcp command does, for the given flags.
//
// @created-by T040
func mcpExplainServer(t *testing.T, cfg config.Config, args ...string) *mcpserver.Server {
	t.Helper()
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

// TestMCPExplainProfileHidesPersonalSources is the end-to-end test of User Story 4. The config,
// the collector, the carder (a fake provider), the store, the scope runner and the server
// options of the mcp command are real. Two repositories are collected: a team one and a
// personal one. With the profile docs-writer, list_sources shows only the team repository and
// explain_scope for the personal path gives the hidden reply, which names nothing. The controls:
// explain_scope for the team path gives scope team with its rule, and the server without a
// profile lists both repositories, so the hidden result is not an accident.
//
// @created-by T040
// @spec FR-026
// @spec FR-027
// @spec SC-005
func TestMCPExplainProfileHidesPersonalSources(t *testing.T) {
	cfg, teamRoot, personalRoot := mcpExplainFixture(t)
	profile := mcpExplainServer(t, cfg, "--profile", "docs-writer")

	// Nothing of the personal repository may appear in any reply of the profile.
	leaks := []string{
		personalRoot, filepath.ToSlash(personalRoot), mcpExplainPersonalOrigin,
		mcpExplainPersonalName, "private-notes",
	}
	noLeak := func(what string, r mcpToolReply) {
		t.Helper()
		for _, l := range leaks {
			if strings.Contains(r.whole, l) {
				t.Errorf("%s names the personal repository (%q): %s", what, l, r.whole)
			}
		}
	}

	for _, tc := range []struct {
		name string
		args map[string]any
	}{{"default", nil}, {"scope all", map[string]any{"scope": "all"}}} {
		r := mcpServerCall(t, profile, "list_sources", tc.args)
		var list mcpserver.SourcesAnswer
		r.decode(t, &list)
		if list.Total != 1 || len(list.Sources) != 1 {
			t.Fatalf("list_sources %s: total %d, sources %+v, want only the team repository", tc.name, list.Total, list.Sources)
		}
		src := list.Sources[0]
		if src.Kind != "repo" || src.Name != mcpExplainTeamOrigin || src.Scope != "team" {
			t.Errorf("list_sources %s: source = %+v, want the team repository %s", tc.name, src, mcpExplainTeamOrigin)
		}
		noLeak("list_sources "+tc.name, r)
	}

	// explain_scope for the personal path: exactly the hidden reply.
	r := mcpServerCall(t, profile, "explain_scope", map[string]any{"path": personalRoot})
	var hidden map[string]any
	r.decode(t, &hidden)
	if hidden["kind"] != "hidden" || hidden["message"] != "not in team scope" {
		t.Errorf("explain_scope personal path = %v, want kind hidden and message %q", hidden, "not in team scope")
	}
	keys := make([]string, 0, len(hidden))
	for k := range hidden {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"effective_scope", "kind", "message"}; !slices.Equal(keys, want) {
		t.Errorf("hidden reply fields = %v, want %v", keys, want)
	}
	noLeak("explain_scope personal path", r)

	// Control 1: the team path is explained with its rule.
	var team mcpserver.ExplainAnswer
	mcpServerCall(t, profile, "explain_scope", map[string]any{"path": teamRoot}).decode(t, &team)
	if team.Kind != "repo" || team.Scope != "team" || !strings.Contains(team.Rule, "pattern") {
		t.Errorf("explain_scope team path = %+v, want a team repo with a pattern rule", team)
	}
	if team.Indexed == nil || !*team.Indexed {
		t.Errorf("explain_scope team path indexed = %v, want true", team.Indexed)
	}

	// Control 2: without a profile both repositories are listed and the personal path is explained.
	open := mcpExplainServer(t, cfg)
	var all mcpserver.SourcesAnswer
	mcpServerCall(t, open, "list_sources", map[string]any{"scope": "all", "kind": "repo"}).decode(t, &all)
	var names []string
	for _, s := range all.Sources {
		names = append(names, s.Name)
	}
	if all.Total != 2 || !slices.Contains(names, mcpExplainTeamOrigin) || !slices.Contains(names, mcpExplainPersonalOrigin) {
		t.Errorf("list_sources without a profile = %v (total %d), want both repositories", names, all.Total)
	}
	var mine mcpserver.ExplainAnswer
	mcpServerCall(t, open, "explain_scope", map[string]any{"path": personalRoot, "scope": "all"}).decode(t, &mine)
	if mine.Kind != "repo" || mine.Scope != "personal" {
		t.Errorf("explain_scope personal path without a profile = %+v, want a personal repo", mine)
	}
}
