package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNoInstance is returned when a writer store without WithInstance is asked to insert a card.
//
// @created-by T008
// @spec FR-004
var ErrNoInstance = errors.New("store: no instance identity set")

// WithInstance sets the instance id (the origin of own cards) and the uid generator
// that the store uses for every new card.
//
// @created-by T008
// @modified-by T009
// @spec FR-004
func WithInstance(id string, newUID func() string) Option {
	return func(o *options) { o.instanceID, o.newUID = id, newUID }
}

// assignIdentity fills the uid and the origin of a new card. A card that already has
// them (an imported card) keeps them. It returns ErrNoInstance when it needs the own
// identity and the store has none.
//
// @created-by T009
// @spec FR-004
func (s *Store) assignIdentity(c *Card) error {
	if c.UID != "" && c.Origin != "" {
		return nil
	}
	if s.instanceID == "" || s.newUID == nil {
		return ErrNoInstance
	}
	if c.UID == "" {
		c.UID = s.newUID()
	}
	if c.Origin == "" {
		c.Origin = s.instanceID
	}
	return nil
}

// EnsureCardIdentity gives the own origin and a new uid to every card whose uid or
// origin is NULL, in one transaction. It returns the number of cards it changed.
// A second call returns 0. A store without an instance changes nothing.
//
// @created-by T008
// @modified-by T009
// @spec FR-004
func (s *Store) EnsureCardIdentity(ctx context.Context) (int, error) {
	if s.mode == ReadOnly || s.instanceID == "" || s.newUID == nil {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: ensure card identity: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	todo, err := cardsWithoutIdentityTx(ctx, tx)
	if err != nil {
		return 0, err
	}

	for _, p := range todo {
		uid := p.uid
		if uid == "" {
			uid = s.newUID()
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE cards SET uid = ?, origin = COALESCE(origin, ?) WHERE id = ?`,
			uid, s.instanceID, p.id); err != nil {
			return 0, fmt.Errorf("store: ensure card identity: update card %d: %w", p.id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: ensure card identity: commit: %w", err)
	}
	return len(todo), nil
}

// pendingIdentity is a card row that lacks its uid or its origin.
//
// @created-by T009
type pendingIdentity struct {
	id  int64
	uid string
}

// cardsWithoutIdentityTx lists the cards whose uid or origin is NULL, in id order.
//
// @created-by T009
// @spec FR-004
func cardsWithoutIdentityTx(ctx context.Context, tx *sql.Tx) ([]pendingIdentity, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, COALESCE(uid, '') FROM cards WHERE uid IS NULL OR origin IS NULL ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: ensure card identity: select: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []pendingIdentity
	for rows.Next() {
		var p pendingIdentity
		if err := rows.Scan(&p.id, &p.uid); err != nil {
			return nil, fmt.Errorf("store: ensure card identity: scan: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: ensure card identity: rows: %w", err)
	}
	return out, nil
}

// ErrForeignCard is returned when a write targets a card that another instance owns.
// The own instance changes only its own cards (research R5).
//
// @created-by T035
// @spec FR-016
var ErrForeignCard = errors.New("store: card belongs to another instance")

// ForeignCardError says which instance owns the card that a write refused.
// It matches ErrForeignCard with errors.Is.
//
// @created-by T035
// @spec FR-016
type ForeignCardError struct {
	Origin string // instance id of the owner
	Name   string // instance name from sync_instances; empty when unknown
}

// Error returns the message of the error.
//
// @created-by T035
func (e *ForeignCardError) Error() string {
	name := e.Name
	if name == "" {
		name = e.Origin
	}
	return fmt.Sprintf("card belongs to instance %q; change it there", name)
}

// Unwrap lets errors.Is(err, ErrForeignCard) match.
//
// @created-by T035
func (e *ForeignCardError) Unwrap() error { return ErrForeignCard }

// foreignOwner returns a *ForeignCardError when the card with the given id belongs
// to another instance, and nil when the card is own, has no origin yet, or does not
// exist (the caller reports a missing card on its own). A store without an instance id guards nothing. The import path does not call
// it: ApplyImport writes foreign cards on purpose with its own transaction helpers.
//
// @created-by T040
// @spec FR-016, FR-019
func (s *Store) foreignOwner(ctx context.Context, q rowQuerier, id int64) error {
	if s.instanceID == "" {
		return nil // no own identity, so no card can be told apart as foreign
	}
	var origin string
	err := q.QueryRowContext(ctx, `SELECT COALESCE(origin, '') FROM cards WHERE id = ?`, id).Scan(&origin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: read origin of card %d: %w", id, err)
	}
	if origin == "" || origin == s.instanceID {
		return nil
	}
	var name string
	err = q.QueryRowContext(ctx, `SELECT name FROM sync_instances WHERE id = ?`, origin).Scan(&name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: read instance %s: %w", origin, err)
	}
	return &ForeignCardError{Origin: origin, Name: name}
}
