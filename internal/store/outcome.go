package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// outcomeSourceName is the name of the one source that holds agent outcomes.
//
// @created-by T038
const outcomeSourceName = "Agent outcomes"

// OutcomeRecord is one agent outcome ready to store: the item, its cards and
// the entities of each card. Entities[i] belongs to Cards[i]. Cards[0] is the
// outcome card; the other cards are decision cards.
//
// @created-by T030
// @spec FR-043
type OutcomeRecord struct {
	Project  string
	Item     Item
	Cards    []CardInput
	Entities [][]EntityInput
}

// OutcomeIDs is the result of storing an outcome.
//
// @created-by T030
// @spec FR-043
type OutcomeIDs struct {
	OutcomeCardID   int64
	DecisionCardIDs []int64
	Duplicate       bool // the same outcome was stored before; the ids are the existing ones
}

// RecordOutcome stores one agent outcome in a single transaction: the outcome
// source, the project, the item, the cards, their entities and links. A repeated
// external_id returns the existing ids with Duplicate set and stores nothing.
//
// @created-by T031
// @modified-by T038
// @spec FR-043, FR-045
func (s *Store) RecordOutcome(ctx context.Context, rec OutcomeRecord) (OutcomeIDs, error) {
	if s.mode == ReadOnly {
		return OutcomeIDs{}, ErrReadOnly
	}
	if len(rec.Cards) == 0 || strings.TrimSpace(rec.Project) == "" {
		return OutcomeIDs{}, fmt.Errorf("%w: outcome needs a project and at least one card", ErrInvalidCard)
	}
	if err := validateItem(&rec.Item); err != nil {
		return OutcomeIDs{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OutcomeIDs{}, fmt.Errorf("store: begin outcome: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ids, err := s.recordOutcomeTx(ctx, tx, rec)
	if err != nil {
		return OutcomeIDs{}, err
	}
	if err := tx.Commit(); err != nil {
		return OutcomeIDs{}, fmt.Errorf("store: commit outcome: %w", err)
	}
	return ids, nil
}

// recordOutcomeTx runs the steps of RecordOutcome inside the transaction.
//
// @created-by T038
// @spec FR-043, FR-045
func (s *Store) recordOutcomeTx(ctx context.Context, tx *sql.Tx, rec OutcomeRecord) (OutcomeIDs, error) {
	sourceID, namespace, err := ensureSourceTx(ctx, tx, "outcome", outcomeSourceName)
	if err != nil {
		return OutcomeIDs{}, err
	}
	projectID, _, err := ensureProjectTx(ctx, tx, rec.Project, rec.Project, "")
	if err != nil {
		return OutcomeIDs{}, err
	}
	it := rec.Item
	it.SourceID, it.ProjectID = sourceID, &projectID
	res, err := tx.ExecContext(ctx,
		`INSERT INTO items(source_id, external_id, kind, project_id, title, url, author,
			meta_json, started_at, occurred_at)
		 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
		 ON CONFLICT(source_id, external_id) DO NOTHING`, itemArgs(it)...)
	if err != nil {
		return OutcomeIDs{}, fmt.Errorf("store: insert outcome item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return existingOutcomeTx(ctx, tx, sourceID, it.ExternalID)
	}
	itemID, err := res.LastInsertId()
	if err != nil {
		return OutcomeIDs{}, fmt.Errorf("store: outcome item id: %w", err)
	}

	ids := make([]int64, 0, len(rec.Cards))
	inputs := make([]CardInput, len(rec.Cards))
	for i, in := range rec.Cards {
		c := in.Card
		c.ItemID, c.Seq, c.Namespace, c.ProjectID = itemID, i, namespace, &projectID
		c.SegmentID, c.BatchID, c.Pinned = nil, nil, false
		if err := validateCard(&c); err != nil {
			return OutcomeIDs{}, err
		}
		id, err := s.insertCardTx(ctx, tx, c)
		if err != nil {
			return OutcomeIDs{}, err
		}
		ids = append(ids, id)
		inputs[i] = CardInput{Card: c}
		if i < len(rec.Entities) {
			inputs[i].Entities = rec.Entities[i]
		}
	}
	extra, err := projectEntitiesInTextTx(ctx, tx, projectID, inputs[0].Card.Title+" "+inputs[0].Card.Summary)
	if err != nil {
		return OutcomeIDs{}, err
	}
	inputs[0].Entities = append(append([]EntityInput(nil), inputs[0].Entities...), extra...)

	if err := linkGraphTx(ctx, tx, inputs, ids); err != nil {
		return OutcomeIDs{}, err
	}
	if err := linkOutcomeDecisionsTx(ctx, tx, ids); err != nil {
		return OutcomeIDs{}, err
	}
	return OutcomeIDs{OutcomeCardID: ids[0], DecisionCardIDs: ids[1:]}, nil
}

// ensureSourceTx returns the id and namespace of the source with this name and
// creates it with the kind when it does not exist. A source of the same name
// with another kind is an error.
//
// @created-by T003
// @spec FR-001
func ensureSourceTx(ctx context.Context, tx *sql.Tx, kind, name string) (id int64, namespace string, err error) {
	var gotKind string
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO sources(kind, name, namespace, enabled) VALUES (?, ?, ?, 1)
		 ON CONFLICT(name) DO UPDATE SET name = excluded.name
		 RETURNING id, namespace, kind`, kind, name, defaultNamespace).Scan(&id, &namespace, &gotKind); err != nil {
		return 0, "", fmt.Errorf("store: %s source: %w", kind, err)
	}
	if gotKind != kind {
		return 0, "", fmt.Errorf("store: source %q has kind %q, want %s", name, gotKind, kind)
	}
	return id, namespace, nil
}

// existingOutcomeTx reads the card ids of an outcome that was stored before.
//
// @created-by T038
// @spec FR-043
func existingOutcomeTx(ctx context.Context, tx *sql.Tx, sourceID int64, externalID string) (OutcomeIDs, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT c.id FROM cards c JOIN items i ON i.id = c.item_id
		 WHERE i.source_id = ? AND i.external_id = ? ORDER BY c.seq`, sourceID, externalID)
	if err != nil {
		return OutcomeIDs{}, fmt.Errorf("store: read existing outcome cards: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var all []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return OutcomeIDs{}, fmt.Errorf("store: scan existing outcome card: %w", err)
		}
		all = append(all, id)
	}
	if err := rows.Err(); err != nil {
		return OutcomeIDs{}, fmt.Errorf("store: read existing outcome cards: %w", err)
	}
	if len(all) == 0 {
		return OutcomeIDs{}, fmt.Errorf("%w: outcome %q has no cards", ErrNotFound, externalID)
	}
	return OutcomeIDs{OutcomeCardID: all[0], DecisionCardIDs: all[1:], Duplicate: true}, nil
}

// projectEntitiesInTextTx returns the tech and topic entities that cards of the
// project already use and whose name is a whole word (or phrase) of the text.
//
// @created-by T038
// @spec FR-045
func projectEntitiesInTextTx(ctx context.Context, tx *sql.Tx, projectID int64, text string) ([]EntityInput, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT DISTINCT e.kind, e.name FROM entities e
		 JOIN card_entities ce ON ce.entity_id = e.id
		 JOIN cards c ON c.id = ce.card_id
		 WHERE c.project_id = ? AND e.kind IN ('tech', 'topic')
		 ORDER BY e.kind, e.name`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list project entities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []EntityInput
	for rows.Next() {
		var e EntityInput
		if err := rows.Scan(&e.Kind, &e.Name); err != nil {
			return nil, fmt.Errorf("store: scan project entity: %w", err)
		}
		if containsWholeWord(text, e.Name) {
			out = append(out, e)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read project entities: %w", err)
	}
	return out, nil
}

// containsWholeWord reports whether name appears in text as a whole word or
// phrase, ignoring case. A letter, digit or underscore next to it is not a boundary.
//
// @created-by T038
func containsWholeWord(text, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	text, name = strings.ToLower(text), strings.ToLower(name)
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	for from := 0; from <= len(text)-len(name); {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(name)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if (start == 0 || !isWord(before)) && (end == len(text) || !isWord(after)) {
			return true
		}
		from = start + 1
	}
	return false
}

// linkOutcomeDecisionsTx links the outcome card (ids[0]) and each decision card
// as related/auto in both directions. An existing link is kept.
//
// @created-by T038
// @spec FR-045
func linkOutcomeDecisionsTx(ctx context.Context, tx *sql.Tx, ids []int64) error {
	for _, dec := range ids[1:] {
		for _, pair := range [2][2]int64{{ids[0], dec}, {dec, ids[0]}} {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
				 VALUES (?, ?, 'related', 1.0, 'auto')
				 ON CONFLICT(src_card_id, dst_card_id, relation) DO NOTHING`,
				pair[0], pair[1]); err != nil {
				return fmt.Errorf("store: link outcome cards %d->%d: %w", pair[0], pair[1], err)
			}
			if err := refreshLinkScope(ctx, tx, pair[0], pair[1]); err != nil {
				return err
			}
		}
	}
	return nil
}
