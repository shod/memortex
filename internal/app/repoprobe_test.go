package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// @created-by T024
// @spec FR-001, FR-010, FR-011

const mainPlaceholder = "{{MAIN}}"

// copyRepoFixture copies ../gitrepo/testdata/<name> to t.TempDir(), renames each "dot-git" entry
// to ".git" and rewrites the main path placeholder (it mirrors the helper of package gitrepo).
func copyRepoFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "gitrepo", "testdata", name)
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copy fixture %q: %v", name, err)
	}
	var renames []string
	_ = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "dot-git" {
			renames = append(renames, path)
		}
		return nil
	})
	// Deepest paths first, so a parent rename does not break a child path.
	sort.Slice(renames, func(i, j int) bool { return len(renames[i]) > len(renames[j]) })
	for _, p := range renames {
		if err := os.Rename(p, filepath.Join(filepath.Dir(p), ".git")); err != nil {
			t.Fatalf("rename dot-git in %q: %v", name, err)
		}
	}
	mainRepo := filepath.ToSlash(filepath.Join(dst, "main"))
	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out := strings.ReplaceAll(string(data), mainPlaceholder, mainRepo)
		if out == string(data) {
			return nil
		}
		return os.WriteFile(path, []byte(out), 0o600)
	})
	if err != nil {
		t.Fatalf("rewrite fixture %q: %v", name, err)
	}
	return dst
}

func TestRepoProbePlain(t *testing.T) {
	dir := copyRepoFixture(t, "plain")
	deep := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(deep, 0o750); err != nil {
		t.Fatal(err)
	}
	root, origin, ok := newRepoProbe(nil).Root(deep)
	if !ok || root != dir || origin != "github.com/acme/kb" {
		t.Fatalf("Root = %q, %q, %v; want %q, github.com/acme/kb, true", root, origin, ok, dir)
	}
}

func TestRepoProbeOutsideRepository(t *testing.T) {
	// The temp folder of the test has no .git above it.
	if _, _, ok := newRepoProbe(nil).Root(t.TempDir()); ok {
		t.Fatal("ok = true outside a repository")
	}
}

func TestRepoProbeWorktreeUsesMainOrigin(t *testing.T) {
	dir := copyRepoFixture(t, "worktree")
	wt := filepath.Join(dir, "wt")
	root, origin, ok := newRepoProbe(nil).Root(wt)
	if !ok || root != wt || origin != "github.com/acme/kb" {
		t.Fatalf("Root = %q, %q, %v; want %q, github.com/acme/kb, true", root, origin, ok, wt)
	}
}

func TestRepoProbeSubmoduleUsesOwnOrigin(t *testing.T) {
	dir := copyRepoFixture(t, "submodule")
	sub := filepath.Join(dir, "sub")
	root, origin, ok := newRepoProbe(nil).Root(sub)
	if !ok || root != sub || origin != "github.com/acme/sub" {
		t.Fatalf("Root = %q, %q, %v; want %q, github.com/acme/sub, true", root, origin, ok, sub)
	}
}

func TestRepoProbeNoOriginOrBrokenConfig(t *testing.T) {
	for _, name := range []string{"no-origin", "broken-config"} {
		t.Run(name, func(t *testing.T) {
			dir := copyRepoFixture(t, name)
			root, origin, ok := newRepoProbe(nil).Root(dir)
			if !ok || root != dir || origin != "" {
				t.Fatalf("Root = %q, %q, %v; want %q, empty, true", root, origin, ok, dir)
			}
		})
	}
}

func TestRepoProbeTokenURLHasNoUserPart(t *testing.T) {
	dir := copyRepoFixture(t, "token-url")
	_, origin, ok := newRepoProbe(nil).Root(dir)
	if !ok || origin != "github.com/acme/kb" {
		t.Fatalf("origin = %q, %v; want github.com/acme/kb, true", origin, ok)
	}
}

func TestRepoProbeCacheExpires(t *testing.T) {
	dir := copyRepoFixture(t, "plain")
	now := time.Unix(1_000_000, 0)
	p := newRepoProbe(func() time.Time { return now })
	if _, origin, _ := p.Root(dir); origin != "github.com/acme/kb" {
		t.Fatalf("origin = %q", origin)
	}
	cfg := filepath.Join(dir, ".git", "config")
	if err := os.WriteFile(cfg, []byte("[remote \"origin\"]\n\turl = git@github.com:acme/moved.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, origin, _ := p.Root(dir); origin != "github.com/acme/kb" {
		t.Fatalf("origin before expiry = %q, want the cached value", origin)
	}
	now = now.Add(repoProbeTTL + time.Second)
	if _, origin, _ := p.Root(dir); origin != "github.com/acme/moved" {
		t.Fatalf("origin after expiry = %q, want github.com/acme/moved", origin)
	}
}

func TestRepoProbeConcurrent(t *testing.T) {
	dir := copyRepoFixture(t, "plain")
	p := newRepoProbe(nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Root(dir)
		}()
	}
	wg.Wait()
}

func TestClaudeCodeSetWakeScope(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	set := newClaudeCodeSet(st, cfg, nil)
	set.wakeScope() // no wake set: must not panic
	n := 0
	set.setWake(func() { n++ })
	set.wakeScope()
	if n != 1 {
		t.Fatalf("wake calls = %d, want 1", n)
	}
}
