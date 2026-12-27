package ext

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

// Daemon is the view of the running daemon that the host gives to a module.
//
// @created-by T009
type Daemon interface {
	// Write runs fn in one transaction on the single daemon write connection.
	// An error from fn rolls everything back, the core function calls included.
	// Inside fn, read through the Tx: it sees the data of this transaction.
	// Read, Cards and Scope use separate read-only connections. They are safe
	// to call inside Write, but they see only committed data, not the data of
	// the open transaction.
	Write(ctx context.Context, fn func(tx Tx) error) error
	// Read runs fn with a read-only query handle on its own read-only connections.
	// It never waits for Write. A statement that writes fails.
	Read(ctx context.Context, fn func(q Queryer) error) error
	// Cards returns the card reader.
	Cards() CardReader
	// Scope returns the scope reader.
	Scope() ScopeReader
	// Publish sends an event. The name must come from Registry.EventType.
	// It never blocks.
	Publish(name string, data any)
	// Wake asks the named job of the module to run one more pass.
	Wake(job string)
	// Paused reports whether the daemon is paused.
	Paused() bool
	// Now returns the current time of the daemon clock.
	Now() time.Time
	// Logger returns the daemon logger.
	Logger() *slog.Logger
	// Config returns the config of the module.
	Config() Config
}

// Queryer is the read side of a database handle.
//
// @created-by T009
type Queryer interface {
	// QueryContext runs a query that returns rows.
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	// QueryRowContext runs a query that returns one row.
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Tx is a write transaction on the daemon write connection.
//
// @created-by T009
type Tx interface {
	Queryer
	// ExecContext runs a statement that returns no rows.
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	// UpsertDerivedCard creates or updates the item, the card and the search
	// index rows of a derived card.
	UpsertDerivedCard(ctx context.Context, c DerivedCard) (DerivedIDs, error)
	// DeleteDerived deletes a derived item and its cards.
	DeleteDerived(ctx context.Context, kind, externalID string) error
}

// CardOrder is the sort order of CardReader.Page.
//
// @created-by T009
type CardOrder int

const (
	// ByUpdated orders cards by the last change (updated_at, id).
	ByUpdated CardOrder = iota
	// ByOccurred orders cards by the time of the event (occurred_at, id).
	ByOccurred
)

// CardCursor is a position in a card list. The zero value means no position.
//
// @created-by T009
type CardCursor struct {
	// Time is updated_at or occurred_at, by the order of the query.
	Time time.Time
	// ID is the card id.
	ID int64
}

// IsZero reports whether the cursor has no position.
//
// @created-by T009
func (c CardCursor) IsZero() bool { return c.Time.IsZero() && c.ID == 0 }

// CardPageQuery selects one page of cards.
//
// @created-by T009
type CardPageQuery struct {
	// Order is ByUpdated or ByOccurred.
	Order CardOrder
	// After is an exclusive start position.
	After CardCursor
	// UpTo is an inclusive (updated_at, id) limit; ByOccurred only. Zero means none.
	UpTo CardCursor
	// ExcludeTypes lists card types to leave out.
	ExcludeTypes []string
	// Limit is the page size, 1..500.
	Limit int
}

// Card is a read-only copy of a stored card.
//
// @created-by T009
type Card struct {
	ID          int64
	ItemID      int64
	SegmentID   int64
	SourceKind  string
	ItemPath    string
	ItemTitle   string
	Type        string
	Project     string
	Scope       string
	Title       string
	Summary     string
	Keywords    []string
	AtomsText   string
	SegmentText string // at most 64 KiB
	// StartedAt is the segment start time; zero when the card has no segment.
	StartedAt  time.Time
	OccurredAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Entities maps an entity kind to the names of that kind.
	Entities map[string][]string
}

// CardReader reads cards.
//
// @created-by T009
type CardReader interface {
	// Page returns one page of cards in the order of the query.
	Page(ctx context.Context, q CardPageQuery) ([]Card, error)
	// ByIDs returns the cards with the given ids. Missing ids are skipped.
	ByIDs(ctx context.Context, ids []int64) ([]Card, error)
}

// ScopeState is the scope configuration of the instance.
//
// @created-by T009
type ScopeState struct {
	// Mode is the instance scope mode (for example "personal" or "team").
	Mode string
	// Ceiling is the scope ceiling of the caller, empty when none.
	Ceiling string
}

// ScopeReader reads scope data.
//
// @created-by T009
type ScopeReader interface {
	// State returns the scope state of the instance.
	State(ctx context.Context) (ScopeState, error)
	// OfCards returns the scope of each card id. An id that does not exist or
	// has no clear scope gets "personal".
	OfCards(ctx context.Context, ids []int64) (map[int64]string, error)
}

// DerivedKind registers a kind of derived card.
//
// @created-by T009
type DerivedKind struct {
	SourceKind string
	SourceName string
	CardType   string
}

// DerivedCard is a card that a module builds from its own data.
//
// @created-by T009
type DerivedCard struct {
	// Kind is the SourceKind of a DerivedKind of the same module.
	Kind       string
	ExternalID string
	Title      string
	Summary    string
	Keywords   []string
	OccurredAt time.Time
	// Scope is "personal" or "team".
	Scope string
}

// ErrInvalidDerivedCard is wrapped by the error of Tx.UpsertDerivedCard when the host refuses
// the content of the card (for example an empty title or summary). Any other error of the call
// is a failure of the host or the database, not a bad card.
var ErrInvalidDerivedCard = errors.New("ext: invalid derived card")

// DerivedIDs are the ids that UpsertDerivedCard created or updated.
//
// @created-by T009
type DerivedIDs struct {
	ItemID    int64
	SegmentID int64
	CardID    int64
}
