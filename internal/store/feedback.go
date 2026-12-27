package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// feedbackDedupWindow is the time in which an identical mark counts as a duplicate.
const feedbackDedupWindow = 10 * time.Minute

// feedbackKeep is the most feedback rows the store keeps per card.
const feedbackKeep = 20

// feedbackMarksChunk is the most ids one FeedbackMarksFor query binds. It stays far below
// the SQLite variable limit.
const feedbackMarksChunk = 500

// FeedbackMarks holds the feedback counters of one card.
//
// @created-by T008
type FeedbackMarks struct {
	// Useful is the number of useful verdicts.
	Useful int
	// Wrong is the number of wrong verdicts.
	Wrong int
	// MarkedWrong is true when Wrong is greater than Useful.
	MarkedWrong bool
}

// FeedbackInput is one feedback mark on a card. The card is addressed by id; the store keeps
// the mark under the card uid. Reason is already validated and masked by the caller.
//
// @created-by T023
type FeedbackInput struct {
	// CardID is the id of the card that gets the mark.
	CardID int64
	// Verdict is "useful" or "wrong".
	Verdict string
	// Reason is the masked reason text. It can be empty.
	Reason string
	// Source is "agent" or "user".
	Source string
	// Client is the MCP client name, "cli" or "panel".
	Client string
}

// FeedbackResult is the outcome of AddFeedback.
//
// @created-by T023
type FeedbackResult struct {
	// Duplicate is true when the same (card, verdict, source, client) mark came in the last
	// 10 minutes. Nothing is written then.
	Duplicate bool
	// Useful is the total useful count of the card after the call.
	Useful int
	// Wrong is the total wrong count of the card after the call.
	Wrong int
}

// AddFeedback stores one feedback mark and adds 1 to the matching counter in one transaction.
// It returns Duplicate when the same (card, verdict, source, client) mark is under 10 minutes
// old, and writes nothing then. It keeps the newest 20 marks per card; counters keep the totals.
// It returns ErrReadOnly in read-only mode and ErrNotFound for an unknown card.
//
// @created-by T023
// @modified-by T028
// @spec FR-020
func (s *Store) AddFeedback(ctx context.Context, in FeedbackInput) (FeedbackResult, error) {
	if s.mode == ReadOnly {
		return FeedbackResult{}, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("store: add feedback: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var uid string
	err = tx.QueryRowContext(ctx, `SELECT uid FROM cards WHERE id = ?`, in.CardID).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return FeedbackResult{}, fmt.Errorf("%w: card %d", ErrNotFound, in.CardID)
	}
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("store: add feedback: card %d: %w", in.CardID, err)
	}

	now := s.now()
	var dup int
	err = tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM card_feedback
		 WHERE card_uid = ? AND verdict = ? AND source = ? AND client = ? AND created_at > ?`,
		uid, in.Verdict, in.Source, in.Client, now.Add(-feedbackDedupWindow).UTC().Format(time.RFC3339)).Scan(&dup)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("store: add feedback: dedup: %w", err)
	}
	if dup == 0 {
		if err := writeFeedback(ctx, tx, uid, in, now.UTC().Format(time.RFC3339)); err != nil {
			return FeedbackResult{}, err
		}
	}
	res := FeedbackResult{Duplicate: dup > 0}
	err = tx.QueryRowContext(ctx,
		`SELECT useful, wrong FROM card_feedback_counts WHERE card_uid = ?`, uid).Scan(&res.Useful, &res.Wrong)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return FeedbackResult{}, fmt.Errorf("store: add feedback: totals: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return FeedbackResult{}, fmt.Errorf("store: add feedback: commit: %w", err)
	}
	return res, nil
}

// writeFeedback inserts the mark, bumps the counter and prunes old rows of the card.
//
// @created-by T028
func writeFeedback(ctx context.Context, tx *sql.Tx, uid string, in FeedbackInput, at string) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO card_feedback (card_uid, verdict, reason, source, client, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		uid, in.Verdict, in.Reason, in.Source, in.Client, at); err != nil {
		return fmt.Errorf("store: add feedback: insert: %w", err)
	}
	useful, wrong := 0, 0
	if in.Verdict == "useful" {
		useful = 1
	} else {
		wrong = 1
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO card_feedback_counts (card_uid, useful, wrong, last_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(card_uid) DO UPDATE SET
		   useful = useful + excluded.useful, wrong = wrong + excluded.wrong, last_at = excluded.last_at`,
		uid, useful, wrong, at); err != nil {
		return fmt.Errorf("store: add feedback: counts: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM card_feedback WHERE card_uid = ? AND id NOT IN (
		   SELECT id FROM card_feedback WHERE card_uid = ? ORDER BY created_at DESC, id DESC LIMIT ?)`,
		uid, uid, feedbackKeep); err != nil {
		return fmt.Errorf("store: add feedback: prune: %w", err)
	}
	return nil
}

// FeedbackMarksFor returns the feedback counters of the given cards. It joins cards.uid to
// card_feedback_counts.card_uid, one query per chunk of ids. A card with no counts row, or with
// both counts at 0, is absent from the map. A counts row whose uid has no card is never returned.
//
// @created-by T008
func (s *Store) FeedbackMarksFor(ctx context.Context, ids []int64) (map[int64]FeedbackMarks, error) {
	out := make(map[int64]FeedbackMarks)
	for start := 0; start < len(ids); start += feedbackMarksChunk {
		chunk := ids[start:min(start+feedbackMarksChunk, len(ids))]
		if err := s.feedbackMarksChunk(ctx, chunk, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// feedbackMarksChunk fills out for one chunk of ids.
//
// @created-by T008
func (s *Store) feedbackMarksChunk(ctx context.Context, ids []int64, out map[int64]FeedbackMarks) error {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	// Only placeholders are built dynamically; the ids go in as arguments.
	var q strings.Builder
	q.WriteString(`SELECT c.id, f.useful, f.wrong
		 FROM cards c JOIN card_feedback_counts f ON f.card_uid = c.uid
		 WHERE (f.useful > 0 OR f.wrong > 0) AND c.id IN (`)
	q.WriteString(strings.TrimSuffix(strings.Repeat("?,", len(ids)), ","))
	q.WriteString(")")
	rows, err := s.db.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return fmt.Errorf("store: feedback marks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var m FeedbackMarks
		if err := rows.Scan(&id, &m.Useful, &m.Wrong); err != nil {
			return fmt.Errorf("store: scan feedback marks: %w", err)
		}
		m.MarkedWrong = m.Wrong > m.Useful
		out[id] = m
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: feedback marks rows: %w", err)
	}
	return nil
}
