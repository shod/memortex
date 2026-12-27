package markdown

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// brokenFM is a file with an unclosed frontmatter list.
const brokenFM = "---\ntitle: B\nkey: [unclosed\n---\n\nBody text.\n"

// cursorOf returns the stored cursor of the env source.
func cursorOf(t *testing.T, e *badEnv) string {
	t.Helper()

	cur, err := e.store.SourceCursor(t.Context(), e.srcID)
	if err != nil {
		t.Fatalf("SourceCursor: %v", err)
	}

	return cur
}

// TestFullPassWritesCheckCursor checks that a successful full pass stores the time of the
// check in sources.cursor (RFC 3339, UTC), and that a dirty pass and a pass over a missing
// root leave it alone (contracts/status-search-mcp.md "checked", last_check_at).
//
// @created-by phase-7-review
// @spec FR-029
func TestFullPassWritesCheckCursor(t *testing.T) {
	e := newBadEnv(t, Config{})
	now := time.Date(2026, 11, 28, 15, 4, 5, 0, time.UTC)
	c := e.newCollector(t, e.root, Config{}, func(o *Options) { o.Clock = func() time.Time { return now } })

	writeFile(t, e.root, "a.md", "# A\n\ntext\n")

	if got := cursorOf(t, e); got != "" {
		t.Fatalf("cursor before the first pass = %q, want empty", got)
	}

	syncFull(t, c)

	want := now.Format(time.RFC3339)
	if got := cursorOf(t, e); got != want {
		t.Fatalf("cursor after a full pass = %q, want %q", got, want)
	}

	// A dirty pass does not check the whole root.
	now = now.Add(time.Hour)

	writeFile(t, e.root, "b.md", "# B\n\ntext\n")
	c.MarkDirty([]string{filepath.Join(e.root, "b.md")})

	if _, err := c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("dirty Sync: %v", err)
	}

	if got := cursorOf(t, e); got != want {
		t.Errorf("cursor after a dirty pass = %q, want the old %q", got, want)
	}

	// A missing root was not checked.
	gone := e.newCollector(t, filepath.Join(t.TempDir(), "none"), Config{}, func(o *Options) { o.Clock = func() time.Time { return now } })
	syncFull(t, gone)

	if got := cursorOf(t, e); got != want {
		t.Errorf("cursor after a pass over a missing root = %q, want the old %q", got, want)
	}

	// The next full pass moves it.
	syncFull(t, c)

	if got, next := cursorOf(t, e), now.Format(time.RFC3339); got != next {
		t.Errorf("cursor after the next full pass = %q, want %q", got, next)
	}
}

// TestFrontmatterErrorsCountOnEveryFullPass checks that "errors" stays 1 on the second full
// pass, when the broken file is not read again but md_frontmatter is still raised.
//
// @created-by phase-7-review
// @spec FR-034
func TestFrontmatterErrorsCountOnEveryFullPass(t *testing.T) {
	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "broken.md", brokenFM)
	writeFile(t, e.root, "ok.md", "# Ok\n\ntext\n")

	for pass := 1; pass <= 3; pass++ {
		res := syncFull(t, e.c)
		if res.ParseErrors != 1 {
			t.Errorf("pass %d: ParseErrors = %d, want 1", pass, res.ParseErrors)
		}

		if _, ok := e.warning(t, "md_frontmatter"); !ok {
			t.Errorf("pass %d: md_frontmatter is not raised", pass)
		}
	}
}

// TestTextProblemChecksWholeFile checks that an invalid UTF-8 byte after the first 8 KB makes
// no item and raises md_not_text, while a NUL byte after the head is not a problem (R16) and a
// BOM and a rune cut at the 8 KB border are fine.
//
// @created-by phase-7-review
// @spec FR-030
func TestTextProblemChecksWholeFile(t *testing.T) {
	pad := strings.Repeat("a", textCheckBytes)

	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"latin1 after the head", pad + "calf\xe9\n", true},
		{"nul in the head", "ab\x00cd", true},
		{"nul after the head", pad + "\x00", false},
		{"bom", "\xef\xbb\xbf# Title\n", false},
		{"rune cut at the border", pad[:textCheckBytes-1] + "é tail\n", false},
		{"valid long text", pad + "é\n", false},
	}

	for _, tc := range cases {
		if got := textProblem([]byte(tc.raw)) != ""; got != tc.want {
			t.Errorf("%s: textProblem bad = %v, want %v", tc.name, got, tc.want)
		}
	}

	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "ok.md", "# Ok\n")
	writeFile(t, e.root, "late.md", "# Late\n\n"+pad+"\ncaf\xe9\n")

	res := syncFull(t, e.c)

	e.wantItems(t, "ok.md")

	if res.ParseErrors != 1 {
		t.Errorf("ParseErrors = %d, want 1", res.ParseErrors)
	}

	if msg := e.wantWarning(t, "md_not_text"); !strings.Contains(msg, "late.md") {
		t.Errorf("md_not_text message = %q, want late.md", msg)
	}
}

// pathErr is a read error as the OS gives it: it holds the absolute path.
func pathErr(abs string, cause error) error {
	return &fs.PathError{Op: "open", Path: abs, Err: cause}
}

// TestReadErrorLogHasNoAbsolutePath checks that the log of a read error holds the masked
// relative path and the error class, but no absolute path or user folder name.
//
// @created-by phase-7-review
// @spec NFR-06
func TestReadErrorLogHasNoAbsolutePath(t *testing.T) {
	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "dir/locked.md", "# Locked\n")

	old := readFile

	readFile = func(name string) ([]byte, error) {
		if filepath.Base(name) == "locked.md" {
			return nil, pathErr(name, fs.ErrPermission)
		}

		return old(name)
	}

	t.Cleanup(func() { readFile = old })

	res := syncFull(t, e.c)
	if res.ParseErrors != 1 {
		t.Errorf("ParseErrors = %d, want 1", res.ParseErrors)
	}

	out := e.log.String()

	if !strings.Contains(out, "dir/locked.md") {
		t.Errorf("log lacks the relative path:\n%s", out)
	}

	if !strings.Contains(out, "permission") {
		t.Errorf("log lacks the error class:\n%s", out)
	}

	for _, leak := range []string{e.root, filepath.Dir(e.root), filepath.Base(filepath.Dir(e.root)), os.TempDir()} {
		// The text handler doubles every backslash, so check both spellings.
		if leak != "" && (strings.Contains(out, leak) || strings.Contains(out, strings.ReplaceAll(leak, `\`, `\\`))) {
			t.Errorf("log holds %q:\n%s", leak, out)
		}
	}
}

// TestMissingRootLogHasNoAbsolutePath checks that the missing root log line holds no path.
//
// @created-by phase-7-review
// @spec NFR-06
func TestMissingRootLogHasNoAbsolutePath(t *testing.T) {
	e := newBadEnv(t, Config{})
	root := filepath.Join(t.TempDir(), "notes-of-a-customer")
	c := e.collectorAt(t, root, Config{})

	syncFull(t, c)

	if out := e.log.String(); strings.Contains(out, "notes-of-a-customer") || strings.Contains(out, filepath.Dir(root)) {
		t.Errorf("log holds the root path:\n%s", out)
	}
}
