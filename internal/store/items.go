package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrInvalidItem is returned when an item fails validation.
//
// @created-by T012
var ErrInvalidItem = errors.New("store: invalid item")

// ErrInvalidSegment is returned when a segment fails validation.
//
// @created-by T012
var ErrInvalidSegment = errors.New("store: invalid segment")

// Item is one session, e-mail, issue or page. It holds metadata only;
// the text lives in its segments.
//
// @created-by T012
// @spec FR-007
type Item struct {
	ID         int64
	SourceID   int64
	ExternalID string // sessionId, message-id, issue number, page id
	Kind       string // session, email, issue, pr, commit, page, note, outcome, file
	ProjectID  *int64
	Title      string
	URL        string
	Author     string
	MetaJSON   string // default "{}"
	StartedAt  *time.Time
	OccurredAt time.Time // time of the last event; the base for freshness
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// StaleAt is set when the markdown file is gone or its source is removed; nil means active.
	// The store reads and writes it in ApplyDocUpdate and MarkDocsStale.
	//
	// @created-by T008
	StaleAt *time.Time
}

// Segment is a piece of an item that goes to the LLM. Status is the queue state;
// the queue logic itself belongs to feature 005.
//
// @created-by T012
// @spec FR-007
type Segment struct {
	ID            int64
	ItemID        int64
	Seq           int
	Kind          string // dialog (default), run, doc
	FromUUID      string
	ToUUID        string
	StartedAt     time.Time
	EndedAt       time.Time
	Text          string
	TextChars     int // 0 means "count the runes of Text"
	StatsJSON     string
	ContentHash   string
	Redactions    int
	BatchID       *int64
	Status        string // pending (default), processing, carded, skipped, failed
	SkipReason    string
	Attempts      int
	NextAttemptAt *time.Time
	LastError     string
	CreatedAt     time.Time
}

// itemKinds lists the allowed item kinds.
//
// @created-by T012
// @modified-by T038
// @modified-by T008
// @modified-by T005
var itemKinds = map[string]bool{
	"session": true, "email": true, "issue": true, "pr": true,
	"commit": true, "page": true, "note": true, "outcome": true, "file": true,
}

// segmentKinds lists the allowed segment kinds.
//
// @created-by T012
var segmentKinds = map[string]bool{"dialog": true, "run": true, "doc": true}

// segmentStatuses lists the allowed segment queue states. "open" marks the last,
// still growing segment of a session (schema version 2).
//
// @created-by T012
// @modified-by T004
var segmentStatuses = map[string]bool{
	"pending": true, "processing": true, "carded": true, "skipped": true, "failed": true,
	"open": true,
}

// itemColumns is the column list used by every item SELECT.
//
// @created-by T012
const itemColumns = `id, source_id, external_id, kind, project_id, COALESCE(title, ''),
	COALESCE(url, ''), COALESCE(author, ''), meta_json, started_at, occurred_at,
	created_at, updated_at`

// segmentColumns is the column list used by every segment SELECT.
//
// @created-by T012
const segmentColumns = `id, item_id, seq, kind, COALESCE(from_uuid, ''), COALESCE(to_uuid, ''),
	started_at, ended_at, text, text_chars, stats_json, content_hash, redactions, batch_id,
	status, COALESCE(skip_reason, ''), attempts, next_attempt_at, COALESCE(last_error, ''),
	created_at`

// validateItem checks the item rules and fills the defaults.
//
// @created-by T012
// @spec FR-007
func validateItem(i *Item) error { return validateItemKind(i, nil) }

// validateItemRegistered is validateItem for a store: an item kind that a module registered as a
// derived kind is allowed too (T012, T052).
//
// @created-by T052
func (s *Store) validateItemRegistered(i *Item) error {
	return validateItemKind(i, func(kind string) bool {
		_, ok := s.derivedKind(kind)
		return ok
	})
}

// validateItemKind is validateItem with an extra kind check: a kind that the core list does not
// have is allowed when extra returns true for it (nil means no extra kinds).
//
// @created-by T012
func validateItemKind(i *Item, extra func(string) bool) error {
	if i.MetaJSON == "" {
		i.MetaJSON = "{}"
	}
	switch {
	case strings.TrimSpace(i.ExternalID) == "":
		return fmt.Errorf("%w: empty external id", ErrInvalidItem)
	case !itemKinds[i.Kind] && (extra == nil || !extra(i.Kind)):
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidItem, i.Kind)
	case i.OccurredAt.IsZero():
		return fmt.Errorf("%w: zero occurred_at", ErrInvalidItem)
	}
	return nil
}

// validateSegment checks the segment rules and fills the defaults.
//
// @created-by T012
// @spec FR-007
func validateSegment(g *Segment) error {
	if g.Kind == "" {
		g.Kind = "dialog"
	}
	if g.Status == "" {
		g.Status = "pending"
	}
	if g.StatsJSON == "" {
		g.StatsJSON = "{}"
	}
	if g.TextChars == 0 {
		g.TextChars = utf8.RuneCountInString(g.Text)
	}
	switch {
	case g.Seq < 0:
		return fmt.Errorf("%w: negative seq %d", ErrInvalidSegment, g.Seq)
	case !segmentKinds[g.Kind]:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidSegment, g.Kind)
	case !segmentStatuses[g.Status]:
		return fmt.Errorf("%w: unknown status %q", ErrInvalidSegment, g.Status)
	case g.Text == "":
		return fmt.Errorf("%w: empty text", ErrInvalidSegment)
	case g.ContentHash == "":
		return fmt.Errorf("%w: empty content hash", ErrInvalidSegment)
	case g.StartedAt.IsZero() || g.EndedAt.IsZero():
		return fmt.Errorf("%w: zero started_at or ended_at", ErrInvalidSegment)
	}
	return nil
}

// nullTime converts an optional time to RFC 3339 UTC text or NULL.
//
// @created-by T012
func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return formatTime(*t)
}

// parseOptTime parses an optional RFC 3339 text column.
//
// @created-by T012
func parseOptTime(v sql.NullString) (*time.Time, error) {
	if !v.Valid {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return nil, fmt.Errorf("store: parse time %q: %w", v.String, err)
	}
	t = t.UTC()
	return &t, nil
}

// parseTimes parses required RFC 3339 text columns into their targets.
//
// @created-by T012
func parseTimes(pairs []timePair) error {
	for _, p := range pairs {
		t, err := time.Parse(time.RFC3339Nano, p.src)
		if err != nil {
			return fmt.Errorf("store: parse time %q: %w", p.src, err)
		}
		*p.dst = t.UTC()
	}
	return nil
}

// timePair couples a stored time text with the field that receives it.
//
// @created-by T012
type timePair struct {
	dst *time.Time
	src string
}

// scanItem reads one row selected with itemColumns.
//
// @created-by T012
func scanItem(r scanner) (Item, error) {
	var (
		it                         Item
		projID                     sql.NullInt64
		started                    sql.NullString
		occurred, created, updated string
	)
	err := r.Scan(&it.ID, &it.SourceID, &it.ExternalID, &it.Kind, &projID, &it.Title,
		&it.URL, &it.Author, &it.MetaJSON, &started, &occurred, &created, &updated)
	if err != nil {
		return Item{}, err
	}
	if err := parseTimes([]timePair{
		{&it.OccurredAt, occurred}, {&it.CreatedAt, created}, {&it.UpdatedAt, updated},
	}); err != nil {
		return Item{}, err
	}
	if it.StartedAt, err = parseOptTime(started); err != nil {
		return Item{}, err
	}
	if projID.Valid {
		it.ProjectID = &projID.Int64
	}
	return it, nil
}

// scanSegment reads one row selected with segmentColumns.
//
// @created-by T012
func scanSegment(r scanner) (Segment, error) {
	var (
		g                       Segment
		batchID                 sql.NullInt64
		next                    sql.NullString
		started, ended, created string
	)
	err := r.Scan(&g.ID, &g.ItemID, &g.Seq, &g.Kind, &g.FromUUID, &g.ToUUID, &started, &ended,
		&g.Text, &g.TextChars, &g.StatsJSON, &g.ContentHash, &g.Redactions, &batchID,
		&g.Status, &g.SkipReason, &g.Attempts, &next, &g.LastError, &created)
	if err != nil {
		return Segment{}, err
	}
	if err := parseTimes([]timePair{
		{&g.StartedAt, started}, {&g.EndedAt, ended}, {&g.CreatedAt, created},
	}); err != nil {
		return Segment{}, err
	}
	if g.NextAttemptAt, err = parseOptTime(next); err != nil {
		return Segment{}, err
	}
	if batchID.Valid {
		g.BatchID = &batchID.Int64
	}
	return g, nil
}

// itemArgs returns the column values shared by INSERT and UPDATE, in column order
// from source_id to occurred_at.
//
// @created-by T012
func itemArgs(i Item) []any {
	return []any{
		i.SourceID, i.ExternalID, i.Kind, nullInt64(i.ProjectID), i.Title, i.URL, i.Author,
		i.MetaJSON, nullTime(i.StartedAt), formatTime(i.OccurredAt),
	}
}

// CreateItem validates and inserts an item and returns its ID.
// The pair (source_id, external_id) must be unique.
//
// @created-by T012
// @spec FR-007
func (s *Store) CreateItem(ctx context.Context, i Item) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if err := s.validateItemRegistered(&i); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO items(source_id, external_id, kind, project_id, title, url, author,
			meta_json, started_at, occurred_at)
		 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)`,
		itemArgs(i)...)
	if err != nil {
		return 0, fmt.Errorf("store: create item: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: create item id: %w", err)
	}
	return id, nil
}

// GetItem returns the item with the given ID or ErrNotFound.
//
// @created-by T012
// @spec FR-007
func (s *Store) GetItem(ctx context.Context, id int64) (Item, error) {
	it, err := scanItem(s.db.QueryRowContext(ctx,
		`SELECT `+itemColumns+` FROM items WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, fmt.Errorf("%w: item %d", ErrNotFound, id)
	}
	if err != nil {
		return Item{}, fmt.Errorf("store: get item %d: %w", id, err)
	}
	return it, nil
}

// UpdateItem validates and updates an item by its ID and refreshes updated_at.
//
// @created-by T012
// @spec FR-007
func (s *Store) UpdateItem(ctx context.Context, i Item) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if err := s.validateItemRegistered(&i); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE items SET source_id = ?, external_id = ?, kind = ?, project_id = ?,
			title = NULLIF(?, ''), url = NULLIF(?, ''), author = NULLIF(?, ''),
			meta_json = ?, started_at = ?, occurred_at = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE id = ?`,
		append(itemArgs(i), i.ID)...)
	if err != nil {
		return fmt.Errorf("store: update item %d: %w", i.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update item %d rows affected: %w", i.ID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: item %d", ErrNotFound, i.ID)
	}
	return nil
}

// CreateSegment validates and inserts a segment and returns its ID.
// The pair (item_id, seq) must be unique and the item must exist.
//
// Callers redact collected text (pkg/redact) before they call the store.
//
// @created-by T012
// @spec FR-007
func (s *Store) CreateSegment(ctx context.Context, g Segment) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if err := validateSegment(&g); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO segments(item_id, seq, kind, from_uuid, to_uuid, started_at, ended_at,
			text, text_chars, stats_json, content_hash, redactions, batch_id, status,
			skip_reason, attempts, next_attempt_at, last_error)
		 VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?,
			NULLIF(?, ''), ?, ?, NULLIF(?, ''))`,
		g.ItemID, g.Seq, g.Kind, g.FromUUID, g.ToUUID, formatTime(g.StartedAt),
		formatTime(g.EndedAt), g.Text, g.TextChars, g.StatsJSON, g.ContentHash, g.Redactions,
		nullInt64(g.BatchID), g.Status, g.SkipReason, g.Attempts, nullTime(g.NextAttemptAt),
		g.LastError)
	if err != nil {
		return 0, fmt.Errorf("store: create segment: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: create segment id: %w", err)
	}
	return id, nil
}

// GetSegment returns the segment with the given ID or ErrNotFound.
//
// @created-by T012
// @spec FR-007
func (s *Store) GetSegment(ctx context.Context, id int64) (Segment, error) {
	g, err := scanSegment(s.db.QueryRowContext(ctx,
		`SELECT `+segmentColumns+` FROM segments WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Segment{}, fmt.Errorf("%w: segment %d", ErrNotFound, id)
	}
	if err != nil {
		return Segment{}, fmt.Errorf("store: get segment %d: %w", id, err)
	}
	return g, nil
}

// ListSegmentsByItem returns the segments of an item ordered by seq.
// An item without segments gives an empty list.
//
// @created-by T012
// @spec FR-007
func (s *Store) ListSegmentsByItem(ctx context.Context, itemID int64) ([]Segment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+segmentColumns+` FROM segments WHERE item_id = ? ORDER BY seq`, itemID)
	if err != nil {
		return nil, fmt.Errorf("store: list segments of item %d: %w", itemID, err)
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
		return nil, fmt.Errorf("store: list segments of item %d: %w", itemID, err)
	}
	return out, nil
}
