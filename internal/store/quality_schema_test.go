package store

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// qualityOrphanUID is a uid that no card has, used for rows keyed on card_uid.
const qualityOrphanUID = "01K0000000000000000000ORPH"

// sqlOne reads one string value, or fails the test.
func sqlOne(t *testing.T, s *Store, query string, args ...any) string {
	t.Helper()
	var v string
	if err := s.db.QueryRowContext(t.Context(), query, args...).Scan(&v); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return v
}

// tableSQL returns the CREATE statement of a table or index, or "" when it is missing.
func tableSQL(t *testing.T, s *Store, name string) string {
	t.Helper()
	var v string
	err := s.db.QueryRowContext(t.Context(),
		`SELECT COALESCE(sql, '') FROM sqlite_master WHERE name = ?`, name).Scan(&v)
	if err != nil {
		return ""
	}
	return v
}

// TestQualityMigrationSchemaVersion checks that migration 0007 moves the schema to
// the current version and creates the five tables.
//
// @created-by T003
// @spec FR-029
func TestQualityMigrationSchemaVersion(t *testing.T) {
	s := openProjectsStore(t)
	requireSchemaVersion(t, s)
	for _, table := range []string{
		"card_feedback", "card_feedback_counts", "card_usage", "card_quality", "quality_state",
	} {
		if tableSQL(t, s, table) == "" {
			t.Errorf("table %s does not exist", table)
		}
	}
}

// TestQualityTableColumns checks the columns of the new tables against data-model.md.
//
// @created-by T003
// @spec FR-029
func TestQualityTableColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	want := map[string]map[string]columnInfo{
		"card_feedback": {
			"id": {typ: "INTEGER"}, "card_uid": {typ: "TEXT", notNull: true},
			"verdict": {typ: "TEXT", notNull: true}, "reason": {typ: "TEXT", notNull: true},
			"source": {typ: "TEXT", notNull: true}, "client": {typ: "TEXT", notNull: true},
			"created_at": {typ: "TEXT", notNull: true},
		},
		"card_feedback_counts": {
			"card_uid": {typ: "TEXT"}, "useful": {typ: "INTEGER", notNull: true},
			"wrong": {typ: "INTEGER", notNull: true}, "last_at": {typ: "TEXT", notNull: true},
		},
		"card_usage": {
			"card_uid": {typ: "TEXT"}, "returns": {typ: "INTEGER", notNull: true},
			"opens": {typ: "INTEGER", notNull: true}, "last_used_at": {typ: "TEXT", notNull: true},
		},
		"card_quality": {
			"card_id": {typ: "INTEGER"}, "thin": {typ: "INTEGER", notNull: true},
			"thin_reason": {typ: "TEXT", notNull: true}, "dup_group": {typ: "INTEGER"},
			"dup_score": {typ: "INTEGER"},
		},
		"quality_state": {
			"id": {typ: "INTEGER"}, "built_at": {typ: "TEXT"}, "cards_checked": {typ: "INTEGER", notNull: true},
			"duration_ms": {typ: "INTEGER", notNull: true}, "status": {typ: "TEXT", notNull: true},
			"error_class": {typ: "TEXT", notNull: true},
		},
	}
	for table, cols := range want {
		got := tableColumns(ctx, t, s, table)
		for name, w := range cols {
			g, ok := got[name]
			if !ok {
				t.Errorf("%s.%s is missing", table, name)
				continue
			}
			if !strings.EqualFold(g.typ, w.typ) {
				t.Errorf("%s.%s type = %q, want %q", table, name, g.typ, w.typ)
			}
			// A PRIMARY KEY column may report notnull = 0, so only the NOT NULL columns are checked.
			if w.notNull && !g.notNull {
				t.Errorf("%s.%s is nullable, want NOT NULL", table, name)
			}
		}
		if len(got) != len(cols) {
			t.Errorf("%s has %d columns, want %d", table, len(got), len(cols))
		}
	}
}

// TestQualityStateSeedRow checks the single seeded quality_state row.
//
// @created-by T003
// @spec FR-029
func TestQualityStateSeedRow(t *testing.T) {
	s := openProjectsStore(t)
	if n := countRows(t, s, `SELECT COUNT(*) FROM quality_state`); n != 1 {
		t.Fatalf("quality_state rows = %d, want 1", n)
	}
	if st := sqlOne(t, s, `SELECT status FROM quality_state WHERE id = 1`); st != "never" {
		t.Errorf("status = %q, want never", st)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM quality_state WHERE built_at IS NULL`); n != 1 {
		t.Errorf("built_at must be NULL before the first build")
	}
	if err := execSQL(t.Context(), s, `INSERT INTO quality_state(id) VALUES (2)`); err == nil {
		t.Error("a second quality_state row (id = 2) was accepted, want a CHECK failure")
	}
}

// TestQualityCheckConstraints checks the verdict and source CHECK constraints.
//
// @created-by T003
// @spec FR-029
func TestQualityCheckConstraints(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	const ins = `INSERT INTO card_feedback(card_uid, verdict, source, created_at)
		VALUES (?, ?, ?, '2026-03-01T00:00:00Z')`
	for _, v := range []struct{ verdict, source string }{{"useful", "agent"}, {"wrong", "user"}} {
		if err := execSQL(ctx, s, ins, qualityOrphanUID, v.verdict, v.source); err != nil {
			t.Errorf("insert %+v: %v", v, err)
		}
	}
	for _, v := range []struct{ verdict, source string }{{"bad", "agent"}, {"useful", "bot"}} {
		if err := execSQL(ctx, s, ins, qualityOrphanUID, v.verdict, v.source); err == nil {
			t.Errorf("insert %+v was accepted, want a CHECK failure", v)
		}
	}
	// A card_quality row for a card id that does not exist breaks the foreign key.
	if err := execSQL(ctx, s,
		`INSERT INTO card_quality(card_id, thin, thin_reason) VALUES (999999, 0, '')`); err == nil {
		t.Error("card_quality row without a card was accepted, want a foreign key failure")
	}
	// No foreign key on the uid tables: an orphan uid is accepted.
	if err := execSQL(ctx, s,
		`INSERT INTO card_usage(card_uid, returns, opens, last_used_at) VALUES (?, 1, 0, '2026-03-01T00:00:00Z')`,
		qualityOrphanUID); err != nil {
		t.Errorf("card_usage with an unknown uid: %v (the uid tables have no foreign key)", err)
	}
	if err := execSQL(ctx, s,
		`INSERT INTO card_feedback_counts(card_uid, useful, wrong, last_at) VALUES (?, 1, 0, '2026-03-01T00:00:00Z')`,
		qualityOrphanUID); err != nil {
		t.Errorf("card_feedback_counts with an unknown uid: %v", err)
	}
}

// TestQualityForeignKeys checks the keys: the uid tables have no foreign key and
// card_quality cascades on cards(id).
//
// @created-by T003
// @spec FR-029
func TestQualityForeignKeys(t *testing.T) {
	s := openProjectsStore(t)
	for _, table := range []string{"card_feedback", "card_feedback_counts", "card_usage"} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM pragma_foreign_key_list('`+table+`')`); n != 0 {
			t.Errorf("%s has %d foreign keys, want none", table, n)
		}
	}
	var table, onDelete string
	err := s.db.QueryRowContext(t.Context(),
		`SELECT "table", on_delete FROM pragma_foreign_key_list('card_quality')`).Scan(&table, &onDelete)
	if err != nil {
		t.Fatalf("card_quality foreign key: %v", err)
	}
	if table != "cards" || onDelete != "CASCADE" {
		t.Errorf("card_quality foreign key = %s ON DELETE %s, want cards ON DELETE CASCADE", table, onDelete)
	}
}

// TestQualityIndexes checks the indexes of data-model.md.
//
// @created-by T003
// @spec FR-029
func TestQualityIndexes(t *testing.T) {
	s := openProjectsStore(t)
	want := []struct {
		table string
		cols  []string
	}{
		{"card_feedback", []string{"card_uid", "created_at"}},
		{"card_feedback", []string{"card_uid", "verdict", "source", "client", "created_at"}},
		{"card_quality", []string{"dup_group"}},
	}
	for _, w := range want {
		if !hasIndex(t, s, w.table, w.cols) {
			t.Errorf("%s has no index on %v", w.table, w.cols)
		}
	}
}

// hasIndex reports whether table has an index whose columns start as cols, in order.
func hasIndex(t *testing.T, s *Store, table string, cols []string) bool {
	t.Helper()
	idx := queryNames(t, s, `SELECT name FROM pragma_index_list('`+table+`')`)
	for _, n := range idx {
		got := queryNames(t, s, `SELECT name FROM pragma_index_info('`+n+`') ORDER BY seqno`)
		if slices.Equal(got, cols) {
			return true
		}
	}
	return false
}

// queryNames runs a query that returns one text column and collects the values.
func queryNames(t *testing.T, s *Store, query string) []string {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", query, err)
	}
	return out
}

// TestQualitySettingsDefaults checks the seven settings and their defaults.
//
// @created-by T003
// @spec FR-029
func TestQualitySettingsDefaults(t *testing.T) {
	s := openProjectsStore(t)
	want := map[string]string{
		"quality.thin_chars":         "40",
		"quality.dup_threshold_pct":  "80",
		"quality.unused_days":        "30",
		"quality.worst_limit":        "20",
		"search.feedback_wrong_pct":  "30",
		"search.feedback_useful_pct": "120",
		"feedback.reason_max":        "500",
	}
	for key, def := range want {
		var got string
		err := s.db.QueryRowContext(t.Context(), `SELECT value FROM settings WHERE key = ?`, key).Scan(&got)
		if err != nil {
			t.Errorf("setting %s: %v", key, err)
			continue
		}
		if got != def {
			t.Errorf("setting %s = %q, want %q", key, got, def)
		}
	}
}

// seedQualityRows adds quality, mark, counter and usage rows for one card.
func seedQualityRows(t *testing.T, s *Store, cardID int64, uid string) {
	t.Helper()
	ctx := t.Context()
	steps := []struct {
		q    string
		args []any
	}{
		{
			`INSERT INTO card_quality(card_id, thin, thin_reason, dup_group, dup_score) VALUES (?, 1, 'short', ?, 90)`,
			[]any{cardID, cardID},
		},
		{`INSERT INTO card_feedback(card_uid, verdict, reason, source, client, created_at)
		  VALUES (?, 'wrong', 'outdated', 'user', 'panel', '2026-03-01T00:00:00Z')`, []any{uid}},
		{
			`INSERT INTO card_feedback_counts(card_uid, useful, wrong, last_at) VALUES (?, 2, 1, '2026-03-01T00:00:00Z')`,
			[]any{uid},
		},
		{
			`INSERT INTO card_usage(card_uid, returns, opens, last_used_at) VALUES (?, 5, 3, '2026-03-02T00:00:00Z')`,
			[]any{uid},
		},
	}
	for _, st := range steps {
		if err := execSQL(ctx, s, st.q, st.args...); err != nil {
			t.Fatalf("seed %q: %v", st.q, err)
		}
	}
}

// TestDeleteCardCascadesQuality checks that Store.DeleteCard removes the card_quality
// row (ON DELETE CASCADE) and leaves the uid rows as orphans for the next build.
//
// @created-by T003
// @spec FR-029
func TestDeleteCardCascadesQuality(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	id, err := s.CreateCard(ctx, validCard(itemID))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	uid := sqlOne(t, s, `SELECT uid FROM cards WHERE id = ?`, id)
	seedQualityRows(t, s, id, uid)

	if err := s.DeleteCard(ctx, id); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_quality WHERE card_id = ?`, id); n != 0 {
		t.Errorf("card_quality rows after DeleteCard = %d, want 0", n)
	}
	for _, table := range []string{"card_feedback", "card_feedback_counts", "card_usage"} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table+` WHERE card_uid = ?`, uid); n != 1 {
			t.Errorf("%s orphan rows after DeleteCard = %d, want 1 (the next build removes them)", table, n)
		}
	}
}

// TestApplyImportTombstoneCascadesQuality checks that a tombstone removes the
// card_quality row of the deleted foreign card.
//
// @created-by T003
// @spec FR-029
func TestApplyImportTombstoneCascadesQuality(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	if _, err := s.ApplyImport(ctx, importBatch("alpha")); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM cards WHERE uid = ?`, importUID(1)).Scan(&id); err != nil {
		t.Fatalf("find card: %v", err)
	}
	seedQualityRows(t, s, id, importUID(1))

	if _, err := s.ApplyImport(ctx, tombstoneBatch(importUID(1))); err != nil {
		t.Fatalf("ApplyImport with a tombstone: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_quality WHERE card_id = ?`, id); n != 0 {
		t.Errorf("card_quality rows after the tombstone = %d, want 0", n)
	}
}

// TestApplyCardResultKeepsMarksAndUsage checks that a batch re-process (new card ids,
// same uids) keeps the marks, the counters and the usage of the cards (FR-029).
//
// @created-by T003
// @spec FR-029
func TestApplyCardResultKeepsMarksAndUsage(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "keepmarks", nil)

	first, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("Marked one", ""), answerCard("Marked two", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	})
	if err != nil {
		t.Fatalf("first ApplyCardResult: %v", err)
	}
	uids := make([]string, len(first))
	for i, id := range first {
		uids[i] = sqlOne(t, s, `SELECT uid FROM cards WHERE id = ?`, id)
		seedQualityRows(t, s, id, uids[i])
	}

	if err := execSQL(ctx, s, `UPDATE segments SET status = 'processing' WHERE batch_id = ?`, b.ID); err != nil {
		t.Fatalf("reset status: %v", err)
	}
	second, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("Marked one", ""), answerCard("Marked two", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	})
	if err != nil {
		t.Fatalf("second ApplyCardResult: %v", err)
	}
	// The cards table has no AUTOINCREMENT, so SQLite may reuse the ids of the deleted
	// cards. The marks are keyed on uid, so they must survive either way.
	for i, uid := range uids {
		if got := sqlOne(t, s, `SELECT uid FROM cards WHERE id = ?`, second[i]); got != uid {
			t.Errorf("card %d uid = %s after the re-process, want %s", i, got, uid)
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM card_feedback WHERE card_uid = ?`, uid); n != 1 {
			t.Errorf("marks of %s = %d, want 1", uid, n)
		}
		if n := countRows(t, s,
			`SELECT COUNT(*) FROM card_feedback_counts WHERE card_uid = ? AND useful = 2 AND wrong = 1`, uid); n != 1 {
			t.Errorf("counters of %s changed by the re-process", uid)
		}
		if n := countRows(t, s,
			`SELECT COUNT(*) FROM card_usage WHERE card_uid = ? AND returns = 5 AND opens = 3`, uid); n != 1 {
			t.Errorf("usage of %s changed by the re-process", uid)
		}
		// The marks still join the new card by uid.
		if n := countRows(t, s,
			`SELECT COUNT(*) FROM card_feedback f JOIN cards c ON c.uid = f.card_uid WHERE c.id = ?`,
			second[i]); n != 1 {
			t.Errorf("the marks of %s do not join the new card %d", uid, second[i])
		}
	}
}

// leakyFieldWords are the field-name parts that feedback or usage data would use.
var leakyFieldWords = []string{"feedback", "usage", "useful", "wrong", "verdict", "returns", "opens", "quality"}

// leakyFields returns the field names of t that look like feedback or usage data.
func leakyFields(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		name := strings.ToLower(t.Field(i).Name)
		for _, w := range leakyFieldWords {
			if strings.Contains(name, w) {
				out = append(out, t.Field(i).Name)
			}
		}
	}
	return out
}

// TestExportAndExchangeCarryNoFeedback checks that the data behind the Obsidian
// export snapshot and the exchange notes holds no feedback or usage field, and
// that marks change nothing in the snapshot (FR-030). Marks and usage stay local.
//
// @created-by T003
// @spec FR-030
func TestExportAndExchangeCarryNoFeedback(t *testing.T) {
	ctx := t.Context()
	// The types that the Obsidian export and the exchange notes are built from.
	for _, typ := range []reflect.Type{
		reflect.TypeOf(Card{}), reflect.TypeOf(ExportCard{}), reflect.TypeOf(ExportSnapshot{}),
		reflect.TypeOf(ImportCard{}),
	} {
		if bad := leakyFields(typ); len(bad) > 0 {
			t.Errorf("%s has feedback or usage fields: %v", typ.Name(), bad)
		}
	}

	s, itemID := openCardsStore(t)
	id, err := s.CreateCard(ctx, validCard(itemID))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	before, err := s.ExportSnapshot(ctx)
	if err != nil {
		t.Fatalf("ExportSnapshot before: %v", err)
	}
	uid := sqlOne(t, s, `SELECT uid FROM cards WHERE id = ?`, id)
	seedQualityRows(t, s, id, uid)
	after, err := s.ExportSnapshot(ctx)
	if err != nil {
		t.Fatalf("ExportSnapshot after: %v", err)
	}
	if len(before.Cards) != 1 || !reflect.DeepEqual(before, after) {
		t.Errorf("snapshot changed after marks and usage:\nbefore %+v\nafter  %+v", before, after)
	}
}
