package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/markdown"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/redact"
)

// mdStatusCheckedAt is the last full check of the "notes" source in the status tests.
var mdStatusCheckedAt = time.Date(2026, 11, 28, 14, 2, 11, 0, time.UTC)

// mdStatusTeamCheckedAt is the last full check of the "team-kb" source.
var mdStatusTeamCheckedAt = time.Date(2026, 11, 28, 14, 3, 0, 0, time.UTC)

// mdStatusWarning is the message of the md_frontmatter warning of the "notes" source.
const mdStatusWarning = "guides/setup.md:3:7: mapping values are not allowed here"

// mdStatusEnv is a status store with two markdown sources: "notes" (personal) and "team-kb" (team).
type mdStatusEnv struct {
	cfg config.Config
	// rawRoot is the real root of "notes". It holds a secret, so the output must show it masked.
	rawRoot string
}

// mdStatusCard seeds one card of the item.
//
// @created-by T045
func mdStatusCard(t *testing.T, s *store.Store, itemID int64, seq int, title string) {
	t.Helper()
	if _, err := s.CreateCard(t.Context(), store.Card{
		ItemID: itemID, Seq: seq, Type: "note", Title: title, Summary: "Summary of " + title + ".",
		Importance: 2, OccurredAt: mdStatusCheckedAt,
	}); err != nil {
		t.Fatalf("CreateCard %s: %v", title, err)
	}
}

// mdStatusFile seeds one indexed markdown file with the given path.
//
// @created-by T045
func mdStatusFile(t *testing.T, s *store.Store, sourceID int64, path string) int64 {
	t.Helper()
	res, err := s.ApplyDocUpdate(t.Context(), store.DocUpdate{
		SourceID: sourceID, Path: path, Title: path, MetaJSON: "{}", OccurredAt: mdStatusCheckedAt,
		File:  store.SourceFile{SourceID: sourceID, Path: path, State: "active", FileHash: "sha256:" + path},
		Parts: []store.DocPart{{Text: "File: " + path + "\n\nbody", Part: 1, Parts: 1}},
	})
	if err != nil {
		t.Fatalf("ApplyDocUpdate %s: %v", path, err)
	}
	return res.ItemID
}

// mdStatusRun records a finished full sync run with the given counters.
//
// @created-by T045
func mdStatusRun(t *testing.T, s *store.Store, sourceID int64, finished time.Time, skipped, parseErrors int) {
	t.Helper()
	ctx := t.Context()
	id, err := s.StartSyncRun(ctx, sourceID, "timer")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	if err := s.FinishSyncRun(ctx, store.SyncRun{
		ID: id, Status: "ok", FinishedAt: &finished, SegmentsSkipped: skipped, ParseErrors: parseErrors,
	}); err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
}

// newMdStatusEnv creates the store in a fresh data folder, makes the rows of two markdown
// sources through prepareMarkdownSources and seeds their counters through real store calls:
//
//	notes    personal  2 active files (a 3rd file is gone, a 4th has no hash), 3 skipped, 1 error, 2 stale cards,
//	                   one md_frontmatter warning, checked at mdStatusCheckedAt
//	team-kb  team      2 files, 0 skipped, 0 errors, 0 stale, no warning, checked at mdStatusTeamCheckedAt
//
// An older sync run of "notes" has other counters; only the last run counts.
//
// @created-by T045
// @spec FR-029
func newMdStatusEnv(t *testing.T) *mdStatusEnv {
	t.Helper()
	cfg := statusConfig(t)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The folder name holds a token-shaped secret (built in two parts, so no scanner sees it).
	rawRoot := t.TempDir() + string(os.PathSeparator) + "ghp_" + "Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7bC0eF3hJ6"
	cfg.MarkdownSources = []config.MarkdownSource{
		{Name: "notes", Path: rawRoot, Namespace: "personal"},
		{Name: "team-kb", Path: t.TempDir(), Namespace: "work"},
	}

	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := prepareMarkdownSources(ctx, s, cfg, mdStatusCheckedAt); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}

	ids := map[string]int64{}
	rows, err := s.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		ids[r.Name] = r.ID
	}
	notes, team := ids[markdownNamePrefix+"notes"], ids[markdownNamePrefix+"team-kb"]
	if notes == 0 || team == 0 {
		t.Fatalf("source rows = %v, want notes and team-kb", ids)
	}

	// notes: three indexed files; a.md is stale and gone (not counted), so two stay active.
	// One more row has no hash (not counted). Two stale cards.
	staleItem := mdStatusFile(t, s, notes, "a.md")
	mdStatusFile(t, s, notes, "b.md")
	mdStatusFile(t, s, notes, "c.md")
	if _, err := s.UpsertSourceFile(ctx, store.SourceFile{SourceID: notes, Path: "nohash.md", State: "active"}); err != nil {
		t.Fatalf("UpsertSourceFile: %v", err)
	}
	mdStatusCard(t, s, staleItem, 1, "stale one")
	mdStatusCard(t, s, staleItem, 2, "stale two")
	if n, err := s.MarkDocsStale(ctx, notes, []string{"a.md"}, mdStatusCheckedAt); err != nil || n != 1 {
		t.Fatalf("MarkDocsStale = %d, %v; want 1, nil", n, err)
	}
	mdStatusRun(t, s, notes, mdStatusCheckedAt.Add(-time.Hour), 9, 9)
	mdStatusRun(t, s, notes, mdStatusCheckedAt, 3, 1)
	if err := s.SetSourceCursor(ctx, notes, mdStatusCheckedAt.Format(time.RFC3339)); err != nil {
		t.Fatalf("SetSourceCursor: %v", err)
	}
	if err := s.RaiseWarning(ctx, store.SourceWarning{SourceID: notes, Kind: "md_frontmatter", Message: mdStatusWarning}); err != nil {
		t.Fatalf("RaiseWarning: %v", err)
	}

	// team-kb: two files, a clean run, scope team.
	mdStatusFile(t, s, team, "guide.md")
	mdStatusFile(t, s, team, "faq.md")
	mdStatusRun(t, s, team, mdStatusTeamCheckedAt, 0, 0)
	if err := s.SetSourceCursor(ctx, team, mdStatusTeamCheckedAt.Format(time.RFC3339)); err != nil {
		t.Fatalf("SetSourceCursor: %v", err)
	}
	folders, err := s.ListScopeFolders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var targets []store.ScopeTarget
	for _, f := range folders {
		if f.SourceID == team {
			targets = append(targets, store.ScopeTarget{ID: f.ID, Scope: "team", Reason: "bundle"})
		}
	}
	if len(targets) != 1 {
		t.Fatalf("scope folders of team-kb = %d, want 1", len(targets))
	}
	if _, err := s.ApplyScope(ctx, store.ScopeInput{BundleState: "none", Folders: targets}); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	return &mdStatusEnv{cfg: cfg, rawRoot: rawRoot}
}

// removeTeamKB removes the "team-kb" entry from the config and runs the start step that
// disables the row of a removed entry.
//
// @created-by T045
// @spec FR-021
func (e *mdStatusEnv) removeTeamKB(t *testing.T) {
	t.Helper()
	s, err := store.Open(t.Context(), config.StorePath(e.cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	e.cfg.MarkdownSources = e.cfg.MarkdownSources[:1]
	if err := prepareMarkdownSources(t.Context(), s, e.cfg, mdStatusCheckedAt.Add(time.Hour)); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}
}

// displayRoot is the root as the output must show it: the stored root (redact.Secrets, as the
// store writes it) masked with redact.Default(). One rule for every source.
func displayRoot(path string) string {
	return redact.Default().Redact(redact.Secrets().Redact(path).Text).Text
}

// maskedRoot is the root of "notes" as the output must show it.
func (e *mdStatusEnv) maskedRoot(t *testing.T) string {
	t.Helper()
	masked := displayRoot(e.rawRoot)
	if masked == e.rawRoot || strings.Contains(masked, "Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7bC0eF3hJ6") {
		t.Fatalf("test root %q is not masked by redact.Default(): %q", e.rawRoot, masked)
	}
	return masked
}

// mdStatusBlock returns the lines of the "Markdown sources:" block of the status text (the
// header line first) and whether the block exists. The block ends at the first line that is
// not indented.
//
// @created-by T045
func mdStatusBlock(text string) ([]string, bool) {
	lines := strings.Split(text, "\n")
	start := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "Markdown sources:" })
	if start < 0 {
		return nil, false
	}
	block := []string{lines[start]}
	for _, l := range lines[start+1:] {
		if !strings.HasPrefix(l, " ") {
			break
		}
		block = append(block, l)
	}
	return block, true
}

// TestStatusMarkdownTextBlock checks the "Markdown sources" block of contracts/status-search-mcp.md:
// name, masked root, scope, files, skipped, errors, stale, checked time, then the warnings.
//
// @created-by T045
// @spec FR-029
func TestStatusMarkdownTextBlock(t *testing.T) {
	env := newMdStatusEnv(t)
	root := env.maskedRoot(t)

	text := statusText(t, env.cfg)
	block, ok := mdStatusBlock(text)
	if !ok {
		t.Fatalf("no \"Markdown sources:\" block in the status text:\n%s", text)
	}

	want := []string{
		"notes " + root + " personal 2 files 3 skipped 1 error 2 stale checked " + mdStatusCheckedAt.In(time.Local).Format("15:04"),
		"warning: md_frontmatter: " + mdStatusWarning,
		"team-kb " + collapse(displayRoot(env.cfg.MarkdownSources[1].Path)) + " team 2 files 0 skipped 0 errors 0 stale checked " +
			mdStatusTeamCheckedAt.In(time.Local).Format("15:04"),
	}
	got := make([]string, 0, len(block)-1)
	for _, l := range block[1:] {
		got = append(got, collapse(l))
	}
	if !slices.Equal(got, want) {
		t.Errorf("block lines =\n%q\nwant\n%q\nfull text:\n%s", got, want, text)
	}
	if strings.Contains(text, "Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7bC0eF3hJ6") {
		t.Errorf("the status text shows the secret of the root:\n%s", text)
	}
	// Source lines are indented under the header; the warning is indented deeper than its source.
	if len(block) == 4 && !strings.HasPrefix(block[2], "    ") {
		t.Errorf("warning line %q is not indented under its source", block[2])
	}
}

// TestStatusMarkdownTextNoBlockWithoutSources checks SC-009: with no markdown source the
// status text has no block.
//
// @created-by T045
// @spec FR-029
func TestStatusMarkdownTextNoBlockWithoutSources(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)

	text := statusText(t, cfg)
	if strings.Contains(text, "Markdown sources") {
		t.Errorf("status text without markdown sources has the block:\n%s", text)
	}
}

// TestStatusMarkdownTextRemovedSourceNotListed checks that a removed (disabled) source is not
// listed, and that the block is gone when no enabled source is left.
//
// @created-by T045
// @spec FR-021
func TestStatusMarkdownTextRemovedSourceNotListed(t *testing.T) {
	env := newMdStatusEnv(t)
	env.removeTeamKB(t)

	block, ok := mdStatusBlock(statusText(t, env.cfg))
	if !ok {
		t.Fatal("no \"Markdown sources:\" block, want the block of the remaining source")
	}
	joined := strings.Join(block, "\n")
	if !strings.Contains(joined, "notes") {
		t.Errorf("block does not list the remaining source notes:\n%s", joined)
	}
	if strings.Contains(joined, "team-kb") {
		t.Errorf("block lists the removed source team-kb:\n%s", joined)
	}

	// Remove the last entry: no enabled source, no block.
	s, err := store.Open(t.Context(), config.StorePath(env.cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	env.cfg.MarkdownSources = nil
	if err := prepareMarkdownSources(t.Context(), s, env.cfg, mdStatusCheckedAt.Add(2*time.Hour)); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}
	if text := statusText(t, env.cfg); strings.Contains(text, "Markdown sources") {
		t.Errorf("status text still has the block after all entries were removed:\n%s", text)
	}
}

// mdStatusAPIJSON returns GET /status of the env as a raw JSON object.
//
// @created-by T045
func mdStatusAPIJSON(t *testing.T, cfg config.Config) map[string]any {
	t.Helper()
	src := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(st); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestStatusMarkdownAPIFields checks the "markdown" array of GET /status: the fields and
// names of contracts/status-search-mcp.md, the masked root and the real scope of each source.
//
// @created-by T045
// @spec FR-029
func TestStatusMarkdownAPIFields(t *testing.T) {
	env := newMdStatusEnv(t)
	root := env.maskedRoot(t)

	raw := mdStatusAPIJSON(t, env.cfg)
	list, ok := raw["markdown"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("markdown = %#v, want an array of 2 sources", raw["markdown"])
	}
	byName := map[string]map[string]any{}
	for _, e := range list {
		obj, ok := e.(map[string]any)
		if !ok {
			t.Fatalf("markdown entry = %#v, want an object", e)
		}
		name, _ := obj["name"].(string)
		byName[name] = obj
	}

	notes, team := byName["notes"], byName["team-kb"]
	if notes == nil || team == nil {
		t.Fatalf("markdown sources = %v, want notes and team-kb", byName)
	}

	wantNotes := map[string]any{
		"name": "notes", "root": root, "scope": "personal",
		// a gone file is not counted (data-model.md)
		"files": float64(2), "skipped": float64(3), "errors": float64(1), "stale_cards": float64(2),
		"last_check_at": mdStatusCheckedAt.Format(time.RFC3339),
	}
	for k, want := range wantNotes {
		if got := notes[k]; got != want {
			t.Errorf("notes.%s = %#v, want %#v", k, got, want)
		}
	}
	warns, ok := notes["warnings"].([]any)
	if !ok || len(warns) != 1 {
		t.Fatalf("notes.warnings = %#v, want 1 warning", notes["warnings"])
	}
	if w, _ := warns[0].(map[string]any); w["kind"] != "md_frontmatter" || w["message"] != mdStatusWarning {
		t.Errorf("notes.warnings[0] = %#v, want kind md_frontmatter and message %q", warns[0], mdStatusWarning)
	}

	wantTeam := map[string]any{
		"name": "team-kb", "scope": "team",
		"files": float64(2), "skipped": float64(0), "errors": float64(0), "stale_cards": float64(0),
		"last_check_at": mdStatusTeamCheckedAt.Format(time.RFC3339),
	}
	for k, want := range wantTeam {
		if got := team[k]; got != want {
			t.Errorf("team-kb.%s = %#v, want %#v", k, got, want)
		}
	}
	if got, _ := team["root"].(string); got == "" || strings.Contains(got, "Ab3dE6gH9jK2mN5pQ8sT1vW4yZ7bC0eF3hJ6") {
		t.Errorf("team-kb.root = %q, want a non-empty masked root", got)
	}
	if w, ok := team["warnings"].([]any); ok && len(w) != 0 {
		t.Errorf("team-kb.warnings = %v, want none", w)
	}
}

// TestStatusMarkdownAPINoSources checks that GET /status has no "markdown" key without
// markdown sources, and after a removed source the key lists only the enabled ones.
//
// @created-by T045
// @spec FR-021
func TestStatusMarkdownAPINoSources(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	if raw := mdStatusAPIJSON(t, cfg); raw["markdown"] != nil {
		t.Errorf("markdown = %#v, want the key absent without markdown sources", raw["markdown"])
	}

	env := newMdStatusEnv(t)
	env.removeTeamKB(t)
	list, _ := mdStatusAPIJSON(t, env.cfg)["markdown"].([]any)
	if len(list) != 1 {
		t.Fatalf("markdown = %#v, want only the remaining source", list)
	}
	if obj, _ := list[0].(map[string]any); obj["name"] != "notes" {
		t.Errorf("markdown[0].name = %v, want notes (the removed source is not listed)", obj["name"])
	}
}

// TestStatusMarkdownShowsCheckTimeOfARealPass runs a real markdown job (not a seeded cursor)
// and checks that the status text shows the time of the full check and /status has
// last_check_at, and that a watcher (dirty) pass does not move it.
//
// @created-by phase-7-review
// @spec FR-029
func TestStatusMarkdownShowsCheckTimeOfARealPass(t *testing.T) {
	ctx := t.Context()
	cfg := statusConfig(t)
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# A\n\ntext\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.MarkdownSources = []config.MarkdownSource{{Name: "notes", Path: root, Namespace: "personal"}}

	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := prepareMarkdownSources(ctx, s, cfg, mdStatusCheckedAt); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}
	rows, err := s.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var srcID int64
	for _, r := range rows {
		if r.Name == markdownNamePrefix+"notes" {
			srcID = r.ID
		}
	}
	if srcID == 0 {
		t.Fatal("no source row for notes")
	}

	now := mdStatusCheckedAt
	c, err := markdown.New(markdown.Options{
		SourceID: srcID, Root: root, Config: markdown.Config{Root: root}, Store: s,
		Redactor: redact.Default(), Clock: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	job := markdownJob{c: c}
	if _, err := job.Run(ctx, scheduler.TriggerTimer); err != nil {
		t.Fatalf("full run: %v", err)
	}

	checked := mdStatusCheckedAt.In(time.Local).Format("15:04")
	block, _ := mdStatusBlock(statusText(t, cfg))
	if len(block) < 2 || !strings.HasSuffix(collapse(block[1]), "checked "+checked) {
		t.Errorf("status block = %q, want a line that ends with \"checked %s\"", block, checked)
	}
	list, _ := mdStatusAPIJSON(t, cfg)["markdown"].([]any)
	if len(list) != 1 {
		t.Fatalf("markdown = %#v, want 1 source", list)
	}
	if got, _ := list[0].(map[string]any)["last_check_at"].(string); got != mdStatusCheckedAt.Format(time.RFC3339) {
		t.Errorf("last_check_at = %q, want %q", got, mdStatusCheckedAt.Format(time.RFC3339))
	}

	// A watcher pass is a dirty pass: the time of the full check stays.
	now = now.Add(time.Hour)
	c.MarkDirty([]string{filepath.Join(root, "a.md")})
	if _, err := job.Run(ctx, scheduler.TriggerWatcher); err != nil {
		t.Fatalf("watcher run: %v", err)
	}
	list, _ = mdStatusAPIJSON(t, cfg)["markdown"].([]any)
	if got, _ := list[0].(map[string]any)["last_check_at"].(string); got != mdStatusCheckedAt.Format(time.RFC3339) {
		t.Errorf("last_check_at after a watcher pass = %q, want the old %q", got, mdStatusCheckedAt.Format(time.RFC3339))
	}
}

// mdScopeDir makes a short temp folder, so that redact does not mask its name.
//
// @created-by T004
func mdScopeDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// mdScopeWrite writes one markdown file below root.
//
// @created-by T004
func mdScopeWrite(t *testing.T, root, rel string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# "+rel+"\n\ntext\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// mdScopeStore opens the store of a fresh data folder and runs the daemon start step for the
// given markdown sources.
//
// @created-by T004
func mdScopeStore(t *testing.T, cfg *config.Config, sources ...config.MarkdownSource) *store.Store {
	t.Helper()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg.MarkdownSources = sources
	s, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := prepareMarkdownSources(t.Context(), s, *cfg, mdStatusCheckedAt); err != nil {
		t.Fatalf("prepareMarkdownSources: %v", err)
	}
	return s
}

// mdScopeSync runs the real markdown job of every source and then the real scope runner with a
// bundle that names the repository github.com/acme/team-kb and no folder.
//
// @created-by T004
func mdScopeSync(t *testing.T, s *store.Store, cfg config.Config) {
	t.Helper()
	for _, row := range listMarkdownSources(t, s) {
		job, err := markdownFactory(s, cfg, nil)(row)
		if err != nil {
			t.Fatalf("markdown factory: %v", err)
		}
		if _, err := job.Run(t.Context(), scheduler.TriggerTimer); err != nil {
			t.Fatalf("markdown sync: %v", err)
		}
	}
	bundleDir := makeBundle(t, filepath.Join(mdScopeDir(t), "bundle"), "github.com/acme/team-kb")
	newScopeRunner(newFakeExportClock(), s, bundleDir, nil, discardLog()).recompute(t.Context())
}

// requireMarkdownScope checks the scope of one source in GET /status and in its line of the
// status text.
//
// @created-by T004
func requireMarkdownScope(t *testing.T, cfg config.Config, name, want string) {
	t.Helper()
	list, _ := mdStatusAPIJSON(t, cfg)["markdown"].([]any)
	i := slices.IndexFunc(list, func(e any) bool { obj, _ := e.(map[string]any); return obj["name"] == name })
	if i < 0 {
		t.Fatalf("markdown = %#v, want the source %s", list, name)
	}
	if got := list[i].(map[string]any)["scope"]; got != want {
		t.Errorf("%s.scope = %#v, want %q", name, got, want)
	}

	j := slices.IndexFunc(cfg.MarkdownSources, func(m config.MarkdownSource) bool { return m.Name == name })
	prefix := name + " " + collapse(displayRoot(cfg.MarkdownSources[j].Path)) + " " + want + " "
	block, _ := mdStatusBlock(statusText(t, cfg))
	if !slices.ContainsFunc(block, func(l string) bool { return strings.HasPrefix(collapse(l), prefix) }) {
		t.Errorf("status block = %q, want a line that starts with %q", block, prefix)
	}
}

// TestStatusMarkdownScopeFromRepository checks a source on a team repository that is not in
// "folders": its folder row is personal, but its items are team.
//
// @created-by T004
func TestStatusMarkdownScopeFromRepository(t *testing.T) {
	cfg := statusConfig(t)
	root := filepath.Join(makeGitRepo(t, "team-kb", "https://github.com/acme/team-kb.git"), "docs")
	mdScopeWrite(t, root, "guide.md")
	s := mdScopeStore(t, &cfg, config.MarkdownSource{Name: "team-kb", Path: root, Namespace: "personal"})
	mdScopeSync(t, s, cfg)

	folders, err := s.ListScopeFolders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) != 1 || folders[0].Scope != "personal" {
		t.Fatalf("scope folders = %+v, want one personal folder row", folders)
	}
	requireMarkdownScope(t, cfg, "team-kb", "team")
}

// TestStatusMarkdownScopeMixed checks a source that holds a file of a team repository and a
// file outside of it.
//
// @created-by T004
func TestStatusMarkdownScopeMixed(t *testing.T) {
	cfg := statusConfig(t)
	root := mdScopeDir(t)
	mdScopeWrite(t, root, "mine.md")
	mdScopeWrite(t, root, "clone/guide.md")
	mdScopeWrite(t, root, "clone/.git/config")
	if err := os.WriteFile(filepath.Join(root, "clone", ".git", "config"),
		[]byte("[remote \"origin\"]\n\turl = https://github.com/acme/team-kb.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := mdScopeStore(t, &cfg, config.MarkdownSource{Name: "notes", Path: root, Namespace: "personal"})
	mdScopeSync(t, s, cfg)

	requireMarkdownScope(t, cfg, "notes", "mixed")
}

// TestStatusMarkdownScopeWithoutItems checks that a source without items shows the scope of its
// folder row, and personal when it has no folder row.
//
// @created-by T004
func TestStatusMarkdownScopeWithoutItems(t *testing.T) {
	cfg := statusConfig(t)
	s := mdScopeStore(t, &cfg,
		config.MarkdownSource{Name: "team-kb", Path: mdScopeDir(t), Namespace: "work"},
		config.MarkdownSource{Name: "notes", Path: mdScopeDir(t), Namespace: "personal"},
	)
	folders, err := s.ListScopeFolders(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rows := listMarkdownSources(t, s)
	team := slices.IndexFunc(rows, func(r store.Source) bool { return r.Name == markdownNamePrefix+"team-kb" })
	var targets []store.ScopeTarget
	for _, f := range folders {
		if f.SourceID == rows[team].ID {
			targets = append(targets, store.ScopeTarget{ID: f.ID, Scope: "team", Reason: "bundle"})
		}
	}
	if _, err := s.ApplyScope(t.Context(), store.ScopeInput{BundleState: "none", Folders: targets}); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	// A new entry gets its sources row, but no folder row.
	cfg.MarkdownSources = append(cfg.MarkdownSources,
		config.MarkdownSource{Name: "no-row", Path: mdScopeDir(t), Namespace: "work"})
	if err := syncMarkdownSources(t.Context(), s, cfg); err != nil {
		t.Fatalf("syncMarkdownSources: %v", err)
	}

	requireMarkdownScope(t, cfg, "team-kb", "team")
	requireMarkdownScope(t, cfg, "notes", "personal")
	list, _ := mdStatusAPIJSON(t, cfg)["markdown"].([]any)
	if !slices.ContainsFunc(list, func(e any) bool {
		obj, _ := e.(map[string]any)
		return obj["name"] == "no-row" && obj["scope"] == "personal"
	}) {
		t.Errorf("markdown = %#v, want no-row with scope personal", list)
	}
}

// TestMarkdownSourceScope checks the scope rule of a markdown source.
//
// @created-by T004
func TestMarkdownSourceScope(t *testing.T) {
	cases := []struct {
		name     string
		counts   store.ScopeItemCounts
		hasItems bool
		folder   string
		want     string
	}{
		{"all team, personal folder", store.ScopeItemCounts{Team: 2}, true, "personal", "team"},
		{"all personal, team folder", store.ScopeItemCounts{Personal: 2}, true, "team", "personal"},
		{"both", store.ScopeItemCounts{Personal: 1, Team: 1}, true, "personal", "mixed"},
		{"no items, team folder", store.ScopeItemCounts{}, false, "team", "team"},
		{"no items, personal folder", store.ScopeItemCounts{}, false, "personal", "personal"},
		{"no items, no folder", store.ScopeItemCounts{}, false, "", "personal"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := markdownSourceScope(c.counts, c.hasItems, c.folder); got != c.want {
				t.Errorf("markdownSourceScope(%+v, %v, %q) = %q, want %q", c.counts, c.hasItems, c.folder, got, c.want)
			}
		})
	}
}
