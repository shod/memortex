package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/store"
)

// gateSnapshot builds a valid allowlist snapshot whose bundle lives in bundleRepo.
func gateSnapshot(t *testing.T, bundleRepo string, patterns ...string) bundle.Snapshot {
	t.Helper()
	dir := filepath.Join(bundleRepo, "bundle")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return bundle.Snapshot{State: bundle.StateOK, ID: "test-team", Root: dir, Patterns: patterns}
}

// withFolders returns a copy of snap with the mapped folders set.
func withFolders(snap bundle.Snapshot, folders map[string]string) bundle.Snapshot {
	snap.Folders = folders
	return snap
}

// TestScopeGateDecide covers the three decisions of the gate (research R6, FR-020).
//
// @created-by T023
// @spec FR-020
func TestScopeGateDecide(t *testing.T) {
	bundleRepo := makeGitRepo(t, "team-bundle", "git@github.com:acme/team-bundle.git")
	valid := gateSnapshot(t, bundleRepo, "github.com/acme/*")
	teamApp := store.TouchedRepo{Root: "/w/app", Origin: "github.com/acme/app"}
	teamLib := store.TouchedRepo{Root: "/w/lib", Origin: "github.com/acme/lib"}
	personal := store.TouchedRepo{Root: "/w/me", Origin: "github.com/me/notes"}

	tests := []struct {
		name      string
		snap      bundle.Snapshot
		facts     gateFacts
		wantDec   gateDecision
		wantScope string
		wantRule  string
	}{
		{
			name:    "no bundle defers",
			snap:    bundle.Snapshot{State: bundle.StateNone},
			facts:   gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app"},
			wantDec: gateDefer,
		},
		{
			name:    "invalid allowlist defers",
			snap:    bundle.Snapshot{State: bundle.StateInvalid},
			facts:   gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app"},
			wantDec: gateDefer,
		},
		{
			name:      "matched origin admits with the pattern rule",
			snap:      valid,
			facts:     gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app"},
			wantDec:   gateAdmit,
			wantScope: scopeTeam,
			wantRule:  scopeReasonPatternPrefix + "github.com/acme/*",
		},
		{
			name:      "matched origin with team touched repositories admits",
			snap:      valid,
			facts:     gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app", Touched: []store.TouchedRepo{teamApp, teamLib}},
			wantDec:   gateAdmit,
			wantScope: scopeTeam,
			wantRule:  scopeReasonPatternPrefix + "github.com/acme/*",
		},
		{
			name:    "origin that does not match skips",
			snap:    valid,
			facts:   gateFacts{RepoRoot: "/w/me", Origin: "github.com/me/notes"},
			wantDec: gateSkip,
		},
		{
			name:    "repository without origin skips",
			snap:    valid,
			facts:   gateFacts{RepoRoot: "/w/local"},
			wantDec: gateSkip,
		},
		{
			name:    "a touched personal repository skips",
			snap:    valid,
			facts:   gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app", Touched: []store.TouchedRepo{teamLib, personal}},
			wantDec: gateSkip,
		},
		{
			name:    "a touched repository without origin skips",
			snap:    valid,
			facts:   gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app", Touched: []store.TouchedRepo{{Root: "/w/x"}}},
			wantDec: gateSkip,
		},
		{
			name:    "cwd outside a repository skips",
			snap:    valid,
			facts:   gateFacts{Outside: true},
			wantDec: gateSkip,
		},
		{
			name:    "a cwd outside a repository skips even with a team repository",
			snap:    valid,
			facts:   gateFacts{RepoRoot: "/w/app", Origin: "github.com/acme/app", Outside: true},
			wantDec: gateSkip,
		},
		{
			name:      "the bundle repository admits with bundle repository",
			snap:      valid,
			facts:     gateFacts{RepoRoot: bundleRepo, Origin: "github.com/other/unmatched"},
			wantDec:   gateAdmit,
			wantScope: scopeTeam,
			wantRule:  scopeReasonBundleRepo,
		},
		{
			name:      "folder mapped by the allowlist admits with the folder rule",
			snap:      withFolders(valid, map[string]string{"team-notes": filepath.Join(bundleRepo, "notes")}),
			facts:     gateFacts{Outside: true, FolderRoot: filepath.Join(bundleRepo, "notes", "sub")},
			wantDec:   gateAdmit,
			wantScope: scopeTeam,
			wantRule:  scopeReasonFolderPrefix + "team-notes",
		},
		{
			name:    "folder that is not mapped skips",
			snap:    withFolders(valid, map[string]string{"team-notes": filepath.Join(bundleRepo, "notes")}),
			facts:   gateFacts{Outside: true, FolderRoot: filepath.Join(bundleRepo, "other")},
			wantDec: gateSkip,
		},
		{
			name:    "folder rule needs a valid allowlist",
			snap:    bundle.Snapshot{State: bundle.StateNone},
			facts:   gateFacts{Outside: true, FolderRoot: "/w/notes"},
			wantDec: gateDefer,
		},
		{
			name:    "a file in a personal repository skips even in a mapped folder",
			snap:    withFolders(valid, map[string]string{"team-notes": filepath.Join(bundleRepo, "notes")}),
			facts:   gateFacts{RepoRoot: "/w/me", Origin: "github.com/me/notes", FolderRoot: filepath.Join(bundleRepo, "notes")},
			wantDec: gateSkip,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gate := newScopeGate(func() bundle.Snapshot { return tc.snap })
			dec, scope, rule := gate.Decide(tc.facts)
			if dec != tc.wantDec || scope != tc.wantScope || rule != tc.wantRule {
				t.Fatalf("Decide = (%v, %q, %q), want (%v, %q, %q)",
					dec, scope, rule, tc.wantDec, tc.wantScope, tc.wantRule)
			}
		})
	}
}
