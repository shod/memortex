package carder

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// maxErrorChars is the longest error text written to llm_calls.error,
// segments.last_error, carder_state.reason or a log line (research R15).
const maxErrorChars = 500

// maxValidationChars is the longest validator text put into the repeat request.
const maxValidationChars = 1000

// limitPause is the pause after a provider limit that names no resume time.
const limitPause = time.Hour

// errCallNotReady says that a call found the provider not ready and that the
// batch is back in the queue. RunOnce turns it into an idle wait.
var errCallNotReady = errors.New("carder: provider not ready at the call")

// invalidAnswerError is the error of an answer that failed validation twice.
// Its text is the validator text (redacted and cut), never the answer.
type invalidAnswerError struct{ msg string }

// Error returns the validator text.
func (e *invalidAnswerError) Error() string { return "invalid answer: " + e.msg }

// processBatch runs one batch: build the input, call the provider, validate
// the answer, map it to cards and write the result in one transaction.
//
// An invalid answer is asked again once with the validation error (FR-008).
// An oversize single segment goes out in parts (queue.Split), one call per
// part; the cards of all parts are written together. A failed attempt (two
// invalid answers, a call error, a timeout) is recorded with the backoff time
// (FR-012, FR-013). A provider limit gives the segments back without an
// attempt and pauses the carder (FR-013a). A result that the store rejects as
// invalid (store.ErrInvalidCard) is a failed attempt too. A handled failure returns nil;
// only an unexpected store error or a stop of ctx is returned.
//
// No segment, card or answer text goes into an error or a log line.
//
// @created-by T023
// @modified-by T032, T037, T044, T015, T002
// @spec FR-001, FR-005, FR-006, FR-007, FR-008, FR-012, FR-013, FR-013a, FR-021, FR-023
func (c *Carder) processBatch(ctx context.Context, set Settings, b store.Batch) error {
	// The context is read first: the profile of the batch depends on it.
	bc, err := c.st.BatchContext(ctx, b)
	if err != nil {
		return fmt.Errorf("carder: context of batch %d: %w", b.ID, err)
	}
	// The profile is chosen once per batch; every part and repeat uses it.
	prof := DefaultProfile()
	if c.profile != nil {
		prof = c.profile(bc)
	}

	// Text that was already carded or skipped needs no call (FR-023).
	reuse, ok, err := c.st.FindReuse(ctx, b, PromptVersion, prof.ID, prof.Version)
	if err != nil {
		return fmt.Errorf("carder: find reuse of batch %d: %w", b.ID, err)
	}
	if ok {
		if err := c.st.ApplyReuse(ctx, b, reuse); err != nil {
			return fmt.Errorf("carder: apply reuse of batch %d: %w", b.ID, err)
		}

		return nil
	}

	units := batchUnits(b, set.MaxCardChars)
	mode := batchMode(b)
	result := store.CardResult{Batch: b}
	var skipReason string

	for i, u := range units {
		part := ""
		partNo := 0
		if len(units) > 1 {
			partNo = i + 1
			part = "part " + strconv.Itoa(partNo) + " of " + strconv.Itoa(len(units))
		}

		mapped, calls, err := c.askUnit(ctx, set, b, u, bc, prof, mode, part, partNo)
		result.Calls = append(result.Calls, calls...)
		if err != nil {
			return c.handleFailure(ctx, set, b, result.Calls, err)
		}

		result.Cards = append(result.Cards, mapped.Cards...)
		if len(mapped.Cards) == 0 && skipReason == "" {
			skipReason = mapped.SkipReason
		}

		// The next part sees the last card made so far as previous_card.
		if n := len(result.Cards); n > 0 {
			bc.PreviousTitle = result.Cards[n-1].Card.Title
			bc.PreviousText = result.Cards[n-1].Card.Summary
		}
	}

	if len(result.Cards) == 0 {
		result.SkipReason = skipReason
	}
	ids, err := c.st.ApplyCardResult(ctx, result)
	if errors.Is(err, store.ErrInvalidCard) {
		// A result the store rejects is a failed attempt with backoff, not a
		// reason to stop the carder. The store text names only ids and types.
		return c.handleFailure(ctx, set, b, result.Calls, err)
	}
	if err != nil {
		return fmt.Errorf("carder: apply result of batch %d: %w", b.ID, err)
	}
	c.sendCardsCreated(ctx, ids)

	return nil
}

// sendCardsCreated emits card.created for each stored card (FR-031). The
// title, type and project come from the stored row, so the project is the one
// the store resolved. A card that cannot be read is sent with its id only
// (empty title, project and type); the read error is logged without text.
//
// @created-by T035
// @spec FR-031
func (c *Carder) sendCardsCreated(ctx context.Context, ids []int64) {
	if c.emit == nil || len(ids) == 0 {
		return
	}
	slugs := map[int64]string{}
	if projects, err := c.st.ListProjects(ctx); err != nil {
		c.log.Warn("carder: cannot read projects for events", "error", errorText(err.Error(), maxErrorChars))
	} else {
		for _, p := range projects {
			slugs[p.ID] = p.Slug
		}
	}
	for _, id := range ids {
		attrs := map[string]any{"card_id": id, "title": "", "project": "", "type": ""}
		card, err := c.st.GetCard(ctx, id)
		if err != nil {
			c.log.Warn("carder: cannot read card for event", "card_id", id, "error", errorText(err.Error(), maxErrorChars))
		} else {
			attrs["title"], attrs["type"] = card.Title, card.Type
			if card.ProjectID != nil {
				attrs["project"] = slugs[*card.ProjectID]
			}
		}
		c.send("card.created", attrs)
	}
}

// askUnit sends one unit and returns its mapped answer and the llm_calls rows
// of its calls. An invalid first answer gives one repeat request with the
// validation_error block; the invalid answer is not sent back. The error is
// the provider error, or an *invalidAnswerError after two invalid answers.
//
// @created-by T032
// @modified-by T015
// @spec FR-008, FR-013, FR-013a
func (c *Carder) askUnit(ctx context.Context, set Settings, b, u store.Batch, bc store.BatchContext, prof Profile, mode, part string, partNo int) (store.CardResult, []store.LLMCall, error) {
	schema, err := ComposeSchema(prof, mode)
	if err != nil {
		return store.CardResult{}, nil, fmt.Errorf("carder: schema of profile %s: %w", prof.ID, err)
	}
	system := ComposeSystem(prof)
	base := BuildInput(bc, u, part)
	input := base
	var calls []store.LLMCall

	for attempt := 1; ; attempt++ {
		started := c.clock.Now()
		resp, err := c.provider.Call(ctx, Request{
			System:  system,
			Input:   input,
			Schema:  schema,
			Model:   set.Model,
			Timeout: set.Timeout,
		})
		ended := c.clock.Now()
		if err != nil {
			if ctx.Err() != nil {
				return store.CardResult{}, calls, ctx.Err()
			}
			row := c.llmCall(b, prof, partNo, attempt, set, Response{}, 0, started, ended)
			row.Outcome = "error"
			var le *LimitError
			if errors.As(err, &le) {
				row.Outcome = "limit"
			}
			row.Error = errorText(err.Error(), maxErrorChars)

			return store.CardResult{}, append(calls, row), err
		}

		c.callNotReadyKey = ""
		ans, verr := Validate(resp.Text, mode, prof.Types)
		if verr == nil {
			mapped := MapAnswer(b, ans, resp, set, PromptVersion)
			StampProfile(&mapped, prof)
			calls = append(calls, c.llmCall(b, prof, partNo, attempt, set, resp, len(mapped.Cards), started, ended))

			return mapped, calls, nil
		}

		text := errorText(verr.Error(), maxValidationChars)
		row := c.llmCall(b, prof, partNo, attempt, set, resp, 0, started, ended)
		row.Outcome = "invalid"
		row.Error = errorText(text, maxErrorChars)
		calls = append(calls, row)
		if attempt >= 2 {
			return store.CardResult{}, calls, &invalidAnswerError{msg: text}
		}

		input = base + "\n\n<validation_error>\nYour previous answer was not valid: " + text +
			".\nReturn only JSON that matches the schema.\n</validation_error>"
	}
}

// handleFailure records a failed call of a batch. A stop of ctx is returned
// as it is: the segments stay processing and the next start takes them again.
// A provider limit releases the batch and pauses the carder. A provider that
// is not ready (ErrNotReady, for example a missing login) releases the batch
// without an attempt and returns errCallNotReady. Any other error is a failed
// attempt with the backoff time. It returns nil when that failure or the limit
// was recorded.
//
// @created-by T032
// @spec FR-012, FR-013, FR-013a, FR-021
func (c *Carder) handleFailure(ctx context.Context, set Settings, b store.Batch, calls []store.LLMCall, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}

	var le *LimitError
	if errors.As(cause, &le) {
		return c.pauseForLimit(ctx, set, b, calls, le)
	}

	if errors.Is(cause, ErrNotReady) {
		return c.releaseNotReady(ctx, set, b, calls, cause)
	}

	attempts := 0
	for _, s := range b.Segments {
		attempts = max(attempts, s.Attempts)
	}
	attempts++
	text := errorText(cause.Error(), maxErrorChars)
	next := queue.NextAttempt(attempts, c.clock.Now())
	err := c.st.FailBatch(ctx, store.BatchFailure{BatchID: b.ID, Error: text, NextAttemptAt: next, Calls: calls})
	if err != nil {
		return fmt.Errorf("carder: fail batch %d: %w", b.ID, err)
	}
	c.log.Warn("carder: batch attempt failed", "batch", b.ID, "attempt", attempts, "retry", next != nil, "error", text)

	return nil
}

// releaseNotReady gives the batch back without an attempt and sets the state
// not_ready, like a failed Ready check. The call happened, so its row stays.
//
// @spec 043-codex-cli-provider/FR-012
func (c *Carder) releaseNotReady(ctx context.Context, set Settings, b store.Batch, calls []store.LLMCall, cause error) error {
	if err := c.st.ReleaseBatch(ctx, b.ID, calls); err != nil {
		return fmt.Errorf("carder: release batch %d: %w", b.ID, err)
	}
	if key := c.setNotReady(ctx, set, notReadyReason(cause)); key != c.callNotReadyKey {
		c.callNotReadyKey = key
		c.logNotReady(cause)
	}

	return errCallNotReady
}

// pauseForLimit gives the batch back without an attempt, sets the state
// paused_limit and blocks new calls until the resume time (FR-013a).
//
// @created-by T032
// @spec FR-013a
func (c *Carder) pauseForLimit(ctx context.Context, set Settings, b store.Batch, calls []store.LLMCall, le *LimitError) error {
	if err := c.st.ReleaseBatch(ctx, b.ID, calls); err != nil {
		return fmt.Errorf("carder: release batch %d: %w", b.ID, err)
	}

	resume := le.RetryAt
	if resume.IsZero() {
		resume = c.clock.Now().Add(limitPause)
	}
	c.mu.Lock()
	c.pausedUntil = resume
	c.pausedBy = c.provider.Name()
	c.mu.Unlock()
	// The error is ignored on purpose: the state is a status display only.
	_ = c.st.SetCarderState(ctx, store.CarderState{
		State:     "paused_limit",
		Reason:    "provider usage limit",
		ResumeAt:  &resume,
		Provider:  c.provider.Name(),
		Model:     ModelName(c.provider, set.Model),
		UpdatedAt: c.clock.Now(),
	})
	c.log.Warn("carder: provider limit, paused", "batch", b.ID, "resume_at", resume.UTC().Format(time.RFC3339))

	return nil
}

// errorText redacts text, then cuts it to limit characters (redact BEFORE cut,
// so a secret is never cut in half and left as a piece).
//
// @created-by T032
// @spec FR-021
func errorText(text string, limit int) string {
	clean := redact.Default().Redact(text).Text
	if r := []rune(clean); len(r) > limit {
		return string(r[:limit])
	}

	return clean
}

// batchUnits returns the batches to send: the batch itself, or one batch per
// part when it holds a single segment longer than maxChars.
func batchUnits(b store.Batch, maxChars int) []store.Batch {
	if len(b.Segments) != 1 || utf8.RuneCountInString(b.Segments[0].Text) <= maxChars {
		return []store.Batch{b}
	}

	texts := queue.Split(b.Segments[0].Text, maxChars)
	units := make([]store.Batch, len(texts))
	for i, t := range texts {
		seg := b.Segments[0]
		seg.Text = t
		u := b
		u.Segments = []store.Segment{seg}
		units[i] = u
	}

	return units
}

// llmCall builds the metering row of one provider call.
//
// @modified-by T015
func (c *Carder) llmCall(b store.Batch, prof Profile, part, attempt int, set Settings, resp Response, cards int, started, ended time.Time) store.LLMCall {
	item := b.ItemID
	outcome := "cards"
	if cards == 0 {
		outcome = "skip"
	}
	model := resp.Model
	if model == "" {
		model = ModelName(c.provider, set.Model)
	}

	return store.LLMCall{
		BatchID:        b.ID,
		ItemID:         &item,
		Part:           part,
		Attempt:        attempt,
		Provider:       c.provider.Name(),
		Model:          model,
		PromptVersion:  PromptVersion,
		ProfileID:      prof.ID,
		ProfileVersion: prof.Version,
		Outcome:        outcome,
		Cards:          cards,
		TokensIn:       resp.TokensIn,
		TokensOut:      resp.TokensOut,
		CostUSD:        roundCost(CallCost(resp, set)),
		CostReported:   resp.CostReported,
		StartedAt:      started,
		EndedAt:        ended,
		BudgetDay:      queue.BudgetDay(ended, time.Local),
	}
}
