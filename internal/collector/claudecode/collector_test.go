package claudecode

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/redact"
)

// @created-by T015
// @spec FR-001, FR-002, FR-007, FR-021

const demoFolder = "C--Projects-demo"

type collectorEnv struct {
	t      testing.TB
	store  *store.Store
	root   string
	srcID  int64
	dbPath string
	cfg    Config
	c      *Collector
	projID int64
}

// newEnv makes a temp root, a real store with the default source and a project
// with the slug of fixtureCwd (its last folder), and a Collector for them.
func newEnv(t testing.TB, mutate func(*Config)) *collectorEnv {
	t.Helper()
	ctx := t.Context()
	// The architecture rules do not let the collector import internal/store/storetest,
	// so the test opens a real store itself.
	dbPath := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := store.Open(ctx, dbPath, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	root := filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	srcID, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	projID, err := s.UpsertProject(ctx, store.Project{Slug: "demo", Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	env := &collectorEnv{t: t, store: s, root: root, srcID: srcID, projID: projID, dbPath: dbPath}
	env.cfg = Config{Roots: []string{root}}
	if mutate != nil {
		mutate(&env.cfg)
	}
	env.c, err = New(Options{
		SourceID:   srcID,
		Config:     env.cfg,
		LLMWorkDir: filepath.Join(t.TempDir(), "llm-workdir"),
		Store:      s,
		Now:        fixtureStart,
		Getenv:     func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return env
}

// put writes data to <root>/<folder>/<name> and returns the path.
func (e *collectorEnv) put(folder, name string, data []byte) string {
	e.t.Helper()
	p := filepath.Join(e.root, filepath.FromSlash(folder), filepath.FromSlash(name))
	if err := writeFile(p, data); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *collectorEnv) setting(key, value string) {
	e.t.Helper()
	if err := e.store.SetSetting(e.t.Context(), key, value); err != nil {
		e.t.Fatal(err)
	}
}

func (e *collectorEnv) item(externalID string) store.Item {
	e.t.Helper()
	it, err := e.store.GetItemByExternalID(e.t.Context(), e.srcID, externalID)
	if err != nil {
		e.t.Fatalf("item %q: %v", externalID, err)
	}
	return it
}

func (e *collectorEnv) segments(itemID int64) []store.Segment {
	e.t.Helper()
	segs, err := e.store.ListSegmentsByItem(e.t.Context(), itemID)
	if err != nil {
		e.t.Fatal(err)
	}
	return segs
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDiscover(t *testing.T) {
	e := newEnv(t, nil)
	want := []string{
		e.put(demoFolder, "sess-a.jsonl", []byte("{}\n")),
		e.put(demoFolder, "sess-b.jsonl", []byte("{}\n")),
		e.put("C--Projects-other", "sess-c.jsonl", []byte("{}\n")),
	}
	e.put(demoFolder, "sess-a/subagents/agent-1.jsonl", []byte("{}\n"))
	e.put(demoFolder, "sess-a/tool-results/out.jsonl", []byte("{}\n"))
	e.put(demoFolder, "notes.txt", []byte("not a session"))
	e.put(demoFolder, "sess-a.jsonl.bak", []byte("{}\n"))
	if err := writeFile(filepath.Join(e.root, "stray.jsonl"), []byte("{}\n")); err != nil {
		t.Fatal(err)
	}

	got, err := e.c.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("Discover =\n%q\nwant\n%q", got, want)
	}
}

func TestDiscoverExcludeProjectsGlob(t *testing.T) {
	e := newEnv(t, func(c *Config) { c.ExcludeProjectsGlob = []string{"*-other", "tmp-*"} })
	keep := e.put(demoFolder, "sess-a.jsonl", []byte("{}\n"))
	e.put("C--Projects-other", "sess-c.jsonl", []byte("{}\n"))
	e.put("tmp-scratch", "sess-d.jsonl", []byte("{}\n"))

	got, err := e.c.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if !slices.Equal(got, []string{keep}) {
		t.Errorf("Discover = %q, want [%q]", got, keep)
	}
}

func TestSyncFullDialogBugfix(t *testing.T) {
	e := newEnv(t, nil)
	// No segment is too short in this test: every closed one must be pending.
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
	data := readFixture(t, "dialog_bugfix.jsonl")
	path := e.put(demoFolder, "sess-bugfix.jsonl", data)

	res, err := e.c.Sync(context.Background(), SyncFull)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	userTurns, lines := 0, 0
	var firstAt, lastAt time.Time
	for _, l := range strings.SplitAfter(string(data), "\n") {
		if l == "" {
			continue
		}
		lines++
		ev, kind := parseLine([]byte(l))
		if kind != LineOK {
			continue
		}
		if firstAt.IsZero() {
			firstAt = ev.Timestamp
		}
		lastAt = ev.Timestamp
		if isRealUserTurn(ev) {
			userTurns++
		}
	}

	want := SyncResult{ItemsSeen: 1, ItemsNew: 1, SegmentsNew: userTurns, SegmentsSkipped: 0, LinesTotal: lines}
	if res != want {
		t.Errorf("SyncResult = %+v, want %+v", res, want)
	}

	it := e.item("sess-bugfix")
	if it.Kind != "session" {
		t.Errorf("kind = %q, want session", it.Kind)
	}
	if want := "The parser crashes on an empty line. Look at internal/parser/parse.go"; it.Title != want {
		t.Errorf("title = %q, want %q", it.Title, want)
	}
	if it.URL != path {
		t.Errorf("url = %q, want %q", it.URL, path)
	}
	if it.ProjectID == nil || *it.ProjectID != e.projID {
		t.Errorf("project_id = %v, want %d", it.ProjectID, e.projID)
	}
	if it.StartedAt == nil || !it.StartedAt.Equal(firstAt) {
		t.Errorf("started_at = %v, want %v", it.StartedAt, firstAt)
	}
	if !it.OccurredAt.Equal(lastAt) {
		t.Errorf("occurred_at = %v, want %v", it.OccurredAt, lastAt)
	}
	var meta map[string]string
	if err := json.Unmarshal([]byte(it.MetaJSON), &meta); err != nil {
		t.Fatalf("meta_json: %v", err)
	}
	wantMeta := map[string]string{"cwd": fixtureCwd, "gitBranch": fixtureBranch, "cli_version": fixtureVersion, "root": e.root}
	for k, v := range wantMeta {
		if meta[k] != v {
			t.Errorf("meta_json[%q] = %q, want %q", k, meta[k], v)
		}
	}

	segs := e.segments(it.ID)
	if len(segs) != userTurns {
		t.Fatalf("segments = %d, want %d", len(segs), userTurns)
	}
	for i, g := range segs {
		wantStatus := "pending"
		if i == len(segs)-1 {
			wantStatus = "open"
		}
		if g.Seq != i+1 || g.Status != wantStatus || g.Kind != "dialog" {
			t.Errorf("segment %d: seq=%d status=%q kind=%q, want seq=%d status=%q kind=dialog",
				i, g.Seq, g.Status, g.Kind, i+1, wantStatus)
		}
		checkStoredText(t, g)
	}
	if !strings.HasPrefix(segs[0].Text, "USER: The parser crashes") {
		t.Errorf("first segment text starts with %q", firstLine(segs[0].Text))
	}

	has, err := e.c.HasOpenSegments(context.Background())
	if err != nil || !has {
		t.Errorf("HasOpenSegments = %v, %v; want true, nil", has, err)
	}

	files, err := e.store.ListSourceFiles(context.Background(), e.srcID)
	if err != nil || len(files) != 1 {
		t.Fatalf("source files = %v, %v", files, err)
	}
	f := files[0]
	if f.Path != path || f.ByteOffset != int64(len(data)) || f.MTime == nil || f.State != "active" {
		t.Errorf("source file = %+v, want path=%q byte_offset=%d with mtime", f, path, len(data))
	}
	if f.OpenOffset <= 0 || f.OpenOffset > f.ByteOffset {
		t.Errorf("open_offset = %d, want 0 < open_offset <= %d", f.OpenOffset, f.ByteOffset)
	}
}

func TestSyncFullDialogShortIsSkippedWhenClosed(t *testing.T) {
	e := newEnv(t, nil)
	// A second user message closes the first segment; the first one is too short.
	b := buildDialogShort().userText("and one more question").assistantText("Answer.")
	e.put(demoFolder, "sess-short.jsonl", b.bytes())

	res, err := e.c.Sync(context.Background(), SyncFull)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.SegmentsNew != 2 || res.SegmentsSkipped != 1 {
		t.Errorf("SegmentsNew=%d SegmentsSkipped=%d, want 2 and 1", res.SegmentsNew, res.SegmentsSkipped)
	}
	segs := e.segments(e.item("sess-short").ID)
	if len(segs) != 2 {
		t.Fatalf("segments = %d, want 2", len(segs))
	}
	if segs[0].Status != "skipped" || segs[0].SkipReason != "too_short" {
		t.Errorf("segment 1 = %q/%q, want skipped/too_short", segs[0].Status, segs[0].SkipReason)
	}
	if segs[1].Status != "open" {
		t.Errorf("segment 2 status = %q, want open", segs[1].Status)
	}
}

func TestSyncTitleCutTo120Runes(t *testing.T) {
	e := newEnv(t, nil)
	long := strings.Repeat("é", 200)
	b := newSession("sess-long-title", fixtureCwd, fixtureStart()).userText(long).assistantText("ok")
	e.put(demoFolder, "sess-long-title.jsonl", b.bytes())

	if _, err := e.c.Sync(context.Background(), SyncFull); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if got := utf8.RuneCountInString(e.item("sess-long-title").Title); got != 120 {
		t.Errorf("title runes = %d, want 120", got)
	}
}

func TestSyncRedactsTextTitleAndMeta(t *testing.T) {
	e := newEnv(t, nil)
	secret := "ghp_" + strings.Repeat("aB3dE5gH7j", 3) + "aB3dE5"
	if red := redact.Default().Redact("token " + secret); red.Total == 0 {
		t.Fatal("test input is not detected as a secret by pkg/redact")
	}
	b := newSession("sess-secret", fixtureCwd, fixtureStart())
	b.gitBranch = "feature/" + secret
	b.userText("My token " + secret + " - check access").assistantText("The token " + secret + " is accepted.")
	e.put(demoFolder, "sess-secret.jsonl", b.bytes())

	if _, err := e.c.Sync(context.Background(), SyncFull); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	it := e.item("sess-secret")
	if strings.Contains(it.Title, secret) || strings.Contains(it.MetaJSON, secret) {
		t.Errorf("secret left in title %q or meta_json %q", it.Title, it.MetaJSON)
	}
	segs := e.segments(it.ID)
	if len(segs) == 0 {
		t.Fatal("no segments stored")
	}
	for _, g := range segs {
		if strings.Contains(g.Text, secret) {
			t.Errorf("secret left in segment %d text", g.Seq)
		}
		if g.Redactions == 0 {
			t.Errorf("segment %d: redactions = 0, want > 0", g.Seq)
		}
		checkStoredText(t, g)
	}
}

func TestSyncDirtyProcessesOnlyMarkedFiles(t *testing.T) {
	e := newEnv(t, nil)
	a := e.put(demoFolder, "sess-a.jsonl", newSession("sess-a", fixtureCwd, fixtureStart()).
		userText("first question").assistantText("first answer").bytes())
	e.put(demoFolder, "sess-b.jsonl", newSession("sess-b", fixtureCwd, fixtureStart()).
		userText("another question").assistantText("another answer").bytes())
	if _, err := e.c.Sync(context.Background(), SyncFull); err != nil {
		t.Fatalf("SyncFull: %v", err)
	}

	// Both files grow; only a is marked.
	for _, name := range []string{"sess-a", "sess-b"} {
		p := filepath.Join(e.root, demoFolder, name+".jsonl")
		b := newSession(name, fixtureCwd, fixtureStart().Add(time.Minute)).userText("one more question").assistantText("one more answer")
		appendFile(t, p, b.bytes())
	}
	e.c.MarkDirty(a)
	res, err := e.c.Sync(context.Background(), SyncDirty)
	if err != nil {
		t.Fatalf("SyncDirty: %v", err)
	}
	if res.ItemsSeen != 1 || res.ItemsUpdated != 1 {
		t.Errorf("SyncDirty: ItemsSeen=%d ItemsUpdated=%d, want 1 and 1", res.ItemsSeen, res.ItemsUpdated)
	}
	if got := len(e.segments(e.item("sess-a").ID)); got != 2 {
		t.Errorf("sess-a segments = %d, want 2", got)
	}
	if got := len(e.segments(e.item("sess-b").ID)); got != 1 {
		t.Errorf("sess-b segments = %d, want 1 (not marked, not read)", got)
	}
}

func TestHasOpenSegmentsFalseOnEmptyStore(t *testing.T) {
	e := newEnv(t, nil)
	has, err := e.c.HasOpenSegments(context.Background())
	if err != nil || has {
		t.Errorf("HasOpenSegments = %v, %v; want false, nil", has, err)
	}
}

func TestProcessReportsFileResult(t *testing.T) {
	e := newEnv(t, nil)
	data := readFixture(t, "dialog_short.jsonl")
	path := e.put(demoFolder, "sess-short.jsonl", data)

	res, err := e.c.Process(context.Background(), path)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Path != path || !res.ItemCreated || res.SegmentsNew != 1 || res.LinesTotal != strings.Count(string(data), "\n") {
		t.Errorf("FileResult = %+v", res)
	}
}

// checkStoredText checks the rules every stored segment text follows.
func checkStoredText(t *testing.T, g store.Segment) {
	t.Helper()
	if g.Text == "" {
		t.Errorf("segment %d: empty text", g.Seq)
		return
	}
	if again := redact.Default().Redact(g.Text); again.Text != g.Text {
		t.Errorf("segment %d: stored text is not redacted text", g.Seq)
	}
	if want := utf8.RuneCountInString(g.Text); g.TextChars != want {
		t.Errorf("segment %d: text_chars = %d, want %d", g.Seq, g.TextChars, want)
	}
	sum := sha256.Sum256([]byte(g.Text))
	if want := hex.EncodeToString(sum[:]); g.ContentHash != want {
		t.Errorf("segment %d: content_hash = %q, want %q", g.Seq, g.ContentHash, want)
	}
}

func appendFile(t testing.TB, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// isRealUserTurn mirrors the rule of research R15 for the fixtures of this
// test: a user line with a text block that is not meta.
func isRealUserTurn(ev Event) bool {
	if ev.Type != "user" || ev.IsMeta || ev.IsSidechain {
		return false
	}
	for _, b := range ev.Blocks {
		if b.Kind == "text" && !strings.HasPrefix(b.Text, "<") {
			return true
		}
	}
	return false
}

// syncFull runs one full sync and fails the test on error.
func (e *collectorEnv) syncFull() SyncResult {
	e.t.Helper()
	res, err := e.c.Sync(context.Background(), SyncFull)
	if err != nil {
		e.t.Fatalf("Sync: %v", err)
	}
	return res
}

func (e *collectorEnv) file(path string) store.SourceFile {
	e.t.Helper()
	files, err := e.store.ListSourceFiles(context.Background(), e.srcID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, f := range files {
		if f.Path == path {
			return f
		}
	}
	e.t.Fatalf("no source file %q", path)
	return store.SourceFile{}
}

// @spec FR-019
func TestSyncCountsUserTurnOfFirstSegmentWithLeadingLines(t *testing.T) {
	// Segment 1 starts with SUMMARY, not USER. Its user message still counts,
	// so segment 2 closes with 2 user turns and is not too short.
	e := newEnv(t, nil)
	b := newSession("sess-lead", fixtureCwd, fixtureStart()).
		compactSummary("Earlier work on the parser.").
		userText("first").assistantText("ok").
		userText("second").assistantText("ok").
		userText("third")
	e.put(demoFolder, "sess-lead.jsonl", b.bytes())
	e.syncFull()

	segs := e.segments(e.item("sess-lead").ID)
	if len(segs) != 3 {
		t.Fatalf("segments = %d, want 3", len(segs))
	}
	if !strings.HasPrefix(segs[0].Text, "SUMMARY: ") {
		t.Fatalf("segment 1 starts with %q, want SUMMARY", firstLine(segs[0].Text))
	}
	if segs[1].Status != "pending" {
		t.Errorf("segment 2 = %q/%q, want pending", segs[1].Status, segs[1].SkipReason)
	}
}

// @spec FR-019
func TestSyncCountsUserTurnOfStoredFirstSegmentWithLeadingLines(t *testing.T) {
	e := newEnv(t, nil)
	b := newSession("sess-lead2", fixtureCwd, fixtureStart()).
		compactSummary("Earlier work on the parser.").
		userText("first").assistantText("ok").
		userText("second").assistantText("ok")
	part := b.snapshotCopy().bytes()
	b.userText("third").assistantText("ok")
	full := b.bytes()
	path := e.put(demoFolder, "sess-lead2.jsonl", part)
	e.syncFull()
	appendFile(t, path, full[len(part):])
	e.syncFull()

	segs := e.segments(e.item("sess-lead2").ID)
	if len(segs) != 3 {
		t.Fatalf("segments = %d, want 3", len(segs))
	}
	if segs[1].Status != "pending" {
		t.Errorf("segment 2 = %q/%q, want pending (2 user turns)", segs[1].Status, segs[1].SkipReason)
	}
}

// @spec FR-019, FR-021
func TestSyncMinCharsUsesRedactedText(t *testing.T) {
	secret := "ghp_" + strings.Repeat("aB3dE5gH7j", 3) + "aB3dE5"
	marker := redact.Default().Redact(secret).Text
	diff := utf8.RuneCountInString(secret) - utf8.RuneCountInString(marker)
	if diff <= 0 {
		t.Fatalf("redacted text %q is not shorter than the secret", marker)
	}
	data := newSession("sess-chars", fixtureCwd, fixtureStart()).
		userText("token " + secret).assistantText("ok").
		userText("next").assistantText("ok").
		userText("last").bytes()

	// The first sync only measures the stored (redacted) text.
	probe := newEnv(t, nil)
	probe.put(demoFolder, "sess-chars.jsonl", data)
	probe.syncFull()
	ps := probe.segments(probe.item("sess-chars").ID)
	if len(ps) != 3 {
		t.Fatalf("segments = %d, want 3", len(ps))
	}
	redacted := ps[0].TextChars + ps[1].TextChars

	// min_chars is above the redacted total and equal to the raw total.
	e := newEnv(t, nil)
	e.setting("cc.min_user_turns", "100")
	e.setting("cc.min_chars", strconv.Itoa(redacted+diff))
	e.put(demoFolder, "sess-chars.jsonl", data)
	e.syncFull()
	segs := e.segments(e.item("sess-chars").ID)
	if segs[1].Status != "skipped" || segs[1].SkipReason != "too_short" {
		t.Errorf("segment 2 = %q/%q, want skipped/too_short (redacted chars %d < %d)",
			segs[1].Status, segs[1].SkipReason, redacted, redacted+diff)
	}
}

// @spec FR-006, FR-015, FR-018
func TestSyncSecondPassRebuildsOpenSegment(t *testing.T) {
	e := newEnv(t, nil)
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
	b := newSession("sess-grow", fixtureCwd, fixtureStart()).userText("first").assistantText("ok")
	open1 := int64(len(b.snapshotCopy().bytes()))
	b.userText("second").assistantText("ok")
	part := b.snapshotCopy().bytes()
	open2 := int64(len(part))
	b.userText("third").assistantText("done")
	full := b.bytes()

	path := e.put(demoFolder, "sess-grow.jsonl", part)
	e.syncFull()
	if f := e.file(path); f.OpenOffset != open1 || f.ByteOffset != int64(len(part)) {
		t.Fatalf("pass 1: open_offset=%d byte_offset=%d, want %d and %d", f.OpenOffset, f.ByteOffset, open1, len(part))
	}
	id := e.item("sess-grow").ID
	before := e.segments(id)
	if len(before) != 2 || before[0].Status != "pending" || before[1].Status != "open" {
		t.Fatalf("pass 1 segments = %+v", before)
	}

	appendFile(t, path, full[len(part):])
	res := e.syncFull()
	if res.SegmentsNew != 2 {
		t.Errorf("pass 2 SegmentsNew = %d, want 2 (rebuilt segment 2 and new segment 3)", res.SegmentsNew)
	}
	if f := e.file(path); f.OpenOffset != open2 || f.ByteOffset != int64(len(full)) {
		t.Errorf("pass 2: open_offset=%d byte_offset=%d, want %d and %d", f.OpenOffset, f.ByteOffset, open2, len(full))
	}
	after := e.segments(id)
	if len(after) != 3 {
		t.Fatalf("pass 2 segments = %d, want 3", len(after))
	}
	wantStatus := []string{"pending", "pending", "open"}
	for i, g := range after {
		if g.Seq != i+1 || g.Status != wantStatus[i] {
			t.Errorf("segment %d: seq=%d status=%q, want seq=%d status=%q", i, g.Seq, g.Status, i+1, wantStatus[i])
		}
		checkStoredText(t, g)
	}
	if after[0].ID != before[0].ID || after[0].ContentHash != before[0].ContentHash || after[0].Text != before[0].Text {
		t.Errorf("closed segment 1 changed: %+v -> %+v", before[0], after[0])
	}
	if !strings.HasPrefix(after[1].Text, "USER: second") || !strings.HasPrefix(after[2].Text, "USER: third") {
		t.Errorf("segment texts = %q, %q", firstLine(after[1].Text), firstLine(after[2].Text))
	}
}

// @spec FR-006, FR-015
func TestSyncKeepsOffsetOfEmptyOpenSegment(t *testing.T) {
	e := newEnv(t, nil)
	b := newSession("sess-empty", fixtureCwd, fixtureStart()).assistantThinking("Planning the work.")
	part := b.snapshotCopy().bytes()
	b.userText("first").assistantText("ok")
	full := b.bytes()

	path := e.put(demoFolder, "sess-empty.jsonl", part)
	e.syncFull()
	if f := e.file(path); f.OpenOffset != 0 || f.ByteOffset != int64(len(part)) {
		t.Fatalf("pass 1: open_offset=%d byte_offset=%d, want 0 and %d", f.OpenOffset, f.ByteOffset, len(part))
	}

	appendFile(t, path, full[len(part):])
	e.syncFull()
	segs := e.segments(e.item("sess-empty").ID)
	if len(segs) != 1 {
		t.Fatalf("segments = %d, want 1", len(segs))
	}
	if segs[0].Seq != 1 || segs[0].FromUUID != "u-0001" || !segs[0].StartedAt.Equal(fixtureStart()) {
		t.Errorf("segment 1: seq=%d from_uuid=%q started_at=%v, want 1, u-0001, %v",
			segs[0].Seq, segs[0].FromUUID, segs[0].StartedAt, fixtureStart())
	}
}

// countOpens counts the session-file opens until the test ends.
func countOpens(t *testing.T) *int {
	t.Helper()
	var n int
	old := openFile
	openFile = func(name string) (*os.File, error) {
		n++
		return old(name)
	}
	t.Cleanup(func() { openFile = old })
	return &n
}

// newCollector builds one more Collector on the store of the env, as a daemon restart does.
func (e *collectorEnv) newCollector() *Collector {
	e.t.Helper()
	c, err := New(Options{
		SourceID:   e.srcID,
		Config:     e.cfg,
		LLMWorkDir: filepath.Join(e.t.TempDir(), "llm-workdir"),
		Store:      e.store,
		Now:        fixtureStart,
		Getenv:     func(string) string { return "" },
	})
	if err != nil {
		e.t.Fatalf("New: %v", err)
	}
	return c
}

// forceSegmentStatus sets a segment status with a second connection, for test setup
// (the store has no API for the states of the carder).
func (e *collectorEnv) forceSegmentStatus(id int64, status string) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(e.t.Context(), `UPDATE segments SET status = ? WHERE id = ?`, status, id); err != nil {
		e.t.Fatalf("set segment status: %v", err)
	}
}

func (e *collectorEnv) lowFilter() {
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
}

// segmentView is what two runs must agree on, without database ids.
type segmentView struct {
	Seq         int
	Status      string
	SkipReason  string
	FromUUID    string
	ToUUID      string
	ContentHash string
}

func viewSegments(segs []store.Segment) []segmentView {
	out := make([]segmentView, len(segs))
	for i, g := range segs {
		out[i] = segmentView{g.Seq, g.Status, g.SkipReason, g.FromUUID, g.ToUUID, g.ContentHash}
	}
	return out
}

// oneShotSegments syncs the whole data once in a fresh env and returns its segments.
func oneShotSegments(t *testing.T, externalID string, data []byte) []segmentView {
	t.Helper()
	e := newEnv(t, nil)
	e.lowFilter()
	e.put(demoFolder, externalID+".jsonl", data)
	e.syncFull()
	return viewSegments(e.segments(e.item(externalID).ID))
}

// @spec FR-006, FR-015
func TestSyncUnchangedFileIsSkipped(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	data := newSession("sess-same", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok").bytes()
	path := e.put(demoFolder, "sess-same.jsonl", data)
	e.syncFull()

	id := e.item("sess-same").ID
	before := e.segments(id)
	statusBefore, err := e.store.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	fileBefore := e.file(path)

	opens := countOpens(t)
	res := e.syncFull()
	if *opens != 0 {
		t.Errorf("unchanged file was opened %d times, want 0", *opens)
	}
	if res.SegmentsNew != 0 || res.SegmentsSkipped != 0 || res.ItemsNew != 0 {
		t.Errorf("second sync = %+v, want no new segments and no new items", res)
	}
	statusAfter, err := e.store.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if statusAfter.QueuePending != statusBefore.QueuePending {
		t.Errorf("queue = %d, want %d (no new queue entries)", statusAfter.QueuePending, statusBefore.QueuePending)
	}
	after := e.segments(id)
	if len(after) != len(before) {
		t.Fatalf("segments = %d, want %d", len(after), len(before))
	}
	for i := range before {
		if after[i].ID != before[i].ID {
			t.Errorf("segment %d was rewritten: id %d -> %d", before[i].Seq, before[i].ID, after[i].ID)
		}
	}
	if f := e.file(path); f.ByteOffset != fileBefore.ByteOffset || f.OpenOffset != fileBefore.OpenOffset {
		t.Errorf("positions changed: %+v -> %+v", fileBefore, f)
	}
}

// @spec FR-006, FR-018
func TestSyncResumeAppendsOnlyNewSegments(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	before, after := buildResume()
	partData, fullData := before.bytes(), after.bytes()
	if !strings.HasPrefix(string(fullData), string(partData)) {
		t.Fatal("resume fixture: the second file does not start with the first one")
	}
	path := e.put(demoFolder, "sess-resume.jsonl", partData)
	e.syncFull()
	appendFile(t, path, fullData[len(partData):])
	e.syncFull()

	got := viewSegments(e.segments(e.item("sess-resume").ID))
	want := oneShotSegments(t, "sess-resume", fullData)
	if !slices.Equal(got, want) {
		t.Errorf("incremental segments differ from one read of the whole file:\n got %+v\nwant %+v", got, want)
	}
	for i, g := range got {
		if g.Seq != i+1 {
			t.Errorf("segment %d has seq %d, want %d", i, g.Seq, i+1)
		}
	}
}

// @spec FR-006, FR-018
func TestSyncKeepsClosedSegmentsOfEarlierPasses(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	b := newSession("sess-keep", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok")
	part := b.snapshotCopy().bytes()
	b.userText("third").assistantText("ok").userText("fourth").assistantText("ok")
	full := b.bytes()

	path := e.put(demoFolder, "sess-keep.jsonl", part)
	e.syncFull()
	id := e.item("sess-keep").ID
	before := e.segments(id)
	if len(before) != 2 || before[0].Status != "pending" || before[1].Status != "open" {
		t.Fatalf("pass 1 segments = %+v", viewSegments(before))
	}
	appendFile(t, path, full[len(part):])
	e.syncFull()

	after := e.segments(id)
	if len(after) != 4 {
		t.Fatalf("pass 2 segments = %d, want 4", len(after))
	}
	if after[0].ID != before[0].ID || after[0].ContentHash != before[0].ContentHash || after[0].Status != before[0].Status {
		t.Errorf("closed segment 1 changed: %+v -> %+v", before[0], after[0])
	}
	for i, g := range after {
		if g.Seq != i+1 {
			t.Errorf("segment %d has seq %d, want %d", i, g.Seq, i+1)
		}
	}
	if want := oneShotSegments(t, "sess-keep", full); !slices.Equal(viewSegments(after), want) {
		t.Errorf("incremental segments differ from one read:\n got %+v\nwant %+v", viewSegments(after), want)
	}
}

// @spec FR-006, FR-018
func TestSyncNeverChangesCardedSegment(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	b := newSession("sess-card", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok")
	part := b.snapshotCopy().bytes()
	b.userText("third").assistantText("ok")
	full := b.bytes()

	path := e.put(demoFolder, "sess-card.jsonl", part)
	e.syncFull()
	id := e.item("sess-card").ID
	first := e.segments(id)[0]
	e.forceSegmentStatus(first.ID, "carded")

	appendFile(t, path, full[len(part):])
	e.syncFull()

	segs := e.segments(id)
	if len(segs) != 3 {
		t.Fatalf("segments = %d, want 3", len(segs))
	}
	g := segs[0]
	if g.ID != first.ID || g.Status != "carded" || g.ContentHash != first.ContentHash || g.Text != first.Text {
		t.Errorf("carded segment changed: %+v -> %+v", first, g)
	}
}

// @spec FR-022
func TestSyncPartialLineIsReadAfterItIsComplete(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	b := newSession("sess-partial", fixtureCwd, fixtureStart()).
		userText("What does Parse do?").
		assistantText("It reads a string.").
		userText("Show an example call").
		assistantText("Example: Parse(abc) returns a.")
	full := b.bytes()
	part := b.bytesPartial()
	complete := int64(strings.LastIndexByte(string(part), '\n') + 1)

	path := e.put(demoFolder, "sess-partial.jsonl", part)
	res := e.syncFull()
	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors = %d, want 0 for an incomplete last line", res.ParseErrors)
	}
	if f := e.file(path); f.ByteOffset != complete {
		t.Errorf("byte_offset = %d, want %d (before the incomplete line)", f.ByteOffset, complete)
	}
	for _, g := range e.segments(e.item("sess-partial").ID) {
		if strings.Contains(g.Text, "Example: Parse") {
			t.Errorf("segment %d holds text of the incomplete line", g.Seq)
		}
	}

	appendFile(t, path, full[len(part):])
	res = e.syncFull()
	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors after the line is complete = %d, want 0", res.ParseErrors)
	}
	if f := e.file(path); f.ByteOffset != int64(len(full)) {
		t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(full))
	}
	got := viewSegments(e.segments(e.item("sess-partial").ID))
	if want := oneShotSegments(t, "sess-partial", full); !slices.Equal(got, want) {
		t.Errorf("segments differ from one read:\n got %+v\nwant %+v", got, want)
	}
}

// @spec FR-006, FR-026
func TestSyncContinuesAfterRestart(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	b := newSession("sess-restart", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok")
	part := b.snapshotCopy().bytes()
	b.userText("third").assistantText("ok")
	full := b.bytes()

	path := e.put(demoFolder, "sess-restart.jsonl", part)
	e.syncFull()
	saved := e.file(path)

	restarted := e.newCollector()
	opens := countOpens(t)
	if _, err := restarted.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("Sync after restart: %v", err)
	}
	if *opens != 0 {
		t.Errorf("restarted collector opened the unchanged file %d times, want 0", *opens)
	}
	if f := e.file(path); f.ByteOffset != saved.ByteOffset || f.OpenOffset != saved.OpenOffset {
		t.Errorf("positions after restart = %+v, want %+v", f, saved)
	}

	appendFile(t, path, full[len(part):])
	res, err := restarted.Sync(t.Context(), SyncFull)
	if err != nil {
		t.Fatalf("Sync after append: %v", err)
	}
	if res.LinesTotal == 0 {
		t.Error("restarted collector did not read the appended lines")
	}
	if f := e.file(path); f.ByteOffset != int64(len(full)) {
		t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(full))
	}
	got := viewSegments(e.segments(e.item("sess-restart").ID))
	if want := oneShotSegments(t, "sess-restart", full); !slices.Equal(got, want) {
		t.Errorf("segments differ from one read:\n got %+v\nwant %+v", got, want)
	}
}

// @spec FR-002, FR-006
func TestSyncSameSessionInTwoRoots(t *testing.T) {
	second := filepath.Join(t.TempDir(), "projects2")
	e := newEnv(t, func(c *Config) { c.Roots = append(c.Roots, second) })
	e.lowFilter()
	data := newSession("sess-twice", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok").
		userText("third").assistantText("ok").bytes()
	p1 := e.put(demoFolder, "sess-twice.jsonl", data)
	p2 := filepath.Join(second, demoFolder, "sess-twice.jsonl")
	if err := writeFile(p2, data); err != nil {
		t.Fatal(err)
	}
	e.syncFull()

	files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("source_files = %d, want 2", len(files))
	}
	f1, f2 := e.file(p1), e.file(p2)
	if f1.ItemID == nil || f2.ItemID == nil || *f1.ItemID != *f2.ItemID {
		t.Errorf("both files must point to one item: %v, %v", f1.ItemID, f2.ItemID)
	}
	got := viewSegments(e.segments(e.item("sess-twice").ID))
	if want := oneShotSegments(t, "sess-twice", data); !slices.Equal(got, want) {
		t.Errorf("segments differ from a single copy (duplicates?):\n got %+v\nwant %+v", got, want)
	}
}

// setNow moves the injected clock of the env collector.
func (e *collectorEnv) setNow(now time.Time) {
	e.c.opts.Now = func() time.Time { return now }
}

// idleSession puts a one-segment session, syncs it while its segment is young
// and returns the path and the time of its last line.
func (e *collectorEnv) idleSession(id string) (path string, last time.Time) {
	e.t.Helper()
	data := newSession(id, fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").bytes()
	path = e.put(demoFolder, id+".jsonl", data)
	e.setNow(fixtureStart())
	e.syncFull()
	f := e.file(path)
	if f.LastLineAt == nil {
		e.t.Fatal("source file has no last_line_at")
	}
	return path, *f.LastLineAt
}

// @created-by T023
// @spec FR-015
func TestSyncIdleOpenSegmentBecomesPending(t *testing.T) {
	for name, mode := range map[string]SyncMode{"full": SyncFull, "dirty": SyncDirty} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.lowFilter()
			_, last := e.idleSession("sess-idle")
			id := e.item("sess-idle").ID
			if segs := e.segments(id); len(segs) != 1 || segs[0].Status != "open" {
				t.Fatalf("before idle: %+v", viewSegments(segs))
			}
			opens := countOpens(t)

			e.setNow(last.Add(31 * time.Minute))
			if _, err := e.c.Sync(context.Background(), mode); err != nil {
				t.Fatalf("Sync: %v", err)
			}
			segs := e.segments(id)
			if len(segs) != 1 || segs[0].Status != "pending" {
				t.Fatalf("after idle: %+v, want one pending segment", viewSegments(segs))
			}
			if *opens != 0 {
				t.Errorf("idle close opened %d files, want 0", *opens)
			}
			has, err := e.c.HasOpenSegments(context.Background())
			if err != nil || has {
				t.Errorf("HasOpenSegments = %v, %v, want false", has, err)
			}
		})
	}
}

// @created-by T023
// @spec FR-015
func TestSyncYoungOpenSegmentStaysOpen(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	_, last := e.idleSession("sess-young")

	e.setNow(last.Add(29 * time.Minute))
	e.syncFull()
	segs := e.segments(e.item("sess-young").ID)
	if len(segs) != 1 || segs[0].Status != "open" {
		t.Fatalf("segments = %+v, want one open segment", viewSegments(segs))
	}
	has, err := e.c.HasOpenSegments(context.Background())
	if err != nil || !has {
		t.Errorf("HasOpenSegments = %v, %v, want true", has, err)
	}
}

// @created-by T023
// @spec FR-015
func TestSyncIdleMinutesSettingIsUsed(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setting("cc.idle_minutes", "10")
	_, last := e.idleSession("sess-idle10")

	e.setNow(last.Add(11 * time.Minute))
	e.syncFull()
	if segs := e.segments(e.item("sess-idle10").ID); segs[0].Status != "pending" {
		t.Errorf("status = %q, want pending after 11 minutes with cc.idle_minutes = 10", segs[0].Status)
	}
}

// @created-by T023
// @spec FR-015, FR-019
func TestSyncIdleCloseAppliesFilters(t *testing.T) {
	e := newEnv(t, nil) // default filter: fewer than 2 user turns and fewer than 500 chars
	_, last := e.idleSession("sess-idle-short")

	e.setNow(last.Add(31 * time.Minute))
	e.syncFull()
	segs := e.segments(e.item("sess-idle-short").ID)
	if len(segs) != 1 || segs[0].Status != "skipped" || segs[0].SkipReason != "too_short" {
		t.Fatalf("segments = %+v, want one skipped too_short", viewSegments(segs))
	}
}

// An idle-closed segment 1 without a real user message holds no user turn.
// The session total of a later segment must not count it.
//
// @created-by T023
// @spec FR-015, FR-019
func TestSyncIdleCloseOfSegmentWithoutUserMessageCountsNoTurn(t *testing.T) {
	e := newEnv(t, nil) // default filter: fewer than 2 user turns and fewer than 500 chars
	b := newSession("sess-idle-lead", fixtureCwd, fixtureStart()).
		compactSummary("Earlier work on the parser.").
		assistantText("Ready.")
	path := e.put(demoFolder, "sess-idle-lead.jsonl", b.bytes())
	e.setNow(fixtureStart())
	e.syncFull()
	last := e.file(path).LastLineAt
	if last == nil {
		t.Fatal("source file has no last_line_at")
	}

	e.setNow(last.Add(31 * time.Minute))
	e.syncFull() // idle close of segment 1: 0 user turns
	id := e.item("sess-idle-lead").ID
	segs := e.segments(id)
	if len(segs) != 1 || segs[0].Status != "skipped" || segs[0].SkipReason != "too_short" {
		t.Fatalf("after idle: %+v, want segment 1 skipped too_short", viewSegments(segs))
	}

	part := b.snapshotCopy().bytes()
	b.at(last.Add(31 * time.Minute)).userText("one").assistantText("ok").userText("two")
	appendFile(t, path, b.bytes()[len(part):])
	e.setNow(last.Add(32 * time.Minute))
	e.syncFull()

	segs = e.segments(id)
	if len(segs) != 3 {
		t.Fatalf("segments = %+v, want 3", viewSegments(segs))
	}
	// Segment 2 holds "one" and closes at "two": one user turn in the session, not two.
	if segs[1].Status != "skipped" || segs[1].SkipReason != "too_short" {
		t.Errorf("segment 2 = %q/%q, want skipped/too_short (1 true user turn)", segs[1].Status, segs[1].SkipReason)
	}
	if segs[2].Status != "open" {
		t.Errorf("segment 3 = %q, want open", segs[2].Status)
	}
}

// writeShorter replaces the file with shorter data and fails if it is not shorter.
func writeShorter(t *testing.T, path string, data []byte) {
	t.Helper()
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(data)) >= old.Size() {
		t.Fatalf("new data (%d bytes) is not shorter than the file (%d bytes)", len(data), old.Size())
	}
	if err := writeFile(path, data); err != nil {
		t.Fatal(err)
	}
}

// @created-by T024
// @spec FR-008, FR-018
func TestSyncTruncatedFileIsReadAgainFromZero(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart()) // no idle close: the test is about the rebuild only
	full := newSession("sess-trunc", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok").
		userText("third").assistantText("ok").bytes()
	rewritten := newSession("sess-trunc", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("changed").assistantText("ok").bytes()

	path := e.put(demoFolder, "sess-trunc.jsonl", full)
	e.syncFull()
	id := e.item("sess-trunc").ID
	before := e.segments(id)
	if len(before) != 3 {
		t.Fatalf("pass 1 segments = %+v, want 3", viewSegments(before))
	}

	writeShorter(t, path, rewritten)
	res := e.syncFull()
	if res.LinesTotal == 0 {
		t.Error("truncated file was not read again")
	}
	if f := e.file(path); f.ByteOffset != int64(len(rewritten)) {
		t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(rewritten))
	}
	after := e.segments(id)
	if len(after) != 2 {
		t.Fatalf("segments after truncate = %+v, want 2 (seq 3 is gone)", viewSegments(after))
	}
	for i, g := range after {
		if g.Seq != i+1 {
			t.Errorf("segment %d has seq %d, want %d", i, g.Seq, i+1)
		}
		checkStoredText(t, g)
	}
	if after[0].Status != "pending" || after[1].Status != "open" {
		t.Errorf("statuses = %q, %q, want pending, open", after[0].Status, after[1].Status)
	}
	if !strings.HasPrefix(after[1].Text, "USER: changed") {
		t.Errorf("segment 2 text = %q, want the rewritten text", firstLine(after[1].Text))
	}
}

// @created-by T024
// @spec FR-008, FR-018
func TestSyncTruncateKeepsSeqOfRebuiltSegments(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart())
	b := newSession("sess-seq", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok")
	part := b.snapshotCopy().bytes()
	b.userText("third").assistantText("ok")
	full := b.bytes()

	path := e.put(demoFolder, "sess-seq.jsonl", full)
	e.syncFull()
	id := e.item("sess-seq").ID
	before := viewSegments(e.segments(id))

	writeShorter(t, path, part)
	e.syncFull()

	got := viewSegments(e.segments(id))
	if len(got) != 2 {
		t.Fatalf("segments = %+v, want 2", got)
	}
	for i, g := range got {
		if g.Seq != before[i].Seq || g.FromUUID != before[i].FromUUID || g.ContentHash != before[i].ContentHash {
			t.Errorf("segment %d = %+v, want seq, from_uuid and hash of %+v", i, g, before[i])
		}
	}
	if got[1].Status != "open" {
		t.Errorf("last segment status = %q, want open", got[1].Status)
	}
	if f := e.file(path); f.ByteOffset != int64(len(part)) {
		t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(part))
	}
}

// @created-by T024
// @spec FR-008, FR-018
func TestSyncTruncateNeverChangesKeptSegment(t *testing.T) {
	for _, status := range []string{"carded", "skipped", "processing", "failed"} {
		t.Run(status, func(t *testing.T) {
			e := newEnv(t, nil)
			e.lowFilter()
			e.setNow(fixtureStart())
			b := newSession("sess-kept", fixtureCwd, fixtureStart()).
				userText("first").assistantText("ok").
				userText("second").assistantText("ok")
			part := b.snapshotCopy().bytes()
			b.userText("third").assistantText("ok")
			full := b.bytes()

			path := e.put(demoFolder, "sess-kept.jsonl", full)
			e.syncFull()
			id := e.item("sess-kept").ID
			first := e.segments(id)[0]
			e.forceSegmentStatus(first.ID, status)

			writeShorter(t, path, part)
			e.syncFull()

			segs := e.segments(id)
			if len(segs) != 2 {
				t.Fatalf("segments = %+v, want 2 (no second copy of the kept one)", viewSegments(segs))
			}
			g := segs[0]
			if g.ID != first.ID || g.Status != status || g.ContentHash != first.ContentHash || g.Text != first.Text {
				t.Errorf("kept segment changed: %+v -> %+v", first, g)
			}
			n := 0
			for _, s := range segs {
				if s.FromUUID == first.FromUUID {
					n++
				}
			}
			if n != 1 {
				t.Errorf("segments with from_uuid %q = %d, want 1", first.FromUUID, n)
			}
			if segs[1].Seq != 2 || segs[1].Status != "open" {
				t.Errorf("segment 2 = seq %d status %q, want seq 2 open", segs[1].Seq, segs[1].Status)
			}
		})
	}
}

// backfillSessions puts three small sessions and returns their paths.
func (e *collectorEnv) backfillSessions() []string {
	e.t.Helper()
	var paths []string
	for _, id := range []string{"sess-bf1", "sess-bf2", "sess-bf3"} {
		data := newSession(id, fixtureCwd, fixtureStart()).
			userText("first").assistantText("ok").bytes()
		paths = append(paths, e.put(demoFolder, id+".jsonl", data))
	}
	return paths
}

// progress returns the backfill progress of the env source.
func (e *collectorEnv) progress() store.Progress {
	e.t.Helper()
	all, err := e.store.BackfillProgress(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return all[e.srcID]
}

// @created-by T026
// @spec FR-026
func TestSyncRegistersDiscoveredFilesBeforeProcessing(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart())
	paths := e.backfillSessions()

	var (
		seen    bool
		tracked []store.SourceFile
		hookErr error
	)
	old := openFile
	openFile = func(name string) (*os.File, error) {
		if !seen {
			seen = true
			tracked, hookErr = e.store.ListSourceFiles(context.Background(), e.srcID)
		}
		return old(name)
	}
	t.Cleanup(func() { openFile = old })

	e.syncFull()
	if hookErr != nil {
		t.Fatal(hookErr)
	}
	if !seen {
		t.Fatal("no file was opened")
	}
	if len(tracked) != len(paths) {
		t.Fatalf("files tracked before the first read = %d, want %d", len(tracked), len(paths))
	}
	for _, f := range tracked {
		if f.MTime != nil {
			t.Errorf("file %s has mtime before processing: %v", f.Path, f.MTime)
		}
	}
	for _, p := range paths {
		if f := e.file(p); f.MTime == nil {
			t.Errorf("file %s has no mtime after the sync", p)
		}
	}
}

// @created-by T026
// @spec FR-026
func TestSyncInterruptedBackfillShowsPartialProgress(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart())
	paths := e.backfillSessions()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var opens int
	old := openFile
	openFile = func(name string) (*os.File, error) {
		opens++
		if opens == 2 { // the first file is done; stop while the second one starts
			cancel()
		}
		return old(name)
	}
	t.Cleanup(func() { openFile = old })

	if _, err := e.c.Sync(ctx, SyncFull); !errors.Is(err, context.Canceled) {
		t.Fatalf("Sync error = %v, want context.Canceled", err)
	}
	p := e.progress()
	if p.Total != len(paths) {
		t.Errorf("Total = %d, want %d (all discovered files registered)", p.Total, len(paths))
	}
	if p.Processed != 1 || p.Processed >= p.Total {
		t.Errorf("progress = %+v, want Processed 1 < Total", p)
	}
}

// @created-by T026
// @spec FR-026
func TestSyncFullBackfillProcessesAllFiles(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart())
	paths := e.backfillSessions()

	e.syncFull()
	p := e.progress()
	if p.Total != len(paths) || p.Processed != p.Total {
		t.Errorf("progress = %+v, want Processed == Total == %d", p, len(paths))
	}
}

// forceSegmentText sets a segment text with a second connection, for test setup.
func (e *collectorEnv) forceSegmentText(id int64, text string) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(e.t.Context(), `UPDATE segments SET text = ? WHERE id = ?`, text, id); err != nil {
		e.t.Fatalf("set segment text: %v", err)
	}
}

// cursor returns sources.cursor of the env source.
func (e *collectorEnv) cursor() string {
	e.t.Helper()
	c, err := e.store.SourceCursor(e.t.Context(), e.srcID)
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

// @created-by T029
// @spec FR-008
func TestSyncStoresNormVersionInCursor(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.put(demoFolder, "sess-norm0.jsonl", newSession("sess-norm0", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").bytes())
	if got := e.cursor(); got != "" {
		t.Fatalf("cursor before the first sync = %q, want empty", got)
	}
	e.syncFull()
	if got, want := e.cursor(), `{"norm_version":1}`; got != want {
		t.Errorf("cursor = %q, want %q", got, want)
	}
}

// @created-by T029
// @spec FR-008
func TestSyncSameNormVersionDoesNotRebuild(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart())
	e.put(demoFolder, "sess-norm1.jsonl", newSession("sess-norm1", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").bytes())
	e.syncFull()
	id := e.item("sess-norm1").ID
	before := e.segments(id)

	if res := e.syncFull(); res.LinesTotal != 0 {
		t.Errorf("second sync read %d lines, want 0", res.LinesTotal)
	}
	after := e.segments(id)
	if len(after) != len(before) || after[0].ID != before[0].ID {
		t.Errorf("segments changed: %+v -> %+v", viewSegments(before), viewSegments(after))
	}
}

// @created-by T029
// @modified-by T043
// @spec FR-008, FR-018
func TestSyncNormVersionChangeRebuildsOnlyOpenAndPending(t *testing.T) {
	for _, stored := range []string{`{"norm_version":0}`, `{"norm_version":"x"}`, `{}`, `not json`, ""} {
		t.Run(stored, func(t *testing.T) {
			e := newEnv(t, nil)
			e.lowFilter()
			e.setNow(fixtureStart())
			data := newSession("sess-norm2", fixtureCwd, fixtureStart()).
				userText("first").assistantText("ok").
				userText("second").assistantText("ok").
				userText("third").assistantText("ok").bytes()
			path := e.put(demoFolder, "sess-norm2.jsonl", data)
			e.syncFull()
			id := e.item("sess-norm2").ID
			before := e.segments(id)
			if len(before) != 3 {
				t.Fatalf("pass 1 segments = %+v, want 3", viewSegments(before))
			}
			e.forceSegmentStatus(before[0].ID, "carded") // seq 1 final; seq 2 pending; seq 3 open
			for _, g := range before {                   // the old rule: every stored text differs from the new one
				e.forceSegmentText(g.ID, "OLD RULE")
			}

			if err := e.store.SetSourceCursor(t.Context(), e.srcID, stored); err != nil {
				t.Fatal(err)
			}
			res := e.syncFull()
			if res.LinesTotal != 6 || res.ParseErrors != 0 || res.Unrecognized != 0 {
				t.Errorf("rebuild run: LinesTotal=%d ParseErrors=%d Unrecognized=%d, want 6, 0, 0 (each line once)",
					res.LinesTotal, res.ParseErrors, res.Unrecognized)
			}
			after := e.segments(id)
			if len(after) != 3 {
				t.Fatalf("segments after rebuild = %+v, want 3", viewSegments(after))
			}
			if after[0].ID != before[0].ID || after[0].Status != "carded" || after[0].Text != "OLD RULE" {
				t.Errorf("carded segment changed: %+v -> %+v", before[0], after[0])
			}
			for i := 1; i < 3; i++ {
				if after[i].Text == "OLD RULE" {
					t.Errorf("segment %d was not rebuilt", i+1)
				}
				if after[i].Seq != before[i].Seq || after[i].FromUUID != before[i].FromUUID ||
					after[i].ContentHash != before[i].ContentHash {
					t.Errorf("segment %d = %+v, want seq, from_uuid and hash of %+v", i+1, after[i], before[i])
				}
			}
			if after[1].Status != "pending" || after[2].Status != "open" {
				t.Errorf("statuses = %q, %q, want pending, open", after[1].Status, after[2].Status)
			}
			if f := e.file(path); f.ByteOffset != int64(len(data)) {
				t.Errorf("byte_offset = %d, want %d", f.ByteOffset, len(data))
			}
			if got, want := e.cursor(), `{"norm_version":1}`; got != want {
				t.Errorf("cursor = %q, want %q", got, want)
			}
			if res := e.syncFull(); res.LinesTotal != 0 {
				t.Errorf("sync after the rebuild read %d lines, want 0", res.LinesTotal)
			}
		})
	}
}

// @created-by T029
// @spec FR-008
func TestSyncNormVersionChangeKeepsOtherCursorKeys(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.put(demoFolder, "sess-norm3.jsonl", newSession("sess-norm3", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").bytes())
	if err := e.store.SetSourceCursor(t.Context(), e.srcID, `{"other":"kept","norm_version":0}`); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if got, want := e.cursor(), `{"norm_version":1,"other":"kept"}`; got != want {
		t.Errorf("cursor = %q, want %q", got, want)
	}
}

// appendTo adds data to the end of an existing session file.
func appendTo(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// noDuplicateSegments fails when two segments share a from_uuid or a seq.
func noDuplicateSegments(t *testing.T, segs []store.Segment) {
	t.Helper()
	uuids, seqs := map[string]bool{}, map[int]bool{}
	for _, g := range segs {
		if uuids[g.FromUUID] || seqs[g.Seq] {
			t.Errorf("duplicate segment seq %d from %s: %+v", g.Seq, g.FromUUID, viewSegments(segs))
		}
		uuids[g.FromUUID], seqs[g.Seq] = true, true
	}
}

// A session that gets new lines after its open segment was closed by idle must
// not store the closed segment again: the next pass reads only the new lines.
//
// @created-by T028
// @spec FR-006, FR-015
func TestSyncIdleCloseThenAppendDoesNotDuplicate(t *testing.T) {
	for name, mode := range map[string]SyncMode{"full": SyncFull, "dirty": SyncDirty} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.lowFilter()
			path, last := e.idleSession("sess-resume")
			id := e.item("sess-resume").ID
			e.setNow(last.Add(31 * time.Minute))
			e.syncFull()
			closed := e.segments(id)
			if len(closed) != 1 || closed[0].Status != "pending" {
				t.Fatalf("after idle: %+v, want one pending segment", viewSegments(closed))
			}

			more := newSession("sess-resume", fixtureCwd, last.Add(40*time.Minute))
			more.seq, more.lastUUID = 2, "u-0002" // the lines go on after the two stored ones
			appendTo(t, path, more.userText("second").assistantText("ok").bytes())
			e.setNow(last.Add(41 * time.Minute))
			e.c.MarkDirty(path)
			if _, err := e.c.Sync(context.Background(), mode); err != nil {
				t.Fatalf("Sync: %v", err)
			}
			segs := e.segments(id)
			noDuplicateSegments(t, segs)
			if len(segs) != 2 {
				t.Fatalf("segments = %+v, want the closed one and one new", viewSegments(segs))
			}
			if segs[0].ID != closed[0].ID || segs[0].Status != "pending" {
				t.Errorf("closed segment changed: %+v", viewSegments(segs))
			}
			if segs[1].Seq != 2 || segs[1].Status != "open" || !strings.Contains(segs[1].Text, "second") ||
				strings.Contains(segs[1].Text, "first") {
				t.Errorf("new segment = %+v, want seq 2 open with only the new turn", viewSegments(segs)[1])
			}
		})
	}
}

// A rebuild for a new normalization version that stops before a file is read
// leaves the file at offset 0. A later dirty sync must rebuild it, not add the
// stored segments a second time.
//
// @created-by T029
// @spec FR-008, FR-018
func TestSyncInterruptedNormRebuildThenDirtyDoesNotDuplicate(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.setNow(fixtureStart())
	data := newSession("sess-norm4", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok").
		userText("third").assistantText("ok").bytes()
	path := e.put(demoFolder, "sess-norm4.jsonl", data)
	e.syncFull()
	id := e.item("sess-norm4").ID
	before := viewSegments(e.segments(id))
	if len(before) != 3 {
		t.Fatalf("pass 1 segments = %+v, want 3", before)
	}
	if err := e.store.SetSourceCursor(t.Context(), e.srcID, `{"norm_version":0}`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	old := openFile
	openFile = func(name string) (*os.File, error) {
		cancel() // the daemon stops before the file is read
		return old(name)
	}
	if _, err := e.c.Sync(ctx, SyncFull); !errors.Is(err, context.Canceled) {
		openFile = old
		t.Fatalf("Sync error = %v, want context.Canceled", err)
	}
	openFile = old
	if f := e.file(path); f.OpenOffset != 0 {
		t.Fatalf("setup: open_offset = %d, want 0 after the interrupted rebuild", f.OpenOffset)
	}

	e.c.MarkDirty(path)
	if _, err := e.c.Sync(context.Background(), SyncDirty); err != nil {
		t.Fatalf("SyncDirty: %v", err)
	}
	segs := e.segments(id)
	noDuplicateSegments(t, segs)
	if got := viewSegments(segs); !slices.Equal(got, before) {
		t.Errorf("segments after dirty sync:\n got %+v\nwant %+v", got, before)
	}
}

// A night run is one run segment with the digest as text and every statistics key.
// The single user message of run_night.jsonl leaves the segment open, so the test
// closes it by idle time: Now is after the last line by more than cc.idle_minutes.
//
// @created-by T034
// @spec FR-016 FR-017
func TestSyncRunNightIsOneRunSegment(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	path := e.put(demoFolder, "sess-night.jsonl", readFixture(t, "run_night.jsonl"))
	e.setNow(fixtureStart())
	e.syncFull()
	last := e.file(path).LastLineAt
	if last == nil {
		t.Fatal("source file has no last_line_at")
	}
	e.setNow(last.Add(31 * time.Minute)) // the default cc.idle_minutes is 30
	e.syncFull()

	segs := e.segments(e.item("sess-night").ID)
	if len(segs) != 1 {
		t.Fatalf("segments = %+v, want exactly 1", viewSegments(segs))
	}
	g := segs[0]
	if g.Status != "pending" {
		t.Errorf("status = %q, want pending after the idle close", g.Status)
	}
	if g.Kind != "run" {
		t.Errorf("kind = %q, want run", g.Kind)
	}
	chars := g.TextChars
	if chars == 0 {
		chars = utf8.RuneCountInString(g.Text)
	}
	if chars == 0 || chars > 12000 {
		t.Errorf("text_chars = %d, want 1..12000", chars)
	}
	if !strings.HasPrefix(g.Text, "TASK: ") || !strings.Contains(g.Text, "\nSTATS: tool_calls=300 ") {
		t.Errorf("text is not a run digest: %.200q", g.Text)
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(g.StatsJSON), &raw); err != nil {
		t.Fatalf("stats_json %q: %v", g.StatsJSON, err)
	}
	for _, key := range []string{
		"tool_calls", "files_changed", "errors", "commits",
		"todo_first", "todo_last", "duration_min", "user_turns",
	} {
		if _, ok := raw[key]; !ok {
			t.Errorf("stats_json has no key %q: %s", key, g.StatsJSON)
		}
	}
	if len(raw) != 8 {
		t.Errorf("stats_json has %d keys, want 8: %s", len(raw), g.StatsJSON)
	}
	var stats dialogStats
	if err := json.Unmarshal([]byte(g.StatsJSON), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.ToolCalls != 300 || stats.Commits != 3 || stats.Errors != 5 || stats.UserTurns != 1 {
		t.Errorf("stats = %+v, want tool_calls=300 commits=3 errors=5 user_turns=1", stats)
	}
}

// A run segment closes in a normal pass when the next real user message
// arrives: it becomes one pending run segment with the digest, and the new
// message starts an open dialog segment.
//
// @created-by T036
// @spec FR-016 FR-017
func TestSyncRunClosedByNextUserMessage(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	b := buildRunNight()
	b.advance(time.Minute).userText("next task").assistantText("ok")
	e.put(demoFolder, "sess-night.jsonl", b.bytes())
	e.setNow(runStart()) // before the last line: no idle close in the first pass
	e.syncFull()

	segs := e.segments(e.item("sess-night").ID)
	noDuplicateSegments(t, segs)
	if len(segs) != 2 {
		t.Fatalf("segments = %+v, want the run and the next open segment", viewSegments(segs))
	}
	run, next := segs[0], segs[1]
	if run.Kind != kindRun || run.Status != "pending" {
		t.Errorf("segment 1 kind=%q status=%q, want run pending", run.Kind, run.Status)
	}
	if !strings.HasPrefix(run.Text, "TASK: implement tasks.md\n") ||
		!strings.Contains(run.Text, "\nSTATS: tool_calls=300 ") {
		t.Errorf("segment 1 is not the run digest: %.200q", run.Text)
	}
	if strings.Contains(run.Text, "next task") {
		t.Errorf("the run digest holds the next message: %.200q", run.Text)
	}
	if next.Kind != kindDialog || next.Status != "open" || !strings.Contains(next.Text, "next task") {
		t.Errorf("segment 2 = %+v, want an open dialog with the next message", viewSegments(segs)[1])
	}
}

// When the lines of an idle run segment cannot be read again, the segment
// closes as a dialog with its stored text, as before the run digest.
//
// @created-by T036
// @spec FR-015 FR-016
func TestSyncIdleRunFallsBackToDialog(t *testing.T) {
	cases := map[string]func(t *testing.T, path string){
		"reread fails": func(t *testing.T, _ string) {
			old := openFile
			openFile = func(string) (*os.File, error) { return nil, errors.New("boom") }
			t.Cleanup(func() { openFile = old })
		},
		"file gone": func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, breakFile := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.lowFilter()
			path := e.put(demoFolder, "sess-night.jsonl", readFixture(t, "run_night.jsonl"))
			e.setNow(runStart()) // before the last line: no idle close in the first pass
			e.syncFull()
			id := e.item("sess-night").ID
			before := e.segments(id)
			if len(before) != 1 || before[0].Status != "open" || before[0].Kind != kindDialog {
				t.Fatalf("before idle: %+v, want one open dialog segment", viewSegments(before))
			}
			last := e.file(path).LastLineAt
			if last == nil {
				t.Fatal("source file has no last_line_at")
			}

			breakFile(t, path)
			e.setNow(last.Add(31 * time.Minute))
			e.syncFull()

			segs := e.segments(id)
			noDuplicateSegments(t, segs)
			if len(segs) != 1 {
				t.Fatalf("segments = %+v, want exactly 1", viewSegments(segs))
			}
			g := segs[0]
			if g.ID != before[0].ID || g.Kind != kindDialog || g.Status != "pending" {
				t.Errorf("segment = %+v, want the same segment closed as a pending dialog", viewSegments(segs)[0])
			}
			if g.Text != before[0].Text {
				t.Errorf("text changed on the dialog close: %.200q", g.Text)
			}
			if f := e.file(path); f.State != "gone" && f.OpenOffset != f.ByteOffset {
				t.Errorf("open_offset = %d, want byte_offset %d", f.OpenOffset, f.ByteOffset)
			}
		})
	}
}

// A processed file that is deleted from disk becomes "gone" after a full sync.
// The item, its segments and its card stay. When the file appears again the
// state goes back to "active".
//
// @created-by T038
// @modified-by T043
// @spec FR-005
func TestSyncFullMarksDeletedFileGoneAndBackToActive(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	data := newSession("sess-gone", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").bytes()
	path := e.put(demoFolder, "sess-gone.jsonl", data)
	e.syncFull()

	item := e.item("sess-gone")
	segs := e.segments(item.ID)
	if len(segs) == 0 {
		t.Fatal("no segments after the first sync")
	}
	e.forceSegmentStatus(segs[0].ID, "carded")
	cardID, err := e.store.CreateCard(t.Context(), store.Card{
		ItemID: item.ID, SegmentID: &segs[0].ID, Type: "note", Title: "t", Summary: "s",
		Importance: 1, OccurredAt: fixtureStart(),
	})
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if got := e.file(path).State; got != "active" {
		t.Fatalf("state before delete = %q, want active", got)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	e.syncFull()

	if got := e.file(path).State; got != "gone" {
		t.Errorf("state after delete = %q, want gone", got)
	}
	if got := e.item("sess-gone").ID; got != item.ID {
		t.Errorf("item id changed: %d -> %d", item.ID, got)
	}
	after := e.segments(item.ID)
	if len(after) != len(segs) || after[0].ID != segs[0].ID || after[0].Status != "carded" {
		t.Errorf("segments changed: %+v -> %+v", viewSegments(segs), viewSegments(after))
	}
	cards, err := e.store.ListCards(t.Context(), store.CardFilter{ItemID: item.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].ID != cardID {
		t.Errorf("cards = %+v, want only card %d", cards, cardID)
	}

	e.put(demoFolder, "sess-gone.jsonl", data)
	if res := e.syncFull(); res.LinesTotal != 2 || res.ParseErrors != 0 {
		t.Errorf("file is back: LinesTotal=%d ParseErrors=%d, want 2 and 0 (each line once)", res.LinesTotal, res.ParseErrors)
	}
	if got := e.file(path).State; got != "active" {
		t.Errorf("state after the file is back = %q, want active", got)
	}
}

// Sessions in the LLM work folder, under it, or under a configured exclude_cwd
// folder are skipped as excluded. None of them reaches the card queue.
//
// @created-by T038
// @spec FR-020
func TestSyncExcludedCwdSegmentsAreSkipped(t *testing.T) {
	// Short fixed folders: the redactor changes a long random-looking name in a
	// stored cwd, and then the folder no longer matches (not what this test checks).
	base := "/brain-test"
	if runtime.GOOS == "windows" {
		base = `C:\brain-test`
	}
	excluded := filepath.Join(base, "private")
	e := newEnv(t, func(c *Config) { c.ExcludeCwd = []string{excluded} })
	e.lowFilter()
	work := filepath.Join(base, "llm-workdir")
	e.c.opts.LLMWorkDir = work
	cwds := map[string]string{
		"sess-llm":      work,
		"sess-llm-sub":  filepath.Join(work, "sub", "dir"),
		"sess-excl":     excluded,
		"sess-excl-sub": filepath.Join(excluded, "deep"),
	}
	for id, cwd := range cwds {
		e.put(demoFolder, id+".jsonl", newSession(id, cwd, fixtureStart()).
			userText("first").assistantText("ok").userText("second").assistantText("ok").bytes())
	}
	e.setNow(fixtureStart().Add(24 * time.Hour)) // every segment is idle and closes
	e.syncFull()

	for id := range cwds {
		segs := e.segments(e.item(id).ID)
		if len(segs) == 0 {
			t.Errorf("%s: no segments", id)
		}
		for _, g := range segs {
			if g.Status != "skipped" || g.SkipReason != "excluded" {
				t.Errorf("%s: segment %d status/reason = %q/%q, want skipped/excluded",
					id, g.Seq, g.Status, g.SkipReason)
			}
		}
	}
}

// A session in an excluded folder (the LLM work folder, under it, or under an
// exclude_cwd folder) gets no project, and no project row is made for it: an
// excluded folder is not usable (spec 015 FR-004).
//
// @created-by phase-3 review fix
// @spec FR-004
func TestSyncExcludedCwdGivesNoProject(t *testing.T) {
	base := "/brain-test"
	if runtime.GOOS == "windows" {
		base = `C:\brain-test`
	}
	excluded := filepath.Join(base, "private")
	e := newEnv(t, func(c *Config) { c.ExcludeCwd = []string{excluded} })
	e.lowFilter()
	work := filepath.Join(base, "llm-workdir")
	e.c.opts.LLMWorkDir = work
	before, err := e.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cwds := map[string]string{
		"sess-llm":      work,
		"sess-llm-sub":  filepath.Join(work, "sub", "dir"),
		"sess-excl":     excluded,
		"sess-excl-sub": filepath.Join(excluded, "deep"),
	}
	for id, cwd := range cwds {
		e.put(demoFolder, id+".jsonl", newSession(id, cwd, fixtureStart()).
			userText("first").assistantText("ok").bytes())
	}
	e.syncFull()

	for id := range cwds {
		if it := e.item(id); it.ProjectID != nil {
			t.Errorf("%s: project_id = %d, want nil for an excluded folder", id, *it.ProjectID)
		}
	}
	after, err := e.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("projects = %d, want %d: an excluded folder made a project", len(after), len(before))
	}
}

// entropyFolder is a long random-looking folder name: the redactor replaces it
// with a high_entropy marker in a stored value.
const entropyFolder = "Zk3vQ9xLp2Rt7WmNb5Yc8HdFg1Js4AaE"

// The exclusion is decided on the raw cwd. A long random-looking folder name
// under the LLM work folder or an exclude_cwd folder is redacted in meta_json,
// and the segments must still be skipped as excluded (FR-020), both when the
// segment closes in a pass and when it closes by idle time.
//
// @created-by T039
// @spec FR-020
func TestSyncExcludedCwdWithHighEntropyFolderIsSkipped(t *testing.T) {
	base := "/brain-test"
	if runtime.GOOS == "windows" {
		base = `C:\brain-test`
	}
	excluded := filepath.Join(base, entropyFolder)
	e := newEnv(t, func(c *Config) { c.ExcludeCwd = []string{excluded} })
	e.lowFilter()
	work := filepath.Join(base, "llm-workdir")
	e.c.opts.LLMWorkDir = work
	cwds := map[string]string{
		"sess-llm-entropy":  filepath.Join(work, entropyFolder),
		"sess-excl-entropy": filepath.Join(excluded, "deep"),
		"sess-excl-root":    excluded,
	}
	for id, cwd := range cwds {
		e.put(demoFolder, id+".jsonl", newSession(id, cwd, fixtureStart()).
			userText("first").assistantText("ok").userText("second").assistantText("ok").bytes())
	}
	e.setNow(fixtureStart().Add(24 * time.Hour)) // every segment is idle and closes
	e.syncFull()

	for id := range cwds {
		it := e.item(id)
		if !strings.Contains(metaValue(it.MetaJSON, "cwd"), "[REDACTED:") {
			t.Errorf("%s: stored cwd %q was not redacted: the test no longer checks the case", id, it.MetaJSON)
		}
		segs := e.segments(it.ID)
		if len(segs) == 0 {
			t.Errorf("%s: no segments", id)
		}
		for _, g := range segs {
			if g.Status != "skipped" || g.SkipReason != "excluded" {
				t.Errorf("%s: segment %d status/reason = %q/%q, want skipped/excluded",
					id, g.Seq, g.Status, g.SkipReason)
			}
		}
	}
}

// A session in a folder with a long random-looking name gets no project (the
// redacted name is unusable, research R3), and the raw folder name reaches
// neither meta_json nor a project row.
//
// @created-by T039
// @modified-by T008
// @spec FR-001, FR-007
func TestSyncProjectWithHighEntropyFolderGivesNoProject(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	cwd := `C:\Projects\` + entropyFolder
	e.put(demoFolder, "sess-entropy.jsonl", newSession("sess-entropy", cwd, fixtureStart()).
		userText("first").assistantText("ok").bytes())
	e.syncFull()

	it := e.item("sess-entropy")
	if it.ProjectID != nil {
		t.Errorf("project_id = %d, want nil for a redacted folder name", *it.ProjectID)
	}
	if strings.Contains(it.MetaJSON, entropyFolder) {
		t.Errorf("raw folder name left in meta_json %q", it.MetaJSON)
	}
	all, err := e.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		for _, v := range []string{p.Slug, p.Name, p.LocalPath} {
			if strings.Contains(v, entropyFolder) {
				t.Errorf("project %+v holds the raw folder name", p)
			}
		}
	}
}

// A sync whose root is missing marks nothing as gone: that is a root problem,
// reported by the warnings task, not a deleted file.
//
// @created-by T039
// @spec FR-005
func TestSyncFullMissingRootMarksNothingGone(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	path := e.put(demoFolder, "sess-root.jsonl",
		newSession("sess-root", fixtureCwd, fixtureStart()).userText("first").assistantText("ok").bytes())
	e.syncFull()
	if err := os.RemoveAll(e.root); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if got := e.file(path).State; got != "active" {
		t.Errorf("state with a missing root = %q, want active", got)
	}
}

// redactMeta catches a secret that follows a path separator in a short meta value.
//
// @created-by T039
// @spec FR-021
func TestRedactMetaCatchesSecretAfterSeparator(t *testing.T) {
	for _, in := range []string{
		"feature/DB_PASSWORD=hunter2hunter2",
		`feature\API_KEY=hunter2hunter2`,
		"a/b/SECRET=hunter2hunter2/c",
	} {
		if got := redactMeta(in); strings.Contains(got, "hunter2") {
			t.Errorf("redactMeta(%q) = %q, secret left", in, got)
		}
	}
	for _, in := range []string{"main", "feature/login-form", `C:\Projects\demo`, "2.1.0"} {
		if got := redactMeta(in); got != in {
			t.Errorf("redactMeta(%q) = %q, want it unchanged", in, got)
		}
	}
}

// excludeTestBase is a short fixed folder for the exclusion tests: the
// redactor does not change it in a stored cwd.
func excludeTestBase() string {
	if runtime.GOOS == "windows" {
		return `C:\brain-test`
	}
	return "/brain-test"
}

// wantSegmentStatus fails when the segments of the item do not have the
// statuses in want (status or status/reason), in seq order.
func (e *collectorEnv) wantSegmentStatus(externalID string, want []string) {
	e.t.Helper()
	segs := e.segments(e.item(externalID).ID)
	got := make([]string, len(segs))
	for i, g := range segs {
		got[i] = g.Status
		if g.SkipReason != "" {
			got[i] += "/" + g.SkipReason
		}
	}
	if !slices.Equal(got, want) {
		e.t.Errorf("%s: segment statuses = %v, want %v", externalID, got, want)
	}
}

// A session that starts under an excluded folder and later moves out of it
// stays excluded: the decision is sticky, so the segments that close in a
// later pass do not reach the card queue.
//
// @created-by T039
// @spec FR-020
func TestSyncExcludedCwdStaysExcludedAfterCdOut(t *testing.T) {
	excluded := filepath.Join(excludeTestBase(), "private")
	e := newEnv(t, func(c *Config) { c.ExcludeCwd = []string{excluded} })
	e.lowFilter()
	b := newSession("sess-cd-out", excluded, fixtureStart()).userText("first").assistantText("ok")
	b.cwd = fixtureCwd
	b.userText("second").assistantText("ok")
	part := b.bytes()
	path := e.put(demoFolder, "sess-cd-out.jsonl", part)
	e.syncFull()
	e.wantSegmentStatus("sess-cd-out", []string{"skipped/excluded", "open"})

	b.userText("third").assistantText("ok")
	appendTo(t, path, b.bytes()[len(part):])
	e.setNow(fixtureStart().Add(24 * time.Hour)) // the last segment closes by idle time
	e.syncFull()
	e.wantSegmentStatus("sess-cd-out", []string{"skipped/excluded", "skipped/excluded", "skipped/excluded"})
	if got := metaValue(e.item("sess-cd-out").MetaJSON, metaCwdExcluded); got != "true" {
		t.Errorf("cwd_excluded after cd out = %q, want true", got)
	}
}

// A session that moves into an excluded folder is excluded from that pass on:
// any excluded cwd of a pass excludes the session. A segment closed before
// the move keeps its status.
//
// @created-by T039
// @spec FR-020
func TestSyncCdIntoExcludedCwdExcludesLaterSegments(t *testing.T) {
	excluded := filepath.Join(excludeTestBase(), "private")
	e := newEnv(t, func(c *Config) { c.ExcludeCwd = []string{excluded} })
	e.lowFilter()
	b := newSession("sess-cd-in", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").userText("second").assistantText("ok")
	part := b.bytes()
	path := e.put(demoFolder, "sess-cd-in.jsonl", part)
	e.syncFull()
	e.wantSegmentStatus("sess-cd-in", []string{"pending", "open"})

	b.cwd = excluded
	b.userText("third").assistantText("ok").userText("fourth").assistantText("ok")
	appendTo(t, path, b.bytes()[len(part):])
	e.setNow(fixtureStart().Add(24 * time.Hour))
	e.syncFull()
	e.wantSegmentStatus("sess-cd-in",
		[]string{"pending", "skipped/excluded", "skipped/excluded", "skipped/excluded"})
}

// removeMetaKey deletes one key of items.meta_json with a second connection,
// to build an item as it was stored before the key existed.
func (e *collectorEnv) removeMetaKey(itemID int64, key string) {
	e.t.Helper()
	db, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(e.t.Context(),
		`UPDATE items SET meta_json = json_remove(meta_json, '$.' || ?) WHERE id = ?`, key, itemID); err != nil {
		e.t.Fatalf("remove meta key: %v", err)
	}
}

// An item stored before cwd_excluded existed falls back to its stored cwd in
// both close paths: a segment that closes in a pass without any cwd line is
// excluded like a segment that closes by idle time.
//
// @created-by T039
// @spec FR-020
func TestSyncOldItemWithoutExcludedKeyUsesStoredCwd(t *testing.T) {
	excluded := filepath.Join(excludeTestBase(), "private")
	e := newEnv(t, func(c *Config) { c.ExcludeCwd = []string{excluded} })
	e.lowFilter()
	b := newSession("sess-old", excluded, fixtureStart()).userText("first").assistantText("ok")
	b.cwd = "" // the next lines have no cwd
	b.userText("second").assistantText("ok")
	part := b.bytes()
	path := e.put(demoFolder, "sess-old.jsonl", part)
	e.syncFull()
	it := e.item("sess-old")
	e.removeMetaKey(it.ID, metaCwdExcluded)
	if got := e.item("sess-old").MetaJSON; strings.Contains(got, metaCwdExcluded) {
		t.Fatalf("meta_json still has the key: %s", got)
	}

	b.userText("third").assistantText("ok")
	appendTo(t, path, b.bytes()[len(part):])
	e.setNow(fixtureStart().Add(24 * time.Hour))
	e.syncFull()
	e.wantSegmentStatus("sess-old", []string{"skipped/excluded", "skipped/excluded", "skipped/excluded"})
}

// When the primary file of a session is gone, the copy in a second root takes
// over: its new lines reach the database and no segment is stored twice. When
// the primary file is back, it is read again without duplicates.
//
// @created-by T039
// @modified-by T043
// @spec FR-002, FR-005, FR-006
func TestSyncMirrorTakesOverWhenPrimaryIsGone(t *testing.T) {
	second := filepath.Join(t.TempDir(), "projects2")
	e := newEnv(t, func(c *Config) { c.Roots = append(c.Roots, second) })
	e.lowFilter()
	b := newSession("sess-takeover", fixtureCwd, fixtureStart()).
		userText("first").assistantText("ok").
		userText("second").assistantText("ok").
		userText("third").assistantText("ok")
	part := b.bytes()
	p1 := e.put(demoFolder, "sess-takeover.jsonl", part)
	p2 := filepath.Join(second, demoFolder, "sess-takeover.jsonl")
	if err := writeFile(p2, part); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if f1, f2 := e.file(p1), e.file(p2); f1.ID > f2.ID {
		t.Fatalf("the test needs the first root file as primary: ids %d, %d", f1.ID, f2.ID)
	}

	if err := os.Remove(p1); err != nil {
		t.Fatal(err)
	}
	if res := e.syncFull(); res.LinesTotal != 6 {
		t.Errorf("takeover run: LinesTotal = %d, want 6 (the copy is read once from 0)", res.LinesTotal)
	}
	if got := e.file(p1).State; got != "gone" {
		t.Fatalf("primary state = %q, want gone", got)
	}

	b.userText("fourth").assistantText("ok").userText("fifth").assistantText("ok")
	full := b.bytes()
	appendTo(t, p2, full[len(part):])
	if res := e.syncFull(); res.LinesTotal != 4 {
		t.Errorf("run after takeover: LinesTotal = %d, want 4 (only the appended lines)", res.LinesTotal)
	}

	want := oneShotSegments(t, "sess-takeover", full)
	segs := e.segments(e.item("sess-takeover").ID)
	noDuplicateSegments(t, segs)
	if got := viewSegments(segs); !slices.Equal(got, want) {
		t.Errorf("segments after takeover differ from one read:\n got %+v\nwant %+v", got, want)
	}

	// The primary file is back with the same content.
	if err := writeFile(p1, full); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	segs = e.segments(e.item("sess-takeover").ID)
	noDuplicateSegments(t, segs)
	if got := viewSegments(segs); !slices.Equal(got, want) {
		t.Errorf("segments after the primary is back differ from one read:\n got %+v\nwant %+v", got, want)
	}
}

// warningKinds returns the kinds of the active warnings of the env source.
func (e *collectorEnv) warningKinds() []string {
	e.t.Helper()
	all, err := e.store.ListWarnings(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	var kinds []string
	for _, w := range all {
		if w.SourceID == e.srcID {
			kinds = append(kinds, w.Kind)
		}
	}
	return kinds
}

// wantNoFormatWarning fails when the source has a format warning.
func (e *collectorEnv) wantNoFormatWarning(when string) {
	e.t.Helper()
	if slices.Contains(e.warningKinds(), "format") {
		e.t.Errorf("%s: unexpected format warning", when)
	}
}

// allSegmentText returns the stored texts of all segments of the item.
func (e *collectorEnv) allSegmentText(externalID string) string {
	e.t.Helper()
	var sb strings.Builder
	for _, g := range e.segments(e.item(externalID).ID) {
		sb.WriteString(g.Text)
		sb.WriteString("\n")
	}
	return sb.String()
}

// @created-by T040
// @spec FR-022, FR-023
func TestSyncGarbage5PctProcessesLinesWithoutFormatWarning(t *testing.T) {
	e := newEnv(t, nil)
	e.put(demoFolder, "sess-garbage5.jsonl", readFixture(t, "garbage_5pct.jsonl"))

	res := e.syncFull()
	if res.LinesTotal != 40 || res.ParseErrors != 2 {
		t.Errorf("LinesTotal=%d ParseErrors=%d, want 40 and 2", res.LinesTotal, res.ParseErrors)
	}
	if res.Partial {
		t.Error("Partial = true, want false: bad lines are not a file error")
	}
	text := e.allSegmentText("sess-garbage5")
	if !strings.Contains(text, "Question number 0") || !strings.Contains(text, "Answer number 39") {
		t.Errorf("valid lines around the bad ones are not stored: %q", text)
	}
	e.wantNoFormatWarning("5% bad lines")
}

// @created-by T040
// @spec FR-022, FR-023
func TestSyncGarbage25PctRaisesFormatWarning(t *testing.T) {
	e := newEnv(t, nil)
	e.put(demoFolder, "sess-garbage25.jsonl", readFixture(t, "garbage_25pct.jsonl"))

	res := e.syncFull()
	if res.LinesTotal != 40 || res.ParseErrors != 10 {
		t.Errorf("LinesTotal=%d ParseErrors=%d, want 40 and 10", res.LinesTotal, res.ParseErrors)
	}
	if text := e.allSegmentText("sess-garbage25"); !strings.Contains(text, "Question number 0") {
		t.Errorf("valid lines are not stored: %q", text)
	}
	// Fails until T043 raises the format warning.
	if got := e.warningKinds(); !slices.Equal(got, []string{"format"}) {
		t.Errorf("warnings = %v, want [format]", got)
	}
}

// @created-by T040
// @spec FR-022, FR-023
func TestSyncKnownIgnoredTypesRaiseNoFormatWarning(t *testing.T) {
	e := newEnv(t, nil)
	b := newSession("sess-known", fixtureCwd, fixtureStart())
	for i := 0; i < 20; i++ {
		b.userText("question " + strconv.Itoa(i))
		switch i % 3 {
		case 0:
			b.systemLine("note")
		case 1:
			b.snapshotLine()
		default:
			b.rawLine(`{"type":"summary","summary":"earlier work","leafUuid":"x"}`)
		}
	}
	e.put(demoFolder, "sess-known.jsonl", b.bytes()) // 40 lines, 20 of them known and ignored

	res := e.syncFull()
	if res.LinesTotal != 40 || res.ParseErrors != 0 {
		t.Errorf("LinesTotal=%d ParseErrors=%d, want 40 and 0", res.LinesTotal, res.ParseErrors)
	}
	e.wantNoFormatWarning("known, ignored types")
}

// @created-by T040
// @spec FR-022, FR-023
func TestSyncUnknownTypesCountTowardFormatWarning(t *testing.T) {
	e := newEnv(t, nil)
	b := newSession("sess-unknown", fixtureCwd, fixtureStart())
	for i := 0; i < 30; i++ {
		b.userText("question " + strconv.Itoa(i))
		if i%3 == 0 {
			b.rawLine(`{"type":"hologram","uuid":"h-` + strconv.Itoa(i) + `"}`)
		} else {
			b.rawLine(`{"uuid":"nt-` + strconv.Itoa(i) + `"}`) // missing type
		}
	}
	e.put(demoFolder, "sess-unknown.jsonl", b.bytes()) // 60 lines, 50% unrecognized

	res := e.syncFull()
	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors = %d, want 0: unrecognized lines are not parse errors", res.ParseErrors)
	}
	// Fails until T043 counts unrecognized lines in the format rule.
	if got := e.warningKinds(); !slices.Equal(got, []string{"format"}) {
		t.Errorf("warnings = %v, want [format]", got)
	}
}

// @created-by T040
// @spec FR-022, FR-023
func TestSyncFormatRuleNeedsTwentyLines(t *testing.T) {
	e := newEnv(t, nil)
	// 10 lines, 6 of them bad (60%), but fewer than 20 lines in the run.
	e.put(demoFolder, "sess-small.jsonl",
		buildGarbage("sess-small", 10, map[int]bool{1: true, 2: true, 4: true, 5: true, 7: true, 8: true}).bytes())

	res := e.syncFull()
	if res.LinesTotal != 10 || res.ParseErrors != 6 {
		t.Errorf("LinesTotal=%d ParseErrors=%d, want 10 and 6", res.LinesTotal, res.ParseErrors)
	}
	e.wantNoFormatWarning("10 lines in the run")
}

// @created-by T040
// @spec FR-022, FR-023, FR-024
func TestSyncLaterCleanRunClearsFormatWarning(t *testing.T) {
	e := newEnv(t, nil)
	e.put(demoFolder, "sess-garbage25.jsonl", readFixture(t, "garbage_25pct.jsonl"))
	e.syncFull()
	if got := e.warningKinds(); !slices.Equal(got, []string{"format"}) {
		t.Errorf("after the bad run warnings = %v, want [format] (fails until T043)", got)
	}

	// The bad file is unchanged and skipped; the new file is clean: the run has 40 clean lines.
	clean := newSession("sess-clean", fixtureCwd, fixtureStart())
	for i := 0; i < 20; i++ {
		clean.userText("question " + strconv.Itoa(i)).assistantText("answer " + strconv.Itoa(i))
	}
	e.put(demoFolder, "sess-clean.jsonl", clean.bytes())
	res := e.syncFull()
	if res.LinesTotal != 40 || res.ParseErrors != 0 {
		t.Errorf("clean run: LinesTotal=%d ParseErrors=%d, want 40 and 0", res.LinesTotal, res.ParseErrors)
	}
	e.wantNoFormatWarning("a later clean run")
}

// @created-by T040
// @spec FR-022
func TestSyncUnknownTypeAndMissingFieldsNeverStopTheFile(t *testing.T) {
	e := newEnv(t, nil)
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
	b := newSession("sess-odd", fixtureCwd, fixtureStart()).
		rawLine(`{"type":"hologram","payload":{"a":1}}`).
		rawLine(`{}`).
		rawLine(`{"type":"user"}`).
		rawLine(`{"type":"assistant","message":{"role":"assistant"}}`).
		rawLine(`{"type":"user","message":{"role":"user","content":42}}`).
		userText("FIRSTMARK after odd lines").
		rawLine(`{"type":"hologram"}`).
		assistantText("SECONDMARK reply")
	e.put(demoFolder, "sess-odd.jsonl", b.bytes())

	res := e.syncFull()
	if res.Partial {
		t.Error("Partial = true, want false")
	}
	text := e.allSegmentText("sess-odd")
	if !strings.Contains(text, "FIRSTMARK") || !strings.Contains(text, "SECONDMARK") {
		t.Errorf("lines after the odd ones are lost: %q", text)
	}
}

// failOpen makes openFile fail for the paths in bad.
func failOpen(t *testing.T, bad ...string) {
	t.Helper()
	old := openFile
	openFile = func(name string) (*os.File, error) {
		if slices.Contains(bad, name) {
			return nil, errors.New("simulated: permission denied")
		}
		return old(name)
	}
	t.Cleanup(func() { openFile = old })
}

// @created-by T040
// @spec FR-022, FR-026
func TestSyncUnopenableFileKeepsPositionSetsPartialAndOthersRun(t *testing.T) {
	e := newEnv(t, nil)
	e.setting("cc.min_user_turns", "1")
	e.setting("cc.min_chars", "1")
	a1 := newSession("sess-a", fixtureCwd, fixtureStart()).userText("A-one").assistantText("ok")
	pathA := e.put(demoFolder, "sess-a.jsonl", a1.snapshotCopy().bytes())
	b1 := newSession("sess-b", fixtureCwd, fixtureStart()).userText("B-one").assistantText("ok")
	pathB := e.put(demoFolder, "sess-b.jsonl", b1.snapshotCopy().bytes())
	e.syncFull()
	beforeA, beforeB := e.file(pathA), e.file(pathB)

	a1.userText("A-two SECRETTEXT").assistantText("ok")
	b1.userText("B-two").assistantText("ok")
	appendFile(t, pathA, a1.bytes()[beforeA.ByteOffset:])
	appendFile(t, pathB, b1.bytes()[beforeB.ByteOffset:])
	failOpen(t, pathA)
	var logs strings.Builder
	e.c.opts.Logger = slog.New(slog.NewTextHandler(&logs, nil))

	res, err := e.c.Sync(context.Background(), SyncFull)
	if err != nil {
		t.Fatalf("Sync returned an error for one bad file: %v", err)
	}
	if !res.Partial {
		t.Error("Partial = false, want true")
	}
	afterA := e.file(pathA)
	if afterA.ByteOffset != beforeA.ByteOffset || afterA.OpenOffset != beforeA.OpenOffset {
		t.Errorf("file A moved: byte %d->%d open %d->%d", beforeA.ByteOffset, afterA.ByteOffset, beforeA.OpenOffset, afterA.OpenOffset)
	}
	if e.file(pathB).ByteOffset <= beforeB.ByteOffset {
		t.Error("file B was not processed after A failed")
	}
	if !strings.Contains(e.allSegmentText("sess-b"), "B-two") {
		t.Error("new text of file B is not stored")
	}
	if !strings.Contains(logs.String(), "sess-a.jsonl") {
		t.Errorf("log has no file path: %q", logs.String())
	}
	if strings.Contains(logs.String(), "SECRETTEXT") {
		t.Errorf("log holds collected text: %q", logs.String())
	}

	// The file is readable again: the next run reads from the kept position.
	openFile = os.Open
	res = e.syncFull()
	if res.Partial {
		t.Error("Partial = true after the file is readable again")
	}
	if !strings.Contains(e.allSegmentText("sess-a"), "A-two") {
		t.Error("file A was not read from the kept position")
	}
}

// openRegionSession builds 80 clean lines, then one user line and 19 lines
// (5 bad) that all belong to the one open segment: 100 lines, 5 bad (5%).
func openRegionSession() *sessionBuilder {
	b := newSession("sess-open", fixtureCwd, fixtureStart())
	for i := 0; i < 40; i++ {
		b.userText("old question " + strconv.Itoa(i)).assistantText("old answer " + strconv.Itoa(i))
	}
	b.userText("final question")
	for i := 0; i < 19; i++ {
		if i%4 == 1 && i < 18 {
			b.rawLine("]]] broken " + strconv.Itoa(i) + " [[[")
		} else {
			b.assistantText("step " + strconv.Itoa(i))
		}
	}
	return b
}

// An open segment is read again from open_offset on every pass. Its bad lines
// must not be counted again: 5 bad lines in 100 (5%) never reach 20%, even
// though the open region alone is 25% bad.
//
// @created-by T040
// @spec FR-022, FR-023
func TestSyncFormatRuleCountsEachPhysicalLineOncePerRun(t *testing.T) {
	e := newEnv(t, nil)
	b := openRegionSession()
	path := e.put(demoFolder, "sess-open.jsonl", b.snapshotCopy().bytes())

	res := e.syncFull()
	if res.LinesTotal != 100 || res.ParseErrors != 5 {
		t.Fatalf("pass 1: LinesTotal=%d ParseErrors=%d, want 100 and 5", res.LinesTotal, res.ParseErrors)
	}
	e.wantNoFormatWarning("pass 1")

	for pass := 2; pass <= 4; pass++ {
		before := e.file(path)
		b.assistantText("more " + strconv.Itoa(pass))
		appendFile(t, path, b.bytes()[before.ByteOffset:])
		res = e.syncFull()
		e.wantNoFormatWarning("pass " + strconv.Itoa(pass) + " with an open segment")

		if res.ParseErrors > 5 {
			t.Errorf("pass %d: ParseErrors = %d, more than the 5 bad lines in the file", pass, res.ParseErrors)
		}
		// Fails until T043 counts only the lines that are new in this run.
		if res.LinesTotal != 1 || res.ParseErrors != 0 {
			t.Errorf("pass %d: LinesTotal=%d ParseErrors=%d, want 1 and 0 (only the appended line is new)",
				pass, res.LinesTotal, res.ParseErrors)
		}
	}
	if kinds := e.warningKinds(); len(kinds) != 0 {
		t.Errorf("warnings = %v, want none", kinds)
	}
}
