package app

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/shod/memortex/internal/config"
)

// TestMCPProfileTeamCeilingEndToEnd is the end-to-end test of User Story 2. The control set
// holds team cards and one personal card. A real config.toml defines [mcp.profiles.docs-writer]
// with the ceiling team. The config loader reads it, and the same helper that the mcp command
// calls builds the server from the config and the --profile flag. The search tool, over an
// in-memory transport, gets the scope all: it returns only team cards. The control: the server
// without a profile returns the personal card for the same call, so the empty personal result
// is not an accident.
//
// @created-by T022
// @spec FR-006
// @spec SC-002
func TestMCPProfileTeamCeilingEndToEnd(t *testing.T) {
	cards := mcpScopeFixture(t)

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
	cfg, err := config.Resolve(config.Overrides{ConfigPath: cfgPath, DataDir: cards.cfg.DataDir},
		func(string) string { return "" }, runtime.GOOS, cfgDir)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if _, ok := cfg.MCPProfiles["docs-writer"]; !ok {
		t.Fatalf("config holds no docs-writer profile: %+v", cfg.MCPProfiles)
	}

	mcpEnv := func(args ...string) cmdEnv {
		fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		registerMCPFlags(fs)
		if err := fs.Parse(args); err != nil {
			t.Fatalf("parse flags: %v", err)
		}
		return cmdEnv{Stdout: io.Discard, Stderr: io.Discard, Config: cfg, Flags: fs}
	}

	srv, msg := newMCPCommandServer(mcpEnv("--profile", "docs-writer"))
	if msg != "" {
		t.Fatalf("profile docs-writer: %s", msg)
	}
	ans := mcpServerSearch(t, srv, mdControlWord, "all")
	if ans.EffectiveScope != "team" {
		t.Errorf("effective_scope = %q, want team", ans.EffectiveScope)
	}
	personal := 0
	for _, c := range ans.Cards {
		if c.Scope != "team" {
			t.Errorf("card %d has scope %q, want team", c.ID, c.Scope)
		}
		if c.ID == cards.personal {
			personal++
		}
	}
	if personal != 0 {
		t.Errorf("profile docs-writer returned %d personal cards, want 0", personal)
	}
	if len(ans.Cards) == 0 {
		t.Error("profile docs-writer returned no card: the test would pass by accident")
	}

	// Control: without a profile the same call returns the personal card.
	ctl, msg := newMCPCommandServer(mcpEnv())
	if msg != "" {
		t.Fatalf("no profile: %s", msg)
	}
	all := mcpServerSearch(t, ctl, mdControlWord, "all")
	found := false
	for _, c := range all.Cards {
		if c.ID == cards.personal {
			found = true
		}
	}
	if !found {
		t.Errorf("control: scope all without a profile did not return the personal card %d", cards.personal)
	}
}
