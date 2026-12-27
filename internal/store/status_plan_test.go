package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// queryPlan returns the EXPLAIN QUERY PLAN lines of a query.
func queryPlan(t *testing.T, s *Store, query string, args ...any) string {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), qualitySQL("EXPLAIN QUERY PLAN ", query), args...)
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var lines []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		lines = append(lines, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read plan: %v", err)
	}
	return strings.Join(lines, "\n")
}

// TestStatusQueryPlans checks that the queries of GET /status and GET /projects use the indexes
// that keep them fast on a large database (issue #115). A time limit alone does not show a bad
// plan on a small fixture, and the plan check also runs in CI.
//
// @spec FR-004
func TestStatusQueryPlans(t *testing.T) {
	s, _ := openRuntimeStore(t)
	const bySource = "x USING COVERING INDEX idx_sync_runs_source_finished (source_id=?"
	const cardCounts = "USING COVERING INDEX idx_cards_counts"
	tests := []struct {
		name  string
		query string
		args  []any
		want  string
	}{
		{"last syncs", lastSyncsSQL, nil, bySource},
		{"last sync runs", lastSyncRunsSQL, nil, bySource},
		{"projects with cards", projectsWithCardsSQL, []any{defaultNamespace}, "idx_cards_project (project_id=?)"},
		{"status view", statusSQL, nil, "SCAN cards " + cardCounts},
		{"cards by scope", cardCountsByScopeSQL, nil, "SCAN cards " + cardCounts},
		{"quality counts", qualityCountsSQL(""), []any{unusedCutoff(1)}, "c " + cardCounts},
		{"quality groups", qualityGroupsSQL(""), nil, "c " + cardCounts},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if plan := queryPlan(t, s, tt.query, tt.args...); !strings.Contains(plan, tt.want) {
				t.Errorf("plan has no %q:\n%s", tt.want, plan)
			}
		})
	}
}

// TestLastSyncsSameFinishTime checks that the run with the highest id wins when two runs of a
// source have the same finish time, and that the start order does not matter.
//
// @spec FR-004, FR-016
func TestLastSyncsSameFinishTime(t *testing.T) {
	ctx := t.Context()
	s, _ := openRuntimeStore(t)
	src := runtimeSource(t, s, "a")
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	finishRun(t, s, src, "ok", at.Add(-time.Hour))
	finishRun(t, s, src, "failed", at)
	finishRun(t, s, src, "partial", at)
	finishRun(t, s, src, "ok", at.Add(-time.Minute)) // the newest id, but an older finish time

	syncs, err := s.LastSyncs(ctx)
	if err != nil {
		t.Fatalf("LastSyncs: %v", err)
	}
	if got := syncs[src]; got.Status != "partial" || !got.FinishedAt.Equal(at) {
		t.Errorf("LastSyncs = %+v, want partial at %v", got, at)
	}
	runs, err := s.LastSyncRuns(ctx)
	if err != nil {
		t.Fatalf("LastSyncRuns: %v", err)
	}
	if got := runs[src]; got.Status != "partial" || got.FinishedAt == nil || !got.FinishedAt.Equal(at) {
		t.Errorf("LastSyncRuns = %+v, want partial at %v", got, at)
	}
}

// TestMigration0018UpgradesVersion17 checks that the upgrade from version 17 adds both indexes.
//
// @spec FR-001
func TestMigration0018UpgradesVersion17(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for _, q := range []string{
		"DROP INDEX idx_sync_runs_source_finished", "DROP INDEX idx_cards_counts", "PRAGMA user_version = 17",
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s, err = Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	requireSchemaVersion(t, s)
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index'
		AND name IN ('idx_sync_runs_source_finished', 'idx_cards_counts')`).Scan(&n); err != nil {
		t.Fatalf("count indexes: %v", err)
	}
	if n != 2 {
		t.Errorf("indexes = %d, want 2", n)
	}
}
