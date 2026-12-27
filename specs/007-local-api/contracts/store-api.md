# Contract: New store methods and hooks

All read methods work in `ReadWrite` and `ReadOnly` mode and never write. Existing methods reused:
`CardDetail` (006), `ListSources`, `LastSyncs`, `ListWarnings`, `Status`, `CarderStatus`,
`BudgetUsage`, `GetSetting`, `SetSetting`.

```go
// CardPage lists short cards newest first, by keyset on (occurred_at DESC, id DESC).
type CardPageQuery struct {
    Namespace string     // default "personal"
    Project   string     // slug, optional
    Type      string     // optional
    From, To  time.Time  // optional, inclusive local days converted by the caller
    Limit     int        // 1..100
    After     *CardCursor // nil = first page
}
type CardCursor struct { OccurredAt time.Time; ID int64 }
func (s *Store) CardPage(ctx, CardPageQuery) (rows []ShortCardRow, next *CardCursor, err error)

// CardGraph returns the card, its entities and its directly linked cards.
// ErrNotFound when the card does not exist.
func (s *Store) CardGraph(ctx, id int64) (CardGraph, error)
type CardGraph struct {
    Card     ShortCardRow
    Entities []Entity
    Linked   []LinkedCard // ShortCardRow + link kind
}

// QueueSummary counts segments by status and lists the newest failed ones.
func (s *Store) QueueSummary(ctx, failedLimit int) (QueueSummary, error)

// CostSummary sums llm_calls by budget_day.
func (s *Store) CostSummary(ctx, today, monthStart string, days int) (CostSummary, error)

// SetSettings writes all pairs in one transaction (ReadWrite only).
func (s *Store) SetSettings(ctx, kv map[string]string) error

// WithWarningHook calls h after RaiseWarning stored a new warning or a
// changed message. It is not called for an unchanged warning.
func WithWarningHook(h func(SourceWarning)) Option
```

## Rules

- `CardPage` with `Limit` outside 1..100 → `ErrInvalidArgument`.
- `CostSummary` returns one entry per day in the range, zero days included.
- `QueueSummary` includes all statuses with a count (0 for absent ones).
- The warning hook runs after the commit, outside the transaction, and must not block (the app
  passes the non-blocking hub publish).
