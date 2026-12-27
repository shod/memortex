package markdown

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fmSyncFiles are the frontmatter fixtures that the sync tests copy.
var fmSyncFiles = []string{"full.md", "secret.md", "broken.md", "only-fm.md"}

// fmSyncSecret is the token inside testdata/frontmatter/secret.md.
const fmSyncSecret = "AKIAIOSFODNN7EXAMPLE"

// fmSyncRoot builds a root with the fixtures above plus empty.md (zero bytes)
// and spaces.txt (only blanks). The two blank files are made here, not stored
// as fixtures.
//
// @created-by T034
func fmSyncRoot(t *testing.T) string {
	t.Helper()

	root := t.TempDir()

	for _, name := range fmSyncFiles {
		raw, err := os.ReadFile(filepath.Join("testdata", "frontmatter", name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}

		writeFile(t, root, name, string(raw))
	}

	writeFile(t, root, "empty.md", "")
	writeFile(t, root, "spaces.txt", "  \n\t\n  \n")

	return root
}

// metaOf returns the raw items.meta_json of one item.
//
// @created-by T034
func (e *mdEnv) metaOf(t *testing.T, itemID int64) string {
	t.Helper()

	var meta string

	err := e.db.QueryRowContext(t.Context(), `SELECT meta_json FROM items WHERE id = ?`, itemID).Scan(&meta)
	if err != nil {
		t.Fatalf("read meta_json of item %d: %v", itemID, err)
	}

	return meta
}

// fmSyncRun syncs the frontmatter root once and returns the env, the items
// and the result.
//
// @created-by T034
func fmSyncRun(t *testing.T) (*mdEnv, map[string]itemRow, SyncResult) {
	t.Helper()

	env := newMDEnv(t)
	c := env.newCollector(t, fmSyncRoot(t), Config{MaxSegmentChars: 8000}, nil)
	res := syncFull(t, c)

	return env, env.items(t), res
}

// TestFrontmatterSyncTitleAndMeta checks the item title and items.meta_json.
//
// @created-by T034
// @spec FR-034
func TestFrontmatterSyncTitleAndMeta(t *testing.T) {
	env, items, _ := fmSyncRun(t)

	full, ok := items["full.md"]
	if !ok {
		t.Fatalf("no item full.md, got %v", itemKeys(items))
	}

	if full.Title != "Full Note" {
		t.Errorf("full.md title = %q, want the frontmatter title %q", full.Title, "Full Note")
	}

	meta := env.metaOf(t, full.ID)

	var got struct {
		Frontmatter map[string]any `json:"frontmatter"`
	}

	if err := json.Unmarshal([]byte(meta), &got); err != nil {
		t.Fatalf("meta_json %q is not JSON: %v", meta, err)
	}

	if got.Frontmatter["title"] != "Full Note" || got.Frontmatter["owner"] != "olga" || got.Frontmatter["status"] != "active" {
		t.Errorf("meta_json frontmatter = %v, want title, owner and status from full.md", got.Frontmatter)
	}

	if tags, _ := got.Frontmatter["tags"].([]any); len(tags) != 2 || tags[0] != "alpha" || tags[1] != "beta" {
		t.Errorf("meta_json frontmatter tags = %v, want [alpha beta]", got.Frontmatter["tags"])
	}

	// Feature 033 filters on this path.
	var date string

	err := env.db.QueryRowContext(t.Context(),
		`SELECT COALESCE(json_extract(meta_json, '$.frontmatter.next_action_date'), '') FROM items WHERE id = ?`,
		full.ID).Scan(&date)
	if err != nil {
		t.Fatalf("json_extract: %v", err)
	}

	if date != "2026-12-01" {
		t.Errorf("json_extract next_action_date = %q, want %q", date, "2026-12-01")
	}
}

// TestFrontmatterSyncSegmentHasNoFrontmatter checks that the segment text
// holds the body only.
//
// @created-by T034
// @spec FR-034
func TestFrontmatterSyncSegmentHasNoFrontmatter(t *testing.T) {
	env, items, _ := fmSyncRun(t)

	full, ok := items["full.md"]
	if !ok {
		t.Fatalf("no item full.md, got %v", itemKeys(items))
	}

	segs := env.segments(t, full.ID)
	if len(segs) != 1 {
		t.Fatalf("full.md has %d segments, want 1", len(segs))
	}

	text := segs[0].Text
	for _, bad := range []string{"owner: olga", "next_action_date", "tags:", "---"} {
		if strings.Contains(text, bad) {
			t.Errorf("segment text holds frontmatter part %q: %q", bad, text)
		}
	}

	if !strings.Contains(text, "Body text.") {
		t.Errorf("segment text = %q, want the body %q", text, "Body text.")
	}
}

// TestFrontmatterSyncSecretIsMasked checks that a secret in a frontmatter value
// reaches no stored column.
//
// @created-by T034
// @spec FR-034
func TestFrontmatterSyncSecretIsMasked(t *testing.T) {
	env, items, _ := fmSyncRun(t)

	it, ok := items["secret.md"]
	if !ok {
		t.Fatalf("no item secret.md, got %v", itemKeys(items))
	}

	meta := env.metaOf(t, it.ID)
	if strings.Contains(meta, fmSyncSecret) {
		t.Errorf("meta_json holds the secret: %s", meta)
	}

	if !strings.Contains(meta, `"frontmatter"`) || !strings.Contains(meta, "api_note") {
		t.Errorf("meta_json = %s, want a frontmatter map with the key api_note (masked value)", meta)
	}

	if strings.Contains(it.Title, fmSyncSecret) {
		t.Errorf("title holds the secret: %q", it.Title)
	}

	for _, g := range env.segments(t, it.ID) {
		if strings.Contains(g.Text, fmSyncSecret) {
			t.Errorf("segment text holds the secret: %q", g.Text)
		}
	}
}

// TestFrontmatterSyncBrokenKeepsBodyAndWarns checks the broken frontmatter
// path: the body is stored, the error position is in meta_json, ParseErrors
// counts it and the md_frontmatter warning names the position.
//
// @created-by T034
// @spec FR-034
func TestFrontmatterSyncBrokenKeepsBodyAndWarns(t *testing.T) {
	env, items, res := fmSyncRun(t)

	it, ok := items["broken.md"]
	if !ok {
		t.Fatalf("no item broken.md, got %v", itemKeys(items))
	}

	segs := env.segments(t, it.ID)
	if len(segs) != 1 || !strings.Contains(segs[0].Text, "Body text.") {
		t.Errorf("broken.md segments = %+v, want one with the body", segs)
	}

	meta := env.metaOf(t, it.ID)

	var got map[string]any
	if err := json.Unmarshal([]byte(meta), &got); err != nil {
		t.Fatalf("meta_json %q is not JSON: %v", meta, err)
	}

	if _, has := got["frontmatter"]; has {
		t.Errorf("meta_json = %s, want no frontmatter key", meta)
	}

	pos, _ := got["frontmatter_error"].(string)
	if !regexp.MustCompile(`^3:\d+$`).MatchString(pos) {
		t.Errorf("meta_json frontmatter_error = %q, want line:col on line 3", pos)
	}

	if res.ParseErrors != 1 {
		t.Errorf("ParseErrors = %d, want 1 (only broken.md)", res.ParseErrors)
	}

	warns, err := env.store.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}

	var msg string

	for _, w := range warns {
		if w.SourceID == env.srcID && w.Kind == "md_frontmatter" {
			msg = w.Message
		}
	}

	if !regexp.MustCompile(`broken\.md:3:\d+`).MatchString(msg) {
		t.Errorf("md_frontmatter warning message = %q (warnings %+v), want broken.md:3:<col>", msg, warns)
	}
}

// TestFrontmatterSyncOnlyFrontmatterHasNoSegment checks a file that holds only
// frontmatter: an item with the title and meta, but no segment.
//
// @created-by T034
// @spec FR-034
func TestFrontmatterSyncOnlyFrontmatterHasNoSegment(t *testing.T) {
	env, items, _ := fmSyncRun(t)

	it, ok := items["only-fm.md"]
	if !ok {
		t.Fatalf("no item only-fm.md, got %v", itemKeys(items))
	}

	if it.Title != "Only Frontmatter" {
		t.Errorf("only-fm.md title = %q, want %q", it.Title, "Only Frontmatter")
	}

	if segs := env.segments(t, it.ID); len(segs) != 0 {
		t.Errorf("only-fm.md has %d segments, want 0", len(segs))
	}

	if meta := env.metaOf(t, it.ID); !strings.Contains(meta, "Only Frontmatter") {
		t.Errorf("only-fm.md meta_json = %s, want the frontmatter", meta)
	}
}

// TestFrontmatterSyncBlankFilesMakeNoItem checks that an empty file and a file
// of spaces make no item and no error.
//
// @created-by T034
// @spec FR-034
func TestFrontmatterSyncBlankFilesMakeNoItem(t *testing.T) {
	_, items, res := fmSyncRun(t)

	for _, rel := range []string{"empty.md", "spaces.txt"} {
		if _, ok := items[rel]; ok {
			t.Errorf("item %s exists, want none for a blank file", rel)
		}
	}

	if got, want := len(items), 4; got != want {
		t.Errorf("%d items %v, want %d (full, secret, broken, only-fm)", got, itemKeys(items), want)
	}

	if res.ParseErrors != 1 {
		t.Errorf("ParseErrors = %d, want 1: blank files add no error", res.ParseErrors)
	}
}

// fmWarning returns the md_frontmatter warning message of the env source, or "".
//
// @created-by T037
func (e *mdEnv) fmWarning(t *testing.T) string {
	t.Helper()

	warns, err := e.store.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}

	for _, w := range warns {
		if w.SourceID == e.srcID && w.Kind == "md_frontmatter" {
			return w.Message
		}
	}

	return ""
}

// TestFrontmatterSyncWarningSurvivesRestart checks that the warning comes from
// the stored items: a fresh collector (a restart) that syncs an unrelated change
// keeps it, and fixing the broken file clears it.
//
// @created-by T037
// @spec FR-034
func TestFrontmatterSyncWarningSurvivesRestart(t *testing.T) {
	env := newMDEnv(t)
	root := t.TempDir()
	cfg := Config{MaxSegmentChars: 8000}

	writeFile(t, root, "broken.md", "---\ntitle: B\nkey: [unclosed\n---\n\nBody text.\n")
	writeFile(t, root, "other.md", "# Other\n\nFirst.\n")
	syncFull(t, env.newCollector(t, root, cfg, nil))

	if msg := env.fmWarning(t); !strings.HasPrefix(msg, "broken.md:3:") {
		t.Fatalf("warning after first pass = %q, want broken.md:3:<col>", msg)
	}

	writeFile(t, root, "other.md", "# Other\n\nSecond, changed.\n")
	syncFull(t, env.newCollector(t, root, cfg, nil))

	if msg := env.fmWarning(t); !strings.HasPrefix(msg, "broken.md:3:") {
		t.Errorf("warning after an unrelated change = %q, want it still raised", msg)
	}

	writeFile(t, root, "broken.md", "---\ntitle: B\n---\n\nBody text fixed.\n")
	syncFull(t, env.newCollector(t, root, cfg, nil))

	if msg := env.fmWarning(t); msg != "" {
		t.Errorf("warning after the fix = %q, want it cleared", msg)
	}
}
