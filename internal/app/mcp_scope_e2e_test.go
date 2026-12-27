package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/search"
)

// mcpScopeSearch calls the search tool of the MCP server of cfg through an in-memory transport
// and decodes the structured answer. An empty scope leaves the argument out.
//
// @created-by T016
// @spec SC-001
func mcpScopeSearch(t *testing.T, cfg config.Config, query, scope string) mcpserver.SearchAnswer {
	t.Helper()
	return mcpServerSearch(t, newMCPServer(cfg), query, scope)
}

// mcpServerSearch calls the search tool of srv through an in-memory transport and decodes the
// structured answer. An empty scope leaves the argument out.
//
// @created-by T022
// @spec SC-001
func mcpServerSearch(t *testing.T, srv *mcpserver.Server, query, scope string) mcpserver.SearchAnswer {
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

	args := map[string]any{"query": query, "limit": 50}
	if scope != "" {
		args["scope"] = scope
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: args})
	if err != nil {
		t.Fatalf("search scope %q: %v", scope, err)
	}
	if res.IsError {
		t.Fatalf("search scope %q returned a tool error: %+v", scope, res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("encode structured content: %v", err)
	}
	var ans mcpserver.SearchAnswer
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatalf("decode search answer: %v; %s", err, raw)
	}
	return ans
}

// mcpScopeCards holds the config and the card ids of the scope control set.
//
// @created-by T022
type mcpScopeCards struct {
	cfg                    config.Config
	repo, folder, personal int64
}

// mcpScopeFixture builds the control set of the scope tests: markdown sources in an allowlisted
// repository (team), a folder that the allowlist maps (team) and a personal folder, all with
// the same shared word. The collector, the carder (a fake provider), the store and the scope
// runner are real. The returned config points to the data folder that holds the cards.
//
// @created-by T022
// @spec SC-001
func mcpScopeFixture(t *testing.T) mcpScopeCards {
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

	repoRoot := makeGitRepo(t, mdControlLongName, "https://github.com/acme/team-kb.git")
	repoNotes := filepath.Join(repoRoot, "docs")
	teamFolder, personalFolder := mdControlLongDir(t), mdLifeRoot(t)
	mdLifeWrite(t, repoNotes, "repo.md", "zqrepo1")
	mdLifeWrite(t, teamFolder, "folder.md", "zqfolder1")
	mdLifeWrite(t, personalFolder, "mine.md", "zqpersonal1")

	cfg := mdLifeConfig(t, map[string]string{"repo": repoNotes, "team": teamFolder, "mine": personalFolder})
	// Use the data folder of the store, so the MCP server reads the same database.
	cfg.DataDir = base.DataDir
	rows := env.start(t, cfg)
	for _, name := range []string{"repo", "team", "mine"} {
		env.run(t, env.job(t, cfg, rows[name]))
	}
	env.drain(t)

	bundleDir := filepath.Join(t.TempDir(), "bundle")
	mdControlWriteBundle(t, bundleDir, true)
	runner := newScopeRunner(newFakeExportClock(), env.st, bundleDir,
		map[string]string{folderTeamName: teamFolder}, discardLog())
	runner.recompute(t.Context())

	return mcpScopeCards{
		cfg:      cfg,
		repo:     mdControlCardID(t, cfg.DataDir, "zqrepo1"),
		folder:   mdControlCardID(t, cfg.DataDir, "zqfolder1"),
		personal: mdControlCardID(t, cfg.DataDir, "zqpersonal1"),
	}
}

// TestMCPScopeTeamSearchControlSet is the end-to-end test of User Story 1. Three markdown
// sources hold files with the same shared word: one in an allowlisted repository (team), one in
// a folder that the allowlist maps (team) and one personal folder. The config, the collector,
// the carder (a fake provider), the store and the scope runner are real. The search tool of the
// MCP server, over an in-memory transport, is called with the scope team: it returns 0 personal
// items and only items with scope team. The same search with the scope all returns the personal
// item, so the filter is the cause of the empty personal result.
//
// @created-by T016
// @spec SC-001
func TestMCPScopeTeamSearchControlSet(t *testing.T) {
	cards := mcpScopeFixture(t)
	cfg := cards.cfg
	repoCard, folderCard, personalCard := cards.repo, cards.folder, cards.personal

	// SC-001: the scope team returns 0 personal items and at least one team item.
	team := mcpScopeSearch(t, cfg, mdControlWord, "team")
	if team.EffectiveScope != "team" {
		t.Errorf("scope team: effective_scope = %q, want team", team.EffectiveScope)
	}
	var teamIDs []int64
	for _, c := range team.Cards {
		teamIDs = append(teamIDs, c.ID)
		if c.Scope != "team" {
			t.Errorf("scope team: card %d has scope %q, want team", c.ID, c.Scope)
		}
		if c.ID == personalCard {
			t.Errorf("scope team returned the personal card %d", c.ID)
		}
	}
	slices.Sort(teamIDs)
	if want := []int64{repoCard, folderCard}; !slices.Equal(teamIDs, sortedIDs(want)) {
		t.Errorf("scope team: card ids = %v, want the team cards %v", teamIDs, sortedIDs(want))
	}
	if team.Count == 0 {
		t.Error("scope team returned no card: the test would pass by accident")
	}

	// The scope all returns the personal card too, so the scope filter is the cause.
	all := mcpScopeSearch(t, cfg, mdControlWord, "all")
	if all.EffectiveScope != "all" {
		t.Errorf("scope all: effective_scope = %q, want all", all.EffectiveScope)
	}
	var allIDs []int64
	for _, c := range all.Cards {
		allIDs = append(allIDs, c.ID)
	}
	if !slices.Contains(allIDs, personalCard) {
		t.Errorf("scope all: card ids = %v, want the personal card %d", allIDs, personalCard)
	}
}

// sortedIDs returns a sorted copy of ids.
//
// @created-by T016
func sortedIDs(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}
