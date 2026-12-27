package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// maxScanErrorLen is the longest last_error text that a scan row keeps.
//
// @created-by T005
const maxScanErrorLen = 500

// ScanCard is a card that needs a contradiction scan.
//
// @created-by T003
// @spec FR-001
type ScanCard struct {
	ID         int64
	UID        string
	ProjectID  int64
	Type       string
	Title      string
	Summary    string
	TextHash   string // SHA-256 hex of title + "\n" + summary
	OccurredAt time.Time
	Attempts   int // failed attempts of the current text hash; 0 for a new or changed card
}

// PairVerdict is the stored verdict for one pair of cards.
//
// @created-by T003
// @spec FR-005
type PairVerdict struct {
	OlderUID  string
	NewerUID  string
	OlderHash string
	NewerHash string
	Verdict   string // supersedes | conflicts | none | rejected
	Reason    string
}

// ContradictionCall is the metering row of one LLM call of the detection.
//
// @created-by T003
// @spec FR-013
type ContradictionCall struct {
	OlderUID      string
	NewerUID      string
	Attempt       int
	Provider      string
	Model         string
	PromptVersion int
	TokensIn      int
	TokensOut     int
	CostUSD       float64
	CostReported  bool
	Outcome       string // verdict | invalid | error | limit
	Error         string
	StartedAt     time.Time
	EndedAt       time.Time
	BudgetDay     string
}

// ScanResult is the outcome of scanning one card.
//
// @created-by T003
// @spec FR-001
type ScanResult struct {
	CardUID   string
	TextHash  string
	Pairs     []PairVerdict
	Calls     []ContradictionCall
	ScannedAt time.Time
}

// TextHash returns the SHA-256 hex digest of title + "\n" + summary. The detection
// uses it to see that the text of a card changed.
//
// @created-by T005
// @spec FR-005
func TextHash(title, summary string) string {
	sum := sha256.Sum256([]byte(title + "\n" + summary))
	return hex.EncodeToString(sum[:])
}

// ScanQueue returns the cards that need a scan, newest first (occurred_at DESC,
// id DESC). A card needs a scan when it has a project and no scan row, or its text
// hash changed, or its scan is in status retry with next_attempt_at <= now. Attempts is
// the stored failed-attempt count when the text hash is unchanged, otherwise 0.
//
// @created-by T003
// @modified-by T005
// @spec FR-001
func (s *Store) ScanQueue(ctx context.Context, now time.Time, limit int) ([]ScanCard, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, c.uid, c.project_id, c.card_type, c.title, c.summary, c.occurred_at,
			sc.text_hash, sc.status, sc.next_attempt_at, sc.attempts
		 FROM cards c
		 LEFT JOIN contradiction_scans sc ON sc.card_uid = c.uid
		 WHERE c.project_id IS NOT NULL AND c.uid IS NOT NULL AND c.uid != ''
		 ORDER BY c.occurred_at DESC, c.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: scan queue: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ScanCard
	for rows.Next() {
		var c ScanCard
		var occurred string
		var scanHash, status, next sql.NullString
		var attempts sql.NullInt64
		if err := rows.Scan(&c.ID, &c.UID, &c.ProjectID, &c.Type, &c.Title, &c.Summary, &occurred,
			&scanHash, &status, &next, &attempts); err != nil {
			return nil, fmt.Errorf("store: scan queue row: %w", err)
		}
		c.TextHash = TextHash(c.Title, c.Summary)
		due, err := scanDue(c.TextHash, scanHash, status, next, now)
		if err != nil {
			return nil, err
		}
		if !due {
			continue
		}
		if scanHash.Valid && scanHash.String == c.TextHash && attempts.Valid {
			c.Attempts = int(attempts.Int64)
		}
		if c.OccurredAt, err = time.Parse(time.RFC3339Nano, occurred); err != nil {
			return nil, fmt.Errorf("store: scan queue card %d occurred_at: %w", c.ID, err)
		}
		out = append(out, c)
		if len(out) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: scan queue: %w", err)
	}
	return out, nil
}

// scanDue reports whether a card with the given scan row needs a scan.
//
// @created-by T005
func scanDue(hash string, scanHash, status, next sql.NullString, now time.Time) (bool, error) {
	if !scanHash.Valid || scanHash.String != hash {
		return true, nil
	}
	if status.String != "retry" {
		return false, nil
	}
	if !next.Valid {
		return true, nil
	}
	t, err := time.Parse(time.RFC3339Nano, next.String)
	if err != nil {
		return false, fmt.Errorf("store: scan next_attempt_at %q: %w", next.String, err)
	}
	return !t.After(now), nil
}

// StoredVerdicts returns the stored pair verdicts of the card with the given uid as the
// newer card. A rejected pair is symmetric: a rejected row where the card is the older one
// is returned too, with the two sides swapped so that it reads as (other, card). The
// detector then skips the rejected pair whatever the order of the two cards.
//
// @created-by T003
// @modified-by T005
// @spec FR-011
func (s *Store) StoredVerdicts(ctx context.Context, newerUID string) ([]PairVerdict, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT older_uid, newer_uid, older_hash, newer_hash, verdict, reason
		 FROM contradiction_pairs WHERE newer_uid = ? ORDER BY older_uid`, newerUID)
	if err != nil {
		return nil, fmt.Errorf("store: stored verdicts of %s: %w", newerUID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []PairVerdict
	for rows.Next() {
		var p PairVerdict
		if err := rows.Scan(&p.OlderUID, &p.NewerUID, &p.OlderHash, &p.NewerHash, &p.Verdict, &p.Reason); err != nil {
			return nil, fmt.Errorf("store: scan stored verdict: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: stored verdicts of %s: %w", newerUID, err)
	}
	flipped, err := s.db.QueryContext(ctx,
		`SELECT older_uid, newer_uid, older_hash, newer_hash, reason
		 FROM contradiction_pairs WHERE older_uid = ? AND verdict = 'rejected' ORDER BY newer_uid`, newerUID)
	if err != nil {
		return nil, fmt.Errorf("store: rejected verdicts of %s: %w", newerUID, err)
	}
	defer func() { _ = flipped.Close() }()
	for flipped.Next() {
		var p PairVerdict
		var storedOlder, storedNewer, storedOlderHash, storedNewerHash string
		if err := flipped.Scan(&storedOlder, &storedNewer, &storedOlderHash, &storedNewerHash, &p.Reason); err != nil {
			return nil, fmt.Errorf("store: scan rejected verdict: %w", err)
		}
		p.OlderUID, p.NewerUID = storedNewer, storedOlder
		p.OlderHash, p.NewerHash = storedNewerHash, storedOlderHash
		p.Verdict = "rejected"
		merged := false
		for i := range out {
			if out[i].OlderUID == p.OlderUID {
				out[i].Verdict = "rejected" // both directions stored: the rejection wins
				merged = true
			}
		}
		if !merged {
			out = append(out, p)
		}
	}
	if err := flipped.Err(); err != nil {
		return nil, fmt.Errorf("store: rejected verdicts of %s: %w", newerUID, err)
	}
	return out, nil
}

// RecordScan writes the result of one scan in one transaction: pair rows (a
// rejected pair keeps its verdict), card links, the scan row and the call rows.
//
// @created-by T003
// @modified-by T005
// @spec FR-002
// @spec FR-013
func (s *Store) RecordScan(ctx context.Context, r ScanResult) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	at := r.ScannedAt
	if at.IsZero() {
		at = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin record scan: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, p := range r.Pairs {
		if err := recordPair(ctx, tx, p, at); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO contradiction_scans(card_uid, text_hash, status, attempts, next_attempt_at, last_error, scanned_at)
		 VALUES (?, ?, 'done', 0, NULL, NULL, ?)
		 ON CONFLICT(card_uid) DO UPDATE SET text_hash = excluded.text_hash, status = 'done',
			attempts = 0, next_attempt_at = NULL, last_error = NULL, scanned_at = excluded.scanned_at`,
		r.CardUID, r.TextHash, formatTime(at)); err != nil {
		return fmt.Errorf("store: write scan row %s: %w", r.CardUID, err)
	}
	if err := insertCalls(ctx, tx, r.Calls); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit record scan: %w", err)
	}
	return nil
}

// recordPair stores one pair verdict and creates its links. A rejected pair is
// never overwritten and gets no links, whatever the order of its two cards.
//
// @created-by T005
// @spec FR-011
func recordPair(ctx context.Context, tx *sql.Tx, p PairVerdict, at time.Time) error {
	var rejected int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM contradiction_pairs WHERE verdict = 'rejected'
		 AND ((older_uid = ? AND newer_uid = ?) OR (older_uid = ? AND newer_uid = ?))`,
		p.OlderUID, p.NewerUID, p.NewerUID, p.OlderUID).Scan(&rejected); err != nil {
		return fmt.Errorf("store: check rejected pair %s/%s: %w", p.OlderUID, p.NewerUID, err)
	}
	if rejected > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO contradiction_pairs(older_uid, newer_uid, older_hash, newer_hash, verdict, reason, checked_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(older_uid, newer_uid) DO UPDATE SET
			older_hash = excluded.older_hash, newer_hash = excluded.newer_hash,
			verdict = excluded.verdict, reason = excluded.reason, checked_at = excluded.checked_at
		 WHERE contradiction_pairs.verdict != 'rejected'`,
		p.OlderUID, p.NewerUID, p.OlderHash, p.NewerHash, p.Verdict, p.Reason, formatTime(at)); err != nil {
		return fmt.Errorf("store: write pair %s/%s: %w", p.OlderUID, p.NewerUID, err)
	}
	var stored string
	if err := tx.QueryRowContext(ctx,
		`SELECT verdict FROM contradiction_pairs WHERE older_uid = ? AND newer_uid = ?`,
		p.OlderUID, p.NewerUID).Scan(&stored); err != nil {
		return fmt.Errorf("store: read pair %s/%s: %w", p.OlderUID, p.NewerUID, err)
	}
	if stored == "rejected" {
		return nil
	}
	olderID, okOlder, err := cardIDByUID(ctx, tx, p.OlderUID)
	if err != nil {
		return err
	}
	newerID, okNewer, err := cardIDByUID(ctx, tx, p.NewerUID)
	if err != nil {
		return err
	}
	if !okOlder || !okNewer {
		return nil
	}
	// A new verdict replaces the old auto links of the pair.
	if _, err := deleteAutoLinks(ctx, tx, olderID, newerID); err != nil {
		return err
	}
	_, err = insertVerdictLinks(ctx, tx, p.Verdict, olderID, newerID)
	return err
}

// cardIDByUID finds the id of the card with the given uid.
//
// @created-by T005
func cardIDByUID(ctx context.Context, q rowQuerier, uid string) (int64, bool, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM cards WHERE uid = ?`, uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: card id of uid %s: %w", uid, err)
	}
	return id, true, nil
}

// execer is the part of *sql.Tx that the link helpers use.
//
// @created-by T005
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// deleteAutoLinks removes the auto supersedes and conflicts links between two cards,
// in both directions. It returns the number of removed rows.
//
// @created-by T005
func deleteAutoLinks(ctx context.Context, tx execer, a, b int64) (int, error) {
	res, err := tx.ExecContext(ctx,
		`DELETE FROM card_links
		 WHERE origin = 'auto' AND relation IN ('supersedes', 'conflicts')
		   AND ((src_card_id = ? AND dst_card_id = ?) OR (src_card_id = ? AND dst_card_id = ?))`,
		a, b, b, a)
	if err != nil {
		return 0, fmt.Errorf("store: delete auto links %d/%d: %w", a, b, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: count deleted links %d/%d: %w", a, b, err)
	}
	return int(n), nil
}

// insertVerdictLinks creates the auto links of a verdict. It returns the number of
// new rows. supersedes links newer to older; conflicts links both ways.
// Verdicts none and rejected create nothing.
//
// @created-by T005
// @spec FR-003
func insertVerdictLinks(ctx context.Context, tx execer, verdict string, olderID, newerID int64) (int, error) {
	var pairs [][2]int64
	switch verdict {
	case "supersedes":
		pairs = [][2]int64{{newerID, olderID}}
	case "conflicts":
		pairs = [][2]int64{{olderID, newerID}, {newerID, olderID}}
	default:
		return 0, nil
	}
	created := 0
	for _, p := range pairs {
		res, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
			 VALUES (?, ?, ?, 1.0, 'auto')`, p[0], p[1], verdict)
		if err != nil {
			return created, fmt.Errorf("store: insert %s link %d->%d: %w", verdict, p[0], p[1], err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return created, fmt.Errorf("store: count %s link %d->%d: %w", verdict, p[0], p[1], err)
		}
		created += int(n)
		if err := refreshLinkScope(ctx, tx, p[0], p[1]); err != nil {
			return created, err
		}
	}
	return created, nil
}

// insertCalls writes the metering rows of the LLM calls.
//
// @created-by T005
// @spec FR-013
func insertCalls(ctx context.Context, tx execer, calls []ContradictionCall) error {
	for _, c := range calls {
		var errText any
		if c.Error != "" {
			errText = c.Error
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO contradiction_calls(older_uid, newer_uid, attempt, provider, model, prompt_version,
				tokens_in, tokens_out, cost_usd, cost_reported, outcome, error, started_at, ended_at, budget_day)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.OlderUID, c.NewerUID, c.Attempt, c.Provider, c.Model, c.PromptVersion,
			c.TokensIn, c.TokensOut, c.CostUSD, boolToInt(c.CostReported), c.Outcome, errText,
			formatTime(c.StartedAt), formatTime(c.EndedAt), c.BudgetDay); err != nil {
			return fmt.Errorf("store: insert contradiction call %s/%s: %w", c.OlderUID, c.NewerUID, err)
		}
	}
	return nil
}

// RecordContradictionCalls stores the metering rows of LLM calls without touching any scan
// row, so a paused scan keeps its cost and uses no attempt.
//
// @created-by T016
// @spec FR-013
func (s *Store) RecordContradictionCalls(ctx context.Context, calls []ContradictionCall) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if len(calls) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin record calls: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertCalls(ctx, tx, calls); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit record calls: %w", err)
	}
	return nil
}

// RecordScanFailure marks a scan as retry (next set) or failed (next nil) and stores the calls.
// The attempt count grows when the text hash is the same, and restarts at 1 otherwise.
//
// @created-by T003
// @modified-by T005
// @spec FR-007
func (s *Store) RecordScanFailure(ctx context.Context, uid, hash, cause string, next *time.Time, calls []ContradictionCall) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	status := "failed"
	var nextText any
	if next != nil {
		status = "retry"
		nextText = formatTime(*next)
	}
	if r := []rune(cause); len(r) > maxScanErrorLen {
		cause = string(r[:maxScanErrorLen])
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin record scan failure: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO contradiction_scans(card_uid, text_hash, status, attempts, next_attempt_at, last_error, scanned_at)
		 VALUES (?, ?, ?, 1, ?, ?, ?)
		 ON CONFLICT(card_uid) DO UPDATE SET
			attempts = CASE WHEN contradiction_scans.text_hash = excluded.text_hash
				THEN contradiction_scans.attempts + 1 ELSE 1 END,
			text_hash = excluded.text_hash, status = excluded.status,
			next_attempt_at = excluded.next_attempt_at, last_error = excluded.last_error,
			scanned_at = excluded.scanned_at`,
		uid, hash, status, nextText, cause, formatTime(time.Now())); err != nil {
		return fmt.Errorf("store: write scan failure %s: %w", uid, err)
	}
	if err := insertCalls(ctx, tx, calls); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit record scan failure: %w", err)
	}
	return nil
}

// ReapplyVerdicts creates the card links again for stored verdicts whose cards exist
// with unchanged text hashes. It returns the number of links created.
//
// @created-by T003
// @modified-by T005
// @spec FR-005
func (s *Store) ReapplyVerdicts(ctx context.Context) (int, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	cands, err := s.reapplyCandidates(ctx)
	if err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin reapply verdicts: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	created := 0
	for _, c := range cands {
		n, err := insertVerdictLinks(ctx, tx, c.verdict, c.olderID, c.newerID)
		if err != nil {
			return 0, err
		}
		created += n
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit reapply verdicts: %w", err)
	}
	return created, nil
}

// RejectContradiction removes the auto supersedes/conflicts links between two cards and
// marks the pair as rejected. It returns the number of removed links. When there are no
// such links, nothing changes and the result is 0.
//
// @created-by T003
// @modified-by T005
// @spec FR-011
func (s *Store) RejectContradiction(ctx context.Context, a, b int64) (int, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: begin reject contradiction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	removed, err := deleteAutoLinks(ctx, tx, a, b)
	if err != nil {
		return 0, err
	}
	if removed == 0 {
		return 0, nil
	}
	if err := markRejected(ctx, tx, a, b); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: commit reject contradiction: %w", err)
	}
	return removed, nil
}

// markRejected sets the pair of two cards to verdict rejected. It updates the row that
// exists in either direction, or inserts one with the older card (by occurred_at, then
// id) first.
//
// @created-by T005
// @spec FR-011
func markRejected(ctx context.Context, tx *sql.Tx, a, b int64) error {
	type cardRef struct {
		id                    int64
		uid, hash, occurredAt string
	}
	load := func(id int64) (cardRef, error) {
		c := cardRef{id: id}
		var title, summary string
		err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(uid, ''), title, summary, occurred_at FROM cards WHERE id = ?`, id).
			Scan(&c.uid, &title, &summary, &c.occurredAt)
		if errors.Is(err, sql.ErrNoRows) {
			return c, fmt.Errorf("%w: card %d", ErrNotFound, id)
		}
		if err != nil {
			return c, fmt.Errorf("store: load card %d: %w", id, err)
		}
		c.hash = TextHash(title, summary)
		return c, nil
	}
	ca, err := load(a)
	if err != nil {
		return err
	}
	cb, err := load(b)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE contradiction_pairs SET verdict = 'rejected'
		 WHERE (older_uid = ? AND newer_uid = ?) OR (older_uid = ? AND newer_uid = ?)`,
		ca.uid, cb.uid, cb.uid, ca.uid)
	if err != nil {
		return fmt.Errorf("store: reject pair %d/%d: %w", a, b, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("store: count rejected pairs %d/%d: %w", a, b, err)
	} else if n > 0 {
		return nil
	}
	older, newer := ca, cb
	if cb.occurredAt < ca.occurredAt || (cb.occurredAt == ca.occurredAt && cb.id < ca.id) {
		older, newer = cb, ca
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO contradiction_pairs(older_uid, newer_uid, older_hash, newer_hash, verdict, reason, checked_at)
		 VALUES (?, ?, ?, ?, 'rejected', '', ?)`,
		older.uid, newer.uid, older.hash, newer.hash, formatTime(time.Now())); err != nil {
		return fmt.Errorf("store: insert rejected pair %d/%d: %w", a, b, err)
	}
	return nil
}

// reapplyCandidate is a stored verdict that can create its links again.
//
// @created-by T005
type reapplyCandidate struct {
	verdict          string
	olderID, newerID int64
}

// reapplyCandidates returns the supersedes and conflicts verdicts whose two cards
// exist with the stored text hashes.
//
// @created-by T005
// @spec FR-005
func (s *Store) reapplyCandidates(ctx context.Context) ([]reapplyCandidate, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.verdict, p.older_hash, p.newer_hash, o.id, o.title, o.summary, n.id, n.title, n.summary
		 FROM contradiction_pairs p
		 JOIN cards o ON o.uid = p.older_uid
		 JOIN cards n ON n.uid = p.newer_uid
		 WHERE p.verdict IN ('supersedes', 'conflicts')
			AND NOT EXISTS (SELECT 1 FROM contradiction_pairs r
				WHERE r.verdict = 'rejected' AND r.older_uid = p.newer_uid AND r.newer_uid = p.older_uid)`)
	if err != nil {
		return nil, fmt.Errorf("store: reapply verdicts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var cands []reapplyCandidate
	for rows.Next() {
		var c reapplyCandidate
		var olderHash, newerHash, olderTitle, olderSummary, newerTitle, newerSummary string
		if err := rows.Scan(&c.verdict, &olderHash, &newerHash, &c.olderID, &olderTitle, &olderSummary, &c.newerID, &newerTitle, &newerSummary); err != nil {
			return nil, fmt.Errorf("store: scan reapply row: %w", err)
		}
		if TextHash(olderTitle, olderSummary) == olderHash && TextHash(newerTitle, newerSummary) == newerHash {
			cands = append(cands, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: reapply verdicts: %w", err)
	}
	return cands, nil
}
