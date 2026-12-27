package store

import (
	"context"
	"database/sql"
)

// Querier is the read side of the store handle: queries only, no Exec and no Begin.
//
// @created-by T016
// @spec FR-026b
type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// readHandle hides the database handle behind the two query methods.
type readHandle struct{ db *sql.DB }

func (r readHandle) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return r.db.QueryContext(ctx, query, args...)
}

func (r readHandle) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return r.db.QueryRowContext(ctx, query, args...)
}

// Reader returns a handle for read queries. A ReadWrite store file gives the handle its own
// read-only connections, so a read never waits for the write connection and never sees an
// uncommitted change of an open WithTx. A statement that writes fails (query_only). An in-memory
// store has no such pool; there the caller must close the rows before it starts another query.
// The handle has no Exec method.
//
// @created-by T016
// @spec FR-026b
func (s *Store) Reader() Querier { return readHandle{db: s.readDB()} }
