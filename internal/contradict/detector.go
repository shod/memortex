package contradict

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// maxErrorChars is the longest error text written to a call row or a scan row.
const maxErrorChars = 500

// maxAnswerTries is the number of calls for one pair: the first call and one repeat.
const maxAnswerTries = 2

// microUSD is the number of millionths of a dollar in a dollar.
const microUSD = 1_000_000

// Call outcomes of the contradiction_calls table.
const (
	outcomeVerdict = "verdict"
	outcomeInvalid = "invalid"
	outcomeError   = "error"
	outcomeLimit   = "limit"
)

// Clock is the time source of the detector. carder.Clock satisfies it.
//
// @created-by T016
type Clock interface {
	Now() time.Time
}

// Detector scans cards for contradictions: it asks the provider about each candidate pair
// and returns the verdicts for the store.
//
// @created-by T016
// @spec FR-001, FR-002, FR-007
type Detector struct {
	Store    *store.Store
	Provider carder.Provider
	// Select picks the provider by the llm.provider value at every Tick and ScanOne, like
	// the carder does. When it is nil, Provider is used.
	Select func(name string) carder.Provider
	Clock  Clock        // nil means the system clock
	Log    *slog.Logger // nil means slog.Default; it never gets card text or answers
}

// provider returns the provider for one pass: the selected one, or the fixed Provider.
func (d *Detector) provider(set Settings) carder.Provider {
	if d.Select != nil {
		return d.Select(set.Provider)
	}
	return d.Provider
}

// FailedError reports a failed scan attempt: a provider error or two invalid answers.
// Cause is masked and cut. Next is the time of the next attempt, or nil when the scan
// has used all attempts.
//
// @created-by T016
// @spec FR-007
type FailedError struct {
	Cause string
	Next  *time.Time
}

// Error returns the masked cause.
func (e *FailedError) Error() string { return "contradict: scan failed: " + e.Cause }

// TickResult counts the work of one Tick.
//
// @created-by T016
type TickResult struct {
	Scanned     int       // scans stored as done
	Failed      int       // failed attempts stored
	Reapplied   int       // links created again from stored verdicts
	PausedUntil time.Time // not zero when the tick stopped on a limit or a budget cap
}

func (d *Detector) now() time.Time {
	if d.Clock == nil {
		return time.Now()
	}
	return d.Clock.Now()
}

func (d *Detector) log() *slog.Logger {
	if d.Log == nil {
		return slog.Default()
	}
	return d.Log
}

// scanRun is the state of the scan of one card.
type scanRun struct {
	set       Settings
	prov      carder.Provider
	card      store.ScanCard
	olderText CardText
	newerText CardText
	newerUID  string
	calls     []store.ContradictionCall
	spent     float64 // cost of the calls of this scan that the store does not know yet
}

// ScanOne scans one card of the queue. It loads the card, finds the older candidates and
// asks the provider about each pair.
//
// The error is nil, or a *FailedError (a failed attempt; the result holds the calls),
// or a *PausedError (a limit or a budget cap; the result holds the calls made so far),
// or another error (a store error, a stop of ctx, or a provider that is not ready at
// the call, which wraps carder.ErrNotReady). Calls are in the result in every case.
//
// @created-by T016
// @spec FR-001, FR-002, FR-006, FR-007, FR-013
func (d *Detector) ScanOne(ctx context.Context, sc store.ScanCard) (store.ScanResult, error) {
	set := ReadSettings(ctx, d.Store)
	return d.scan(ctx, set, d.provider(set), sc)
}

func (d *Detector) scan(ctx context.Context, set Settings, prov carder.Provider, sc store.ScanCard) (store.ScanResult, error) {
	newer, err := d.Store.GetCard(ctx, sc.ID)
	if err != nil {
		return store.ScanResult{}, fmt.Errorf("contradict: load card %d: %w", sc.ID, err)
	}
	newerHash := store.TextHash(newer.Title, newer.Summary)
	res := store.ScanResult{CardUID: newer.UID, TextHash: newerHash}

	slug, err := d.projectSlug(ctx, sc.ProjectID)
	if err != nil {
		return res, err
	}
	cands, err := FindCandidates(ctx, d.Store, newer, slug, set.MaxPairs)
	if err != nil {
		return res, err
	}
	run := &scanRun{set: set, prov: prov, card: sc, newerText: NewCardText(newer), newerUID: newer.UID}
	for _, older := range cands {
		pair, err := d.judge(ctx, run, older, newerHash)
		res.Calls = run.calls
		if err != nil {
			return res, err
		}
		res.Pairs = append(res.Pairs, pair)
	}
	res.Calls = run.calls
	res.ScannedAt = d.now()
	return res, nil
}

// projectSlug returns the slug of the project with the given id, or "" when it is unknown.
func (d *Detector) projectSlug(ctx context.Context, id int64) (string, error) {
	projects, err := d.Store.ListProjects(ctx)
	if err != nil {
		return "", fmt.Errorf("contradict: list projects: %w", err)
	}
	for _, p := range projects {
		if p.ID == id {
			return p.Slug, nil
		}
	}
	return "", nil
}

// judge asks the provider about one pair. An invalid first answer gets one repeat with the
// validation error. Before every call it checks the budget.
func (d *Detector) judge(ctx context.Context, run *scanRun, older store.Card, newerHash string) (store.PairVerdict, error) {
	run.olderText = NewCardText(older)
	base := BuildInput(run.olderText, run.newerText)
	input := base
	for attempt := 1; ; attempt++ {
		paused, isPaused, err := budgetPause(ctx, d.Store, run.set, d.now(), run.spent)
		if err != nil {
			return store.PairVerdict{}, err
		}
		if isPaused {
			return store.PairVerdict{}, &paused
		}

		started := d.now()
		resp, err := run.prov.Call(ctx, carder.Request{
			System:  SystemPrompt,
			Input:   input,
			Schema:  VerdictSchema,
			Model:   run.set.Model,
			Timeout: run.set.Timeout,
		})
		ended := d.now()
		call := d.callRow(run, older.UID, attempt, resp, started, ended)
		if err != nil {
			if ctx.Err() != nil {
				return store.PairVerdict{}, ctx.Err()
			}
			call.Outcome = outcomeError
			call.Error = errorText(err.Error())
			var le *carder.LimitError
			if errors.As(err, &le) {
				call.Outcome = outcomeLimit
				run.calls = append(run.calls, call)
				return store.PairVerdict{}, d.limitPause(le)
			}
			run.calls = append(run.calls, call)
			if errors.Is(err, carder.ErrNotReady) {
				// Not a failed attempt of the card: the provider cannot answer now.
				return store.PairVerdict{}, fmt.Errorf("contradict: provider: %w", err)
			}
			return store.PairVerdict{}, d.failure(run, err.Error())
		}
		run.spent += call.CostUSD

		answer, verr := ParseAnswer(resp.Text)
		if verr == nil {
			call.Outcome = outcomeVerdict
			run.calls = append(run.calls, call)
			return store.PairVerdict{
				OlderUID:  older.UID,
				NewerUID:  run.newerUID,
				OlderHash: store.TextHash(older.Title, older.Summary),
				NewerHash: newerHash,
				Verdict:   answer.Verdict,
				Reason:    cutRunes(redact.Default().Redact(answer.Reason).Text, ReasonMax),
			}, nil
		}
		call.Outcome = outcomeInvalid
		call.Error = errorText(verr.Error())
		run.calls = append(run.calls, call)
		if attempt >= maxAnswerTries {
			return store.PairVerdict{}, d.failure(run, "invalid answer: "+verr.Error())
		}
		input = BuildRepeatInput(run.olderText, run.newerText, verr.Error())
	}
}

// callRow builds the metering row of one provider call. The outcome is set by the caller.
func (d *Detector) callRow(run *scanRun, olderUID string, attempt int, resp carder.Response, started, ended time.Time) store.ContradictionCall {
	model := resp.Model
	if model == "" {
		model = carder.ModelName(run.prov, run.set.Model)
	}
	return store.ContradictionCall{
		OlderUID:      olderUID,
		NewerUID:      run.newerUID,
		Attempt:       attempt,
		Provider:      run.prov.Name(),
		Model:         model,
		PromptVersion: PromptVersion,
		TokensIn:      resp.TokensIn,
		TokensOut:     resp.TokensOut,
		CostUSD:       roundCost(carder.CallCost(resp, run.set.Settings)),
		CostReported:  resp.CostReported,
		StartedAt:     started,
		EndedAt:       ended,
		BudgetDay:     queue.BudgetDay(ended, time.Local),
	}
}

// limitPause turns a provider limit into a pause until the reset time.
func (d *Detector) limitPause(le *carder.LimitError) *PausedError {
	until := le.RetryAt
	if until.IsZero() {
		until = d.now().Add(limitPause)
	}
	return &PausedError{Until: until, Reason: "provider usage limit"}
}

// failure builds the error of a failed attempt, with the time of the next attempt.
func (d *Detector) failure(run *scanRun, cause string) *FailedError {
	return &FailedError{
		Cause: errorText(cause),
		Next:  queue.NextAttempt(run.card.Attempts+1, d.now()),
	}
}

// Tick runs one pass: it creates again the links of stored verdicts, takes up to limit
// cards from the scan queue, scans each one and stores the result or the failed attempt.
// It stops at a provider limit or a budget cap and returns the reset time in PausedUntil,
// so a runner can wait until then. When contradict.max_pairs is 0, only the re-apply runs and nothing is scanned.
//
// A pause that comes after some paid calls keeps their cost; the scan row and its attempt
// count do not change.
//
// @created-by T016
// @spec FR-001, FR-005, FR-007, FR-013
func (d *Detector) Tick(ctx context.Context, limit int) (TickResult, error) {
	var out TickResult
	set := ReadSettings(ctx, d.Store)
	// Re-apply makes no LLM call, so it runs also when the detection is off.
	n, err := d.Store.ReapplyVerdicts(ctx)
	if err != nil {
		return out, fmt.Errorf("contradict: reapply verdicts: %w", err)
	}
	out.Reapplied = n
	if set.MaxPairs == 0 {
		return out, nil
	}

	queued, err := d.Store.ScanQueue(ctx, d.now(), limit)
	if err != nil {
		return out, fmt.Errorf("contradict: scan queue: %w", err)
	}
	if len(queued) == 0 {
		return out, nil
	}
	prov := d.provider(set)
	if err := prov.Ready(ctx); err != nil {
		return out, fmt.Errorf("contradict: provider: %w", err)
	}
	defer func() {
		d.log().Info("contradict: tick", "scanned", out.Scanned, "failed", out.Failed, "reapplied", out.Reapplied)
	}()

	for _, sc := range queued {
		res, err := d.scan(ctx, set, prov, sc)
		if err == nil {
			if err := d.Store.RecordScan(ctx, res); err != nil {
				return out, fmt.Errorf("contradict: record scan of card %d: %w", sc.ID, err)
			}
			out.Scanned++
			continue
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		var paused *PausedError
		var failed *FailedError
		switch {
		case errors.As(err, &paused):
			if err := d.keepCosts(ctx, res); err != nil {
				return out, err
			}
			out.PausedUntil = paused.Until
			d.log().Warn("contradict: paused", "until", paused.Until.UTC().Format(time.RFC3339), "reason", paused.Reason)
			return out, nil
		case errors.As(err, &failed):
			if err := d.Store.RecordScanFailure(ctx, res.CardUID, res.TextHash, failed.Cause, failed.Next, res.Calls); err != nil {
				return out, fmt.Errorf("contradict: record failure of card %d: %w", sc.ID, err)
			}
			out.Failed++
			d.log().Warn("contradict: scan attempt failed", "card_id", sc.ID, "attempt", sc.Attempts+1,
				"retry", failed.Next != nil, "error", failed.Cause)
		case errors.Is(err, carder.ErrNotReady):
			// Like a failed Ready check: the calls are kept, the scan row is not changed.
			if kerr := d.keepCosts(ctx, res); kerr != nil {
				return out, kerr
			}
			return out, err
		case errors.Is(err, store.ErrNotFound):
			// The card was deleted after the queue was read: nothing to scan.
		default:
			return out, err
		}
	}
	return out, nil
}

// keepCosts stores every call of a paused scan, a limit call too (FR-013). The scan row stays
// as it is, so a pause uses no attempt. A scan without a call stores nothing.
func (d *Detector) keepCosts(ctx context.Context, res store.ScanResult) error {
	if err := d.Store.RecordContradictionCalls(ctx, res.Calls); err != nil {
		return fmt.Errorf("contradict: keep costs of card %s: %w", res.CardUID, err)
	}
	return nil
}

// errorText masks text with redact, then cuts it (mask first, so a secret is never cut in half).
func errorText(text string) string {
	clean := redact.Default().Redact(text).Text
	if r := []rune(clean); len(r) > maxErrorChars {
		return string(r[:maxErrorChars])
	}
	return clean
}

// roundCost rounds a cost to whole millionths of a dollar, like the carder.
func roundCost(total float64) float64 {
	return math.Round(total*microUSD) / microUSD
}
