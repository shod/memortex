package claudecode

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fsnotify/fsnotify"
)

// @created-by T039
// @spec NFR-08

// TestRootsReturnsConfiguredRoots checks that Roots gives the expanded roots.
func TestRootsReturnsConfiguredRoots(t *testing.T) {
	e := newEnv(t, nil)
	got := e.c.Roots()
	if len(got) != 1 || filepath.Clean(got[0]) != filepath.Clean(e.root) {
		t.Errorf("Roots() = %v, want [%s]", got, e.root)
	}
}

// TestDefaultDialectIsClaude checks that a collector without a dialect uses
// the Claude Code dialect.
func TestDefaultDialectIsClaude(t *testing.T) {
	e := newEnv(t, nil)
	e.c.opts.Dialect = nil
	if _, ok := e.c.dialect().(claudeDialect); !ok {
		t.Errorf("dialect() = %T, want claudeDialect", e.c.dialect())
	}
	if e.c.logName() != "claude code" {
		t.Errorf("logName() = %q", e.c.logName())
	}
}

// TestDepthBelowRoot checks the depth of a path below the watched roots.
func TestDepthBelowRoot(t *testing.T) {
	e := newEnv(t, nil)
	w, err := NewWatcher(e.c, []string{e.root}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(e.root), "other")
	cases := []struct {
		path string
		want int
	}{
		{e.root, 0},
		{filepath.Join(e.root, "p"), 1},
		{filepath.Join(e.root, "p", "s", "f.jsonl"), 3},
		{other, -1},
		{filepath.Dir(e.root), -1},
	}
	for _, tc := range cases {
		if got := w.depthBelowRoot(tc.path); got != tc.want {
			t.Errorf("depthBelowRoot(%s) = %d, want %d", tc.path, got, tc.want)
		}
	}
}

// TestWatchBelowWarnsOnUnreadableFolders checks the warning texts for a missing
// root and a missing folder, and that addProject warns when a watch fails.
func TestWatchBelowWarnsOnUnreadableFolders(t *testing.T) {
	e := newEnv(t, nil)
	var logs bytes.Buffer
	e.c.opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	w, err := NewWatcher(e.c, []string{e.root}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	fs, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fs.Close() })
	w.fs = fs

	missing := filepath.Join(e.root, "missing")
	w.watchBelow(missing, 0, false)
	w.watchBelow(missing, 1, false)
	w.addProject(missing)

	out := logs.String()
	for _, want := range []string{"root cannot be listed", "folder cannot be listed", "project folder cannot be watched"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
}

// TestWatchBelowRecordsExistingFiles checks that with record set, a session
// file in a new folder is marked dirty and a folder deeper than the dialect
// depth gets no watch.
func TestWatchBelowRecordsExistingFiles(t *testing.T) {
	e := newEnv(t, nil)
	proj := filepath.Join(e.root, "p")
	if err := os.MkdirAll(filepath.Join(proj, "deep"), 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(proj, "s.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var watched []string
	w, err := NewWatcher(e.c, []string{e.root}, func() {}, WithWatchHook(func(d string) { watched = append(watched, d) }))
	if err != nil {
		t.Fatal(err)
	}
	fs, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fs.Close() })
	w.fs = fs

	w.watchBelow(e.root, 0, true)

	if len(watched) != 1 || filepath.Clean(watched[0]) != filepath.Clean(proj) {
		t.Errorf("watched = %v, want only %s", watched, proj)
	}
	got := e.c.takeDirty([]string{e.root})
	if len(got) != 1 || filepath.Clean(got[0]) != filepath.Clean(file) {
		t.Errorf("dirty = %v, want [%s]", got, file)
	}
}
