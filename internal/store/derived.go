package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DerivedKind registers a kind of derived card: a source kind (also the item kind) with the
// name of its one source, and a card type. The extension host maps ext.DerivedKind to it.
//
// @created-by T012
// @spec FR-026b
type DerivedKind struct {
	SourceKind string
	SourceName string
	CardType   string
}

// DerivedCard is a card that a module builds from its own data. The caller masks the text
// before the call, the same as for the case card.
//
// @created-by T012
// @spec FR-026b
type DerivedCard struct {
	// Module is the owner module name. It goes to module_items.
	Module string
	// Kind is the SourceKind of a registered DerivedKind.
	Kind       string
	ExternalID string
	Title      string
	Summary    string
	Keywords   []string
	OccurredAt time.Time
	// Scope is "personal" or "team". Empty means "personal".
	Scope string
}

// validSourceKind reports whether kind is a core source kind or a kind registered on this store.
//
// @created-by T012
func (s *Store) validSourceKind(kind string) bool {
	if sourceKinds[kind] {
		return true
	}
	_, ok := s.derivedKind(kind)
	return ok
}

// derivedKind returns the derived kind registered for a source kind.
//
// @created-by T012
func (s *Store) derivedKind(kind string) (DerivedKind, bool) {
	s.derivedMu.RLock()
	defer s.derivedMu.RUnlock()
	k, ok := s.derivedKinds[kind]
	return k, ok
}

// RegisterDerivedKinds adds derived kinds to this store. The source kind then passes the source
// and item checks, and the card type is accepted for the kind. The list is checked as a whole:
// on an error nothing is registered. A kind or type that a core list has, a second
// registration of a kind or type, an empty source name and a card type that is not a valid
// type id are errors. Registered kinds belong to this store only.
//
// @created-by T012
// @spec FR-026b
func (s *Store) RegisterDerivedKinds(kinds []DerivedKind) error {
	s.derivedMu.Lock()
	defer s.derivedMu.Unlock()
	types := make(map[string]string, len(s.derivedKinds)+len(kinds))
	for _, k := range s.derivedKinds {
		types[k.CardType] = k.SourceKind
	}
	next := make(map[string]DerivedKind, len(kinds))
	for _, k := range kinds {
		switch {
		case strings.TrimSpace(k.SourceKind) == "" || strings.TrimSpace(k.SourceName) == "":
			return fmt.Errorf("store: derived kind %q: empty source kind or source name", k.SourceKind)
		case !customTypeID.MatchString(k.CardType):
			return fmt.Errorf("store: derived kind %q: card type %q is not a valid type id", k.SourceKind, k.CardType)
		case sourceKinds[k.SourceKind] || itemKinds[k.SourceKind]:
			return fmt.Errorf("store: derived kind %q is a core source or item kind", k.SourceKind)
		case cardTypes[k.CardType]:
			return fmt.Errorf("store: derived kind %q: card type %q is a core card type", k.SourceKind, k.CardType)
		}
		if _, ok := s.derivedKinds[k.SourceKind]; ok {
			return fmt.Errorf("store: derived kind %q is already registered", k.SourceKind)
		}
		if _, ok := next[k.SourceKind]; ok {
			return fmt.Errorf("store: derived kind %q is listed twice", k.SourceKind)
		}
		if owner, ok := types[k.CardType]; ok {
			return fmt.Errorf("store: derived kind %q: card type %q is already used by kind %q",
				k.SourceKind, k.CardType, owner)
		}
		types[k.CardType] = k.SourceKind
		next[k.SourceKind] = k
	}
	if s.derivedKinds == nil {
		s.derivedKinds = make(map[string]DerivedKind, len(next))
	}
	for kind, k := range next {
		s.derivedKinds[kind] = k
	}
	return nil
}

// WithTx runs fn in one write transaction. It commits when fn returns nil. It rolls back when fn
// returns an error or panics; a panic goes on after the rollback. It needs a ReadWrite store.
//
// @created-by T012
// @spec FR-026b
func (s *Store) WithTx(ctx context.Context, fn func(*sql.Tx) error) (err error) {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit transaction: %w", err)
	}
	committed = true
	return nil
}

// UpsertDerivedCardTx creates or updates the source, the item, the card (seq 0, importance 2)
// and the module_items row of a derived card inside tx. It is the general form of
// saveCaseCardTx. The item is found by the source of the kind and the external id. A card whose
// title, summary, keywords and time did not change is not written, so the FTS index is not
// rebuilt for nothing. The scope of the input goes to items.scope, cards.scope and
// module_items.scope; an empty scope is "personal". An item of another module is an error.
//
// @created-by T012
// @spec FR-026b
func (s *Store) UpsertDerivedCardTx(ctx context.Context, tx *sql.Tx, c DerivedCard) (itemID, cardID int64, err error) {
	kind, ok := s.derivedKind(c.Kind)
	if !ok {
		return 0, 0, fmt.Errorf("%w: derived kind %q is not registered", ErrInvalidItem, c.Kind)
	}
	if c.Scope == "" {
		c.Scope = defaultNamespace
	}
	if c.Scope != "personal" && c.Scope != "team" {
		return 0, 0, fmt.Errorf("%w: derived scope %q", ErrInvalidItem, c.Scope)
	}
	if strings.TrimSpace(c.Module) == "" {
		return 0, 0, fmt.Errorf("%w: empty derived module", ErrInvalidItem)
	}
	sourceID, namespace, err := ensureSourceTx(ctx, tx, kind.SourceKind, kind.SourceName)
	if err != nil {
		return 0, 0, err
	}
	it := Item{
		SourceID: sourceID, ExternalID: c.ExternalID, Kind: kind.SourceKind,
		Title: c.Title, OccurredAt: c.OccurredAt,
	}
	// The kind is registered (checked above), so the extra check accepts it.
	if err := validateItemKind(&it, func(string) bool { return true }); err != nil {
		return 0, 0, err
	}
	card := Card{
		Namespace: namespace, Type: kind.CardType, Title: c.Title, Summary: c.Summary,
		Keywords: strings.Join(c.Keywords, ", "), Importance: 2, OccurredAt: c.OccurredAt,
	}
	card.ItemID = 1 // placeholder: the real id is known after the item upsert
	if err := validateCard(&card); err != nil {
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO items(source_id, external_id, kind, project_id, title, url, author,
			meta_json, started_at, occurred_at)
		 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
		 ON CONFLICT(source_id, external_id) DO NOTHING`, itemArgs(it)...); err != nil {
		return 0, 0, fmt.Errorf("store: insert derived item %q: %w", c.ExternalID, err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM items WHERE source_id = ? AND external_id = ?`, sourceID, it.ExternalID).Scan(&itemID); err != nil {
		return 0, 0, fmt.Errorf("store: read derived item %q: %w", c.ExternalID, err)
	}
	var owner string
	err = tx.QueryRowContext(ctx, `SELECT module FROM module_items WHERE item_id = ?`, itemID).Scan(&owner)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, 0, fmt.Errorf("store: read module of derived item %d: %w", itemID, err)
	case owner != c.Module:
		return 0, 0, fmt.Errorf("%w: derived item %q belongs to module %q, not %q",
			ErrInvalidItem, c.ExternalID, owner, c.Module)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE items SET title = ?, occurred_at = ?, updated_at = ?
		  WHERE id = ? AND (COALESCE(title, '') <> ? OR occurred_at <> ?)`,
		it.Title, formatTime(it.OccurredAt), formatTime(s.now()), itemID, it.Title, formatTime(it.OccurredAt)); err != nil {
		return 0, 0, fmt.Errorf("store: update derived item %d: %w", itemID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO module_items(item_id, module, scope) VALUES (?, ?, ?)
		 ON CONFLICT(item_id) DO UPDATE SET scope = excluded.scope
		 WHERE module_items.scope <> excluded.scope`, itemID, c.Module, c.Scope); err != nil {
		return 0, 0, fmt.Errorf("store: write module row of derived item %d: %w", itemID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE items SET scope = ? WHERE id = ? AND scope <> ?`, c.Scope, itemID, c.Scope); err != nil {
		return 0, 0, fmt.Errorf("store: set scope of derived item %d: %w", itemID, err)
	}

	card.ItemID = itemID
	err = tx.QueryRowContext(ctx, `SELECT id FROM cards WHERE item_id = ? AND seq = 0`, itemID).Scan(&cardID)
	if errors.Is(err, sql.ErrNoRows) {
		cardID, err = s.insertCardTx(ctx, tx, card)
		if err != nil {
			return 0, 0, err
		}
	} else if err != nil {
		return 0, 0, fmt.Errorf("store: read derived card of item %d: %w", itemID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cards SET title = ?, summary = ?, keywords = ?, occurred_at = ?, updated_at = ?
		  WHERE id = ? AND (title <> ? OR summary <> ? OR keywords <> ? OR occurred_at <> ?)`,
		card.Title, card.Summary, card.Keywords, formatTime(card.OccurredAt), formatTime(s.now()), cardID,
		card.Title, card.Summary, card.Keywords, formatTime(card.OccurredAt)); err != nil {
		return 0, 0, fmt.Errorf("store: update derived card %d: %w", cardID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE cards SET scope = ? WHERE id = ? AND scope <> ?`, c.Scope, cardID, c.Scope); err != nil {
		return 0, 0, fmt.Errorf("store: set scope of derived card %d: %w", cardID, err)
	}
	return itemID, cardID, nil
}

// DeleteDerivedTx deletes the derived item with this source kind and external id inside tx. The
// cards, segments and the module_items row go with it (foreign key cascade; the FTS rows go
// through the card delete trigger). A missing item is not an error.
//
// @created-by T012
// @spec FR-026b
func (s *Store) DeleteDerivedTx(ctx context.Context, tx *sql.Tx, kind, externalID string) error {
	if _, ok := s.derivedKind(kind); !ok {
		return fmt.Errorf("%w: derived kind %q is not registered", ErrInvalidItem, kind)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM items WHERE external_id = ?
		   AND source_id IN (SELECT id FROM sources WHERE kind = ?)`, externalID, kind); err != nil {
		return fmt.Errorf("store: delete derived item %q: %w", externalID, err)
	}
	return nil
}
