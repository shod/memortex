package markdown

import (
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

// failDirs replaces the directory reader so that listing the folders with these base names
// fails with a permission error (an ACL is hard to set up in a test on Windows).
func failDirs(t *testing.T, names ...string) (restore func()) {
	t.Helper()

	old := readDir

	readDir = func(dir string) ([]fs.DirEntry, error) {
		for _, n := range names {
			if filepath.Base(dir) == n {
				return nil, &fs.PathError{Op: "open", Path: dir, Err: syscall.EACCES}
			}
		}

		return old(dir)
	}

	restore = func() { readDir = old }

	t.Cleanup(restore)

	return restore
}

// staleItems counts the stale items of the env source.
func staleItems(t *testing.T, e *badEnv) int {
	t.Helper()

	var n int
	if err := e.db.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM items WHERE source_id = ? AND stale_at IS NOT NULL`, e.srcID).Scan(&n); err != nil {
		t.Fatalf("count stale items: %v", err)
	}

	return n
}

// activeFiles counts the stored files of the env source in the state active.
func activeFiles(t *testing.T, e *badEnv) int {
	t.Helper()

	files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}

	n := 0

	for _, f := range files {
		if f.State == "active" {
			n++
		}
	}

	return n
}

// TestUnreadableRootRaisesRootMissing checks FR-033: a root that exists but cannot be listed
// gives root_missing, Sync returns no error, nothing becomes stale or gone, the check time is
// not written, and the warning goes away when the root is readable again.
//
// @created-by phase-7-review
// @spec FR-033
func TestUnreadableRootRaisesRootMissing(t *testing.T) {
	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "a.md", "# A\n")
	writeFile(t, e.root, "sub/b.md", "# B\n")

	syncFull(t, e.c)
	e.wantItems(t, "a.md", "sub/b.md")

	before := cursorOf(t, e)
	time.Sleep(10 * time.Millisecond)

	restore := failDirs(t, filepath.Base(e.root))

	for _, mode := range []SyncMode{SyncFull, SyncDirty} {
		if mode == SyncDirty {
			e.c.MarkDirty([]string{filepath.Join(e.root, "sub")})
		}

		if _, err := e.c.Sync(t.Context(), mode); err != nil {
			t.Fatalf("Sync(%d) of an unreadable root returned %v, want nil", mode, err)
		}
	}

	msg := e.wantWarning(t, "root_missing")
	if !strings.Contains(msg, "cannot be read") {
		t.Errorf("root_missing message = %q, want the words \"cannot be read\"", msg)
	}

	if n := staleItems(t, e); n != 0 {
		t.Errorf("stale items = %d, want 0", n)
	}

	if n := activeFiles(t, e); n != 2 {
		t.Errorf("active files = %d, want 2", n)
	}

	if got := cursorOf(t, e); got != before {
		t.Errorf("cursor = %q, want the old %q", got, before)
	}

	if out := e.log.String(); strings.Contains(out, filepath.Base(filepath.Dir(e.root))) {
		t.Errorf("log holds the folder of the root:\n%s", out)
	}

	restore()
	syncFull(t, e.c)

	if m, ok := e.warning(t, "root_missing"); ok {
		t.Errorf("root_missing is still raised after the root is readable: %q", m)
	}
}

// TestUnreadableSubfolderIsSkippedNotStale checks FR-033 for a subfolder: the other files are
// indexed, the files of the folder are not marked stale or gone, md_read_failed names the
// masked relative folder, and the warning goes away when the folder is readable again.
//
// @created-by phase-7-review
// @spec FR-033
func TestUnreadableSubfolderIsSkippedNotStale(t *testing.T) {
	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "ok.md", "# Ok\n")
	writeFile(t, e.root, "deep/locked/x.md", "# X\n")

	syncFull(t, e.c)
	e.wantItems(t, "deep/locked/x.md", "ok.md")

	restore := failDirs(t, "locked")

	writeFile(t, e.root, "new.md", "# New\n")

	res, err := e.c.Sync(t.Context(), SyncFull)
	if err != nil {
		t.Fatalf("Sync with an unreadable subfolder returned %v, want nil", err)
	}

	e.wantItems(t, "deep/locked/x.md", "new.md", "ok.md")

	if res.ParseErrors != 1 {
		t.Errorf("ParseErrors = %d, want 1 (the folder)", res.ParseErrors)
	}

	msg := e.wantWarning(t, "md_read_failed")
	if !strings.Contains(msg, "deep/locked") || strings.Contains(msg, e.root) {
		t.Errorf("md_read_failed message = %q, want the relative folder deep/locked only", msg)
	}

	if n := staleItems(t, e); n != 0 {
		t.Errorf("stale items = %d, want 0", n)
	}

	if f := badStoredFile(t, e.mdEnv, "deep/locked/x.md"); f.State != "active" {
		t.Errorf("file in the unreadable folder has state %q, want active", f.State)
	}

	if out := e.log.String(); strings.Contains(out, e.root) || strings.Contains(out, filepath.Base(filepath.Dir(e.root))) {
		t.Errorf("log holds an absolute path:\n%s", out)
	}

	// A dirty pass over the whole folder also keeps the files.
	e.c.MarkDirty([]string{filepath.Join(e.root, "deep")})

	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("dirty Sync: %v", err)
	}

	if n := staleItems(t, e); n != 0 {
		t.Errorf("stale items after a dirty pass = %d, want 0", n)
	}

	restore()
	syncFull(t, e.c)

	if m, ok := e.warning(t, "md_read_failed"); ok {
		t.Errorf("md_read_failed is still raised after the folder is readable: %q", m)
	}
}

// TestUnreadableMaskedFolderKeepsFiles checks FR-033 for a folder whose name holds a fixed-rule
// token: a full pass and a dirty pass over the unreadable folder keep its files active, raise
// md_read_failed and leave the raw token out of the warning and the log. The folder path goes
// through Rules.MaskDir; without it the walk would not match the stored (masked) paths.
//
// @created-by T002
// @spec FR-033
func TestUnreadableMaskedFolderKeepsFiles(t *testing.T) {
	e := newBadEnv(t, Config{})

	// Built at run time so that the secrets scanner sees no literal token.
	token := "ghp_" + strings.Repeat("a1", 18)

	logger := slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.c = e.newCollector(t, e.root, Config{}, func(o *Options) {
		o.Logger = logger
		o.PathRedactor = redact.Secrets()
	})

	writeFile(t, e.root, "ok.md", "# Ok\n")
	writeFile(t, e.root, token+"/in.md", "# In\n")

	syncFull(t, e.c)

	files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}

	var stored string

	for _, f := range files {
		if strings.Contains(f.Path, "/in.md") {
			stored = f.Path
		}
	}

	if stored == "" || strings.Contains(stored, token) {
		t.Fatalf("stored path of the file in the folder = %q, want a masked path", stored)
	}

	restore := failDirs(t, token)
	defer restore()

	activeInFolder := func(when string) {
		t.Helper()

		if f := badStoredFile(t, e.mdEnv, stored); f.State != "active" {
			t.Errorf("%s: file in the unreadable folder has state %q, want active", when, f.State)
		}
	}

	if _, err := e.c.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("full Sync with an unreadable folder returned %v, want nil", err)
	}

	activeInFolder("after a full pass")

	msg := e.wantWarning(t, "md_read_failed")
	if strings.Contains(msg, token) {
		t.Errorf("md_read_failed message holds the raw token: %q", msg)
	}

	e.c.MarkDirty([]string{filepath.Join(e.root, token)})

	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("dirty Sync: %v", err)
	}

	activeInFolder("after a dirty pass")

	if msg := e.wantWarning(t, "md_read_failed"); strings.Contains(msg, token) {
		t.Errorf("md_read_failed message holds the raw token after a dirty pass: %q", msg)
	}

	if strings.Contains(e.log.String(), token) {
		t.Errorf("log holds the raw token:\n%s", e.log.String())
	}
}
