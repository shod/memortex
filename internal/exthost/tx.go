package exthost

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// txAdapter is the ext.Tx of one module over a store transaction.
//
// @created-by T027
type txAdapter struct {
	d  *moduleDaemon
	tx *sql.Tx
}

// @created-by T027
func (t *txAdapter) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return t.tx.QueryContext(ctx, q, args...)
}

// @created-by T027
func (t *txAdapter) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	return t.tx.QueryRowContext(ctx, q, args...)
}

// @created-by T027
func (t *txAdapter) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return t.tx.ExecContext(ctx, q, args...)
}

// checkKind returns an error that names the module and the kind when the module did not
// declare the derived source kind.
//
// @created-by T027
func (t *txAdapter) checkKind(kind string) error {
	if slices.ContainsFunc(t.d.items.DerivedKinds, func(k ext.DerivedKind) bool { return k.SourceKind == kind }) {
		return nil
	}
	return fmt.Errorf("exthost: module %q did not declare the derived kind %q", t.d.module, kind)
}

// UpsertDerivedCard creates or updates a derived card of a kind of this module. The title,
// the summary and the keywords go through pkg/redact before the store.
//
// @created-by T027
// @spec FR-026b
func (t *txAdapter) UpsertDerivedCard(ctx context.Context, c ext.DerivedCard) (ext.DerivedIDs, error) {
	if err := t.checkKind(c.Kind); err != nil {
		return ext.DerivedIDs{}, err
	}
	red := redact.Default()
	keywords := make([]string, len(c.Keywords))
	for i, k := range c.Keywords {
		keywords[i] = red.Redact(k).Text
	}
	itemID, cardID, err := t.d.deps.Store.UpsertDerivedCardTx(ctx, t.tx, store.DerivedCard{
		Module: t.d.module, Kind: c.Kind, ExternalID: c.ExternalID,
		Title: red.Redact(c.Title).Text, Summary: red.Redact(c.Summary).Text,
		Keywords: keywords, OccurredAt: c.OccurredAt, Scope: c.Scope,
	})
	if errors.Is(err, store.ErrInvalidCard) {
		return ext.DerivedIDs{}, fmt.Errorf("%w: %w", ext.ErrInvalidDerivedCard, err)
	}
	if err != nil {
		return ext.DerivedIDs{}, err
	}
	var segmentID int64
	if err := t.tx.QueryRowContext(ctx, `SELECT COALESCE(segment_id, 0) FROM cards WHERE id = ?`, cardID).Scan(&segmentID); err != nil {
		return ext.DerivedIDs{}, fmt.Errorf("exthost: read derived segment: %w", err)
	}
	return ext.DerivedIDs{ItemID: itemID, SegmentID: segmentID, CardID: cardID}, nil
}

// DeleteDerived deletes a derived item of a kind of this module.
//
// @created-by T027
// @spec FR-026b
func (t *txAdapter) DeleteDerived(ctx context.Context, kind, externalID string) error {
	if err := t.checkKind(kind); err != nil {
		return err
	}
	return t.d.deps.Store.DeleteDerivedTx(ctx, t.tx, kind, externalID)
}
