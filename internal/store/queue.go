package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// maxBatchAttempts is the number of tries a batch gets. It mirrors
// queue.MaxAttempts, which the store must not import; a failed batch with this
// many attempts is never taken again.
//
// @created-by T031
// @spec FR-013
const maxBatchAttempts = 4

// NextBatchOption changes how NextBatch selects a batch.
//
// @created-by T005
// @spec FR-004
type NextBatchOption func(*nextBatchOptions)

// nextBatchOptions holds the settings of one NextBatch call.
//
// @created-by T005
// @modified-by T007
// @spec FR-004
type nextBatchOptions struct {
	skipKinds []string // source kinds whose segments stay in the queue
}

// SkipSourceKinds makes NextBatch leave the segments of sources of these kinds in
// the queue, without a change to their rows. It applies to requeued, retry and new
// batches. Without kinds it changes nothing.
//
// @created-by T005
// @modified-by T007
// @spec FR-004
func SkipSourceKinds(kinds ...string) NextBatchOption {
	kinds = slices.Clone(kinds)
	return func(o *nextBatchOptions) { o.skipKinds = append(o.skipKinds, kinds...) }
}

// notSkippedKind is the queue condition that leaves out a segment whose source has
// a skipped kind. Its one parameter is the JSON array of the skipped kinds; the
// JSON null of an empty list matches no kind. It is a correlated check, so the
// queue indexes still give the order of the segments.
//
// @created-by T007
// @spec FR-004
const notSkippedKind = `NOT EXISTS (SELECT 1 FROM items i
	JOIN sources src ON src.id = i.source_id
	WHERE i.id = segments.item_id AND src.kind IN (SELECT value FROM json_each(?)))`

// NextBatch selects the next batch. The order is: first a requeued batch (pending
// with a batch_id, left by RequeueProcessing or ReleaseBatch), then a failed batch
// whose next attempt is due, then a new batch packed from pending segments of the
// item with the newest due segment. A requeued or retried batch keeps its batch_id
// and segments and is not packed again. SkipSourceKinds leaves the batches of some
// source kinds out of all three selections. It sets the status "processing" (and
// batch_id for a new batch) in one transaction. It returns ErrNotFound when
// nothing is due.
//
// @created-by T007
// @modified-by T021
// @modified-by T031
// @modified-by T005
// @modified-by T007
// @spec FR-001
func (s *Store) NextBatch(ctx context.Context, now time.Time, pack PackFunc, opts ...NextBatchOption) (Batch, error) {
	if s.mode == ReadOnly {
		return Batch{}, ErrReadOnly
	}
	var o nextBatchOptions
	for _, opt := range opts {
		opt(&o)
	}
	skipJSON, err := json.Marshal(o.skipKinds)
	if err != nil {
		return Batch{}, fmt.Errorf("store: encode skipped source kinds: %w", err)
	}
	skip := string(skipJSON)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Batch{}, fmt.Errorf("store: begin next batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	nowText := formatTime(now)
	b, err := requeuedBatchTx(ctx, tx, skip)
	if errors.Is(err, ErrNotFound) {
		b, err = retryBatchTx(ctx, tx, nowText, skip)
	}
	if errors.Is(err, ErrNotFound) {
		b, err = newBatchTx(ctx, tx, nowText, skip, pack)
	}
	if err != nil {
		return Batch{}, err
	}
	if err := tx.Commit(); err != nil {
		return Batch{}, fmt.Errorf("store: commit next batch: %w", err)
	}
	return b, nil
}

// requeuedBatchTx takes a pending batch that already has a batch_id. Such a batch
// comes from RequeueProcessing (daemon restart) or ReleaseBatch (provider limit).
// It keeps its batch_id and all its segments; it is not packed again. It returns
// ErrNotFound when there is none.
//
// @created-by T031
// @modified-by T007
// @spec FR-016
func requeuedBatchTx(ctx context.Context, tx *sql.Tx, skip string) (Batch, error) {
	var batchID int64
	err := tx.QueryRowContext(ctx,
		`SELECT batch_id FROM segments WHERE status = 'pending' AND batch_id IS NOT NULL
		   AND `+notSkippedKind+`
		 ORDER BY batch_id LIMIT 1`, skip).Scan(&batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, fmt.Errorf("%w: no requeued batch", ErrNotFound)
	}
	if err != nil {
		return Batch{}, fmt.Errorf("store: select requeued batch: %w", err)
	}
	return startBatchTx(ctx, tx, batchID, "pending")
}

// startBatchTx sets the segments of the batch that have the given status to
// processing and returns the batch with all its segments.
//
// @created-by T031
// @spec FR-001
func startBatchTx(ctx context.Context, tx *sql.Tx, batchID int64, from string) (Batch, error) {
	if _, err := tx.ExecContext(ctx,
		`UPDATE segments SET status = 'processing' WHERE batch_id = ? AND status = ?`,
		batchID, from); err != nil {
		return Batch{}, fmt.Errorf("store: start batch %d: %w", batchID, err)
	}
	segs, err := querySegmentsTx(ctx, tx,
		`SELECT `+segmentColumns+` FROM segments WHERE batch_id = ? ORDER BY seq`, batchID)
	if err != nil {
		return Batch{}, err
	}
	if len(segs) == 0 {
		return Batch{}, fmt.Errorf("%w: batch %d has no segments", ErrNotFound, batchID)
	}
	return Batch{ID: batchID, ItemID: segs[0].ItemID, Mode: batchMode(segs), Segments: segs}, nil
}

// retryBatchTx takes the failed batch whose next attempt is due and that has
// attempts left. A retried batch keeps its batch_id and its segments. It returns
// ErrNotFound when none is due.
//
// @created-by T021
// @modified-by T031
// @modified-by T007
// @spec FR-001
func retryBatchTx(ctx context.Context, tx *sql.Tx, nowText, skip string) (Batch, error) {
	var batchID int64
	err := tx.QueryRowContext(ctx,
		`SELECT batch_id FROM segments
		 WHERE status = 'failed' AND batch_id IS NOT NULL AND attempts < ?
		   AND next_attempt_at IS NOT NULL AND next_attempt_at <= ?
		   AND `+notSkippedKind+`
		 ORDER BY next_attempt_at, batch_id LIMIT 1`, maxBatchAttempts, nowText, skip).Scan(&batchID)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, fmt.Errorf("%w: no batch is due", ErrNotFound)
	}
	if err != nil {
		return Batch{}, fmt.Errorf("store: select retry batch: %w", err)
	}
	return startBatchTx(ctx, tx, batchID, "failed")
}

// FailBatch records a failed attempt of a batch in one transaction: it adds the
// llm_calls rows and sets every segment of the batch to failed with attempts+1,
// last_error and next_attempt_at (NULL after the last attempt). The error text is
// stored as given; the caller redacts and cuts it. It returns ErrNotFound when the
// batch has no segments.
//
// @created-by T031
// @spec FR-013
func (s *Store) FailBatch(ctx context.Context, f BatchFailure) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin fail batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var next any
	if f.NextAttemptAt != nil {
		next = formatTime(*f.NextAttemptAt)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE segments SET status = 'failed', attempts = attempts + 1,
			last_error = ?, next_attempt_at = ? WHERE batch_id = ?`,
		f.Error, next, f.BatchID)
	if err != nil {
		return fmt.Errorf("store: fail batch %d: %w", f.BatchID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: fail batch %d: %w", f.BatchID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: batch %d has no segments", ErrNotFound, f.BatchID)
	}
	for _, c := range f.Calls {
		if err := insertLLMCallTx(ctx, tx, c); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit fail batch: %w", err)
	}
	return nil
}

// ReleaseBatch returns the segments of a batch to pending without an attempt
// (provider limit) and inserts the llm_calls rows, in one transaction. The batch_id
// and attempts stay, so NextBatch takes the same batch again. It returns
// ErrNotFound when the batch has no processing segments.
//
// @created-by T031
// @modified-by T033
// @modified-by T036
// @spec FR-013a
func (s *Store) ReleaseBatch(ctx context.Context, batchID int64, calls []LLMCall) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin release batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE segments SET status = 'pending' WHERE batch_id = ? AND status = 'processing'`, batchID)
	if err != nil {
		return fmt.Errorf("store: release batch %d: %w", batchID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: release batch %d: %w", batchID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: batch %d has no processing segments", ErrNotFound, batchID)
	}
	for _, call := range calls {
		if call.BatchID == 0 {
			call.BatchID = batchID
		}
		if err := insertLLMCallTx(ctx, tx, call); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit release batch: %w", err)
	}
	return nil
}

// newBatchTx packs a new batch from the pending segments of the item with the
// newest due segment and marks its segments processing.
//
// @created-by T021
// @modified-by T007
// @spec FR-001
func newBatchTx(ctx context.Context, tx *sql.Tx, nowText, skip string, pack PackFunc) (Batch, error) {
	const due = `status = 'pending' AND batch_id IS NULL AND (next_attempt_at IS NULL OR next_attempt_at <= ?)`
	var itemID int64
	err := tx.QueryRowContext(ctx,
		`SELECT item_id FROM segments WHERE `+due+` AND `+notSkippedKind+`
		 ORDER BY ended_at DESC, id DESC LIMIT 1`,
		nowText, skip).Scan(&itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, fmt.Errorf("%w: no batch is due", ErrNotFound)
	}
	if err != nil {
		return Batch{}, fmt.Errorf("store: select next item: %w", err)
	}
	pending, err := querySegmentsTx(ctx, tx,
		`SELECT `+segmentColumns+` FROM segments WHERE item_id = ? AND `+due+` ORDER BY seq`,
		itemID, nowText)
	if err != nil {
		return Batch{}, err
	}
	segs := pack(pending)
	if len(segs) == 0 {
		return Batch{}, fmt.Errorf("store: pack chose no segments of item %d", itemID)
	}
	batchID := segs[0].ID
	for i := range segs {
		if _, err := tx.ExecContext(ctx,
			`UPDATE segments SET status = 'processing', batch_id = ? WHERE id = ?`,
			batchID, segs[i].ID); err != nil {
			return Batch{}, fmt.Errorf("store: start segment %d: %w", segs[i].ID, err)
		}
		segs[i].Status = "processing"
		segs[i].BatchID = &batchID
	}
	return Batch{ID: batchID, ItemID: itemID, Mode: batchMode(segs), Segments: segs}, nil
}

// batchMode is "run" when the batch starts with a run segment, else "dialog".
//
// @created-by T021
func batchMode(segs []Segment) string {
	if len(segs) > 0 && segs[0].Kind == "run" {
		return "run"
	}
	return "dialog"
}

// querySegmentsTx reads segments selected with segmentColumns inside a transaction.
//
// @created-by T021
func querySegmentsTx(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]Segment, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query segments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Segment
	for rows.Next() {
		g, err := scanSegment(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan segment: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read segments: %w", err)
	}
	return out, nil
}

// BatchContext returns what the input builder needs for the batch: the item, the
// source kind and namespace, the project slug, all project slugs and aliases, and
// the last card of the item. It returns ErrNotFound for a missing item.
//
// @created-by T007
// @modified-by T021
// @modified-by T009
// @spec FR-003
func (s *Store) BatchContext(ctx context.Context, b Batch) (BatchContext, error) {
	var (
		bc       BatchContext
		occurred string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(i.title, ''), i.kind, i.occurred_at, src.kind, src.namespace,
			COALESCE(p.slug, ''),
			CASE WHEN src.kind = 'markdown' THEN COALESCE(i.url, '') ELSE '' END
		 FROM items i
		 JOIN sources src ON src.id = i.source_id
		 LEFT JOIN projects p ON p.id = i.project_id
		 WHERE i.id = ?`, b.ItemID).Scan(
		&bc.ItemTitle, &bc.ItemKind, &occurred, &bc.SourceKind, &bc.Namespace, &bc.ProjectSlug,
		&bc.ItemPath)
	if errors.Is(err, sql.ErrNoRows) {
		return BatchContext{}, fmt.Errorf("%w: item %d", ErrNotFound, b.ItemID)
	}
	if err != nil {
		return BatchContext{}, fmt.Errorf("store: batch context of item %d: %w", b.ItemID, err)
	}
	t, err := time.Parse(time.RFC3339Nano, occurred)
	if err != nil {
		return BatchContext{}, fmt.Errorf("store: parse item time %q: %w", occurred, err)
	}
	bc.ItemOccurredAt = t.UTC()

	if bc.KnownProjects, err = s.knownProjects(ctx); err != nil {
		return BatchContext{}, err
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT title, summary FROM cards WHERE item_id = ? ORDER BY seq DESC, id DESC LIMIT 1`,
		b.ItemID).Scan(&bc.PreviousTitle, &bc.PreviousText)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return BatchContext{}, fmt.Errorf("store: last card of item %d: %w", b.ItemID, err)
	}
	return bc, nil
}

// knownProjects returns every project slug and alias once, without blanks.
//
// @created-by T021
// @spec FR-003
func (s *Store) knownProjects(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT slug, COALESCE(aliases, '') FROM projects ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list project names: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	seen := map[string]bool{}
	add := func(v string) {
		if v = strings.TrimSpace(v); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for rows.Next() {
		var slug, aliases string
		if err := rows.Scan(&slug, &aliases); err != nil {
			return nil, fmt.Errorf("store: scan project names: %w", err)
		}
		add(slug)
		for _, a := range strings.Split(aliases, ",") {
			add(a)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read project names: %w", err)
	}
	return out, nil
}

// FindReuse returns the earlier result for a batch whose every segment has a
// done twin (research R10), or ok=false. A twin is another segment of the same
// item with the same content_hash, the status carded, or skipped by the LLM
// (skip_reason starts with "llm:", not a collector filter), whose batch has a
// success llm_calls row (cards or skip) of the same prompt_version.
//
// The result is carded when at least one twin is carded; otherwise it is
// skipped with the skip reason of the first twin.
//
// The profile id and version are part of the twin match (research R7): the
// success llm_calls row must carry the same profile id and version.
//
// @created-by T044
// @modified-by T006, T007
// @spec FR-023
func (s *Store) FindReuse(ctx context.Context, b Batch, promptVersion int, profileID string, profileVersion int) (Reuse, bool, error) {
	profileID, profileVersion = profileIDOrDefault(profileID), profileVersionOrDefault(profileVersion)
	if len(b.Segments) == 0 {
		return Reuse{}, false, nil
	}
	ids := make(map[int64]bool, len(b.Segments))
	for _, g := range b.Segments {
		ids[g.ID] = true
	}

	result := Reuse{Status: "skipped"}
	for _, g := range b.Segments {
		status, reason, found, err := s.findTwin(ctx, b.ItemID, g, promptVersion, profileID, profileVersion)
		if err != nil {
			return Reuse{}, false, err
		}
		if !found {
			return Reuse{}, false, nil
		}
		switch {
		case status == "carded":
			result = Reuse{Status: "carded"}
		case result.Status == "skipped" && result.SkipReason == "":
			result.SkipReason = reason
		}
	}
	return result, true, nil
}

// findTwin looks for a done twin of one segment (see FindReuse).
//
// @created-by T044
// @modified-by T007
// @spec FR-023
func (s *Store) findTwin(ctx context.Context, itemID int64, g Segment, promptVersion int, profileID string, profileVersion int) (status, reason string, found bool, err error) {
	var skip sql.NullString
	err = s.db.QueryRowContext(ctx,
		`SELECT t.status, t.skip_reason FROM segments t
		 WHERE t.item_id = ? AND t.id <> ? AND t.content_hash = ?
		   AND (t.status = 'carded' OR (t.status = 'skipped' AND t.skip_reason LIKE 'llm:%'))
		   AND EXISTS (SELECT 1 FROM llm_calls c
		               WHERE c.batch_id = t.batch_id AND c.prompt_version = ?
		                 AND c.profile_id = ? AND c.profile_version = ?
		                 AND c.outcome IN ('cards', 'skip'))
		 ORDER BY (t.status = 'carded') DESC, t.id LIMIT 1`,
		itemID, g.ID, g.ContentHash, promptVersion, profileID, profileVersion).Scan(&status, &skip)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("store: find twin of segment %d: %w", g.ID, err)
	}
	return status, skip.String, true, nil
}

// ApplyReuse gives every segment of the batch the status of an earlier result
// (and the skip reason) in one transaction. It adds no llm_calls row and no
// card: nothing was sent to the provider.
//
// @created-by T044
// @spec FR-023
func (s *Store) ApplyReuse(ctx context.Context, b Batch, r Reuse) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin reuse of batch %d: %w", b.ID, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, g := range b.Segments {
		if _, err := tx.ExecContext(ctx,
			`UPDATE segments SET status = ?, skip_reason = NULLIF(?, ''),
				next_attempt_at = NULL, last_error = NULL WHERE id = ?`,
			r.Status, r.SkipReason, g.ID); err != nil {
			return fmt.Errorf("store: reuse segment %d: %w", g.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit reuse of batch %d: %w", b.ID, err)
	}
	return nil
}
