package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/mcpserver"
)

// TestMCPExplainFolderPath checks explain_scope for a markdown folder that is not in a git
// repository (phase-6 review). A mapped (team) folder is team with kind folder and its rule; an
// unmapped folder is personal and, under the team ceiling, gives the hidden reply that names
// nothing. The server without a profile explains the personal folder, so the hidden reply is not
// an accident.
//
// @created-by T049
// @spec FR-026
// @spec FR-027
func TestMCPExplainFolderPath(t *testing.T) {
	cfg, _, _, teamFolder, personalFolder := mcpExplainBuild(t, true)
	profile := mcpExplainServer(t, cfg, "--profile", "docs-writer")

	var team mcpserver.ExplainAnswer
	mcpServerCall(t, profile, "explain_scope", map[string]any{"path": teamFolder}).decode(t, &team)
	if team.Kind != "folder" || team.Scope != "team" || !strings.Contains(team.Rule, folderTeamName) {
		t.Errorf("explain_scope team folder = %+v, want a team folder with the rule of %q", team, folderTeamName)
	}
	if team.Indexed == nil || !*team.Indexed {
		t.Errorf("explain_scope team folder indexed = %v, want true", team.Indexed)
	}

	r := mcpServerCall(t, profile, "explain_scope", map[string]any{"path": personalFolder})
	var hidden map[string]any
	r.decode(t, &hidden)
	if hidden["kind"] != "hidden" || hidden["message"] != "not in team scope" {
		t.Errorf("explain_scope personal folder = %v, want the hidden reply", hidden)
	}
	for _, leak := range []string{personalFolder, filepath.ToSlash(personalFolder), filepath.Base(personalFolder)} {
		if strings.Contains(r.whole, leak) {
			t.Errorf("hidden reply names the personal folder (%q): %s", leak, r.whole)
		}
	}

	open := mcpExplainServer(t, cfg)
	var mine mcpserver.ExplainAnswer
	mcpServerCall(t, open, "explain_scope", map[string]any{"path": personalFolder, "scope": "all"}).decode(t, &mine)
	if mine.Kind != "folder" || mine.Scope != "personal" || mine.Indexed == nil || !*mine.Indexed {
		t.Errorf("explain_scope personal folder without a profile = %+v, want an indexed personal folder", mine)
	}
}

// TestMCPExplainURLAndUnindexedPath checks explain_scope with the url input and with a path that
// the daemon has not seen (phase-6 review). Under the profile docs-writer: the url of the team
// origin is team; a repository path whose origin matches a live allowlist pattern but that was
// never collected is team with indexed false; the url and the path of other origins give the
// hidden reply.
//
// @created-by T049
// @spec FR-026
// @spec FR-017
func TestMCPExplainURLAndUnindexedPath(t *testing.T) {
	cfg, _, _, _, _ := mcpExplainBuild(t, false)
	// A live wildcard pattern: no collected repository has an origin that matches it.
	sources := "version: 1\nrepos:\n  - github.com/acme/team-kb\n  - github.com/acme/new-*\nfolders: []\n"
	if err := os.WriteFile(filepath.Join(cfg.BundlePath, "sources.yaml"), []byte(sources), 0o644); err != nil {
		t.Fatal(err)
	}
	profile := mcpExplainServer(t, cfg, "--profile", "docs-writer")

	var byURL mcpserver.ExplainAnswer
	mcpServerCall(t, profile, "explain_scope", map[string]any{"url": "https://" + mcpExplainTeamOrigin + ".git"}).decode(t, &byURL)
	if byURL.Kind != "repo" || byURL.Scope != "team" || byURL.Origin != mcpExplainTeamOrigin ||
		!strings.Contains(byURL.Rule, "pattern") || byURL.Indexed == nil || !*byURL.Indexed {
		t.Errorf("explain_scope team url = %+v, want an indexed team repo with a pattern rule", byURL)
	}

	fresh := makeGitRepo(t, "fresh-clone", "https://github.com/acme/new-docs.git")
	var live mcpserver.ExplainAnswer
	mcpServerCall(t, profile, "explain_scope", map[string]any{"path": fresh}).decode(t, &live)
	if live.Kind != "repo" || live.Scope != "team" || live.Rule != "pattern github.com/acme/new-*" ||
		live.Indexed == nil || *live.Indexed {
		t.Errorf("explain_scope not-indexed team path = %+v, want team, rule of the wildcard, indexed false", live)
	}

	other := makeGitRepo(t, "other-clone", "https://github.com/jdoe/elsewhere.git")
	for name, args := range map[string]map[string]any{
		"personal url":           {"url": "https://github.com/jdoe/elsewhere.git"},
		"not-indexed other path": {"path": other},
	} {
		r := mcpServerCall(t, profile, "explain_scope", args)
		var hidden map[string]any
		r.decode(t, &hidden)
		if hidden["kind"] != "hidden" {
			t.Errorf("explain_scope %s = %v, want the hidden reply", name, hidden)
		}
		if strings.Contains(r.whole, "elsewhere") || strings.Contains(r.whole, other) {
			t.Errorf("hidden reply for %s names the source: %s", name, r.whole)
		}
	}
}
