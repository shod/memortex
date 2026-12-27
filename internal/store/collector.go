package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// FileUpdate is the result of processing one file: the file position, the session
// record and the segment changes. ApplyFileUpdate stores all of it in one transaction.
//
// @created-by T003
// @spec FR-006
type FileUpdate struct {
	File SourceFile // with ByteOffset, OpenOffset, size, mtime, state
	Item Item       // upsert by (SourceID, ExternalID)
	// ReplaceFromSeq is 0 for no rebuild; otherwise the open and pending segments
	// with seq >= ReplaceFromSeq are deleted first.
	ReplaceFromSeq int
	Segments       []Segment // inserted; IDs are filled by the store

	// Repository facts of the item (feature 030). The collector fills them; applyRepoFactsTx stores them.
	//
	// RepoRoot and Origin describe the repository of the session working folder. Both are
	// redacted and empty outside a repository.
	//
	// @created-by T015
	RepoRoot string
	Origin   string
	// TouchedRoots are the repositories of the files the pass touched. The store adds them.
	TouchedRoots []TouchedRepo
	// TouchedOutside is true when the pass touched a file outside any repository. It is only ever
	// true or unset: a pass without such a file does not clear it, and the store keeps it sticky.
	TouchedOutside bool
}

// TouchedRepo is a repository of a touched file: its root and normalized origin, both redacted.
//
// @created-by T015
type TouchedRepo struct {
	Root   string
	Origin string
}

// FileUpdateResult tells what ApplyFileUpdate did.
//
// @created-by T003
// @modified-by review-phase-3
type FileUpdateResult struct {
	ItemID          int64
	ItemCreated     bool
	SegmentsDeleted int
	SegmentsAdded   int
	// NewRepoFacts is true when the pass added a repository fact that was not stored before.
	NewRepoFacts bool
}

// OpenSegment is a segment with status "open", with the data the collector needs
// to extend or close it.
//
// @created-by T003
type OpenSegment struct {
	ID          int64
	ItemID      int64
	ExternalID  string // external_id of the item
	Seq         int
	Kind        string
	FromUUID    string
	ToUUID      string
	StartedAt   time.Time
	EndedAt     time.Time
	Text        string
	StatsJSON   string
	ContentHash string
	Redactions  int
}

// SegmentClose moves one open segment to "pending" or "skipped".
//
// @created-by T003
type SegmentClose struct {
	SegmentID  int64
	Status     string // pending, skipped
	SkipReason string // required for skipped: too_short, excluded, commands_only
	Kind       string // empty keeps the current kind
	// AdvanceFiles also moves open_offset of the files of the segment item to
	// their byte_offset, so the next pass does not read the closed lines again.
	AdvanceFiles bool
}

// Progress is the backfill progress of one source: how many of its tracked files
// are processed already.
//
// @created-by T003
// @spec FR-026
type Progress struct {
	Total     int // files of the source that are not gone
	Processed int // of them, files with a stored mtime
}

// ApplyFileUpdate stores a file update in one transaction: it upserts the item by
// (source_id, external_id), deletes open and pending segments from ReplaceFromSeq,
// inserts the new segments and upserts the source file. Any failure rolls back all of it.
//
// @created-by T003
// @modified-by T005
// @spec FR-006
func (s *Store) ApplyFileUpdate(ctx context.Context, u FileUpdate) (FileUpdateResult, error) {
	return s.applyFileUpdate(ctx, u, "")
}

// ApplyFileUpdateAdmitted is ApplyFileUpdate for a session that the team-only scope gate admitted.
// In the same transaction it sets scope team, with the reason (the allowlist rule), on the
// repository and the folder row of the item, and then on the item, its segments and its cards,
// so a personal row never exists. The item is team even when it has no repository row: the gate
// is the authority of a team-only database. The reason must not be empty.
//
// @created-by T029
// @spec FR-019
func (s *Store) ApplyFileUpdateAdmitted(ctx context.Context, u FileUpdate, reason string) (FileUpdateResult, error) {
	if strings.TrimSpace(reason) == "" {
		return FileUpdateResult{}, fmt.Errorf("%w: an admitted write needs a scope reason", ErrInvalidSource)
	}
	return s.applyFileUpdate(ctx, u, reason)
}

// applyFileUpdate is the shared body of ApplyFileUpdate and ApplyFileUpdateAdmitted. A non-empty
// admitReason makes the write admit the session as team.
//
// @modified-by T029
func (s *Store) applyFileUpdate(ctx context.Context, u FileUpdate, admitReason string) (FileUpdateResult, error) {
	if s.mode == ReadOnly {
		return FileUpdateResult{}, ErrReadOnly
	}
	if err := validateItem(&u.Item); err != nil {
		return FileUpdateResult{}, err
	}
	if strings.TrimSpace(u.File.Path) == "" {
		return FileUpdateResult{}, fmt.Errorf("%w: empty source file path", ErrInvalidSource)
	}
	if u.File.State == "" {
		u.File.State = "active"
	}
	if !sourceFileStates[u.File.State] {
		return FileUpdateResult{}, fmt.Errorf("%w: unknown source file state %q",
			ErrInvalidSource, u.File.State)
	}
	for i := range u.Segments {
		if err := validateSegment(&u.Segments[i]); err != nil {
			return FileUpdateResult{}, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return FileUpdateResult{}, fmt.Errorf("store: begin file update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var res FileUpdateResult
	if res.ItemID, res.ItemCreated, err = upsertItemTx(ctx, tx, u.Item); err != nil {
		return FileUpdateResult{}, err
	}
	newFacts, err := s.applyRepoFactsTx(ctx, tx, res.ItemID, u)
	if err != nil {
		return FileUpdateResult{}, err
	}
	res.NewRepoFacts = newFacts
	if u.ReplaceFromSeq > 0 {
		r, err := tx.ExecContext(ctx,
			`DELETE FROM segments WHERE item_id = ? AND seq >= ? AND status IN ('open', 'pending')`,
			res.ItemID, u.ReplaceFromSeq)
		if err != nil {
			return FileUpdateResult{}, fmt.Errorf("store: delete segments of item %d: %w", res.ItemID, err)
		}
		n, err := r.RowsAffected()
		if err != nil {
			return FileUpdateResult{}, fmt.Errorf("store: delete segments of item %d: %w", res.ItemID, err)
		}
		res.SegmentsDeleted = int(n)
	}
	for i := range u.Segments {
		g := &u.Segments[i]
		g.ItemID = res.ItemID
		id, err := insertSegmentTx(ctx, tx, *g)
		if err != nil {
			return FileUpdateResult{}, err
		}
		g.ID = id
		res.SegmentsAdded++
	}
	if admitReason != "" {
		if err := s.admitSourceTx(ctx, tx, res.ItemID, admitReason, true); err != nil {
			return FileUpdateResult{}, err
		}
	}
	u.File.ItemID = &res.ItemID
	if err := upsertFileTx(ctx, tx, u.File); err != nil {
		return FileUpdateResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return FileUpdateResult{}, fmt.Errorf("store: commit file update: %w", err)
	}
	return res, nil
}

// upsertItemTx inserts the item or updates the one with the same (source_id, external_id).
//
// @created-by T005
// @spec FR-006
func upsertItemTx(ctx context.Context, tx *sql.Tx, it Item) (int64, bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM items WHERE source_id = ? AND external_id = ?`,
		it.SourceID, it.ExternalID).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.ExecContext(ctx,
			`INSERT INTO items(source_id, external_id, kind, project_id, title, url, author,
				meta_json, started_at, occurred_at)
			 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)`,
			itemArgs(it)...)
		if err != nil {
			return 0, false, fmt.Errorf("store: insert item: %w", err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return 0, false, fmt.Errorf("store: insert item id: %w", err)
		}
		return id, true, nil
	case err != nil:
		return 0, false, fmt.Errorf("store: find item: %w", err)
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE items SET kind = ?, project_id = ?, title = NULLIF(?, ''), url = NULLIF(?, ''),
			author = NULLIF(?, ''), meta_json = ?, started_at = ?, occurred_at = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE id = ?`,
		it.Kind, nullInt64(it.ProjectID), it.Title, it.URL, it.Author, it.MetaJSON,
		nullTime(it.StartedAt), formatTime(it.OccurredAt), id)
	if err != nil {
		return 0, false, fmt.Errorf("store: update item %d: %w", id, err)
	}
	return id, false, nil
}

// insertSegmentTx inserts one validated segment and returns its ID.
//
// @created-by T005
// @spec FR-006
func insertSegmentTx(ctx context.Context, tx *sql.Tx, g Segment) (int64, error) {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO segments(item_id, seq, kind, from_uuid, to_uuid, started_at, ended_at,
			text, text_chars, stats_json, content_hash, redactions, status, skip_reason)
		 VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))`,
		g.ItemID, g.Seq, g.Kind, g.FromUUID, g.ToUUID, formatTime(g.StartedAt),
		formatTime(g.EndedAt), g.Text, g.TextChars, g.StatsJSON, g.ContentHash, g.Redactions,
		g.Status, g.SkipReason)
	if err != nil {
		return 0, fmt.Errorf("store: insert segment seq %d: %w", g.Seq, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: insert segment id: %w", err)
	}
	return id, nil
}

// upsertFileTx inserts the source file or updates the one with the same (source_id, path).
//
// @created-by T005
// @modified-by T009
// @spec FR-006
func upsertFileTx(ctx context.Context, tx *sql.Tx, f SourceFile) error {
	var itemID any
	if f.ItemID != nil {
		itemID = *f.ItemID
	}
	// file_hash is written only when set, so a database of an older schema version still works
	// for the other source kinds (NULL stays).
	hashCol, hashVal, hashSet := "", "", ""
	args := []any{
		f.SourceID, f.Path, f.SizeBytes, nullTime(f.MTime), f.ByteOffset, f.LastLineUUID,
		nullTime(f.LastLineAt), itemID, f.State, f.OpenOffset,
	}
	if f.FileHash != "" {
		hashCol, hashVal, hashSet = ", file_hash", ", ?", ", file_hash = excluded.file_hash"
		args = append(args, f.FileHash)
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO source_files(source_id, path, size_bytes, mtime, byte_offset, last_line_uuid,
			last_line_at, item_id, state, open_offset`+hashCol+`)
		 VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?`+hashVal+`)
		 ON CONFLICT(source_id, path) DO UPDATE SET
			size_bytes = excluded.size_bytes,
			mtime = excluded.mtime,
			byte_offset = excluded.byte_offset,
			last_line_uuid = excluded.last_line_uuid,
			last_line_at = excluded.last_line_at,
			item_id = excluded.item_id,
			state = excluded.state,
			open_offset = excluded.open_offset`+hashSet, args...)
	if err != nil {
		return fmt.Errorf("store: upsert source file %q: %w", f.Path, err)
	}
	return nil
}

// ListSourceFiles returns all tracked files of the source, including gone ones.
//
// @created-by T003
// @modified-by T005, T009
// @spec FR-006
func (s *Store) ListSourceFiles(ctx context.Context, sourceID int64) ([]SourceFile, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, source_id, path, size_bytes, mtime, byte_offset, last_line_uuid, last_line_at,
			item_id, state, open_offset, COALESCE(file_hash, '')
		 FROM source_files WHERE source_id = ? ORDER BY path`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("store: list source files of source %d: %w", sourceID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []SourceFile
	for rows.Next() {
		var (
			f                      SourceFile
			mtime, lastAt, lastUID sql.NullString
			itemID                 sql.NullInt64
		)
		if err := rows.Scan(&f.ID, &f.SourceID, &f.Path, &f.SizeBytes, &mtime, &f.ByteOffset,
			&lastUID, &lastAt, &itemID, &f.State, &f.OpenOffset, &f.FileHash); err != nil {
			return nil, fmt.Errorf("store: scan source file: %w", err)
		}
		f.LastLineUUID = lastUID.String
		if itemID.Valid {
			f.ItemID = &itemID.Int64
		}
		if f.MTime, err = parseOptTime(mtime); err != nil {
			return nil, fmt.Errorf("source file %q mtime: %w", f.Path, err)
		}
		if f.LastLineAt, err = parseOptTime(lastAt); err != nil {
			return nil, fmt.Errorf("source file %q last_line_at: %w", f.Path, err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list source files of source %d: %w", sourceID, err)
	}
	return out, nil
}

// MarkSourceFilesGone sets state 'gone' on the files with the given paths.
// Items and segments stay.
//
// @created-by T003
// @modified-by T005
// @spec FR-005
func (s *Store) MarkSourceFilesGone(ctx context.Context, sourceID int64, paths []string) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if len(paths) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin mark gone: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range paths {
		if _, err := tx.ExecContext(ctx,
			`UPDATE source_files SET state = 'gone' WHERE source_id = ? AND path = ?`,
			sourceID, p); err != nil {
			return fmt.Errorf("store: mark file %q gone: %w", p, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit mark gone: %w", err)
	}
	return nil
}

// ListOpenSegments returns the segments of the source with status "open".
//
// @created-by T003
// @modified-by T005
// @spec FR-006
func (s *Store) ListOpenSegments(ctx context.Context, sourceID int64) ([]OpenSegment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT g.id, g.item_id, i.external_id, g.seq, g.kind, COALESCE(g.from_uuid, ''),
			COALESCE(g.to_uuid, ''), g.started_at, g.ended_at, g.text, g.stats_json,
			g.content_hash, g.redactions
		 FROM segments g JOIN items i ON i.id = g.item_id
		 WHERE i.source_id = ? AND g.status = 'open'
		 ORDER BY g.item_id, g.seq`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("store: list open segments of source %d: %w", sourceID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []OpenSegment
	for rows.Next() {
		var (
			g            OpenSegment
			started, end string
		)
		if err := rows.Scan(&g.ID, &g.ItemID, &g.ExternalID, &g.Seq, &g.Kind, &g.FromUUID,
			&g.ToUUID, &started, &end, &g.Text, &g.StatsJSON, &g.ContentHash,
			&g.Redactions); err != nil {
			return nil, fmt.Errorf("store: scan open segment: %w", err)
		}
		if err := parseTimes([]timePair{{&g.StartedAt, started}, {&g.EndedAt, end}}); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list open segments of source %d: %w", sourceID, err)
	}
	return out, nil
}

// CloseSegments moves open segments to pending or skipped in one transaction.
// It fails for a segment that is not open. A close with AdvanceFiles also moves
// open_offset of the item files to byte_offset in the same transaction.
//
// @created-by T003
// @modified-by T005, T028
// @spec FR-006
func (s *Store) CloseSegments(ctx context.Context, closes []SegmentClose) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	for _, c := range closes {
		switch {
		case c.Status != "pending" && c.Status != "skipped":
			return fmt.Errorf("%w: close status %q", ErrInvalidSegment, c.Status)
		case c.Status == "skipped" && c.SkipReason == "":
			return fmt.Errorf("%w: skipped segment %d without reason", ErrInvalidSegment, c.SegmentID)
		case c.Kind != "" && !segmentKinds[c.Kind]:
			return fmt.Errorf("%w: unknown kind %q", ErrInvalidSegment, c.Kind)
		}
	}
	if len(closes) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin close segments: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range closes {
		res, err := tx.ExecContext(ctx,
			`UPDATE segments SET status = ?, skip_reason = NULLIF(?, ''),
				kind = CASE WHEN ? = '' THEN kind ELSE ? END
			 WHERE id = ? AND status = 'open'`,
			c.Status, c.SkipReason, c.Kind, c.Kind, c.SegmentID)
		if err != nil {
			return fmt.Errorf("store: close segment %d: %w", c.SegmentID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("store: close segment %d: %w", c.SegmentID, err)
		}
		if n == 0 {
			return fmt.Errorf("%w: segment %d is not open", ErrInvalidSegment, c.SegmentID)
		}
		if c.AdvanceFiles {
			if _, err := tx.ExecContext(ctx,
				`UPDATE source_files SET open_offset = byte_offset
				 WHERE item_id = (SELECT item_id FROM segments WHERE id = ?)`, c.SegmentID); err != nil {
				return fmt.Errorf("store: advance files of segment %d: %w", c.SegmentID, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit close segments: %w", err)
	}
	return nil
}

// GetItemByExternalID returns the item of the source with the given external ID
// or ErrNotFound.
//
// @created-by T003
// @modified-by T005
// @spec FR-006
func (s *Store) GetItemByExternalID(ctx context.Context, sourceID int64, externalID string) (Item, error) {
	it, err := scanItem(s.db.QueryRowContext(ctx,
		`SELECT `+itemColumns+` FROM items WHERE source_id = ? AND external_id = ?`,
		sourceID, externalID))
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, fmt.Errorf("%w: item of source %d", ErrNotFound, sourceID)
	}
	if err != nil {
		return Item{}, fmt.Errorf("store: get item of source %d: %w", sourceID, err)
	}
	return it, nil
}

// EnsureSource creates the source row only when no source of the same kind exists.
// It returns the ID and whether the row was created; an existing row stays unchanged.
//
// @created-by T003
// @modified-by T005
// @spec FR-001
func (s *Store) EnsureSource(ctx context.Context, src Source) (int64, bool, error) {
	if s.mode == ReadOnly {
		return 0, false, ErrReadOnly
	}
	var id int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM sources WHERE kind = ? ORDER BY id LIMIT 1`, src.Kind).Scan(&id)
	switch {
	case err == nil:
		return id, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return 0, false, fmt.Errorf("store: find source of kind %q: %w", src.Kind, err)
	}
	id, err = s.UpsertSource(ctx, src)
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// BackfillProgress returns the backfill progress per source ID.
//
// @created-by T003
// @modified-by T005
// @spec FR-026
func (s *Store) BackfillProgress(ctx context.Context) (map[int64]Progress, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT source_id, COUNT(*), COALESCE(SUM(mtime IS NOT NULL), 0)
		 FROM source_files WHERE state != 'gone' GROUP BY source_id`)
	if err != nil {
		return nil, fmt.Errorf("store: backfill progress: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]Progress{}
	for rows.Next() {
		var (
			id int64
			p  Progress
		)
		if err := rows.Scan(&id, &p.Total, &p.Processed); err != nil {
			return nil, fmt.Errorf("store: scan backfill progress: %w", err)
		}
		out[id] = p
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: backfill progress: %w", err)
	}
	return out, nil
}
