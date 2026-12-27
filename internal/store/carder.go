package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// errNotImplemented is returned by the carder store functions until their
// implementation tasks land.
//
// @created-by T007
var errNotImplemented = errors.New("not implemented")

// Batch is the set of segments of one item that go to the LLM in one request.
// ID is the id of the first segment (data-model.md).
//
// @created-by T007
// @spec FR-001
type Batch struct {
	ID       int64
	ItemID   int64
	Mode     string // dialog | run
	Segments []Segment
}

// PackFunc chooses the leading segments of one item that form the next batch.
// queue.Pack implements it; the store stays free of packing rules.
//
// @created-by T007
// @spec FR-002
type PackFunc func(segs []Segment) []Segment

// BatchContext is what the input builder needs for one batch.
//
// @created-by T007
// @modified-by T017
// @modified-by T020
// @modified-by T008
// @spec FR-003
type BatchContext struct {
	ItemTitle      string
	ItemKind       string    // items.kind, for example "session"
	ItemOccurredAt time.Time // items.occurred_at; the date line of the input
	ItemPath       string    // items.url of a markdown item (relative slash path); empty for other source kinds
	SourceKind     string
	Namespace      string
	ProjectSlug    string   // empty when the item has no project
	KnownProjects  []string // all project slugs and aliases
	PreviousTitle  string   // title of the last card of the item; empty when none
	PreviousText   string   // summary of the last card of the item; empty when none
}

// Reuse is the earlier result of a batch whose text was already processed.
//
// @created-by T007
// @spec FR-023
type Reuse struct {
	Status     string // carded | skipped
	SkipReason string // set when Status is skipped, for example "llm:not_useful"
}

// EntityInput is one entity named by a card.
//
// @created-by T007
// @spec FR-021
type EntityInput struct {
	Kind string
	Name string
}

// CardInput is one card to store, already mapped from the validated answer.
//
// @created-by T007
// @spec FR-007
type CardInput struct {
	Card     Card
	Entities []EntityInput
	// ProjectHint is matched to a project slug or alias when the item has no project.
	ProjectHint string
}

// CardResult is the result of one batch: cards, or a skip decision, plus the
// llm_calls rows of the batch.
//
// @created-by T007
// @spec FR-010
type CardResult struct {
	Batch      Batch
	Cards      []CardInput
	SkipReason string // when set and Cards is empty: segments become skipped as "llm:<reason>"
	Calls      []LLMCall
}

// BatchFailure describes one failed attempt of a batch.
//
// @created-by T007
// @spec FR-013
type BatchFailure struct {
	BatchID       int64
	Error         string     // safe, redacted, at most 500 chars
	NextAttemptAt *time.Time // nil after the last attempt
	Calls         []LLMCall
}

// LLMCall is one row of llm_calls: one provider call with its outcome.
//
// @created-by T007
// @spec FR-018
type LLMCall struct {
	ID            int64
	BatchID       int64
	ItemID        *int64
	Part          int // part number of an oversize segment; 0 otherwise
	Attempt       int // 1 = first request, 2 = the repeat with the validation error
	Provider      string
	Model         string
	PromptVersion int
	Outcome       string // cards | skip | invalid | error | limit
	Cards         int
	TokensIn      int
	TokensOut     int
	CostUSD       float64
	CostReported  bool
	Error         string
	StartedAt     time.Time
	EndedAt       time.Time
	BudgetDay     string // local date YYYY-MM-DD of EndedAt
	// ProfileID is the card profile of the call; empty is saved as "default".
	//
	// @created-by T006
	ProfileID string
	// ProfileVersion is the version of that profile; zero is saved as 1.
	//
	// @created-by T006
	ProfileVersion int
}

// BudgetDay is the usage of one budget day.
//
// @created-by T007
// @spec FR-019
type BudgetDay struct {
	Cards   int
	CostUSD float64
	Calls   int
}

// CarderState is the one row of carder_state.
//
// @created-by T007
// @spec FR-025
type CarderState struct {
	State        string // idle | working | paused_budget | paused_limit | not_ready | stopped
	Reason       string
	ResumeAt     *time.Time
	Provider     string
	Model        string
	ExhaustedDay string
	UpdatedAt    time.Time
}

// QueueCounts holds the segment counts per queue status.
//
// @created-by T007
// @spec FR-025
type QueueCounts struct {
	Pending     int
	Processing  int
	Failed      int
	FailedFinal int // failed with no next attempt
}

// CarderStatus is what the status command shows about the carder.
//
// @created-by T007
// @spec FR-025
type CarderStatus struct {
	State CarderState
	Queue QueueCounts
	Today BudgetDay
}

// BudgetUsage returns the cards and the cost of one budget day. The cost also includes the
// cost of the contradiction calls of that day; they add no cards and no calls.
//
// @created-by T007
// @modified-by T031
// @modified-by T007
// @spec FR-019
// @spec FR-007
func (s *Store) BudgetUsage(ctx context.Context, budgetDay string) (BudgetDay, error) {
	var d BudgetDay
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(cards), 0), COALESCE(SUM(cost_usd), 0), COUNT(*)
		 FROM llm_calls WHERE budget_day = ?`, budgetDay).Scan(&d.Cards, &d.CostUSD, &d.Calls)
	if err != nil {
		return BudgetDay{}, fmt.Errorf("store: budget usage of %s: %w", budgetDay, err)
	}
	extra, err := s.ContradictionCostForDay(ctx, budgetDay)
	if err != nil {
		return BudgetDay{}, err
	}
	d.CostUSD += extra
	return d, nil
}

// ContradictionCostForDay returns the sum of cost_usd of the contradiction calls of one
// budget day (YYYY-MM-DD, the same format as BudgetUsage). It is 0 for a day without calls.
//
// @created-by T007
// @spec FR-013
func (s *Store) ContradictionCostForDay(ctx context.Context, day string) (float64, error) {
	var cost float64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(cost_usd), 0) FROM contradiction_calls WHERE budget_day = ?`, day).Scan(&cost)
	if err != nil {
		return 0, fmt.Errorf("store: contradiction cost of %s: %w", day, err)
	}
	return cost, nil
}

// SetCarderState writes the one row of carder_state (upsert). An empty
// ExhaustedDay keeps the stored value; a non-empty one replaces it.
//
// @created-by T007
// @modified-by T031
// @modified-by T036
// @spec FR-025
func (s *Store) SetCarderState(ctx context.Context, st CarderState) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	var resume any
	if st.ResumeAt != nil {
		resume = formatTime(*st.ResumeAt)
	}
	updated := st.UpdatedAt
	if updated.IsZero() {
		updated = time.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO carder_state(id, state, reason, resume_at, provider, model, exhausted_day, updated_at)
		 VALUES (1, ?, NULLIF(?, ''), ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), ?)
		 ON CONFLICT(id) DO UPDATE SET state = excluded.state, reason = excluded.reason,
			resume_at = excluded.resume_at, provider = excluded.provider, model = excluded.model,
			exhausted_day = COALESCE(excluded.exhausted_day, carder_state.exhausted_day), updated_at = excluded.updated_at`,
		st.State, st.Reason, resume, st.Provider, st.Model, st.ExhaustedDay, formatTime(updated))
	if err != nil {
		return fmt.Errorf("store: set carder state: %w", err)
	}
	return nil
}

// CarderStatus reads carder_state (idle when the row is missing), the queue counts
// per status and the usage of the given budget day. It works on a read-only store.
//
// @created-by T007
// @modified-by T031
// @spec FR-025
func (s *Store) CarderStatus(ctx context.Context, budgetDay string) (CarderStatus, error) {
	var out CarderStatus
	out.State = CarderState{State: "idle"}

	var reason, provider, model, exhausted, resume sql.NullString
	var updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT state, reason, resume_at, provider, model, exhausted_day, updated_at
		 FROM carder_state WHERE id = 1`).Scan(
		&out.State.State, &reason, &resume, &provider, &model, &exhausted, &updated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// No row yet: the carder never ran.
	case err != nil:
		return CarderStatus{}, fmt.Errorf("store: read carder state: %w", err)
	default:
		out.State.Reason, out.State.Provider = reason.String, provider.String
		out.State.Model, out.State.ExhaustedDay = model.String, exhausted.String
		if out.State.ResumeAt, err = parseOptTime(resume); err != nil {
			return CarderStatus{}, fmt.Errorf("carder_state resume_at: %w", err)
		}
		if err := parseTimes([]timePair{{&out.State.UpdatedAt, updated}}); err != nil {
			return CarderStatus{}, err
		}
	}

	err = s.db.QueryRowContext(ctx,
		`SELECT
			COALESCE(SUM(status = 'pending'), 0),
			COALESCE(SUM(status = 'processing'), 0),
			COALESCE(SUM(status = 'failed'), 0),
			COALESCE(SUM(status = 'failed' AND next_attempt_at IS NULL), 0)
		 FROM segments`).Scan(
		&out.Queue.Pending, &out.Queue.Processing, &out.Queue.Failed, &out.Queue.FailedFinal)
	if err != nil {
		return CarderStatus{}, fmt.Errorf("store: queue counts: %w", err)
	}
	if out.Today, err = s.BudgetUsage(ctx, budgetDay); err != nil {
		return CarderStatus{}, err
	}
	return out, nil
}
