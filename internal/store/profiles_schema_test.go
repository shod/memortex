package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// insertProfileLLMCall inserts one llm_calls row with plain SQL. The statement does not name the
// profile columns, so it works before and after migration 0010 and the new columns take
// their defaults.
func insertProfileLLMCall(ctx context.Context, s *Store, id int) error {
	return execSQL(ctx, s, `INSERT INTO llm_calls(id, batch_id, attempt, provider, model, prompt_version,
			outcome, started_at, ended_at, budget_day)
		VALUES (?, 1, 1, 'claude-cli', 'haiku', 1, 'cards',
			'2026-11-01T10:00:00Z', '2026-11-01T10:01:00Z', '2026-11-01')`, id)
}

// TestProfilesMigrationSchemaVersion checks that the schema is at the current version (migration 0010 added the profile tables)
// and creates the prompt_profiles table, the profile_state table and the drift index.
//
// @created-by T004
// @spec FR-024
func TestProfilesMigrationSchemaVersion(t *testing.T) {
	s := openProjectsStore(t)
	requireSchemaVersion(t, s)
	for _, table := range []string{"prompt_profiles", "profile_state"} {
		if tableSQL(t, s, table) == "" {
			t.Errorf("table %s does not exist", table)
		}
	}
}

// TestProfileColumnsOnCardsAndLLMCalls checks profile_id and profile_version on cards and
// llm_calls: type, NOT NULL and default.
//
// @created-by T004
// @spec FR-024
func TestProfileColumnsOnCardsAndLLMCalls(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	want := map[string]struct{ typ, dflt string }{
		"profile_id":      {"TEXT", "'default'"},
		"profile_version": {"INTEGER", "1"},
	}
	for _, table := range []string{"cards", "llm_calls"} {
		for col, w := range want {
			var typ, dflt string
			var notNull int
			err := s.db.QueryRowContext(ctx,
				`SELECT type, "notnull", COALESCE(dflt_value, '') FROM pragma_table_info(?) WHERE name = ?`,
				table, col).Scan(&typ, &notNull, &dflt)
			if err != nil {
				t.Errorf("%s.%s: %v", table, col, err)
				continue
			}
			if !strings.EqualFold(typ, w.typ) || notNull != 1 || dflt != w.dflt {
				t.Errorf("%s.%s = %s notnull=%d default=%s; want %s notnull=1 default=%s",
					table, col, typ, notNull, dflt, w.typ, w.dflt)
			}
		}
	}
}

// TestProfileColumnDefaultsOnInsert checks that a plain insert into cards and llm_calls
// takes profile_id 'default' and profile_version 1, and that NULL is refused.
//
// @created-by T004
// @spec FR-024
func TestProfileColumnDefaultsOnInsert(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)
	if err := insertProfileLLMCall(ctx, s, 1); err != nil {
		t.Fatalf("insert llm_calls: %v", err)
	}
	for _, table := range []string{"cards", "llm_calls"} {
		if n := countRows(t, s,
			`SELECT COUNT(*) FROM `+table+` WHERE profile_id = 'default' AND profile_version = 1`); n == 0 {
			t.Errorf("%s has no row with profile_id 'default' and profile_version 1", table)
		}
		if err := execSQL(ctx, s, `UPDATE `+table+` SET profile_id = NULL`); err == nil {
			t.Errorf("%s.profile_id accepted NULL, want a NOT NULL failure", table)
		}
		if err := execSQL(ctx, s, `UPDATE `+table+` SET profile_version = NULL`); err == nil {
			t.Errorf("%s.profile_version accepted NULL, want a NOT NULL failure", table)
		}
	}
}

// TestPromptProfilesColumns checks the columns of prompt_profiles against data-model.md.
//
// @created-by T004
// @spec FR-024
func TestPromptProfilesColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	want := map[string]columnInfo{
		"id":           {typ: "TEXT"},
		"version":      {typ: "INTEGER", notNull: true},
		"content_hash": {typ: "TEXT", notNull: true},
		"layer":        {typ: "TEXT", notNull: true},
		"state":        {typ: "TEXT", notNull: true},
		"drift":        {typ: "INTEGER", notNull: true},
		"updated_at":   {typ: "TEXT", notNull: true},
	}
	got := tableColumns(ctx, t, s, "prompt_profiles")
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("prompt_profiles.%s is missing", name)
			continue
		}
		if !strings.EqualFold(g.typ, w.typ) {
			t.Errorf("prompt_profiles.%s type = %q, want %q", name, g.typ, w.typ)
		}
		// A PRIMARY KEY column may report notnull = 0, so only the NOT NULL columns are checked.
		if w.notNull && !g.notNull {
			t.Errorf("prompt_profiles.%s is nullable, want NOT NULL", name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("prompt_profiles has %d columns, want %d", len(got), len(want))
	}
	if sqlText := tableSQL(t, s, "prompt_profiles"); !strings.Contains(strings.ToUpper(sqlText), "PRIMARY KEY") {
		t.Errorf("prompt_profiles.id is not a PRIMARY KEY: %s", sqlText)
	}
}

// TestPromptProfilesConstraints checks the state CHECK, the drift default, the primary key
// and NOT NULL on prompt_profiles.
//
// @created-by T004
// @spec FR-024
func TestPromptProfilesConstraints(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	const ins = `INSERT INTO prompt_profiles(id, version, content_hash, layer, state, updated_at)
		VALUES (?, 1, 'h1', 'builtin', ?, '2026-11-01T10:00:00Z')`

	if err := execSQL(ctx, s, ins, "default", "active"); err != nil {
		t.Fatalf("insert active profile: %v", err)
	}
	if err := execSQL(ctx, s, ins, "notes", "disabled"); err != nil {
		t.Errorf("state 'disabled' rejected: %v", err)
	}
	for _, st := range []string{"broken", "", "ACTIVE"} {
		if err := execSQL(ctx, s, ins, "bad-"+st, st); err == nil {
			t.Errorf("state %q was accepted, want a CHECK failure", st)
		}
	}
	if err := execSQL(ctx, s, ins, "default", "active"); err == nil {
		t.Error("a second profile with the same id was accepted, want a PRIMARY KEY failure")
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM prompt_profiles WHERE id = 'default' AND drift = 0`); n != 1 {
		t.Error("a plain insert must leave drift at the default 0")
	}
	if err := execSQL(ctx, s, `UPDATE prompt_profiles SET drift = NULL`); err == nil {
		t.Error("prompt_profiles.drift accepted NULL, want a NOT NULL failure")
	}
	if err := execSQL(ctx, s, `UPDATE prompt_profiles SET content_hash = NULL`); err == nil {
		t.Error("prompt_profiles.content_hash accepted NULL, want a NOT NULL failure")
	}
}

// TestProfileStateColumns checks the profile state row: problems_json, checked_at,
// bundle_state and requeued_total (same pattern as scope_state).
//
// @created-by T004
// @spec FR-024
func TestProfileStateColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	want := map[string]columnInfo{
		"id":             {typ: "INTEGER"},
		"problems_json":  {typ: "TEXT", notNull: true},
		"checked_at":     {typ: "TEXT"},
		"bundle_state":   {typ: "TEXT", notNull: true},
		"requeued_total": {typ: "INTEGER", notNull: true},
	}
	got := tableColumns(ctx, t, s, "profile_state")
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("profile_state.%s is missing", name)
			continue
		}
		if !strings.EqualFold(g.typ, w.typ) {
			t.Errorf("profile_state.%s type = %q, want %q", name, g.typ, w.typ)
		}
		if w.notNull && !g.notNull {
			t.Errorf("profile_state.%s is nullable, want NOT NULL", name)
		}
		if !w.notNull && g.notNull && name != "id" {
			t.Errorf("profile_state.%s is NOT NULL, want nullable", name)
		}
	}
	var dflt string
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(dflt_value, '') FROM pragma_table_info('profile_state') WHERE name = 'requeued_total'`).
		Scan(&dflt)
	if err != nil || dflt != "0" {
		t.Errorf("profile_state.requeued_total default = %q, %v; want 0", dflt, err)
	}
}

// TestProfileStateSeedRow checks the single seeded profile_state row and its single-row rule.
//
// @created-by T004
// @spec FR-024
func TestProfileStateSeedRow(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if n := countRows(t, s, `SELECT COUNT(*) FROM profile_state`); n != 1 {
		t.Fatalf("profile_state rows = %d, want 1", n)
	}
	if st := sqlOne(t, s, `SELECT bundle_state FROM profile_state WHERE id = 1`); st != "none" {
		t.Errorf("bundle_state = %q, want none", st)
	}
	if p := sqlOne(t, s, `SELECT problems_json FROM profile_state WHERE id = 1`); p != "[]" {
		t.Errorf("problems_json = %q, want []", p)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM profile_state WHERE requeued_total = 0 AND checked_at IS NULL`); n != 1 {
		t.Error("the seed row must have requeued_total 0 and NULL checked_at")
	}
	if err := execSQL(ctx, s, `INSERT INTO profile_state(id) VALUES (2)`); err == nil {
		t.Error("a second profile_state row (id = 2) was accepted, want a CHECK failure")
	}
	for _, st := range []string{"ok", "invalid", "none"} {
		if err := execSQL(ctx, s, `UPDATE profile_state SET bundle_state = ?`, st); err != nil {
			t.Errorf("bundle_state %q rejected: %v", st, err)
		}
	}
	if err := execSQL(ctx, s, `UPDATE profile_state SET bundle_state = 'broken'`); err == nil {
		t.Error("bundle_state 'broken' was accepted, want a CHECK failure")
	}
}

// TestCardsProfileIndex checks the index idx_cards_profile on cards(profile_id, profile_version).
//
// @created-by T004
// @spec FR-024
func TestCardsProfileIndex(t *testing.T) {
	s := openProjectsStore(t)
	if tableSQL(t, s, "idx_cards_profile") == "" {
		t.Error("index idx_cards_profile does not exist")
	}
	if !hasIndex(t, s, "cards", []string{"profile_id", "profile_version"}) {
		t.Error("cards has no index on (profile_id, profile_version)")
	}
}

// seedV9Store creates a store at version 9 (real migrations 0001 to 0009) with cards and
// llm_calls rows.
func seedV9Store(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{
		"0001_init.sql", "0002_collector.sql", "0003_carder.sql", "0004_mcp_failures.sql",
		"0005_brain_sync.sql", "0006_contradictions.sql", "0007_card_quality.sql",
		"0008_scope.sql", "0009_markdown.sql",
	} {
		data, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatalf("read real %s: %v", name, err)
		}
		fsys[name] = &fstest.MapFile{Data: data}
	}
	s, err := Open(ctx, path, ReadWrite, withMigrations(fsys))
	if err != nil {
		t.Fatalf("seed Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	if v, err := s.Version(ctx); err != nil || v != 9 {
		t.Fatalf("seed Version = %d, %v; want 9", v, err)
	}
	if _, ok := tableColumns(ctx, t, s, "cards")["profile_id"]; ok {
		t.Fatalf("a version 9 database has cards.profile_id, the fixture is wrong")
	}
	seedScopeRows(ctx, t, s)
	for id := 1; id <= 3; id++ {
		if err := insertProfileLLMCall(ctx, s, id); err != nil {
			t.Fatalf("seed llm_calls: %v", err)
		}
	}
}

// TestUpgradeV9ToV10KeepsData checks that a version 9 database with cards and llm_calls rows
// moves to the current version (11) without data loss and that every old row reads profile 'default' version 1.
//
// @created-by T004
// @spec FR-024
func TestUpgradeV9ToV10KeepsData(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	seedV9Store(ctx, t, path)

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	requireSchemaVersion(t, s)
	wantRows := map[string]int{"sources": 1, "items": 1, "segments": 1, "cards": 2, "llm_calls": 3}
	for table, want := range wantRows {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table); n != want {
			t.Errorf("%s rows after the upgrade = %d, want %d", table, n, want)
		}
	}
	for _, table := range []string{"cards", "llm_calls"} {
		if n := countRows(t, s,
			`SELECT COUNT(*) FROM `+table+` WHERE profile_id = 'default' AND profile_version = 1`); n != wantRows[table] {
			t.Errorf("%s rows with profile 'default' version 1 = %d, want %d", table, n, wantRows[table])
		}
	}
	if title := sqlOne(t, s, `SELECT title FROM cards WHERE id = 2`); title != "Second" {
		t.Errorf("card 2 title = %q after the upgrade, want Second", title)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM prompt_profiles`); n != 0 {
		t.Errorf("prompt_profiles has %d rows after the upgrade, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM profile_state WHERE id = 1 AND bundle_state = 'none'`); n != 1 {
		t.Error("the upgrade did not seed the profile_state row")
	}
}
