package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/store"
)

// countingRunner returns a runner whose parser counts its calls.
func countingRunner(t *testing.T, st *fakeScopeStore, bundleDir string) (*scopeRunner, *int) {
	t.Helper()
	r := newScopeRunner(newFakeExportClock(), st, bundleDir, nil, discardLog())
	calls := 0
	r.load = func(path string, folders map[string]string) bundle.Snapshot {
		calls++
		return bundle.Load(path, folders)
	}
	return r, &calls
}

// TestScopeSkipParseUnchanged checks that unchanged files are parsed once and
// that the origin is read in every cycle.
//
// @created-by T034
// @spec FR-019
func TestScopeSkipParseUnchanged(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/other/kb.git")
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "personal", Reason: "no match"})
	r, calls := countingRunner(t, st, bundleDir)

	r.recompute(t.Context())
	if in := waitScopeInput(t, st); targetByID(t, in, 1).Scope != "personal" {
		t.Fatalf("first target = %+v", in.Repos)
	}
	r.recompute(t.Context())
	waitScopeInput(t, st)
	if *calls != 1 {
		t.Fatalf("parser calls = %d, want 1 (second cycle must reuse the snapshot)", *calls)
	}

	// The bundle is unchanged but the origin changes: the target must follow.
	cfg := "[remote \"origin\"]\n\turl = https://github.com/acme/kb.git\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	r.recompute(t.Context())
	got := targetByID(t, waitScopeInput(t, st), 1)
	if got.Scope != "team" {
		t.Fatalf("target after origin change = %+v, want team", got)
	}
	if *calls != 1 {
		t.Fatalf("parser calls = %d, want 1", *calls)
	}
}

// TestScopeSkipParseHashCatchesSameSizeAndTime checks that a content change with
// the same size and modification time is parsed again.
//
// @created-by T034
// @spec FR-019
func TestScopeSkipParseHashCatchesSameSizeAndTime(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/acme/kb.git")
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "personal", Reason: "no match"})
	r, calls := countingRunner(t, st, bundleDir)

	r.recompute(t.Context())
	if got := targetByID(t, waitScopeInput(t, st), 1); got.Scope != "team" {
		t.Fatalf("first target = %+v, want team", got)
	}

	file := filepath.Join(bundleDir, "sources.yaml")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// Same length ("acme" -> "zeta"), same modification time.
	if err := os.WriteFile(file, []byte("version: 1\nrepos:\n  - github.com/zeta/*\nfolders: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	r.recompute(t.Context())
	if got := targetByID(t, waitScopeInput(t, st), 1); got.Scope != "personal" {
		t.Fatalf("target after change = %+v, want personal", got)
	}
	if *calls != 2 {
		t.Fatalf("parser calls = %d, want 2", *calls)
	}
}

// TestScopeSkipParseMtimeChange checks the rule: size, modification time and
// hash must all be unchanged to skip, so a changed modification time parses again.
//
// @created-by T034
// @spec FR-019
func TestScopeSkipParseMtimeChange(t *testing.T) {
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")
	st := newFakeScopeStore()
	r, calls := countingRunner(t, st, bundleDir)

	r.recompute(t.Context())
	waitScopeInput(t, st)
	file := filepath.Join(bundleDir, "bundle.yaml")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	r.recompute(t.Context())
	waitScopeInput(t, st)
	if *calls != 2 {
		t.Fatalf("parser calls = %d, want 2", *calls)
	}
}

// TestScopeSkipParseChangeDuringParse checks that a file change between the
// fingerprint and the parse is never cached. Otherwise the cache pairs the
// snapshot of the new version with the fingerprint of the old one, and a later
// return to the old version (same modification time) reuses the wrong snapshot.
//
// @created-by review-phase-6
// @spec FR-017
func TestScopeSkipParseChangeDuringParse(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/acme/kb.git")
	bundleDir := makeBundle(t, t.TempDir(), "github.com/zeta/*")
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "personal", Reason: "no match"})
	file := filepath.Join(bundleDir, "sources.yaml")
	orig, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}

	r := newScopeRunner(newFakeExportClock(), st, bundleDir, nil, discardLog())
	calls := 0
	r.load = func(path string, folders map[string]string) bundle.Snapshot {
		calls++
		if calls == 1 {
			// A writer replaces the file after the fingerprint, before the parse.
			changed := strings.ReplaceAll(string(orig), "zeta", "acme")
			if err := os.WriteFile(file, []byte(changed), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return bundle.Load(path, folders)
	}

	r.recompute(t.Context())
	if got := targetByID(t, waitScopeInput(t, st), 1); got.Scope != "team" {
		t.Fatalf("first target = %+v, want team (the parser saw the new version)", got)
	}

	// The writer restores the first version with its first modification time.
	if err := os.WriteFile(file, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	r.recompute(t.Context())
	if got := targetByID(t, waitScopeInput(t, st), 1); got.Scope != "personal" {
		t.Fatalf("target after restore = %+v, want personal (no stale snapshot)", got)
	}
	if calls != 2 {
		t.Fatalf("parser calls = %d, want 2", calls)
	}
}

// TestScopeSkipParseDeletedFileFailsClosed checks that a deleted file is never
// served from the cache: the bundle becomes invalid and the repository personal.
//
// @created-by T034
// @spec FR-017
func TestScopeSkipParseDeletedFileFailsClosed(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/acme/kb.git")
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "personal", Reason: "no match"})
	r, calls := countingRunner(t, st, bundleDir)

	r.recompute(t.Context())
	if got := targetByID(t, waitScopeInput(t, st), 1); got.Scope != "team" {
		t.Fatalf("first target = %+v, want team", got)
	}
	if err := os.Remove(filepath.Join(bundleDir, "sources.yaml")); err != nil {
		t.Fatal(err)
	}
	r.recompute(t.Context())
	in := waitScopeInput(t, st)
	if in.BundleState != string(bundle.StateInvalid) {
		t.Fatalf("bundle state = %q, want invalid", in.BundleState)
	}
	if got := targetByID(t, in, 1); got.Scope != "personal" {
		t.Fatalf("target = %+v, want personal", got)
	}
	if *calls != 2 {
		t.Fatalf("parser calls = %d, want 2", *calls)
	}

	// An invalid bundle is not cached: the next cycle parses again.
	r.recompute(t.Context())
	waitScopeInput(t, st)
	if *calls != 3 {
		t.Fatalf("parser calls = %d, want 3", *calls)
	}
}
