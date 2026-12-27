package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// mcpFailureRetention is how long failure rows stay in the table.
//
// @created-by T052
const mcpFailureRetention = 7 * 24 * time.Hour

// mcpFailureWindow is the window that MCPFailureSummary counts.
//
// @created-by T052
const mcpFailureWindow = 24 * time.Hour

// MCPFailure is one failed MCP tool call. Tool and Error hold masked text only;
// they never hold tool arguments.
//
// @created-by T049
// @spec FR-052
type MCPFailure struct {
	ID       int64
	Tool     string
	Error    string
	FailedAt time.Time
}

// MCPFailureStats is the summary of recent MCP failures. Count24h is the number
// of failures in the 24 hours before now. Last is the newest failure, or nil
// when the table is empty.
//
// @created-by T049
// @spec FR-052
type MCPFailureStats struct {
	Count24h int
	Last     *MCPFailure
}

// AddMCPFailure inserts one failure and deletes the rows older than 7 days
// (relative to now) in the same transaction.
//
// @created-by T049
// @modified-by T052
// @spec FR-052
func (s *Store) AddMCPFailure(ctx context.Context, f MCPFailure, now time.Time) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin add mcp failure: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO mcp_failures (tool, error, failed_at) VALUES (?, ?, ?)`,
		f.Tool, f.Error, f.FailedAt.UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("store: insert mcp failure: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM mcp_failures WHERE failed_at < ?`,
		now.Add(-mcpFailureRetention).UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("store: prune mcp failures: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit add mcp failure: %w", err)
	}
	return nil
}

// MCPFailureSummary returns the count of failures in the last 24 hours (relative
// to now) and the newest failure.
//
// @created-by T049
// @modified-by T052
// @spec FR-052
func (s *Store) MCPFailureSummary(ctx context.Context, now time.Time) (MCPFailureStats, error) {
	var st MCPFailureStats
	since := now.Add(-mcpFailureWindow).UTC().Format(time.RFC3339)
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM mcp_failures WHERE failed_at >= ?`, since).Scan(&st.Count24h); err != nil {
		return MCPFailureStats{}, fmt.Errorf("store: count mcp failures: %w", err)
	}
	var (
		f  MCPFailure
		at string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, tool, error, failed_at FROM mcp_failures
		 ORDER BY failed_at DESC, id DESC LIMIT 1`).Scan(&f.ID, &f.Tool, &f.Error, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return MCPFailureStats{}, fmt.Errorf("store: last mcp failure: %w", err)
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return MCPFailureStats{}, fmt.Errorf("store: parse mcp failure time %q: %w", at, err)
	}
	f.FailedAt = t
	st.Last = &f
	return st, nil
}
