package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
)

// TestNewMCPServerWiresScopeSourceOptions checks that newMCPServer passes the three source
// options of explain_scope. The test fails when one option is missing.
//
// @created-by T038
// @spec FR-026
func TestNewMCPServerWiresScopeSourceOptions(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, ConfigPath: filepath.Join(dir, "config.toml")}
	if !newMCPServer(cfg).ScopeSourceWired() {
		t.Fatal("newMCPServer did not wire the resolver, the normalizer and the allowlist matcher")
	}
	srv, msg := newMCPCommandServer(cmdEnv{Config: cfg, Stderr: &strings.Builder{}})
	if msg != "" {
		t.Fatalf("newMCPCommandServer message = %q", msg)
	}
	if !srv.ScopeSourceWired() {
		t.Fatal("newMCPCommandServer did not wire the source options")
	}
}

// TestMCPSourceResolver checks the path input: the repository root and the normalized origin.
//
// @created-by T038
// @modified-by T049
// @spec FR-026
func TestMCPSourceResolver(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/acme/kb.git")
	sub := filepath.Join(repo, "docs")

	root, origin, ok := mcpSourceResolver(sub)
	if !ok {
		t.Fatal("mcpSourceResolver did not resolve a path inside a repository")
	}
	if filepath.Base(root) != "r" {
		t.Errorf("root = %q, want the repository root", root)
	}
	if origin != "github.com/acme/kb" {
		t.Errorf("origin = %q, want github.com/acme/kb", origin)
	}

	noOrigin := makeGitRepo(t, "n", "")
	if _, o, ok := mcpSourceResolver(noOrigin); !ok || o != "" {
		t.Errorf("repository without origin: origin = %q ok = %v, want empty origin and ok", o, ok)
	}
	// A path outside a repository is a candidate source folder: its path is the root and the
	// origin is empty, so the store looks it up in scope_folders (phase-6 review).
	dir := t.TempDir()
	if r, o, ok := mcpSourceResolver(dir); !ok || o != "" || r == "" {
		t.Errorf("folder outside a repository: root = %q origin = %q ok = %v, want the path as root, no origin, ok", r, o, ok)
	}
}

// TestMCPOriginNormalizer checks the url input: same normalization as the recompute.
//
// @created-by T038
// @spec FR-026
func TestMCPOriginNormalizer(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://github.com/Acme/KB.git", "github.com/acme/kb"},
		{"git@github.com:acme/kb.git", "github.com/acme/kb"},
		{"not a url", ""},
	} {
		if got := mcpOriginNormalizer(tc.in); got != tc.want {
			t.Errorf("mcpOriginNormalizer(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestMCPAllowlistMatcher checks the live match and the fail-closed result.
//
// @created-by T038
// @spec FR-026
func TestMCPAllowlistMatcher(t *testing.T) {
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")
	cfg := config.Config{BundlePath: bundleDir}
	match := mcpAllowlistMatcher(cfg)

	if scope, rule := match("github.com/acme/kb"); scope != "team" || rule != "pattern github.com/acme/*" {
		t.Errorf("match = %q, %q, want team and pattern github.com/acme/*", scope, rule)
	}
	if scope, rule := match("github.com/other/kb"); scope != "personal" || rule != "no match" {
		t.Errorf("no match = %q, %q, want personal and no match", scope, rule)
	}

	// No bundle and a missing bundle folder both fail closed: personal with no rule.
	for name, c := range map[string]config.Config{
		"none":    {},
		"missing": {BundlePath: filepath.Join(t.TempDir(), "absent")},
	} {
		if scope, rule := mcpAllowlistMatcher(c)("github.com/acme/kb"); scope != "personal" || rule != "" {
			t.Errorf("%s: match = %q, %q, want personal and no rule", name, scope, rule)
		}
	}
}
