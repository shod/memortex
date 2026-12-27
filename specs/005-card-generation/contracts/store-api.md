# Contract: new store functions

**Package**: `internal/store` | **Spec**: FR-001–FR-004, FR-010–FR-012, FR-018–FR-023, FR-025

All write functions return `ErrReadOnly` on a read-only store. All times are UTC in the database;
`budgetDay` is computed by the caller from local time.

```go
// NextBatch selects the next batch (research R3): a due retry batch or a new
// batch packed from pending segments of the item with the newest due segment.
// It sets status "processing" (and batch_id for a new batch) in one
// transaction. It returns ErrNotFound when nothing is due.
func (s *Store) NextBatch(ctx context.Context, now time.Time, pack PackFunc) (Batch, error)

// PackFunc chooses the leading segments of one item that form the next batch.
// queue.Pack implements it; the store stays free of packing rules.
type PackFunc func(segs []Segment) []Segment

// BatchContext returns what the input builder needs: the item, the source kind
// and namespace, the project slug, all project slugs and aliases, and the last
// card of the item.
func (s *Store) BatchContext(ctx context.Context, b Batch) (BatchContext, error)

// FindReuse returns the earlier result for a batch whose every segment has a
// done twin (research R10), or ok=false.
func (s *Store) FindReuse(ctx context.Context, b Batch, promptVersion int) (Reuse, bool, error)

// ApplyCardResult writes a valid result: replaces the cards of the batch,
// upserts entities, links cards to entities, builds related links, inserts the
// llm_calls rows and sets the segment status (carded or skipped). One transaction.
func (s *Store) ApplyCardResult(ctx context.Context, r CardResult) ([]int64, error)

// FailBatch records a failed attempt: llm_calls rows, attempts+1, last_error,
// next_attempt_at (nil after the last attempt), status failed. One transaction.
func (s *Store) FailBatch(ctx context.Context, f BatchFailure) error

// ReleaseBatch returns the segments of a batch to pending without an attempt
// (provider limit) and inserts the llm_calls row. One transaction.
func (s *Store) ReleaseBatch(ctx context.Context, batchID int64, call LLMCall) error

// BudgetUsage returns the cards and the cost of one budget day.
func (s *Store) BudgetUsage(ctx context.Context, budgetDay string) (BudgetDay, error)

// SetCarderState writes the one row of carder_state.
func (s *Store) SetCarderState(ctx context.Context, st CarderState) error

// CarderStatus reads carder_state, queue counts per status and today's usage
// (for the status command; works on a read-only store).
func (s *Store) CarderStatus(ctx context.Context, budgetDay string) (CarderStatus, error)
```

The backoff steps and the attempt limit are not in the store: `queue.NextAttempt(attempts int, now
time.Time) *time.Time` computes `next_attempt_at`, and the caller passes it in `BatchFailure`.
