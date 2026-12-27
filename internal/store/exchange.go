package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrInvalidExchange is returned when an exchange state or an exchange warning fails validation.
//
// @created-by T049
// @spec FR-017
var ErrInvalidExchange = errors.New("store: invalid exchange value")

// exchangeTriggers are the allowed values of ExchangeState.Trigger.
var exchangeTriggers = map[string]bool{"start": true, "timer": true, "card": true, "manual": true}

// exchangeStatuses are the allowed values of ExchangeState.Status.
var exchangeStatuses = map[string]bool{"ok": true, "partial": true, "failed": true, "skipped": true}

// exchangeWarningKinds are the allowed values of ExchangeWarning.Kind.
var exchangeWarningKinds = map[string]bool{
	"placeholder": true, "partial": true, "bad_frontmatter": true, "unknown_format": true,
	"conflict_copy": true, "bad_header": true, "own_instance_folder": true,
	"folder_unavailable": true, "write_failed": true,
	"bad_tombstone": true, "unreadable": true, "too_large": true,
}

// ExchangeState is the single state row of the last exchange. The error text is safe and redacted.
//
// @created-by T049
// @spec FR-017
type ExchangeState struct {
	StartedAt  time.Time
	FinishedAt time.Time
	Trigger    string // start, timer, card, manual
	Status     string // ok, partial, failed, skipped

	// Export counts.
	Written           int
	Updated           int
	Removed           int
	TombstonesWritten int

	// Import counts.
	Imported      int
	ImportUpdated int
	Deleted       int
	Unchanged     int
	Skipped       int
	Failed        int

	Error string
}

// ExchangeWarning is a problem found in the sync folder. The pair (Folder, RelPath) is unique.
// The message holds a file name and a reason, never card text.
//
// @created-by T049
// @spec FR-017
type ExchangeWarning struct {
	ID       int64
	Folder   string // instance folder name, or "" for the sync folder
	RelPath  string // "" for a folder warning
	Kind     string // one of exchangeWarningKinds
	Message  string
	RaisedAt time.Time
}

// ExchangeFile names one file of the sync folder by its instance folder and relative path.
//
// @created-by T049
// @spec FR-017
type ExchangeFile struct {
	Folder  string
	RelPath string
}

// ExchangeStatusResult is the last exchange state with the active warnings.
// Found is false when no exchange has run yet.
//
// @created-by T049
// @spec FR-017
type ExchangeStatusResult struct {
	State    ExchangeState
	Found    bool
	Warnings []ExchangeWarning
	// WarningsTotal is the number of all stored warnings; Warnings holds at most
	// MaxExchangeStatusWarnings of them.
	WarningsTotal int
}

// MaxExchangeStatusWarnings is the most warnings that ExchangeStatus returns.
const MaxExchangeStatusWarnings = 20

// SetExchangeState writes the single row of exchange_state (upsert). Times are
// stored as UTC RFC3339 text.
//
// @created-by T049
// @modified-by T050
// @spec FR-017
func (s *Store) SetExchangeState(ctx context.Context, st ExchangeState) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if !exchangeTriggers[st.Trigger] {
		return fmt.Errorf("%w: trigger %q", ErrInvalidExchange, st.Trigger)
	}
	if !exchangeStatuses[st.Status] {
		return fmt.Errorf("%w: status %q", ErrInvalidExchange, st.Status)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO exchange_state(id, started_at, finished_at, trigger, status,
			written, updated, removed, tombstones_written,
			imported, import_updated, deleted, unchanged, skipped, failed, error)
		 VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET started_at = excluded.started_at, finished_at = excluded.finished_at,
			trigger = excluded.trigger, status = excluded.status,
			written = excluded.written, updated = excluded.updated, removed = excluded.removed,
			tombstones_written = excluded.tombstones_written,
			imported = excluded.imported, import_updated = excluded.import_updated,
			deleted = excluded.deleted, unchanged = excluded.unchanged,
			skipped = excluded.skipped, failed = excluded.failed, error = excluded.error`,
		exchangeTime(st.StartedAt), exchangeTime(st.FinishedAt), st.Trigger, st.Status,
		st.Written, st.Updated, st.Removed, st.TombstonesWritten,
		st.Imported, st.ImportUpdated, st.Deleted, st.Unchanged, st.Skipped, st.Failed, st.Error)
	if err != nil {
		return fmt.Errorf("store: set exchange state: %w", err)
	}
	return nil
}

// exchangeTime formats a time as UTC RFC3339 text; the zero time is an empty string.
//
// @created-by T050
func exchangeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// parseExchangeTime reads the text of exchangeTime.
//
// @created-by T050
func parseExchangeTime(v sql.NullString) (time.Time, error) {
	if !v.Valid || v.String == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return time.Time{}, fmt.Errorf("store: parse exchange time %q: %w", v.String, err)
	}
	return t.UTC(), nil
}

// ExchangeStatus reads the exchange state row and the newest warnings (at most
// MaxExchangeStatusWarnings, with the total count). Found is false
// when no exchange has run yet.
//
// @created-by T049
// @modified-by T050
// @spec FR-017
func (s *Store) ExchangeStatus(ctx context.Context) (ExchangeStatusResult, error) {
	var res ExchangeStatusResult
	var started, finished, trigger, status, errText sql.NullString
	st := &res.State
	err := s.db.QueryRowContext(ctx,
		`SELECT started_at, finished_at, trigger, status, written, updated, removed, tombstones_written,
			imported, import_updated, deleted, unchanged, skipped, failed, error
		 FROM exchange_state WHERE id = 1`).Scan(&started, &finished, &trigger, &status,
		&st.Written, &st.Updated, &st.Removed, &st.TombstonesWritten,
		&st.Imported, &st.ImportUpdated, &st.Deleted, &st.Unchanged, &st.Skipped, &st.Failed, &errText)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// No run yet: the state stays empty.
	case err != nil:
		return ExchangeStatusResult{}, fmt.Errorf("store: read exchange state: %w", err)
	default:
		res.Found = true
		st.Trigger, st.Status, st.Error = trigger.String, status.String, errText.String
		if st.StartedAt, err = parseExchangeTime(started); err != nil {
			return ExchangeStatusResult{}, err
		}
		if st.FinishedAt, err = parseExchangeTime(finished); err != nil {
			return ExchangeStatusResult{}, err
		}
	}

	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exchange_warnings`).Scan(&res.WarningsTotal); err != nil {
		return ExchangeStatusResult{}, fmt.Errorf("store: count exchange warnings: %w", err)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, folder, rel_path, kind, message, raised_at FROM exchange_warnings
		 ORDER BY raised_at DESC, folder, rel_path LIMIT ?`, MaxExchangeStatusWarnings)
	if err != nil {
		return ExchangeStatusResult{}, fmt.Errorf("store: read exchange warnings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var w ExchangeWarning
		var raised sql.NullString
		if err := rows.Scan(&w.ID, &w.Folder, &w.RelPath, &w.Kind, &w.Message, &raised); err != nil {
			return ExchangeStatusResult{}, fmt.Errorf("store: scan exchange warning: %w", err)
		}
		if w.RaisedAt, err = parseExchangeTime(raised); err != nil {
			return ExchangeStatusResult{}, err
		}
		res.Warnings = append(res.Warnings, w)
	}
	if err := rows.Err(); err != nil {
		return ExchangeStatusResult{}, fmt.Errorf("store: read exchange warnings: %w", err)
	}
	return res, nil
}

// ReplaceExchangeWarnings removes the rows of the cleared files, then inserts
// the warnings or replaces the rows with the same (folder, rel_path). It runs in
// one transaction; one invalid warning rejects the whole batch. A zero RaisedAt
// becomes the current time.
//
// @created-by T049
// @modified-by T050
// @spec FR-017
func (s *Store) ReplaceExchangeWarnings(ctx context.Context, ws []ExchangeWarning, cleared []ExchangeFile) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if err := validateExchangeWarnings(ws); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin exchange warnings: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, f := range cleared {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM exchange_warnings WHERE folder = ? AND rel_path = ?`, f.Folder, f.RelPath); err != nil {
			return fmt.Errorf("store: clear exchange warning: %w", err)
		}
	}
	if err := insertExchangeWarnings(ctx, tx, ws); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit exchange warnings: %w", err)
	}
	return nil
}

// SetExchangeWarnings replaces the whole warning set with ws in one transaction.
// A finished run reports every current problem again, so a warning that is not in
// ws is gone. One invalid warning rejects the batch and keeps the old rows. A zero
// RaisedAt becomes the current time.
//
// @created-by T049
// @spec FR-017, FR-021
func (s *Store) SetExchangeWarnings(ctx context.Context, ws []ExchangeWarning) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if err := validateExchangeWarnings(ws); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin exchange warnings: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM exchange_warnings`); err != nil {
		return fmt.Errorf("store: clear exchange warnings: %w", err)
	}
	if err := insertExchangeWarnings(ctx, tx, ws); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit exchange warnings: %w", err)
	}
	return nil
}

// validateExchangeWarnings checks the kind and the message of every warning.
func validateExchangeWarnings(ws []ExchangeWarning) error {
	for _, w := range ws {
		if !exchangeWarningKinds[w.Kind] {
			return fmt.Errorf("%w: warning kind %q", ErrInvalidExchange, w.Kind)
		}
		if strings.TrimSpace(w.Message) == "" {
			return fmt.Errorf("%w: warning message is empty", ErrInvalidExchange)
		}
	}
	return nil
}

// insertExchangeWarnings upserts the warnings by (folder, rel_path) in tx.
func insertExchangeWarnings(ctx context.Context, tx *sql.Tx, ws []ExchangeWarning) error {
	now := time.Now()
	for _, w := range ws {
		raised := w.RaisedAt
		if raised.IsZero() {
			raised = now
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO exchange_warnings(folder, rel_path, kind, message, raised_at)
			 VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT(folder, rel_path) DO UPDATE SET kind = excluded.kind,
				message = excluded.message, raised_at = excluded.raised_at`,
			w.Folder, w.RelPath, w.Kind, w.Message, exchangeTime(raised)); err != nil {
			return fmt.Errorf("store: write exchange warning: %w", err)
		}
	}
	return nil
}
