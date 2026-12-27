package store

import (
	"testing"
	"time"
)

// countMCPFailures returns the number of rows in mcp_failures.
//
// @created-by T049
func countMCPFailures(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM mcp_failures`).Scan(&n); err != nil {
		t.Fatalf("count mcp_failures: %v", err)
	}
	return n
}

// TestAddMCPFailureInsertsOneRow checks that one call stores one row.
//
// @created-by T049
// @spec FR-017
func TestAddMCPFailureInsertsOneRow(t *testing.T) {
	s := openProjectsStore(t)
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

	f := MCPFailure{Tool: "brain_search", Error: "timeout", FailedAt: now.Add(-time.Minute)}
	if err := s.AddMCPFailure(t.Context(), f, now); err != nil {
		t.Fatalf("AddMCPFailure: %v", err)
	}
	if got := countMCPFailures(t, s); got != 1 {
		t.Fatalf("rows = %d, want 1", got)
	}
	var tool, msg, at string
	if err := s.db.QueryRowContext(t.Context(),
		`SELECT tool, error, failed_at FROM mcp_failures`).Scan(&tool, &msg, &at); err != nil {
		t.Fatalf("select: %v", err)
	}
	if tool != "brain_search" || msg != "timeout" || at != "2026-11-11T11:59:00Z" {
		t.Errorf("row = %q, %q, %q", tool, msg, at)
	}
}

// TestAddMCPFailureDeletesOldRows checks that rows older than 7 days go away on insert.
//
// @created-by T049
// @spec FR-017
func TestAddMCPFailureDeletesOldRows(t *testing.T) {
	s := openProjectsStore(t)
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

	old := MCPFailure{Tool: "old", Error: "e", FailedAt: now.Add(-7*24*time.Hour - time.Minute)}
	edge := MCPFailure{Tool: "edge", Error: "e", FailedAt: now.Add(-6 * 24 * time.Hour)}
	// The old row goes in with an earlier "now", so it is not deleted yet.
	if err := s.AddMCPFailure(t.Context(), old, old.FailedAt); err != nil {
		t.Fatalf("AddMCPFailure old: %v", err)
	}
	if err := s.AddMCPFailure(t.Context(), edge, edge.FailedAt); err != nil {
		t.Fatalf("AddMCPFailure edge: %v", err)
	}
	if got := countMCPFailures(t, s); got != 2 {
		t.Fatalf("rows before = %d, want 2", got)
	}
	fresh := MCPFailure{Tool: "fresh", Error: "e", FailedAt: now}
	if err := s.AddMCPFailure(t.Context(), fresh, now); err != nil {
		t.Fatalf("AddMCPFailure fresh: %v", err)
	}
	if got := countMCPFailures(t, s); got != 2 {
		t.Fatalf("rows after = %d, want 2 (edge and fresh)", got)
	}
	var n int
	if err := s.db.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM mcp_failures WHERE tool = 'old'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("old rows = %d, %v; want 0", n, err)
	}
}

// TestMCPFailureSummaryCountsLast24h checks the 24 hour window and the newest row.
//
// @created-by T049
// @spec FR-017
func TestMCPFailureSummaryCountsLast24h(t *testing.T) {
	s := openProjectsStore(t)
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

	for _, f := range []MCPFailure{
		{Tool: "a", Error: "e1", FailedAt: now.Add(-3 * 24 * time.Hour)},
		{Tool: "b", Error: "e2", FailedAt: now.Add(-23 * time.Hour)},
		{Tool: "c", Error: "e3", FailedAt: now.Add(-time.Hour)},
	} {
		if err := s.AddMCPFailure(t.Context(), f, f.FailedAt); err != nil {
			t.Fatalf("AddMCPFailure %s: %v", f.Tool, err)
		}
	}
	got, err := s.MCPFailureSummary(t.Context(), now)
	if err != nil {
		t.Fatalf("MCPFailureSummary: %v", err)
	}
	if got.Count24h != 2 {
		t.Errorf("Count24h = %d, want 2", got.Count24h)
	}
	if got.Last == nil || got.Last.Tool != "c" || got.Last.Error != "e3" ||
		!got.Last.FailedAt.Equal(now.Add(-time.Hour)) {
		t.Errorf("Last = %+v, want tool c", got.Last)
	}
}

// TestMCPFailureSummaryEmpty checks the result for an empty table.
//
// @created-by T049
// @spec FR-017
func TestMCPFailureSummaryEmpty(t *testing.T) {
	s := openProjectsStore(t)
	got, err := s.MCPFailureSummary(t.Context(), time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("MCPFailureSummary: %v", err)
	}
	if got.Count24h != 0 || got.Last != nil {
		t.Errorf("summary = %+v, want zero and nil Last", got)
	}
}
