package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T013
// @spec FR-004

// newTestCollector builds a codex collector on a fresh store. Every home
// variable points to home, so the test never reads the real home folder.
func newTestCollector(t *testing.T, rawConfig, home string) (*claudecode.Collector, *store.Store) {
	t.Helper()
	c, st, _ := newTestCollectorSource(t, rawConfig, home)
	return c, st
}

// newTestCollectorSource is newTestCollector that also returns the source id.
//
// @created-by T016
func newTestCollectorSource(t *testing.T, rawConfig, home string) (*claudecode.Collector, *store.Store, int64) {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(home, "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "codex", Name: "codex", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	env := map[string]string{"CODEX_HOME": home, "USERPROFILE": home, "HOME": home}
	c, err := New(claudecode.Options{
		SourceID: srcID,
		Store:    st,
		Getenv:   func(k string) string { return env[k] },
	}, rawConfig)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c, st, srcID
}

// syncAndCountRootMissing runs one full sync and returns the number of
// root_missing warnings in the store.
func syncAndCountRootMissing(t *testing.T, c *claudecode.Collector, st *store.Store) int {
	t.Helper()
	ctx := t.Context()
	if _, err := c.Sync(ctx, claudecode.SyncFull); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	all, err := st.ListWarnings(ctx)
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}
	n := 0
	for _, w := range all {
		if w.Kind == "root_missing" {
			n++
		}
	}
	return n
}

// Default roots that do not exist give no warning (FR-004).
func TestNewDefaultRootsMissingNoWarning(t *testing.T) {
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	c, st := newTestCollector(t, DefaultConfigJSON, home)
	for run := 1; run <= 2; run++ {
		if n := syncAndCountRootMissing(t, c, st); n != 0 {
			t.Fatalf("run %d: %d root_missing warnings, want 0", run, n)
		}
	}
}

// A root the user wrote by hand that does not exist gives exactly one
// root_missing warning, also after a second sync (FR-004).
func TestNewConfiguredRootMissingOneWarning(t *testing.T) {
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	raw, err := json.Marshal(map[string][]string{"roots": {filepath.Join(home, "nope")}})
	if err != nil {
		t.Fatal(err)
	}
	c, st := newTestCollector(t, string(raw), home)
	for run := 1; run <= 2; run++ {
		if n := syncAndCountRootMissing(t, c, st); n != 1 {
			t.Fatalf("run %d: %d root_missing warnings, want 1", run, n)
		}
	}
}

// A bad config returns an error and no collector.
func TestNewInvalidConfig(t *testing.T) {
	c, err := New(claudecode.Options{}, `{"roots": 5}`)
	if err == nil || c != nil {
		t.Fatalf("New = %v, %v; want an error and no collector", c, err)
	}
}

// e2eEnv is a codex collector on a temp store with one root. The home folder
// is short, so the paths do not look like secrets to pkg/redact.
//
// @created-by T016
type e2eEnv struct {
	t     *testing.T
	c     *claudecode.Collector
	st    *store.Store
	srcID int64
	home  string
	root  string
}

// newE2EEnv makes a temp home and a collector. An empty rootRel selects the
// default config (root <home>/sessions, found through CODEX_HOME). Otherwise the
// config has the one root <home>/<rootRel>.
//
// @created-by T016
func newE2EEnv(t *testing.T, rootRel string) *e2eEnv {
	t.Helper()
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	raw, root := DefaultConfigJSON, filepath.Join(home, "sessions")
	if rootRel != "" {
		root = filepath.Join(home, filepath.FromSlash(rootRel))
		b, merr := json.Marshal(map[string][]string{"roots": {root}})
		if merr != nil {
			t.Fatal(merr)
		}
		raw = string(b)
	}
	c, st, srcID := newTestCollectorSource(t, raw, home)
	return &e2eEnv{t: t, c: c, st: st, srcID: srcID, home: home, root: root}
}

// setting stores a setting of the store.
func (e *e2eEnv) setting(key, value string) {
	e.t.Helper()
	if err := e.st.SetSetting(e.t.Context(), key, value); err != nil {
		e.t.Fatal(err)
	}
}

// lowThresholds makes every segment long enough to be kept.
func (e *e2eEnv) lowThresholds() {
	e.t.Helper()
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
}

// put writes a session file as <root>/<date folders>/rollout-<id>.jsonl.
func (e *e2eEnv) put(dateDir, id string, data []byte) {
	e.t.Helper()
	dir := filepath.Join(e.root, filepath.FromSlash(dateDir))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		e.t.Fatal(err)
	}
	name := "rollout-2026-11-27T09-00-00-" + id + ".jsonl"
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// putFixture copies testdata/<name> to the date folder.
func (e *e2eEnv) putFixture(dateDir, id, name string) {
	e.t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureTestdata, name))
	if err != nil {
		e.t.Fatal(err)
	}
	e.put(dateDir, id, data)
}

// sync runs one full sync.
func (e *e2eEnv) sync() {
	e.t.Helper()
	if _, err := e.c.Sync(e.t.Context(), claudecode.SyncFull); err != nil {
		e.t.Fatalf("Sync: %v", err)
	}
}

// item returns the item of a session id.
func (e *e2eEnv) item(id string) store.Item {
	e.t.Helper()
	it, err := e.st.GetItemByExternalID(e.t.Context(), e.srcID, id)
	if err != nil {
		e.t.Fatalf("item %s: %v", id, err)
	}
	return it
}

// segments returns the segments of an item in order.
func (e *e2eEnv) segments(it store.Item) []store.Segment {
	e.t.Helper()
	segs, err := e.st.ListSegmentsByItem(e.t.Context(), it.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return segs
}

// projects returns the slug of every project row by id.
func (e *e2eEnv) projects() map[int64]string {
	e.t.Helper()
	all, err := e.st.ListProjects(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	m := map[int64]string{}
	for _, p := range all {
		m[p.ID] = p.Slug
	}
	return m
}

// projectSlug returns the project slug of an item, or "" without a project.
func (e *e2eEnv) projectSlug(it store.Item) string {
	e.t.Helper()
	if it.ProjectID == nil {
		return ""
	}
	return e.projects()[*it.ProjectID]
}

// meta decodes the meta_json of an item.
func meta(t *testing.T, it store.Item) map[string]string {
	t.Helper()
	m := map[string]string{}
	if err := json.Unmarshal([]byte(it.MetaJSON), &m); err != nil {
		t.Fatalf("meta_json %q: %v", it.MetaJSON, err)
	}
	return m
}

// allText joins the title and the text of the segments.
func allText(it store.Item, segs []store.Segment) string {
	var b strings.Builder
	b.WriteString(it.Title)
	for _, s := range segs {
		b.WriteString("\n")
		b.WriteString(s.Text)
	}
	return b.String()
}

// compareGolden compares got with testdata/<name>. With -update it writes the
// file. Without the file the test fails: the golden file is made and reviewed
// after the event mapping exists (T019).
//
// @created-by T016
func compareGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(fixtureTestdata, name)
	if *update {
		writeFixture(t, name, []byte(got))
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden file %s is missing (%v): run with -update after T017 and review the file", path, err)
	}
	if string(want) != got {
		t.Errorf("text differs from %s (run with -update to rewrite, then review the diff):\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}

// Collects the dialog fixture from <root>/2026/11/27/ with the default roots:
// one item, its meta, its project and its dialog text (US1, FR-013).
//
// @created-by T016
// @spec FR-013
func TestSyncDialogItemMetaProjectAndText(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.putFixture("2026/11/27", uuid(1), "codex_dialog.jsonl")
	e.sync()

	it := e.item(uuid(1))
	if it.Kind != "session" {
		t.Errorf("kind = %q, want session", it.Kind)
	}
	if it.Title != "Show me the project layout." {
		t.Errorf("title = %q, want the first real user message", it.Title)
	}
	if got := e.projectSlug(it); got != "demo-app" {
		t.Errorf("project = %q, want demo-app", got)
	}
	// originator and client_source need a dialect hook in the engine (T019).
	want := map[string]string{
		"cwd":           fixtureCwd,
		"cli_version":   fixtureVersion,
		"originator":    fixtureOrig,
		"client_source": fixtureSource,
		"root":          e.root,
		"cwd_excluded":  "false",
	}
	got := meta(t, it)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("meta_json[%q] = %q, want %q", k, got[k], v)
		}
	}

	segs := e.segments(it)
	if len(segs) == 0 {
		t.Fatal("no segments")
	}
	var texts []string
	for _, s := range segs {
		if s.Status != "pending" {
			t.Errorf("segment %d status = %q, want pending", s.Seq, s.Status)
		}
		texts = append(texts, s.Text)
	}
	compareGolden(t, "codex_dialog.text.golden", strings.Join(texts, "\n=== segment ===\n"))
}

// A long first user message gives a title of at most 120 characters (US1).
//
// @created-by T016
func TestSyncTitleCutTo120Characters(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	long := strings.Repeat("word ", 40) // 200 characters
	r := newRollout(fixtureStart)
	header(r, uuid(21), fixtureCwd)
	r.add(taskStarted("turn-1"), userItem(long), agentItem("final_answer", "Done."),
		taskComplete("turn-1", 1000, "Done."))
	e.put("2026/11/27", uuid(21), r.all())
	e.sync()

	title := e.item(uuid(21)).Title
	if n := len([]rune(title)); n == 0 || n > 120 {
		t.Errorf("title has %d characters, want 1 to 120: %q", n, title)
	}
	if !strings.HasPrefix(title, "word word") {
		t.Errorf("title = %q, want the start of the first user message", title)
	}
}

// Developer, environment and instruction text never reaches a segment or the
// title (SC-006).
//
// @created-by T016
// @spec SC-006
func TestSyncInjectedTextNotCollected(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.putFixture("2026/11/27", uuid(2), "codex_injected.jsonl")
	e.sync()

	it := e.item(uuid(2))
	segs := e.segments(it)
	if it.Title != "Say hello." {
		t.Errorf("title = %q, want %q", it.Title, "Say hello.")
	}
	text := allText(it, segs)
	for _, want := range []string{"Say hello.", "Hello.", "Say goodbye.", "Goodbye."} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks the real message %q", want)
		}
	}
	for _, bad := range []string{
		"You are a coding agent", "Follow the rules", "Tools updated", "skill list changed",
		"Be short", "environment_context", "user_instructions", "Fixture base instructions",
	} {
		if strings.Contains(text, bad) {
			t.Errorf("injected text %q is in the title or a segment", bad)
		}
	}
}

// A Codex Desktop chat folder gives an item with no project and creates no
// project row (FR-013a).
//
// @created-by T016
// @spec FR-013a
func TestSyncDesktopChatHasNoProject(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.putFixture("2026/11/27", uuid(8), "codex_desktop_chat.jsonl")
	before := len(e.projects())
	e.sync()

	it := e.item(uuid(8))
	if it.ProjectID != nil {
		t.Errorf("project = %q, want none", e.projectSlug(it))
	}
	after := e.projects()
	if len(after) != before {
		t.Errorf("projects = %v, want %d rows as before the sync", after, before)
	}
	for _, slug := range after {
		if slug == "new-chat" {
			t.Errorf("project row %q was created for the chat folder", slug)
		}
	}
}

// The project stays the one of the first cwd when the cwd changes between
// turns (FR-013).
//
// @created-by T016
// @spec FR-013
func TestSyncCwdChangeKeepsFirstProject(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	const second = `C:\Projects\later-app`
	r := newRollout(fixtureStart)
	header(r, uuid(22), fixtureCwd)
	r.add(taskStarted("turn-1"), userItem("First question."), agentItem("final_answer", "First."),
		taskComplete("turn-1", 1000, "First."),
		turnContext(second), taskStarted("turn-2"), userItem("Second question."),
		agentItem("final_answer", "Second."), taskComplete("turn-2", 1000, "Second."))
	e.put("2026/11/27", uuid(22), r.all())
	e.sync()

	it := e.item(uuid(22))
	if got := e.projectSlug(it); got != "demo-app" {
		t.Errorf("project = %q, want demo-app (the first cwd)", got)
	}
	for _, slug := range e.projects() {
		if slug == "later-app" {
			t.Errorf("project row %q was created from a later cwd", slug)
		}
	}
}

// A root and a cwd with a space and non-Latin letters work (spec Edge Cases).
//
// @created-by T016
func TestSyncUnicodeRootAndCwd(t *testing.T) {
	e := newE2EEnv(t, "демо приложение/sessions")
	e.lowThresholds()
	e.putFixture("2026/11/27", uuid(11), "codex_unicode_path.jsonl")
	e.sync()

	it := e.item(uuid(11))
	if got := e.projectSlug(it); got == "" || !strings.Contains(got, "приложение") {
		t.Errorf("project = %q, want a slug made from the folder \"демо приложение\"", got)
	}
	if got := meta(t, it)["root"]; got != e.root {
		t.Errorf("meta root = %q, want %q", got, e.root)
	}
	if len(e.segments(it)) == 0 {
		t.Error("no segments for the session in the unicode root")
	}
}

// A short session is skipped as too_short with the cc.* thresholds (FR-016).
//
// @created-by T016
// @spec FR-016
func TestSyncShortSessionSkippedTooShort(t *testing.T) {
	e := newE2EEnv(t, "")
	e.setting("cc.min_user_turns", "2")
	e.setting("cc.min_chars", "500")
	r := newRollout(fixtureStart)
	header(r, uuid(23), fixtureCwd)
	r.add(taskStarted("turn-1"), userItem("Hello."), agentItem("final_answer", "Hi."),
		taskComplete("turn-1", 500, "Hi."))
	e.put("2026/11/27", uuid(23), r.all())
	e.sync()

	segs := e.segments(e.item(uuid(23)))
	if len(segs) == 0 {
		t.Fatal("no segments")
	}
	for _, s := range segs {
		if s.Status != "skipped" || s.SkipReason != "too_short" {
			t.Errorf("segment %d = %q/%q, want skipped/too_short", s.Seq, s.Status, s.SkipReason)
		}
	}
}

// A session whose lines carry no session id gets the uuid at the end of the
// file name as external_id: the engine asks the dialect (review W2, FR-011).
//
// @created-by T019
func TestSyncExternalIDFromFileNameUUID(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	r := newRollout(fixtureStart)
	header(r, "", fixtureCwd) // session_meta without an id
	r.add(taskStarted("turn-1"), userItem("Hello there."), agentItem("final_answer", "Hi."),
		taskComplete("turn-1", 1000, "Hi."))
	e.put("2026/11/27", uuid(31), r.all())
	e.sync()

	it := e.item(uuid(31)) // fails when the id is the file stem rollout-...-<uuid>
	if it.ExternalID != uuid(31) {
		t.Errorf("external_id = %q, want %q", it.ExternalID, uuid(31))
	}
}

// A deleted file shows in the segment text as [Delete: <path relative to cwd>],
// like the Edit marker (contracts/codex-format.md, Items to events). The golden
// file of the dialog fixture has no delete, so this test checks the text itself.
//
// @created-by T017
// @spec FR-013
func TestSyncDeleteMarkerIsRelativeToCwd(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	r := newRollout(fixtureStart)
	header(r, uuid(24), fixtureCwd)
	r.add(taskStarted("turn-1"), userItem("Remove the old file."),
		fileChangeItem(map[string]fileChange{fixtureCwd + `\old.go`: {Type: "delete"}}, "completed", ""),
		agentItem("final_answer", "Removed."), taskComplete("turn-1", 1000, "Removed."))
	e.put("2026/11/27", uuid(24), r.all())
	e.sync()

	var texts []string
	for _, s := range e.segments(e.item(uuid(24))) {
		texts = append(texts, s.Text)
	}
	text := strings.Join(texts, "\n")
	if !strings.Contains(text, "[Delete: old.go]") {
		t.Errorf("segment text has no [Delete: old.go] marker:\n%s", text)
	}
	if strings.Contains(text, fixtureCwd+`\old.go`) {
		t.Errorf("segment text holds the absolute path of the deleted file:\n%s", text)
	}
}
