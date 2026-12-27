package app

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, for the read-only checks on a second connection

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Origins of the scope-change fixtures.
const (
	changeOriginA    = "github.com/acme/kb-a"
	changeOriginB    = "github.com/acme/kb-b"
	changeOriginC    = "github.com/me/private"
	changeOriginGone = "github.com/someone/unlisted"
)

// scopeChangeEnv is the real path of the scope-change tests: two repositories that can be
// team (A and B) and one that never is (C), a bundle folder outside all of them, and one scope
// runner that lives through all cycles.
type scopeChangeEnv struct {
	ctx       context.Context
	st        *store.Store
	dbPath    string
	bundleDir string
	runner    *scopeRunner
	logBuf    *bytes.Buffer
	rootA     string
	rootB     string
	rootC     string
	cards     map[string]int64 // card title -> card id
}

// scopeChangeCards is the fixed answer of each session: the cards, with their entities.
//
// Entity "shared" is on a1 and b1 (A and B), "onlya" on a1 and a2, "onlyb" on b1 only and
// "mixed" on b1 and c1 (B and the never-team repository C).
//
// Links: a1-a2 (A only), a1-b1 (A and B), b1-c1 (B and C).
var scopeChangeCards = map[string][]struct {
	title    string
	entities []string
}{
	"sessa": {{"card a1", []string{"shared", "onlya"}}, {"card a2", []string{"onlya"}}},
	"sessb": {{"card b1", []string{"shared", "onlyb", "mixed"}}},
	"sessc": {{"card c1", []string{"mixed"}}},
}

// newScopeChangeEnv collects one session in each repository, stores the fixed cards and links,
// and installs a bundle that lists only repository A. No cycle has run yet.
func newScopeChangeEnv(t *testing.T) *scopeChangeEnv {
	t.Helper()
	ctx := t.Context()
	e := &scopeChangeEnv{ctx: ctx, cards: map[string]int64{}, logBuf: &bytes.Buffer{}}

	var fileA, fileB, fileC string
	e.rootA, fileA = controlRepo(t, "kb-a", "https://"+changeOriginA+".git", "notes.md")
	e.rootB, fileB = controlRepo(t, "kb-b", "https://"+changeOriginB+".git", "notes.md")
	e.rootC, fileC = controlRepo(t, "private", "https://"+changeOriginC+".git", "notes.md")
	// The bundle folder is outside every repository: the team mark comes from the patterns.
	e.bundleDir = makeBundle(t, filepath.Join(t.TempDir(), "bundle"), changeOriginA)

	sessionsRoot := filepath.Join(t.TempDir(), "projects")
	folder := filepath.Join(sessionsRoot, "scopechange")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	e.dbPath = config.StorePath(dataDir)
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	st, err := store.Open(ctx, e.dbPath, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e.st = st
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	srcJSON := `{"roots":[` + jsonString(sessionsRoot) + `]}`
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, nil)(store.Source{ID: srcID, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}

	sessions := []controlSession{
		{id: "sessa", cwd: e.rootA, reads: []string{fileA}},
		{id: "sessb", cwd: e.rootB, reads: []string{fileB}},
		{id: "sessc", cwd: e.rootC, reads: []string{fileC}},
	}
	start := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	for i, s := range sessions {
		data := controlSessionLines(t, s, start.Add(time.Duration(i)*time.Hour))
		if err := os.WriteFile(filepath.Join(folder, s.id+".jsonl"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("sync: %v", err)
	}

	for _, s := range sessions {
		it, err := st.GetItemByExternalID(ctx, srcID, s.id)
		if err != nil {
			t.Fatalf("item %s: %v", s.id, err)
		}
		segs, err := st.ListSegmentsByItem(ctx, it.ID)
		if err != nil || len(segs) == 0 {
			t.Fatalf("segments of %s: %d, %v", s.id, len(segs), err)
		}
		var inputs []store.CardInput
		for _, c := range scopeChangeCards[s.id] {
			in := store.CardInput{Card: store.Card{
				Type: "decision", Title: c.title, Summary: "The invoice export was checked in " + s.id + ".",
				Keywords: "invoice, " + s.id, Questions: "how does the invoice export work?",
				AtomsJSON: `[{"type":"fact","text":"invoice"}]`, AtomsText: "fact: invoice",
				Importance: 2, Model: "test-model", PromptVersion: 1,
			}}
			for _, name := range c.entities {
				in.Entities = append(in.Entities, store.EntityInput{Kind: "tech", Name: name})
			}
			inputs = append(inputs, in)
		}
		now := time.Now().UTC()
		// One recorded LLM call for each session, so that the llm_calls count is not zero (FR-020).
		ids, err := st.ApplyCardResult(ctx, store.CardResult{
			Batch: store.Batch{ID: segs[0].ID, ItemID: it.ID, Mode: "dialog", Segments: segs},
			Cards: inputs,
			Calls: []store.LLMCall{{
				BatchID: segs[0].ID, ItemID: &it.ID, Attempt: 1, Provider: "claude-cli", Model: "test-model",
				PromptVersion: 1, Outcome: "cards", Cards: len(inputs),
				StartedAt: now, EndedAt: now, BudgetDay: now.Format("2006-01-02"),
			}},
		})
		if err != nil || len(ids) != len(inputs) {
			t.Fatalf("cards of %s: ids = %v, err = %v", s.id, ids, err)
		}
		for i, c := range scopeChangeCards[s.id] {
			e.cards[c.title] = ids[i]
		}
	}
	for _, l := range [][2]string{{"card a1", "card a2"}, {"card a1", "card b1"}, {"card b1", "card c1"}} {
		if err := st.UpsertCardLink(ctx, store.CardLink{SrcCardID: e.cards[l[0]], DstCardID: e.cards[l[1]]}); err != nil {
			t.Fatalf("link %s -> %s: %v", l[0], l[1], err)
		}
	}

	log := slog.New(slog.NewTextHandler(e.logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.runner = newScopeRunner(newFakeExportClock(), st, e.bundleDir, nil, log)
	return e
}

// cycle runs one scope cycle.
func (e *scopeChangeEnv) cycle() { e.runner.recompute(e.ctx) }

// query runs a read-only query on a second connection and returns the rows as strings.
func (e *scopeChangeEnv) query(t *testing.T, q string) [][]string {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(e.dbPath))
	if err != nil {
		t.Fatalf("open second connection: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(e.ctx, q)
	if err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %q: %v", q, err)
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = v.String
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", q, err)
	}
	return out
}

// scopes runs a query that returns (key, scope) rows and returns them as a map.
func (e *scopeChangeEnv) scopes(t *testing.T, q string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, r := range e.query(t, q) {
		out[r[0]] = r[1]
	}
	return out
}

// worldScopes is the scope of every item, segment, card, entity and link of the fixture.
type worldScopes struct {
	items, segments, cards, entities, links map[string]string
}

func (e *scopeChangeEnv) world(t *testing.T) worldScopes {
	t.Helper()
	return worldScopes{
		items:    e.scopes(t, `SELECT external_id, scope FROM items`),
		segments: e.scopes(t, `SELECT i.external_id, s.scope FROM segments s JOIN items i ON i.id = s.item_id`),
		cards:    e.scopes(t, `SELECT title, scope FROM cards`),
		entities: e.scopes(t, `SELECT name, scope FROM entities`),
		links: e.scopes(t, `SELECT a.title || ' -> ' || b.title, l.scope FROM card_links l
			JOIN cards a ON a.id = l.src_card_id JOIN cards b ON b.id = l.dst_card_id`),
	}
}

// assertWorld compares the whole world with the expected scopes.
func assertWorld(t *testing.T, step string, got, want worldScopes) {
	t.Helper()
	for name, pair := range map[string][2]map[string]string{
		"items": {got.items, want.items}, "segments": {got.segments, want.segments},
		"cards": {got.cards, want.cards}, "entities": {got.entities, want.entities},
		"links": {got.links, want.links},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("%s: %s scopes = %v, want %v", step, name, pair[0], pair[1])
		}
	}
}

// history returns the scope_changes rows as "kind|key|old|new|reason", oldest first, and checks
// that every row has a parseable time.
func (e *scopeChangeEnv) history(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, r := range e.query(t, `SELECT source_kind, source_key, old_scope, new_scope, reason, changed_at
		FROM scope_changes ORDER BY id`) {
		if _, err := time.Parse(time.RFC3339, r[5]); err != nil {
			t.Errorf("scope_changes.changed_at = %q, want RFC 3339: %v", r[5], err)
		}
		out = append(out, strings.Join(r[:5], "|"))
	}
	return out
}

// collectorFacts is what a collector pass would change: the sync run count, the state of every
// session file (size, mtime, offset) and the count of recorded LLM calls (FR-020).
func (e *scopeChangeEnv) collectorFacts(t *testing.T) map[string][][]string {
	t.Helper()
	return map[string][][]string{
		"sync_runs":    e.query(t, `SELECT COUNT(*) FROM sync_runs`),
		"llm_calls":    e.query(t, `SELECT COUNT(*) FROM llm_calls`),
		"source_files": e.query(t, `SELECT path, size_bytes, mtime, byte_offset, last_line_uuid, state FROM source_files ORDER BY path`),
	}
}

// changedLines returns the log lines of the scope-changed message.
func (e *scopeChangeEnv) changedLines() []string {
	var out []string
	for _, line := range strings.Split(e.logBuf.String(), "\n") {
		if strings.Contains(line, "level=INFO") && strings.Contains(line, `msg="scope changed"`) {
			out = append(out, line)
		}
	}
	return out
}

// setOrigin rewrites the origin of a fixture repository.
func setOrigin(t *testing.T, root, origin string) {
	t.Helper()
	cfg := "[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n\turl = https://" + origin + ".git\n"
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestScopeChangePromoteAndDemote indexes three repositories while only A is listed, then lists
// B (one cycle: B becomes team) and then changes the origin of A to an unlisted URL (one cycle:
// A becomes personal). After each change the items, segments, cards, entities and links have
// the scope of the rules, exactly one history row and one log line exist for each changed
// repository, and no collector pass or LLM call happens.
//
// @created-by T033
// @spec SC-005
// @spec FR-020
// @spec FR-022
func TestScopeChangePromoteAndDemote(t *testing.T) {
	e := newScopeChangeEnv(t)
	personal := func(keys ...string) map[string]string {
		m := map[string]string{}
		for _, k := range keys {
			m[k] = "personal"
		}
		return m
	}
	team := func(m map[string]string, keys ...string) map[string]string {
		for _, k := range keys {
			m[k] = "team"
		}
		return m
	}
	allItems := []string{"sessa", "sessb", "sessc"}
	allCards := []string{"card a1", "card a2", "card b1", "card c1"}
	allEntities := []string{"shared", "onlya", "onlyb", "mixed"}
	// The card writer also links the two sibling cards of one batch, so a2 -> a1 exists too.
	const (
		linkA  = "card a1 -> card a2"
		linkA2 = "card a2 -> card a1"
		linkAB = "card a1 -> card b1"
		linkBC = "card b1 -> card c1"
	)
	allLinks := []string{linkA, linkA2, linkAB, linkBC}

	// Step 0: only A is listed.
	e.cycle()
	assertWorld(t, "only A listed", e.world(t), worldScopes{
		items:    team(personal(allItems...), "sessa"),
		segments: team(personal(allItems...), "sessa"),
		cards:    team(personal(allCards...), "card a1", "card a2"),
		entities: team(personal(allEntities...), "onlya"),    // "shared" has a personal card of B
		links:    team(personal(allLinks...), linkA, linkA2), // a1-b1 joins a team and a personal card
	})
	wantHistory := []string{"repo|" + changeOriginA + "|personal|team|pattern " + changeOriginA}
	if got := e.history(t); !reflect.DeepEqual(got, wantHistory) {
		t.Fatalf("history after the first cycle = %v, want %v", got, wantHistory)
	}
	e.logBuf.Reset()
	facts := e.collectorFacts(t)
	if n := facts["llm_calls"][0][0]; n != "3" {
		t.Fatalf("fixture has %s llm_calls rows, want 3", n)
	}

	// Step 1: add the pattern of B, one cycle.
	makeBundle(t, e.bundleDir, changeOriginA, changeOriginB)
	e.cycle()
	assertWorld(t, "B listed", e.world(t), worldScopes{
		items:    team(personal(allItems...), "sessa", "sessb"),
		segments: team(personal(allItems...), "sessa", "sessb"),
		cards:    team(personal(allCards...), "card a1", "card a2", "card b1"),
		// Promoted: all cards of "shared" and "onlyb" are team. Still personal: "mixed" has the card of C.
		entities: team(personal(allEntities...), "onlya", "shared", "onlyb"),
		// Promoted: a1-b1 (both team). Still personal: b1-c1 (c1 is personal).
		links: team(personal(allLinks...), linkA, linkA2, linkAB),
	})
	wantHistory = append(wantHistory, "repo|"+changeOriginB+"|personal|team|pattern "+changeOriginB)
	if got := e.history(t); !reflect.DeepEqual(got, wantHistory) {
		t.Errorf("history after listing B = %v, want %v", got, wantHistory)
	}
	lines := e.changedLines()
	if len(lines) != 1 {
		t.Fatalf("log after listing B has %d `scope changed` lines, want 1; log:\n%s", len(lines), e.logBuf.String())
	}
	for _, want := range []string{"source_kind=repo", "source=" + changeOriginB, "from=personal", "to=team", "reason="} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("log line %q lacks %q", lines[0], want)
		}
	}
	if got := e.collectorFacts(t); !reflect.DeepEqual(got, facts) {
		t.Errorf("FR-020: a scope cycle changed the collector facts\nbefore: %v\nafter:  %v", facts, got)
	}
	e.logBuf.Reset()

	// An unchanged cycle writes no history row and no log line.
	e.cycle()
	if got := e.history(t); !reflect.DeepEqual(got, wantHistory) {
		t.Errorf("history after an unchanged cycle = %v, want %v", got, wantHistory)
	}
	if lines := e.changedLines(); len(lines) != 0 {
		t.Errorf("an unchanged cycle logged %d `scope changed` lines, want 0", len(lines))
	}

	// Step 2: the origin of A changes to an unlisted URL, one cycle.
	setOrigin(t, e.rootA, changeOriginGone)
	e.cycle()
	assertWorld(t, "origin of A changed", e.world(t), worldScopes{
		items:    team(personal(allItems...), "sessb"),
		segments: team(personal(allItems...), "sessb"),
		cards:    team(personal(allCards...), "card b1"),
		entities: team(personal(allEntities...), "onlyb"), // "shared" and "onlya" have a personal card of A
		links:    personal(allLinks...),                   // no link joins two team cards any more
	})
	wantHistory = append(wantHistory, "repo|"+changeOriginGone+"|team|personal|no match")
	if got := e.history(t); !reflect.DeepEqual(got, wantHistory) {
		t.Errorf("history after the origin change = %v, want %v", got, wantHistory)
	}
	lines = e.changedLines()
	if len(lines) != 1 {
		t.Fatalf("log after the origin change has %d `scope changed` lines, want 1; log:\n%s", len(lines), e.logBuf.String())
	}
	for _, want := range []string{"source_kind=repo", "source=" + changeOriginGone, "from=team", "to=personal", `reason="no match"`} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("log line %q lacks %q", lines[0], want)
		}
	}
	if got := e.collectorFacts(t); !reflect.DeepEqual(got, facts) {
		t.Errorf("FR-020: the second scope cycle changed the collector facts\nbefore: %v\nafter:  %v", facts, got)
	}

	// One row per repository in scope_repos: no double row for one root (Windows case, worktrees).
	roots := e.query(t, `SELECT root_path FROM scope_repos`)
	if len(roots) != 3 {
		t.Errorf("scope_repos has %d rows for 3 repositories: %v", len(roots), roots)
	}
}

// TestScopeChangeBundleFolderOutsideRepos checks that the fixture bundle folder is outside
// every repository, so that the pattern list is the only trigger of the promotion.
//
// @created-by T033
// @spec SC-005
func TestScopeChangeBundleFolderOutsideRepos(t *testing.T) {
	e := newScopeChangeEnv(t)
	for _, root := range []string{e.rootA, e.rootB, e.rootC} {
		if rel, err := filepath.Rel(root, e.bundleDir); err == nil && !strings.HasPrefix(rel, "..") {
			t.Errorf("the bundle folder %s is inside the repository %s", e.bundleDir, root)
		}
	}
}
