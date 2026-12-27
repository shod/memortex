package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidEntity is returned when an entity fails validation.
//
// @created-by T035
var ErrInvalidEntity = errors.New("store: invalid entity")

// ErrInvalidCardLink is returned when a card link fails validation.
//
// @created-by T035
var ErrInvalidCardLink = errors.New("store: invalid card link")

// entityKinds lists the allowed entity kinds.
//
// @created-by T035
var entityKinds = map[string]bool{"tech": true, "person": true, "topic": true, "org": true, "file": true}

// cardLinkRelations lists the allowed card link relations.
//
// @created-by T035
// @modified-by T005
var cardLinkRelations = map[string]bool{"related": true, "supersedes": true, "fixes": true, "continues": true, "conflicts": true}

// Defaults for card link fields.
//
// @created-by T035
const (
	defaultLinkRelation = "related"
	defaultLinkOrigin   = "auto"
	defaultLinkWeight   = 1.0
)

// Entity is a named thing (technology, person, topic, ...) that cards mention.
// It is unique by (Kind, normalized Name).
//
// @created-by T035
// @spec FR-006
type Entity struct {
	ID          int64
	Kind        string // tech, person, topic, org, file
	Name        string // normalized on write: trimmed, lower case, inner spaces collapsed
	DisplayName string // as shown to the user; defaults to the trimmed input name
}

// CardLink is a directed relation between two cards.
//
// @created-by T035
// @spec FR-006
type CardLink struct {
	SrcCardID int64
	DstCardID int64
	Relation  string  // related (default), supersedes, fixes, continues
	Weight    float64 // default 1.0 when zero
	Origin    string  // auto (default) or manual
}

// normalizeEntityName trims, lower-cases and collapses inner white space.
//
// @created-by T035
func normalizeEntityName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// UpsertEntity inserts an entity or finds the one with the same kind and
// normalized name. It returns the entity ID. An existing display name is kept.
//
// @created-by T035
// @spec FR-006
func (s *Store) UpsertEntity(ctx context.Context, e Entity) (int64, error) {
	if s.mode == ReadOnly {
		return 0, ErrReadOnly
	}
	return upsertEntity(ctx, s.db, e)
}

// rowQuerier is the part of *sql.DB and *sql.Tx that the entity helpers use.
//
// @created-by T040
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// upsertEntity validates and normalizes the entity, then inserts it or finds the
// existing row. It runs on a pool or inside a transaction.
//
// @created-by T040
// @spec FR-006
func upsertEntity(ctx context.Context, q rowQuerier, e Entity) (int64, error) {
	if !entityKinds[e.Kind] {
		return 0, fmt.Errorf("%w: unknown kind %q", ErrInvalidEntity, e.Kind)
	}
	name := normalizeEntityName(e.Name)
	if name == "" {
		return 0, fmt.Errorf("%w: empty name", ErrInvalidEntity)
	}
	display := strings.TrimSpace(e.DisplayName)
	if display == "" {
		display = strings.Join(strings.Fields(e.Name), " ")
	}
	var id int64
	err := q.QueryRowContext(ctx,
		`INSERT INTO entities(kind, name, display_name) VALUES (?, ?, ?)
		 ON CONFLICT(kind, name) DO UPDATE SET name = excluded.name
		 RETURNING id`, e.Kind, name, display).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: upsert entity %q: %w", name, err)
	}
	return id, nil
}

// rowExists reports whether the table has a row with the given id.
// The table name is a constant of this package, never user input.
//
// @created-by T035
func (s *Store) rowExists(ctx context.Context, table string, id int64) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: check %s %d: %w", table, id, err)
	}
	return true, nil
}

// LinkCardEntity links a card to an entity. Linking twice is not an error.
// It returns ErrNotFound when the card or the entity does not exist.
//
// @created-by T035
// @modified-by T003
// @spec FR-006
func (s *Store) LinkCardEntity(ctx context.Context, cardID, entityID int64) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	for _, ref := range []struct {
		table string
		id    int64
	}{{"cards", cardID}, {"entities", entityID}} {
		ok, err := s.rowExists(ctx, ref.table, ref.id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %s %d", ErrNotFound, ref.table, ref.id)
		}
	}
	tx, done, err := s.beginTimed(ctx, opLinkCardEntity)
	if err != nil {
		return fmt.Errorf("store: begin link card entity: %w", err)
	}
	defer done()
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO card_entities(card_id, entity_id) VALUES (?, ?)`,
		cardID, entityID); err != nil {
		return fmt.Errorf("store: link card %d to entity %d: %w", cardID, entityID, err)
	}
	if err := demoteEntityForCard(ctx, tx, cardID, entityID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit link card entity: %w", err)
	}
	return nil
}

// ListCardEntities returns the entities linked to a card, ordered by kind and name.
//
// @created-by T035
// @spec FR-006
func (s *Store) ListCardEntities(ctx context.Context, cardID int64) ([]Entity, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.kind, e.name, e.display_name
		 FROM card_entities ce JOIN entities e ON e.id = ce.entity_id
		 WHERE ce.card_id = ?
		 ORDER BY e.kind, e.name`, cardID)
	if err != nil {
		return nil, fmt.Errorf("store: list entities of card %d: %w", cardID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Entity
	for rows.Next() {
		var e Entity
		if err := rows.Scan(&e.ID, &e.Kind, &e.Name, &e.DisplayName); err != nil {
			return nil, fmt.Errorf("store: scan entity: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list entities of card %d: %w", cardID, err)
	}
	return out, nil
}

// UpsertCardLink inserts a link or updates the weight and origin of the one with
// the same (source, destination, relation). Empty relation, origin and zero weight
// use defaults. A card cannot link to itself (ErrInvalidCardLink); a missing card
// gives ErrNotFound.
//
// @created-by T035
// @spec FR-006
func (s *Store) UpsertCardLink(ctx context.Context, l CardLink) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if l.Relation == "" {
		l.Relation = defaultLinkRelation
	}
	if l.Origin == "" {
		l.Origin = defaultLinkOrigin
	}
	if l.Weight == 0 {
		l.Weight = defaultLinkWeight
	}
	if !cardLinkRelations[l.Relation] {
		return fmt.Errorf("%w: unknown relation %q", ErrInvalidCardLink, l.Relation)
	}
	if l.Origin != "auto" && l.Origin != "manual" {
		return fmt.Errorf("%w: unknown origin %q", ErrInvalidCardLink, l.Origin)
	}
	if l.SrcCardID == l.DstCardID {
		return fmt.Errorf("%w: card %d links to itself", ErrInvalidCardLink, l.SrcCardID)
	}
	for _, id := range []int64{l.SrcCardID, l.DstCardID} {
		ok, err := s.rowExists(ctx, "cards", id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: card %d", ErrNotFound, id)
		}
		if l.Origin == "manual" {
			if err := s.foreignOwner(ctx, s.db, id); err != nil {
				return err
			}
		}
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(src_card_id, dst_card_id, relation) DO UPDATE SET
			weight = excluded.weight,
			origin = excluded.origin`,
		l.SrcCardID, l.DstCardID, l.Relation, l.Weight, l.Origin); err != nil {
		return fmt.Errorf("store: upsert card link %d->%d: %w", l.SrcCardID, l.DstCardID, err)
	}
	return refreshLinkScope(ctx, s.db, l.SrcCardID, l.DstCardID)
}

// ListCardLinks returns the links where the card is the source or the destination,
// ordered by source, destination and relation.
//
// @created-by T035
// @spec FR-006
func (s *Store) ListCardLinks(ctx context.Context, cardID int64) ([]CardLink, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT src_card_id, dst_card_id, relation, weight, origin
		 FROM card_links WHERE src_card_id = ? OR dst_card_id = ?
		 ORDER BY src_card_id, dst_card_id, relation`, cardID, cardID)
	if err != nil {
		return nil, fmt.Errorf("store: list links of card %d: %w", cardID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []CardLink
	for rows.Next() {
		var l CardLink
		if err := rows.Scan(&l.SrcCardID, &l.DstCardID, &l.Relation, &l.Weight, &l.Origin); err != nil {
			return nil, fmt.Errorf("store: scan card link: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list links of card %d: %w", cardID, err)
	}
	return out, nil
}
