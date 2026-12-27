package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AddUsage records which cards an agent result returned and which cards it opened by id.
// It maps each card id to its uid and adds 1 to returns (or opens) per occurrence in one
// transaction. last_used_at is set to the call time for every touched card. An unknown id is
// skipped. It returns ErrReadOnly in read-only mode.
//
// @created-by T039
// @modified-by T042
// @spec FR-025
func (s *Store) AddUsage(ctx context.Context, returned, opened []int64) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if len(returned) == 0 && len(opened) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: add usage: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	at := s.now().UTC().Format(time.RFC3339)
	for _, id := range returned {
		if err := bumpUsage(ctx, tx, id, 1, 0, at); err != nil {
			return err
		}
	}
	for _, id := range opened {
		if err := bumpUsage(ctx, tx, id, 0, 1, at); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: add usage: commit: %w", err)
	}
	return nil
}

// bumpUsage adds the given counts to the card_usage row of one card id. It does nothing when
// the card does not exist.
//
// @created-by T042
func bumpUsage(ctx context.Context, tx *sql.Tx, id int64, returns, opens int, at string) error {
	var uid string
	err := tx.QueryRowContext(ctx, `SELECT uid FROM cards WHERE id = ?`, id).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: add usage: card %d: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO card_usage (card_uid, returns, opens, last_used_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(card_uid) DO UPDATE SET
		   returns = returns + excluded.returns, opens = opens + excluded.opens,
		   last_used_at = excluded.last_used_at`,
		uid, returns, opens, at); err != nil {
		return fmt.Errorf("store: add usage: upsert: %w", err)
	}
	return nil
}
