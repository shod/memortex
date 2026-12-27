package codex

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// @created-by T043
// @spec FR-003

// useCodexHome replaces the collector with one that has the default roots.
// CODEX_HOME is codexHome; HOME and USERPROFILE are home.
func (e *e2eEnv) useCodexHome(codexHome string) {
	e.t.Helper()
	env := map[string]string{"CODEX_HOME": codexHome, "USERPROFILE": e.home, "HOME": e.home}
	c, err := New(claudecode.Options{
		SourceID: e.srcID,
		Store:    e.st,
		Getenv:   func(k string) string { return env[k] },
	}, DefaultConfigJSON)
	if err != nil {
		e.t.Fatalf("New: %v", err)
	}
	e.c = c
}

// checkDefaultRootsOnce runs the whole scenario: two sessions under
// <home>/.codex, a first and a second sync with the default roots.
func checkDefaultRootsOnce(t *testing.T, codexHome func(home string) string) {
	t.Helper()
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useCodexHome(codexHome(e.home))
	e.root = filepath.Join(e.home, ".codex", "sessions")
	dayID, archID := uuid(61), uuid(62)
	dayData := dialogRollout(dayID, fixtureCwd).all()
	archData := dialogRollout(archID, fixtureCwd).all()
	e.put(incrDateDir, dayID, dayData)
	archPath := filepath.Join(e.home, ".codex", archiveDir, "rollout-2026-11-27T09-00-00-"+archID+".jsonl")
	e.root = filepath.Join(e.home, ".codex", archiveDir)
	e.put("", archID, archData)

	files, err := e.c.Discover(t.Context())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("Discover = %d files %v, want 2 (each file once)", len(files), files)
	}
	seen := map[string]bool{}
	for _, f := range files {
		k := strings.ToLower(filepath.Clean(f))
		if seen[k] {
			t.Errorf("Discover lists %s twice", f)
		}
		seen[k] = true
	}
	if !seen[strings.ToLower(archPath)] {
		t.Errorf("archive file %s not found in %v", archPath, files)
	}

	first := e.syncRes()
	if first.ItemsNew != 2 || first.ItemsSeen != 2 || first.Partial || first.ParseErrors != 0 {
		t.Errorf("first sync = %+v, want ItemsSeen 2, ItemsNew 2, no partial, no parse errors", first)
	}
	if n := e.itemCount(); n != 2 {
		t.Errorf("items = %d, want 2", n)
	}
	for _, id := range []string{dayID, archID} {
		noDuplicateSegs(t, viewSegs(e.segments(e.item(id))))
	}
	tracked, err := e.st.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracked) != 2 {
		t.Errorf("tracked files = %d, want 2", len(tracked))
	}
	warns, err := e.st.ListWarnings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 0 {
		t.Errorf("warnings = %+v, want none", warns)
	}

	second := e.syncRes()
	if second.ItemsNew != 0 || second.ItemsUpdated != 0 || second.SegmentsNew != 0 || second.Partial {
		t.Errorf("second sync = %+v, want no change", second)
	}
	if n := e.itemCount(); n != 2 {
		t.Errorf("items after second sync = %d, want 2", n)
	}
}

// When CODEX_HOME is <home>/.codex, two pairs of default roots are the same
// folder. Each session file is still found, counted and stored once (FR-003).
//
// @created-by T043
// @spec FR-003
func TestDefaultRootsSameFolderCountEachSessionOnce(t *testing.T) {
	checkDefaultRootsOnce(t, func(home string) string { return filepath.Join(home, ".codex") })
}

// On Windows the same folder can differ only in letter case. It is still one root.
//
// @created-by T043
// @spec FR-003
func TestDefaultRootsSameFolderDifferentCase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("paths are case-sensitive on this system")
	}
	checkDefaultRootsOnce(t, func(home string) string {
		return strings.ToUpper(filepath.Join(home, ".codex"))
	})
}

// The root list that the watcher uses has no repeated folder (FR-003).
//
// @created-by T043
// @spec FR-003
func TestDefaultRootsListHasNoRepeat(t *testing.T) {
	e := newE2EEnv(t, "")
	e.useCodexHome(filepath.Join(e.home, ".codex"))
	roots := e.c.Roots()
	if len(roots) != 2 {
		t.Fatalf("Roots = %v, want 2 folders", roots)
	}
}
