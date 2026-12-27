package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Card is a search card: a short LLM-made summary of one or more segments of an item.
//
// @created-by T009
// @spec FR-007
type Card struct {
	ID            int64
	ItemID        int64
	SegmentID     *int64
	BatchID       *int64
	Seq           int
	ProjectID     *int64
	Namespace     string // default "personal"
	Type          string // note, decision, task, error_fix, howto, person, idea, run
	Title         string
	Summary       string
	Keywords      string
	Questions     string
	AtomsJSON     string
	AtomsText     string
	Importance    int // 1..3
	Pinned        bool
	OccurredAt    time.Time // required; stored as RFC 3339 UTC text with milliseconds
	Model         string
	PromptVersion int
	TokensIn      int
	TokensOut     int
	CostUSD       float64
	CreatedAt     time.Time
	UpdatedAt     time.Time
	// UID is the stable card id across instances (a ULID).
	//
	// @created-by T008
	UID string
	// Origin is the instance id that made the card.
	//
	// @created-by T008
	Origin string
	// SyncHash is the hash of the last synced content; empty for own cards.
	//
	// @created-by T008
	SyncHash string
	// ProfileID is the id of the card profile that made the card; empty is saved as "default".
	//
	// @created-by T006
	ProfileID string
	// ProfileVersion is the version of that profile; zero is saved as 1.
	//
	// @created-by T006
	ProfileVersion int
}

// CardFilter selects cards for ListCards. Zero fields mean "no filter".
//
// @created-by T009
// @spec FR-007
type CardFilter struct {
	ItemID    int64
	Namespace string
	Type      string
	Limit     int // 0 means no limit
}

// defaultNamespace is used when a card has no namespace.
//
// @created-by T010
const defaultNamespace = "personal"

// cardTypes lists the allowed card types.
//
// @created-by T010
// @modified-by T005
// @modified-by T005
var cardTypes = map[string]bool{
	"note": true, "decision": true, "task": true, "error_fix": true,
	"howto": true, "person": true, "idea": true, "run": true, "outcome": true,
}

// customTypeID is the id rule of a custom card type: a lowercase letter, then
// lowercase letters, digits or hyphens, 2 to 40 characters in all.
//
// @created-by T029
// @spec FR-017
var customTypeID = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)

// ValidCardType reports whether t is an allowed card type: a built-in type,
// outcome, or a custom type id.
//
// @created-by T033
// @modified-by T029
// @spec FR-015
// @spec FR-017
// @spec FR-018
func ValidCardType(t string) bool { return cardTypes[t] || customTypeID.MatchString(t) }

// cardColumns is the column list used by every card SELECT.
//
// @created-by T010
const cardColumns = `id, item_id, segment_id, batch_id, seq, project_id, namespace, card_type,
	title, summary, keywords, questions, atoms_json, atoms_text, importance, pinned,
	occurred_at, COALESCE(model, ''), prompt_version, tokens_in, tokens_out, cost_usd,
	created_at, updated_at, COALESCE(uid, ''), COALESCE(origin, ''), COALESCE(sync_hash, ''),
	profile_id, profile_version`

// validateCard checks the rules from data-model.md and fills the namespace default.
//
// @created-by T010
// @modified-by T029
// @spec FR-007
func validateCard(c *Card) error {
	if c.Namespace == "" {
		c.Namespace = defaultNamespace
	}
	switch {
	case c.ItemID <= 0:
		return fmt.Errorf("%w: item id %d is not positive", ErrInvalidCard, c.ItemID)
	case c.Seq < 0:
		return fmt.Errorf("%w: negative seq %d", ErrInvalidCard, c.Seq)
	case c.OccurredAt.IsZero():
		return fmt.Errorf("%w: zero occurred_at", ErrInvalidCard)
	case c.Importance < 1 || c.Importance > 4:
		return fmt.Errorf("%w: importance %d is not in 1..4", ErrInvalidCard, c.Importance)
	case strings.TrimSpace(c.Title) == "":
		return fmt.Errorf("%w: empty title", ErrInvalidCard)
	case strings.TrimSpace(c.Summary) == "":
		return fmt.Errorf("%w: empty summary", ErrInvalidCard)
	case !ValidCardType(c.Type):
		return fmt.Errorf("%w: unknown type %q", ErrInvalidCard, c.Type)
	}
	return nil
}

// nullInt64 converts an optional ID to a SQL value.
//
// @created-by T010
func nullInt64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

// timeLayout is the fixed-width UTC layout of every stored time. It has exactly
// three fraction digits, the same as the SQLite default strftime('%Y-%m-%dT%H:%M:%fZ'),
// so text order is time order.
//
// @created-by T010
const timeLayout = "2006-01-02T15:04:05.000Z07:00"

// formatTime renders a time as fixed-width RFC 3339 UTC text with milliseconds.
// Precision below one millisecond is dropped.
//
// @created-by T010
func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// boolToInt converts a bool to the 0/1 value SQLite stores.
//
// @created-by T010
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// atomsJSONOrDefault returns "[]" for an empty atoms value.
//
// @created-by T010
func atomsJSONOrDefault(v string) string {
	if v == "" {
		return "[]"
	}
	return v
}

// promptVersionOrDefault returns 1 for an unset prompt version.
//
// @created-by T010
func promptVersionOrDefault(v int) int {
	if v == 0 {
		return 1
	}
	return v
}

// cardArgs returns the column values shared by INSERT and UPDATE, in column order
// from item_id to cost_usd.
//
// @created-by T010
func cardArgs(c Card) []any {
	return []any{
		c.ItemID, nullInt64(c.SegmentID), nullInt64(c.BatchID), c.Seq, nullInt64(c.ProjectID),
		c.Namespace, c.Type, c.Title, c.Summary, c.Keywords, c.Questions,
		atomsJSONOrDefault(c.AtomsJSON), c.AtomsText, c.Importance, boolToInt(c.Pinned),
		formatTime(c.OccurredAt), c.Model, promptVersionOrDefault(c.PromptVersion),
		c.TokensIn, c.TokensOut, c.CostUSD,
	}
}

// scanner is satisfied by *sql.Row and *sql.Rows.
//
// @created-by T010
type scanner interface {
	Scan(dest ...any) error
}

// scanCard reads one row selected with cardColumns.
//
// @created-by T010
func scanCard(r scanner) (Card, error) {
	var (
		c                          Card
		segID, batchID, projID     sql.NullInt64
		pinned                     int
		occurred, created, updated string
	)
	err := r.Scan(&c.ID, &c.ItemID, &segID, &batchID, &c.Seq, &projID, &c.Namespace, &c.Type,
		&c.Title, &c.Summary, &c.Keywords, &c.Questions, &c.AtomsJSON, &c.AtomsText,
		&c.Importance, &pinned, &occurred, &c.Model, &c.PromptVersion, &c.TokensIn,
		&c.TokensOut, &c.CostUSD, &created, &updated, &c.UID, &c.Origin, &c.SyncHash,
		&c.ProfileID, &c.ProfileVersion)
	if err != nil {
		return Card{}, err
	}
	for _, v := range []struct {
		dst *time.Time
		src string
	}{{&c.OccurredAt, occurred}, {&c.CreatedAt, created}, {&c.UpdatedAt, updated}} {
		t, perr := time.Parse(time.RFC3339Nano, v.src)
		if perr != nil {
			return Card{}, fmt.Errorf("store: parse card time %q: %w", v.src, perr)
		}
		*v.dst = t.UTC()
	}
	if segID.Valid {
		c.SegmentID = &segID.Int64
	}
	if batchID.Valid {
		c.BatchID = &batchID.Int64
	}
	if projID.Valid {
		c.ProjectID = &projID.Int64
	}
	c.Pinned = pinned != 0
	return c, nil
}

// requireAffected returns ErrNotFound when a statement changed no row.
//
// @created-by T010
func requireAffected(res sql.Result, id int64) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: card %d rows affected: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: card %d", ErrNotFound, id)
	}
	return nil
}

// CreateCard validates and inserts a card and returns its ID.
//
// Callers redact collected text (pkg/redact) before they call the store.
//
// @created-by T009
// @modified-by T010
// @spec FR-007
func (s *Store) CreateCard(ctx context.Context, c Card) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	if err := validateCard(&c); err != nil {
		return 0, err
	}
	if err := s.assignIdentity(&c); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, insertCardSQL, insertCardArgs(c)...)
	if err != nil {
		return 0, fmt.Errorf("store: create card: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: create card id: %w", err)
	}
	return id, nil
}

// GetCard returns the card with the given ID or ErrNotFound.
//
// @created-by T009
// @modified-by T010
// @spec FR-007
func (s *Store) GetCard(ctx context.Context, id int64) (Card, error) {
	c, err := scanCard(s.db.QueryRowContext(ctx,
		`SELECT `+cardColumns+` FROM cards WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Card{}, fmt.Errorf("%w: card %d", ErrNotFound, id)
	}
	if err != nil {
		return Card{}, fmt.Errorf("store: get card %d: %w", id, err)
	}
	return c, nil
}

// UpdateCard validates and updates a card by its ID.
//
// @created-by T009
// @modified-by T010
// @spec FR-007
func (s *Store) UpdateCard(ctx context.Context, c Card) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if err := validateCard(&c); err != nil {
		return err
	}
	if err := s.foreignOwner(ctx, s.db, c.ID); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE cards SET item_id = ?, segment_id = ?, batch_id = ?, seq = ?, project_id = ?,
			namespace = ?, card_type = ?, title = ?, summary = ?, keywords = ?, questions = ?,
			atoms_json = ?, atoms_text = ?, importance = ?, pinned = ?, occurred_at = ?,
			model = NULLIF(?, ''), prompt_version = ?, tokens_in = ?, tokens_out = ?, cost_usd = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
		 WHERE id = ?`,
		append(cardArgs(c), c.ID)...)
	if err != nil {
		return fmt.Errorf("store: update card %d: %w", c.ID, err)
	}
	return requireAffected(res, c.ID)
}

// DeleteCard removes the card with the given ID or returns ErrNotFound.
//
// @created-by T009
// @modified-by T010
// @spec FR-007
func (s *Store) DeleteCard(ctx context.Context, id int64) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if err := s.foreignOwner(ctx, s.db, id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM cards WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete card %d: %w", id, err)
	}
	return requireAffected(res, id)
}

// ListCards returns the cards that match the filter, newest first.
//
// @created-by T009
// @modified-by T010
// @spec FR-007
func (s *Store) ListCards(ctx context.Context, f CardFilter) ([]Card, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = -1 // SQLite: a negative LIMIT means no limit
	}
	const q = `SELECT ` + cardColumns + ` FROM cards
		WHERE (? = 0 OR item_id = ?)
		  AND (? = '' OR namespace = ?)
		  AND (? = '' OR card_type = ?)
		ORDER BY occurred_at DESC, id DESC
		LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q,
		f.ItemID, f.ItemID, f.Namespace, f.Namespace, f.Type, f.Type, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Card
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, fmt.Errorf("store: list cards: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list cards: %w", err)
	}
	return out, nil
}

// insertCardSQL inserts one card row, including its identity columns.
//
// @created-by T009
// @spec FR-004
const insertCardSQL = `INSERT INTO cards(item_id, segment_id, batch_id, seq, project_id, namespace, card_type,
	title, summary, keywords, questions, atoms_json, atoms_text, importance, pinned,
	occurred_at, model, prompt_version, tokens_in, tokens_out, cost_usd, uid, origin, sync_hash,
	profile_id, profile_version)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)`

// insertCardArgs returns the values for insertCardSQL.
//
// @created-by T009
// @spec FR-004
func insertCardArgs(c Card) []any {
	return append(cardArgs(c), c.UID, c.Origin, c.SyncHash,
		profileIDOrDefault(c.ProfileID), profileVersionOrDefault(c.ProfileVersion))
}

// defaultProfileID is the id of the built-in card profile.
//
// @created-by T007
const defaultProfileID = "default"

// profileIDOrDefault returns "default" for an unset profile id.
//
// @created-by T007
// @spec FR-023
func profileIDOrDefault(id string) string {
	if id == "" {
		return defaultProfileID
	}
	return id
}

// profileVersionOrDefault returns 1 for an unset profile version.
//
// @created-by T007
// @spec FR-023
func profileVersionOrDefault(v int) int {
	if v <= 0 {
		return 1
	}
	return v
}
