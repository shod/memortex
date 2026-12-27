package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

// seedV2Store creates a store at version 2 (real migrations 0001 and 0002) with
// one source, one session item with segments and one overridden setting.
func seedV2Store(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_collector.sql"} {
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
	if v, err := s.Version(ctx); err != nil || v != 2 {
		t.Fatalf("seed Version = %d, %v; want 2", v, err)
	}
	srcID, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "cc", Enabled: true})
	if err != nil {
		t.Fatalf("seed UpsertSource: %v", err)
	}
	if _, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/a.jsonl", "sess-1", 1, 2)); err != nil {
		t.Fatalf("seed ApplyFileUpdate: %v", err)
	}
	// An existing value must survive the upgrade (INSERT OR IGNORE).
	if err := s.SetSetting(ctx, "llm.timeout_s", "600"); err != nil {
		t.Fatalf("seed SetSetting: %v", err)
	}
}

// execSQL runs one statement on the store connection and returns its error.
func execSQL(ctx context.Context, s *Store, query string, args ...any) error {
	_, err := s.db.ExecContext(ctx, query, args...)
	return err
}

// columnInfo holds one row of PRAGMA table_info.
type columnInfo struct {
	typ     string
	notNull bool
}

// tableColumns returns PRAGMA table_info of a table by column name.
func tableColumns(ctx context.Context, t *testing.T, s *Store, table string) map[string]columnInfo {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]columnInfo{}
	for rows.Next() {
		var (
			cid, notNull, pk int
			name, typ        string
			dflt             sql.NullString
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info: %v", err)
		}
		out[name] = columnInfo{typ: typ, notNull: notNull != 0}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

// insertLLMCall inserts a minimal llm_calls row with the given outcome.
func insertLLMCall(ctx context.Context, s *Store, outcome string) error {
	return execSQL(ctx, s, `INSERT INTO llm_calls
		(batch_id, attempt, provider, model, prompt_version, outcome, started_at, ended_at, budget_day)
		VALUES (7, 1, 'claude-cli', 'haiku', 1, ?,
		        '2026-11-05T10:00:00Z', '2026-11-05T10:00:05Z', '2026-11-05')`, outcome)
}

// TestLLMCallsColumnsAndDefaults checks the columns of llm_calls and the defaults
// part, cards, tokens, cost_usd and cost_reported.
//
// @created-by T005
func TestLLMCallsColumnsAndDefaults(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	cols := tableColumns(ctx, t, s, "llm_calls")
	wantCols := map[string]columnInfo{
		"id": {"INTEGER", false}, "batch_id": {"INTEGER", true}, "item_id": {"INTEGER", false},
		"part": {"INTEGER", true}, "attempt": {"INTEGER", true}, "provider": {"TEXT", true},
		"model": {"TEXT", true}, "prompt_version": {"INTEGER", true}, "outcome": {"TEXT", true},
		"cards": {"INTEGER", true}, "tokens_in": {"INTEGER", true}, "tokens_out": {"INTEGER", true},
		"cost_usd": {"REAL", true}, "cost_reported": {"INTEGER", true}, "error": {"TEXT", false},
		"started_at": {"TEXT", true}, "ended_at": {"TEXT", true}, "budget_day": {"TEXT", true},
	}
	for name, want := range wantCols {
		got, ok := cols[name]
		if !ok {
			t.Errorf("llm_calls.%s is missing", name)
			continue
		}
		if got.typ != want.typ || (want.notNull && !got.notNull) {
			t.Errorf("llm_calls.%s = %s notNull=%v; want %s notNull=%v",
				name, got.typ, got.notNull, want.typ, want.notNull)
		}
	}

	if err := insertLLMCall(ctx, s, "cards"); err != nil {
		t.Fatalf("insert llm_calls with defaults: %v", err)
	}
	var part, cards, tin, tout, reported int
	var cost float64
	if err := s.db.QueryRowContext(ctx,
		`SELECT part, cards, tokens_in, tokens_out, cost_usd, cost_reported FROM llm_calls`,
	).Scan(&part, &cards, &tin, &tout, &cost, &reported); err != nil {
		t.Fatalf("read defaults: %v", err)
	}
	if part != 0 || cards != 0 || tin != 0 || tout != 0 || cost != 0 || reported != 0 {
		t.Errorf("defaults = part %d cards %d in %d out %d cost %v reported %d; want all 0",
			part, cards, tin, tout, cost, reported)
	}
}

// TestLLMCallsOutcomeCheck checks that outcome accepts the five values only.
//
// @created-by T005
func TestLLMCallsOutcomeCheck(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	for _, ok := range []string{"cards", "skip", "invalid", "error", "limit"} {
		if err := insertLLMCall(ctx, s, ok); err != nil {
			t.Errorf("outcome %q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "done", "CARDS"} {
		if err := insertLLMCall(ctx, s, bad); err == nil {
			t.Errorf("outcome %q accepted; want a CHECK error", bad)
		}
	}
}

// TestLLMCallsItemSetNullOnDelete checks that deleting an item keeps the call row.
//
// @created-by T005
func TestLLMCallsItemSetNullOnDelete(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)
	res, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/a.jsonl", "sess-1", 1))
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if err := insertLLMCall(ctx, s, "skip"); err != nil {
		t.Fatalf("insert llm_calls: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE llm_calls SET item_id = ?`, res.ItemID); err != nil {
		t.Fatalf("set item_id: %v", err)
	}
	if err := execSQL(ctx, s, `DELETE FROM items WHERE id = ?`, res.ItemID); err != nil {
		t.Fatalf("delete item: %v", err)
	}
	var item sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT item_id FROM llm_calls`).Scan(&item); err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	if item.Valid {
		t.Errorf("item_id = %d; want NULL after the item is deleted", item.Int64)
	}
}

// TestCarderStateAcceptsOnlyIDOne checks the single-row rule of carder_state.
//
// @created-by T005
func TestCarderStateAcceptsOnlyIDOne(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	insert := func(id int) error {
		return execSQL(ctx, s,
			`INSERT INTO carder_state(id, state, updated_at) VALUES (?, 'idle', '2026-11-05T10:00:00Z')`, id)
	}
	if err := insert(1); err != nil {
		t.Fatalf("insert id=1: %v", err)
	}
	if err := insert(2); err == nil {
		t.Error("insert id=2 accepted; want a CHECK error")
	}
	if err := insert(1); err == nil {
		t.Error("second row with id=1 accepted; want a primary key error")
	}
}

// TestLLMSettingsSeeded checks the three new settings of a fresh database.
//
// @created-by T005
func TestLLMSettingsSeeded(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	want := map[string]string{
		"llm.timeout_s":              "300",
		"llm.price_in_usd_per_mtok":  "0.10",
		"llm.price_out_usd_per_mtok": "0.50",
	}
	for key, val := range want {
		got, ok, err := s.GetSetting(ctx, key)
		if err != nil || !ok {
			t.Errorf("GetSetting(%s) = %q, %v, %v; want it to exist", key, got, ok, err)
			continue
		}
		if got != val {
			t.Errorf("setting %s = %q; want %q", key, got, val)
		}
	}
}

// TestUpgradeV2ToV3KeepsData checks that a v2 database with data moves to v3
// without loss and that an existing setting value is not overwritten.
//
// @created-by T005
func TestUpgradeV2ToV3KeepsData(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	seedV2Store(ctx, t, path)

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if v, err := s.Version(ctx); err != nil || v != SchemaVersion {
		t.Errorf("Version = %d, %v; want %d", v, err, SchemaVersion)
	}
	if n := countRows(t, s, `SELECT count(*) FROM sources WHERE name = 'cc'`); n != 1 {
		t.Errorf("sources kept = %d; want 1", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM items WHERE external_id = 'sess-1'`); n != 1 {
		t.Errorf("items kept = %d; want 1", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM segments`); n != 2 {
		t.Errorf("segments kept = %d; want 2", n)
	}
	for _, table := range []string{"llm_calls", "carder_state"} {
		if n := countRows(t, s, `SELECT count(*) FROM sqlite_master WHERE name = ?`, table); n != 1 {
			t.Errorf("table %s missing after upgrade", table)
		}
	}
	if got, _, _ := s.GetSetting(ctx, "llm.timeout_s"); got != "600" {
		t.Errorf("llm.timeout_s = %q; want the existing 600 kept", got)
	}
	if got, _, _ := s.GetSetting(ctx, "llm.price_in_usd_per_mtok"); got != "0.10" {
		t.Errorf("llm.price_in_usd_per_mtok = %q; want 0.10", got)
	}
}

// TestSetCarderStateUpserts checks that SetCarderState writes the one row and a
// second call replaces it, including the optional fields; only exhausted_day is kept.
//
// @created-by T031
// @spec FR-025
func TestSetCarderStateUpserts(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	resume := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	first := CarderState{
		State: "paused_limit", Reason: "provider limit", ResumeAt: &resume,
		Provider: "claude-cli", Model: "haiku", ExhaustedDay: "2026-11-05",
		UpdatedAt: resume.Add(-time.Hour),
	}
	if err := s.SetCarderState(ctx, first); err != nil {
		t.Fatalf("SetCarderState first: %v", err)
	}
	got, err := s.CarderStatus(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	st := got.State
	if st.State != "paused_limit" || st.Reason != "provider limit" || st.Provider != "claude-cli" ||
		st.Model != "haiku" || st.ExhaustedDay != "2026-11-05" {
		t.Errorf("state = %+v, want the first state", st)
	}
	if st.ResumeAt == nil || !st.ResumeAt.Equal(resume) || !st.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("times = resume %v updated %v, want %v / %v", st.ResumeAt, st.UpdatedAt, resume, first.UpdatedAt)
	}

	if err := s.SetCarderState(ctx, CarderState{State: "idle", UpdatedAt: resume}); err != nil {
		t.Fatalf("SetCarderState second: %v", err)
	}
	got, err = s.CarderStatus(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	if st := got.State; st.State != "idle" || st.Reason != "" || st.ResumeAt != nil || st.Provider != "" || st.Model != "" || st.ExhaustedDay != "2026-11-05" {
		t.Errorf("state = %+v, want idle with the optional fields cleared and exhausted_day kept (T033)", st)
	}
	if n := tableCount(ctx, t, s, "carder_state"); n != 1 {
		t.Errorf("carder_state rows = %d, want 1", n)
	}
}

// TestSetCarderStateReadOnly checks that a read-only store refuses the write.
//
// @created-by T031
// @spec FR-025
func TestSetCarderStateReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly
	if err := s.SetCarderState(t.Context(), CarderState{State: "idle"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("SetCarderState err = %v, want ErrReadOnly", err)
	}
}

// TestCarderStatusEmpty checks that an empty database reports idle and zero counts.
//
// @created-by T031
// @spec FR-025
func TestCarderStatusEmpty(t *testing.T) {
	s := openProjectsStore(t)
	got, err := s.CarderStatus(t.Context(), "2026-11-05")
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	if got.State.State != "idle" || got.Queue != (QueueCounts{}) || got.Today != (BudgetDay{}) {
		t.Errorf("status = %+v, want idle and zero counts", got)
	}
}

// TestCarderStatusCountsQueue checks the counts per status and that failed_final
// counts only failed segments without a next attempt.
//
// @created-by T031
// @spec FR-025
func TestCarderStatusCountsQueue(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	seedQueueItem(ctx, t, s, src, "counts",
		queueSeg{status: "pending", endMin: 1}, queueSeg{status: "pending", endMin: 2},
		queueSeg{status: "processing", endMin: 3}, queueSeg{status: "carded", endMin: 4},
		queueSeg{status: "failed", endMin: 5}, queueSeg{status: "failed", endMin: 6})
	next := formatTime(collectorBase.Add(time.Hour))
	if err := execSQL(ctx, s,
		`UPDATE segments SET next_attempt_at = ? WHERE status = 'failed' AND seq = 5`, next); err != nil {
		t.Fatalf("set next attempt: %v", err)
	}
	call := okCall(Batch{ID: 1}, "cards", 3)
	if err := s.FailBatch(ctx, BatchFailure{BatchID: 999, Calls: []LLMCall{call}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FailBatch of a missing batch: err = %v, want ErrNotFound", err)
	}

	got, err := s.CarderStatus(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	want := QueueCounts{Pending: 2, Processing: 1, Failed: 2, FailedFinal: 1}
	if got.Queue != want {
		t.Errorf("queue = %+v, want %+v", got.Queue, want)
	}
	if got.Today != (BudgetDay{}) {
		t.Errorf("today = %+v, want zero: the missing batch must not write llm_calls", got.Today)
	}
}

// TestCarderStatusReadOnlyAndUsage checks that CarderStatus works on a read-only
// store and adds the usage of the given budget day.
//
// @created-by T031
// @spec FR-025
func TestCarderStatusReadOnlyAndUsage(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	src := seedQueueSource(ctx, t, rw, "personal")
	_, b := processingBatch(ctx, t, rw, src, "usage", nil)
	if err := rw.FailBatch(ctx, BatchFailure{
		BatchID: b.ID, Error: "x", Calls: []LLMCall{okCall(b, "cards", 2), okCall(b, "error", 0)},
	}); err != nil {
		t.Fatalf("FailBatch: %v", err)
	}
	if err := rw.SetCarderState(ctx, CarderState{State: "working", UpdatedAt: collectorBase}); err != nil {
		t.Fatalf("SetCarderState: %v", err)
	}

	ro := openRuntimeReadOnly(t, path)
	got, err := ro.CarderStatus(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("CarderStatus on read-only store: %v", err)
	}
	if got.State.State != "working" {
		t.Errorf("state = %q, want working", got.State.State)
	}
	if got.Queue.Failed != 2 || got.Queue.FailedFinal != 2 {
		t.Errorf("queue = %+v, want 2 failed and 2 failed_final", got.Queue)
	}
	if got.Today.Cards != 2 || got.Today.Calls != 2 {
		t.Errorf("today = %+v, want 2 cards and 2 calls", got.Today)
	}
	if other, err := ro.CarderStatus(ctx, "2026-11-06"); err != nil || other.Today != (BudgetDay{}) {
		t.Errorf("other day = %+v, %v; want zero usage", other.Today, err)
	}
}

// TestBudgetUsageSumsOneDay checks that BudgetUsage sums cards and cost and counts
// the calls of one budget day, with skip, invalid and error rows, and ignores
// other days.
//
// @created-by T033
// @spec FR-019
func TestBudgetUsageSumsOneDay(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	rows := []struct {
		outcome string
		cards   int
		cost    float64
		day     string
	}{
		{"cards", 2, 0.10, "2026-11-05"},
		{"cards", 1, 0.20, "2026-11-05"},
		{"skip", 0, 0.05, "2026-11-05"},
		{"invalid", 0, 0.02, "2026-11-05"},
		{"error", 0, 0.01, "2026-11-05"},
		{"cards", 5, 1.00, "2026-11-04"},
	}
	for _, r := range rows {
		if err := execSQL(ctx, s, `INSERT INTO llm_calls
			(batch_id, attempt, provider, model, prompt_version, outcome, cards, cost_usd,
			 started_at, ended_at, budget_day)
			VALUES (7, 1, 'claude-cli', 'haiku', 1, ?, ?, ?,
			        '2026-11-05T10:00:00Z', '2026-11-05T10:00:05Z', ?)`,
			r.outcome, r.cards, r.cost, r.day); err != nil {
			t.Fatalf("insert %s: %v", r.outcome, err)
		}
	}

	got, err := s.BudgetUsage(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("BudgetUsage: %v", err)
	}
	if got.Cards != 3 || got.Calls != 5 || math.Abs(got.CostUSD-0.38) > 1e-9 {
		t.Errorf("usage = %+v, want 3 cards, 5 calls, $0.38", got)
	}
	if empty, err := s.BudgetUsage(ctx, "2026-11-06"); err != nil || empty != (BudgetDay{}) {
		t.Errorf("empty day = %+v, %v; want zero usage", empty, err)
	}
}

// insertContradictionCost writes one contradiction_calls row with the given cost and day.
//
// @created-by T007
// @spec FR-013
func insertContradictionCost(t *testing.T, s *Store, day string, cost float64) {
	t.Helper()
	err := execSQL(t.Context(), s, `INSERT INTO contradiction_calls
		(older_uid, newer_uid, attempt, provider, model, prompt_version, cost_usd, outcome,
		 started_at, ended_at, budget_day)
		VALUES ('old', 'new', 1, 'claude-cli', 'haiku', 1, ?, 'verdict',
		        '2026-11-05T10:00:00Z', '2026-11-05T10:00:05Z', ?)`, cost, day)
	if err != nil {
		t.Fatalf("insert contradiction call: %v", err)
	}
}

// TestBudgetUsageAddsContradictionCost checks that the day cost includes the cost of the
// contradiction calls, while the card and call counts stay the same.
//
// @created-by T007
// @spec FR-007
// @spec FR-013
func TestBudgetUsageAddsContradictionCost(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if err := execSQL(ctx, s, `INSERT INTO llm_calls
		(batch_id, attempt, provider, model, prompt_version, outcome, cards, cost_usd,
		 started_at, ended_at, budget_day)
		VALUES (7, 1, 'claude-cli', 'haiku', 1, 'cards', 2, 0.10,
		        '2026-11-05T10:00:00Z', '2026-11-05T10:00:05Z', '2026-11-05')`); err != nil {
		t.Fatalf("insert llm call: %v", err)
	}
	insertContradictionCost(t, s, "2026-11-05", 0.03)
	insertContradictionCost(t, s, "2026-11-05", 0.02)
	insertContradictionCost(t, s, "2026-11-04", 0.50)

	got, err := s.BudgetUsage(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("BudgetUsage: %v", err)
	}
	if got.Cards != 2 || got.Calls != 1 || math.Abs(got.CostUSD-0.15) > 1e-9 {
		t.Errorf("usage = %+v, want 2 cards, 1 call, $0.15", got)
	}

	// A day with only contradiction calls still has a cost.
	only, err := s.BudgetUsage(ctx, "2026-11-04")
	if err != nil {
		t.Fatalf("BudgetUsage: %v", err)
	}
	if only.Cards != 0 || math.Abs(only.CostUSD-0.50) > 1e-9 {
		t.Errorf("contradiction-only day = %+v, want 0 cards, $0.50", only)
	}
}

// TestContradictionCostForDay checks the own cost of the detection for one budget day.
//
// @created-by T007
// @spec FR-013
func TestContradictionCostForDay(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	insertContradictionCost(t, s, "2026-11-05", 0.03)
	insertContradictionCost(t, s, "2026-11-05", 0.02)
	insertContradictionCost(t, s, "2026-11-04", 0.50)

	got, err := s.ContradictionCostForDay(ctx, "2026-11-05")
	if err != nil || math.Abs(got-0.05) > 1e-9 {
		t.Errorf("cost = %v, %v; want 0.05", got, err)
	}
	if empty, err := s.ContradictionCostForDay(ctx, "2026-11-06"); err != nil || empty != 0 {
		t.Errorf("empty day = %v, %v; want 0", empty, err)
	}
}

// TestCostSummaryAddsContradictionCost checks that today, the month and the day list
// include the cost of the contradiction calls, and that the card counts stay the same.
//
// @created-by T007
// @spec FR-007
// @spec FR-013
func TestCostSummaryAddsContradictionCost(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if err := execSQL(ctx, s, `INSERT INTO llm_calls
		(batch_id, attempt, provider, model, prompt_version, outcome, cards, cost_usd,
		 started_at, ended_at, budget_day)
		VALUES (7, 1, 'claude-cli', 'haiku', 1, 'cards', 3, 0.10,
		        '2026-11-08T10:00:00Z', '2026-11-08T10:00:05Z', '2026-11-08')`); err != nil {
		t.Fatalf("insert llm call: %v", err)
	}
	insertContradictionCost(t, s, "2026-11-08", 0.04)
	insertContradictionCost(t, s, "2026-11-03", 0.06) // contradiction-only day, inside the month
	insertContradictionCost(t, s, "2026-10-20", 9.00) // before the month, inside the 30 days

	got, err := s.CostSummary(ctx, "2026-11-08", "2026-11-01", 30)
	if err != nil {
		t.Fatalf("CostSummary: %v", err)
	}
	if got.Today.Cards != 3 || math.Abs(got.Today.USD-0.14) > 1e-9 {
		t.Errorf("today = %+v, want 3 cards, $0.14", got.Today)
	}
	if got.Month.Cards != 3 || math.Abs(got.Month.USD-0.20) > 1e-9 {
		t.Errorf("month = %+v, want 3 cards, $0.20", got.Month)
	}
	byDay := map[string]CostDay{}
	for _, d := range got.Days {
		byDay[d.Day] = d
	}
	if d := byDay["2026-11-03"]; d.Cards != 0 || math.Abs(d.USD-0.06) > 1e-9 {
		t.Errorf("2026-11-03 = %+v, want 0 cards, $0.06", d)
	}
	if d := byDay["2026-10-20"]; math.Abs(d.USD-9.00) > 1e-9 {
		t.Errorf("2026-10-20 = %+v, want $9.00", d)
	}
}

// TestSetCarderStateKeepsExhaustedDay checks that a later state write with an empty
// ExhaustedDay keeps the stored value, so the budget.exhausted guard survives
// idle and working writes.
//
// @created-by T033
// @spec FR-019
func TestSetCarderStateKeepsExhaustedDay(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	at := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	if err := s.SetCarderState(ctx, CarderState{
		State: "paused_budget", Reason: "daily card limit reached (3)", ExhaustedDay: "2026-11-05", UpdatedAt: at,
	}); err != nil {
		t.Fatalf("SetCarderState paused: %v", err)
	}
	for _, state := range []string{"working", "idle"} {
		if err := s.SetCarderState(ctx, CarderState{State: state, UpdatedAt: at.Add(time.Hour)}); err != nil {
			t.Fatalf("SetCarderState %s: %v", state, err)
		}
		got, err := s.CarderStatus(ctx, "2026-11-05")
		if err != nil {
			t.Fatalf("CarderStatus: %v", err)
		}
		if got.State.State != state || got.State.ExhaustedDay != "2026-11-05" {
			t.Errorf("after %s: state = %+v, want exhausted_day 2026-11-05 kept", state, got.State)
		}
	}
	// A new non-empty value still replaces the stored one.
	if err := s.SetCarderState(ctx, CarderState{State: "paused_budget", ExhaustedDay: "2026-11-06", UpdatedAt: at}); err != nil {
		t.Fatalf("SetCarderState next day: %v", err)
	}
	if got, _ := s.CarderStatus(ctx, "2026-11-06"); got.State.ExhaustedDay != "2026-11-06" {
		t.Errorf("exhausted_day = %q, want 2026-11-06", got.State.ExhaustedDay)
	}
}
