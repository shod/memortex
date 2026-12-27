package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalidWarning is returned when a source warning fails validation.
//
// @created-by T003
var ErrInvalidWarning = errors.New("store: invalid warning")

// warningKinds lists the allowed source warning kinds.
//
// @created-by T005
// @modified-by T028, T037, T046
// @spec FR-023
var warningKinds = map[string]bool{
	"format": true, "retention": true, "root_missing": true, "watch_failed": true,
	"profile_missing": true, "profile_invalid": true, "md_frontmatter": true,
	"md_not_text": true, "md_too_large": true, "md_read_failed": true,
}

// SourceWarning is an active warning of a source. The pair (SourceID, Kind) is unique.
// The message holds no collected text; it may hold a root path.
//
// @created-by T003
// @modified-by T033
// @spec FR-023
type SourceWarning struct {
	ID       int64
	SourceID int64
	Kind     string // format, retention, root_missing, watch_failed, profile_missing, profile_invalid, md_frontmatter, md_not_text, md_too_large, md_read_failed
	Message  string
	RaisedAt time.Time
	// SourceName is the name of the source. RaiseWarning reads it in its
	// transaction and sets it on the value the warning hook gets, so the hook
	// needs no store read. RaiseWarning ignores an input value; ListWarnings
	// leaves it empty.
	SourceName string
}

// RaiseWarning inserts a warning or updates the one with the same (source_id, kind).
//
// @created-by T003
// @modified-by T005
// @modified-by T033
// @spec FR-023
func (s *Store) RaiseWarning(ctx context.Context, w SourceWarning) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if !warningKinds[w.Kind] {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidWarning, w.Kind)
	}
	if strings.TrimSpace(w.Message) == "" {
		return fmt.Errorf("%w: empty message", ErrInvalidWarning)
	}
	raised := w.RaisedAt
	if raised.IsZero() {
		raised = time.Now()
	}
	changed, name, err := s.upsertWarning(ctx, w, raised)
	if err != nil {
		return err
	}
	if changed && s.warningHook != nil {
		w.RaisedAt = raised
		w.SourceName = name
		s.warningHook(w)
	}
	return nil
}

// upsertWarning stores the warning in one transaction. It reports true when the
// warning is new or its message changed, and it returns the source name, read
// in the same transaction.
//
// @created-by T033
// @spec FR-030
// @spec FR-031
func (s *Store) upsertWarning(ctx context.Context, w SourceWarning, raised time.Time) (bool, string, error) {
	wrap := func(err error) error {
		return fmt.Errorf("store: raise %s warning of source %d: %w", w.Kind, w.SourceID, err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, "", wrap(err)
	}
	defer func() { _ = tx.Rollback() }()

	var old string
	changed := false
	switch err := tx.QueryRowContext(ctx,
		`SELECT message FROM source_warnings WHERE source_id = ? AND kind = ?`,
		w.SourceID, w.Kind).Scan(&old); {
	case errors.Is(err, sql.ErrNoRows):
		changed = true
	case err != nil:
		return false, "", wrap(err)
	default:
		changed = old != w.Message
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO source_warnings(source_id, kind, message, raised_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(source_id, kind) DO UPDATE SET
			message = excluded.message, raised_at = excluded.raised_at`,
		w.SourceID, w.Kind, w.Message, formatTime(raised)); err != nil {
		return false, "", wrap(err)
	}
	// The insert passed the foreign key, so the source row exists.
	var name string
	if err := tx.QueryRowContext(ctx,
		`SELECT name FROM sources WHERE id = ?`, w.SourceID).Scan(&name); err != nil {
		return false, "", wrap(err)
	}
	if err := tx.Commit(); err != nil {
		return false, "", wrap(err)
	}
	return changed, name, nil
}

// ClearWarning deletes the warning of the source with the given kind.
// A missing warning is not an error.
//
// @created-by T003
// @modified-by T005
// @spec FR-023
func (s *Store) ClearWarning(ctx context.Context, sourceID int64, kind string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM source_warnings WHERE source_id = ? AND kind = ?`, sourceID, kind); err != nil {
		return fmt.Errorf("store: clear %s warning of source %d: %w", kind, sourceID, err)
	}
	return nil
}

// ListWarnings returns all active warnings, ordered by source ID and kind.
// It works on read-only stores.
//
// @created-by T003
// @modified-by T005
// @spec FR-023
func (s *Store) ListWarnings(ctx context.Context) ([]SourceWarning, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, source_id, kind, message, raised_at FROM source_warnings
		 ORDER BY source_id, kind`)
	if err != nil {
		return nil, fmt.Errorf("store: list warnings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SourceWarning
	for rows.Next() {
		var (
			w      SourceWarning
			raised string
		)
		if err := rows.Scan(&w.ID, &w.SourceID, &w.Kind, &w.Message, &raised); err != nil {
			return nil, fmt.Errorf("store: scan warning: %w", err)
		}
		if err := parseTimes([]timePair{{&w.RaisedAt, raised}}); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list warnings: %w", err)
	}
	return out, nil
}
