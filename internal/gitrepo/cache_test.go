package gitrepo

import (
	"os"
	"path/filepath"
	"testing"
)

// The second lookup must come from the cache. The test removes the ".git"
// folder after the first call: a new walk would find nothing.
//
// @created-by T008
// @spec FR-010
func TestCacheFindRoot(t *testing.T) {
	dir := copyFixture(t, "plain")
	deep := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(deep, 0o750); err != nil {
		t.Fatal(err)
	}

	c := NewCache()
	first, ok := c.FindRoot(deep)
	if !ok || filepath.Clean(first) != filepath.Clean(dir) {
		t.Fatalf("first lookup = %q, %v; want %q, true", first, ok, dir)
	}

	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if _, plainOK := FindRoot(deep); plainOK {
		t.Fatal("setup: FindRoot still finds a root after .git was removed")
	}

	second, ok := c.FindRoot(deep)
	if !ok || second != first {
		t.Errorf("second lookup = %q, %v; want the cached %q, true", second, ok, first)
	}
}

// A folder without a repository is cached as a miss.
//
// @created-by T008
func TestCacheFindRootMiss(t *testing.T) {
	dir := t.TempDir()
	c := NewCache()
	if _, ok := c.FindRoot(dir); ok {
		t.Fatal("first lookup: ok = true, want false")
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.FindRoot(dir); ok {
		t.Error("second lookup: ok = true, want the cached miss")
	}
}
