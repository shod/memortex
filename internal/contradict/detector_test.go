package contradict

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T012
// @spec FR-001, FR-002, FR-006, FR-007, FR-013

// stepClock is a manual clock.
type stepClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// scriptedResult is one scripted result of scriptProvider.Call.
type scriptedResult struct {
	resp carder.Response
	err  error
}

// scriptProvider is a scripted carder.Provider.
type scriptProvider struct {
	mu       sync.Mutex
	script   []scriptedResult
	requests []carder.Request
	readyErr error
	name     string // "fake" when empty
}

func (p *scriptProvider) Name() string {
	if p.name != "" {
		return p.name
	}
	return "fake"
}
func (p *scriptProvider) Ready(context.Context) error { return p.readyErr }

func (p *scriptProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	if len(p.script) == 0 {
		return carder.Response{}, &carder.CallError{Kind: "fake", SafeMsg: "script is empty"}
	}
	next := p.script[0]
	p.script = p.script[1:]
	return next.resp, next.err
}

func (p *scriptProvider) push(text string, cost float64) *scriptProvider {
	p.script = append(p.script, scriptedResult{resp: carder.Response{
		Text: text, Model: "fake-model", TokensIn: 120, TokensOut: 30, CostUSD: cost, CostReported: true,
	}})
	return p
}

func (p *scriptProvider) pushErr(err error) *scriptProvider {
	p.script = append(p.script, scriptedResult{err: err})
	return p
}

func (p *scriptProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.requests)
}

// detFix is a detector on a real temp store with a project and cards.
type detFix struct {
	t     *testing.T
	st    *store.Store
	prov  *scriptProvider
	clock *stepClock
	det   *Detector
	older []store.Card // decisions, oldest first
	newer store.Card
}

var detBase = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

// newDetFix seeds olders decisions that share words with the newer card.
func newDetFix(t *testing.T, olders int) *detFix {
	t.Helper()
	st := storetest.New(t)
	var cards []store.Card
	var slugs []string
	for i := range olders {
		cards = append(cards, store.Card{
			Namespace: "personal", Type: "decision", Title: "Keep the card cache in memory",
			Summary:  "Decision " + string(rune('A'+i)) + ": the card cache stays in memory.",
			Keywords: "cache, memory", AtomsJSON: "[]", Importance: 2,
			OccurredAt: detBase.Add(time.Duration(i-10) * time.Hour),
		})
		slugs = append(slugs, "shop")
	}
	cards = append(cards, store.Card{
		Namespace: "personal", Type: "note", Title: "Move the card cache to Redis",
		Summary: "The card cache moves to Redis.", Keywords: "cache, redis", AtomsJSON: "[]",
		Importance: 2, OccurredAt: detBase,
	})
	slugs = append(slugs, "shop")
	seeded := storetest.SeedCards(t, st, cards, slugs...)

	prov := &scriptProvider{}
	clock := &stepClock{now: detBase.Add(time.Hour)}
	f := &detFix{
		t: t, st: st, prov: prov, clock: clock,
		det:   &Detector{Store: st, Provider: prov, Clock: clock},
		older: seeded[:olders], newer: seeded[olders],
	}
	f.set("budget.daily_usd", "5.00")
	f.set("contradict.daily_usd", "1.00")
	f.set("contradict.max_pairs", "3")
	return f
}

func (f *detFix) set(key, value string) {
	f.t.Helper()
	if err := f.st.SetSetting(f.t.Context(), key, value); err != nil {
		f.t.Fatalf("SetSetting %s: %v", key, err)
	}
}

// scanCard returns the queue entry of the newer card.
func (f *detFix) scanCard(attempts int) store.ScanCard {
	return store.ScanCard{
		ID: f.newer.ID, UID: f.newer.UID, ProjectID: *f.newer.ProjectID, Type: f.newer.Type,
		Title: f.newer.Title, Summary: f.newer.Summary,
		TextHash: store.TextHash(f.newer.Title, f.newer.Summary), OccurredAt: f.newer.OccurredAt,
		Attempts: attempts,
	}
}

func (f *detFix) today() string { return queue.BudgetDay(f.clock.Now(), time.Local) }

// spend stores a metering row of cost usd on today, as an earlier scan would.
func (f *detFix) spend(usd float64) {
	f.t.Helper()
	err := f.st.RecordScan(f.t.Context(), store.ScanResult{
		CardUID: "spender", TextHash: "h", ScannedAt: f.clock.Now(),
		Calls: []store.ContradictionCall{{
			OlderUID: "o", NewerUID: "n", Attempt: 1, Provider: "fake", Model: "m", PromptVersion: 1,
			CostUSD: usd, Outcome: "verdict", StartedAt: f.clock.Now(), EndedAt: f.clock.Now(), BudgetDay: f.today(),
		}},
	})
	if err != nil {
		f.t.Fatalf("spend: %v", err)
	}
}

const (
	answerSupersedes = `{"verdict":"supersedes","reason":"The newer card moved the cache to Redis."}`
	answerNone       = `{"verdict":"none","reason":"Different topics."}`
)

// fakeSecret builds a token that the redactor masks. It is split so that no secret
// scanner flags this file.
func fakeSecret() string { return "sk-" + "ant-" + "Ab3dEf6hIj9kLm2nOp5qRs8tUv1wXy4" }

func TestScanOneMapsVerdicts(t *testing.T) {
	f := newDetFix(t, 2)
	f.prov.push(answerSupersedes, 0.01).push(answerNone, 0.02)

	res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	if err != nil {
		t.Fatalf("ScanOne: %v", err)
	}
	if res.CardUID != f.newer.UID || res.TextHash != store.TextHash(f.newer.Title, f.newer.Summary) {
		t.Errorf("result card = %q hash %q", res.CardUID, res.TextHash)
	}
	if len(res.Pairs) != 2 || len(res.Calls) != 2 {
		t.Fatalf("pairs = %d, calls = %d; want 2 and 2", len(res.Pairs), len(res.Calls))
	}
	verdicts := map[string]int{}
	for _, p := range res.Pairs {
		if p.NewerUID != f.newer.UID || p.NewerHash != res.TextHash {
			t.Errorf("pair newer side = %q %q", p.NewerUID, p.NewerHash)
		}
		var older store.Card
		for _, o := range f.older {
			if o.UID == p.OlderUID {
				older = o
			}
		}
		if older.UID == "" || p.OlderHash != store.TextHash(older.Title, older.Summary) {
			t.Errorf("pair older side = %q %q", p.OlderUID, p.OlderHash)
		}
		verdicts[p.Verdict]++
		if p.Reason == "" {
			t.Errorf("pair %s has no reason", p.OlderUID)
		}
	}
	if verdicts[VerdictSupersedes] != 1 || verdicts[VerdictNone] != 1 {
		t.Errorf("verdicts = %v, want one supersedes and one none", verdicts)
	}
	for i, c := range res.Calls {
		if c.Provider != "fake" || c.Model != "fake-model" || c.PromptVersion != PromptVersion ||
			c.TokensIn != 120 || c.TokensOut != 30 || !c.CostReported ||
			c.Outcome != "verdict" || c.Attempt != 1 || c.BudgetDay != f.today() ||
			c.NewerUID != f.newer.UID {
			t.Errorf("call %d = %+v", i, c)
		}
	}
	if res.Calls[0].CostUSD != 0.01 || res.Calls[1].CostUSD != 0.02 {
		t.Errorf("call costs = %v, %v", res.Calls[0].CostUSD, res.Calls[1].CostUSD)
	}
	req := f.prov.requests[0]
	if req.System != SystemPrompt || string(req.Schema) != string(VerdictSchema) || req.Model != "haiku" {
		t.Errorf("request system/schema/model wrong: model %q", req.Model)
	}
}

func TestScanOneNoCandidatesNoCall(t *testing.T) {
	f := newDetFix(t, 0)
	res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	if err != nil {
		t.Fatalf("ScanOne: %v", err)
	}
	if len(res.Pairs) != 0 || len(res.Calls) != 0 || f.prov.callCount() != 0 {
		t.Errorf("got pairs %d calls %d provider %d, want none", len(res.Pairs), len(res.Calls), f.prov.callCount())
	}
}

func TestScanOneInvalidAnswerRepeatsOnce(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.push("not json", 0.01).push(answerSupersedes, 0.01)

	res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	if err != nil {
		t.Fatalf("ScanOne: %v", err)
	}
	if f.prov.callCount() != 2 {
		t.Fatalf("provider calls = %d, want 2", f.prov.callCount())
	}
	if strings.Contains(f.prov.requests[0].Input, "<validation_error>") {
		t.Error("the first request has a validation_error block")
	}
	if !strings.Contains(f.prov.requests[1].Input, "<validation_error>") {
		t.Error("the repeat request has no validation_error block")
	}
	if len(res.Pairs) != 1 || res.Pairs[0].Verdict != VerdictSupersedes {
		t.Fatalf("pairs = %+v", res.Pairs)
	}
	if res.Calls[0].Outcome != "invalid" || res.Calls[0].Attempt != 1 ||
		res.Calls[1].Outcome != "verdict" || res.Calls[1].Attempt != 2 {
		t.Errorf("call rows = %+v", res.Calls)
	}
}

func TestScanOneTwoInvalidAnswersFail(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.push("not json", 0.01).push(`{"verdict":"maybe","reason":"x"}`, 0.01)

	res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	var failed *FailedError
	if !errors.As(err, &failed) {
		t.Fatalf("error = %v, want *FailedError", err)
	}
	if failed.Next == nil || !failed.Next.Equal(f.clock.Now().Add(15*time.Minute)) {
		t.Errorf("next attempt = %v, want now+15m", failed.Next)
	}
	if f.prov.callCount() != 2 || len(res.Calls) != 2 || res.Calls[1].Outcome != "invalid" {
		t.Errorf("calls = %d / %+v", f.prov.callCount(), res.Calls)
	}
	if len(res.Pairs) != 0 {
		t.Errorf("a failed scan returned pairs: %+v", res.Pairs)
	}
}

func TestScanOneProviderErrorBackoff(t *testing.T) {
	tests := []struct {
		attempts int
		wantNext time.Duration // 0 means nil
	}{
		{0, 15 * time.Minute},
		{1, time.Hour},
		{2, 6 * time.Hour},
		{3, 0},
	}
	for _, tc := range tests {
		f := newDetFix(t, 1)
		f.prov.pushErr(&carder.CallError{Kind: "timeout", SafeMsg: "call timed out"})

		res, err := f.det.ScanOne(t.Context(), f.scanCard(tc.attempts))
		var failed *FailedError
		if !errors.As(err, &failed) {
			t.Fatalf("attempts %d: error = %v, want *FailedError", tc.attempts, err)
		}
		if tc.wantNext == 0 {
			if failed.Next != nil {
				t.Errorf("attempts %d: next = %v, want nil (failed)", tc.attempts, failed.Next)
			}
		} else if failed.Next == nil || !failed.Next.Equal(f.clock.Now().Add(tc.wantNext)) {
			t.Errorf("attempts %d: next = %v, want now+%v", tc.attempts, failed.Next, tc.wantNext)
		}
		if f.prov.callCount() != 1 {
			t.Errorf("attempts %d: a provider error was repeated", tc.attempts)
		}
		if len(res.Calls) != 1 || res.Calls[0].Outcome != "error" || res.Calls[0].Error == "" {
			t.Errorf("attempts %d: calls = %+v", tc.attempts, res.Calls)
		}
	}
}

func TestScanOneLimitErrorPauses(t *testing.T) {
	f := newDetFix(t, 2)
	reset := f.clock.Now().Add(3 * time.Hour)
	f.prov.push(answerNone, 0.01).pushErr(&carder.LimitError{RetryAt: reset})

	res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	var paused *PausedError
	if !errors.As(err, &paused) {
		t.Fatalf("error = %v, want *PausedError", err)
	}
	if !paused.Until.Equal(reset) {
		t.Errorf("paused until %v, want %v", paused.Until, reset)
	}
	if f.prov.callCount() != 2 {
		t.Errorf("provider calls = %d, want 2 (the scan stops at the limit)", f.prov.callCount())
	}
	if len(res.Calls) != 2 || res.Calls[1].Outcome != "limit" {
		t.Errorf("calls = %+v", res.Calls)
	}
}

func TestScanOneLimitWithoutResetTimeUsesOneHour(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.pushErr(&carder.LimitError{})
	_, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	var paused *PausedError
	if !errors.As(err, &paused) || !paused.Until.Equal(f.clock.Now().Add(time.Hour)) {
		t.Fatalf("error = %v, want pause until now+1h", err)
	}
}

func TestScanOneOwnCapStopsBeforeCall(t *testing.T) {
	f := newDetFix(t, 1)
	f.set("contradict.daily_usd", "0.10")
	f.spend(0.10)
	f.prov.push(answerNone, 0.01)

	_, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	var paused *PausedError
	if !errors.As(err, &paused) {
		t.Fatalf("error = %v, want *PausedError", err)
	}
	if want := queue.NextMidnight(f.clock.Now(), time.Local); !paused.Until.Equal(want) {
		t.Errorf("paused until %v, want the next budget day %v", paused.Until, want)
	}
	if f.prov.callCount() != 0 {
		t.Errorf("provider was called %d times after the cap", f.prov.callCount())
	}
}

func TestScanOneTotalBudgetStopsBeforeCall(t *testing.T) {
	f := newDetFix(t, 1)
	f.set("budget.daily_usd", "0.50")
	f.spend(0.50) // the total budget counts the contradiction cost; the own cap (1.00) is not reached
	f.prov.push(answerNone, 0.01)

	_, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	var paused *PausedError
	if !errors.As(err, &paused) {
		t.Fatalf("error = %v, want *PausedError", err)
	}
	if f.prov.callCount() != 0 {
		t.Errorf("provider was called %d times after the total budget", f.prov.callCount())
	}
}

func TestScanOneCapReachedInsideScan(t *testing.T) {
	f := newDetFix(t, 2)
	f.set("contradict.daily_usd", "0.10")
	f.prov.push(answerNone, 0.10).push(answerNone, 0.10)

	res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
	var paused *PausedError
	if !errors.As(err, &paused) {
		t.Fatalf("error = %v, want *PausedError", err)
	}
	if f.prov.callCount() != 1 || len(res.Calls) != 1 {
		t.Errorf("provider calls = %d, rows = %d; want 1 and 1", f.prov.callCount(), len(res.Calls))
	}
}

func TestScanOneMasksSecrets(t *testing.T) {
	secret := fakeSecret()
	t.Run("reason", func(t *testing.T) {
		f := newDetFix(t, 1)
		f.prov.push(`{"verdict":"conflicts","reason":"The key `+secret+` was moved."}`, 0.01)
		res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
		if err != nil {
			t.Fatalf("ScanOne: %v", err)
		}
		if len(res.Pairs) != 1 || strings.Contains(res.Pairs[0].Reason, secret) || res.Pairs[0].Reason == "" {
			t.Errorf("reason not masked: %q", res.Pairs[0].Reason)
		}
	})
	t.Run("failure cause and call error", func(t *testing.T) {
		f := newDetFix(t, 1)
		f.prov.pushErr(&carder.CallError{Kind: "http", SafeMsg: "bad key " + secret})
		res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
		var failed *FailedError
		if !errors.As(err, &failed) {
			t.Fatalf("error = %v, want *FailedError", err)
		}
		if strings.Contains(failed.Cause, secret) || failed.Cause == "" {
			t.Errorf("cause not masked: %q", failed.Cause)
		}
		if strings.Contains(failed.Error(), secret) {
			t.Error("the error text holds the secret")
		}
		if len(res.Calls) != 1 || strings.Contains(res.Calls[0].Error, secret) || res.Calls[0].Error == "" {
			t.Errorf("call error not masked: %+v", res.Calls)
		}
	})
}

func TestTickRecordsVerdictsAndScans(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.push(answerSupersedes, 0.01)

	res, err := f.det.Tick(t.Context(), 10)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if res.Scanned != 2 || res.Failed != 0 || !res.PausedUntil.IsZero() {
		t.Errorf("tick = %+v, want 2 scanned (the older card has no candidate)", res)
	}
	stored, err := f.st.StoredVerdicts(t.Context(), f.newer.UID)
	if err != nil || len(stored) != 1 || stored[0].Verdict != VerdictSupersedes {
		t.Fatalf("stored verdicts = %+v, %v", stored, err)
	}
	cost, err := f.st.ContradictionCostForDay(t.Context(), f.today())
	if err != nil || cost != 0.01 {
		t.Errorf("cost of the day = %v, %v; want 0.01", cost, err)
	}
	queued, err := f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if err != nil || len(queued) != 0 {
		t.Errorf("queue after the tick = %d, %v; want empty", len(queued), err)
	}
	// A second tick has nothing to do and makes no call.
	if _, err := f.det.Tick(t.Context(), 10); err != nil || f.prov.callCount() != 1 {
		t.Errorf("second tick: err %v, provider calls %d", err, f.prov.callCount())
	}
}

func TestTickFailureSchedulesRetry(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.pushErr(&carder.CallError{Kind: "timeout", SafeMsg: "call timed out"})

	res, err := f.det.Tick(t.Context(), 10)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if res.Failed != 1 || res.Scanned != 1 {
		t.Errorf("tick = %+v, want 1 failed and 1 scanned", res)
	}
	queued, _ := f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if len(queued) != 0 {
		t.Fatalf("the failed card is due at once: %d in queue", len(queued))
	}
	f.clock.advance(16 * time.Minute)
	queued, _ = f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if len(queued) != 1 || queued[0].ID != f.newer.ID || queued[0].Attempts != 1 {
		t.Fatalf("queue after the delay = %+v, want the newer card with 1 attempt", queued)
	}
}

func TestTickPausesOnLimit(t *testing.T) {
	f := newDetFix(t, 1)
	reset := f.clock.Now().Add(2 * time.Hour)
	f.prov.pushErr(&carder.LimitError{RetryAt: reset})

	res, err := f.det.Tick(t.Context(), 10)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if !res.PausedUntil.Equal(reset) || res.Scanned != 0 {
		t.Errorf("tick = %+v, want paused until %v with nothing scanned", res, reset)
	}
	// The limit costs no attempt: the card is still due.
	queued, _ := f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if len(queued) != 2 || queued[0].Attempts != 0 {
		t.Errorf("queue = %+v, want both cards with 0 attempts", queued)
	}
}

func TestTickPausesOnCapAndKeepsCosts(t *testing.T) {
	f := newDetFix(t, 2)
	f.set("contradict.daily_usd", "0.10")
	f.prov.push(answerNone, 0.10).push(answerNone, 0.10)

	res, err := f.det.Tick(t.Context(), 10)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if want := queue.NextMidnight(f.clock.Now(), time.Local); !res.PausedUntil.Equal(want) {
		t.Errorf("paused until %v, want %v", res.PausedUntil, want)
	}
	cost, _ := f.st.ContradictionCostForDay(t.Context(), f.today())
	if cost != 0.10 {
		t.Errorf("stored cost = %v, want the paid call 0.10", cost)
	}
	if f.prov.callCount() != 1 {
		t.Errorf("provider calls = %d, want 1", f.prov.callCount())
	}
	// The pause uses no attempt: the card is still due with 0 attempts.
	queued, _ := f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if len(queued) == 0 || queued[0].ID != f.newer.ID || queued[0].Attempts != 0 {
		t.Errorf("queue = %+v, want the newer card with 0 attempts", queued)
	}
}

func TestTickSkipsWhenMaxPairsZero(t *testing.T) {
	f := newDetFix(t, 1)
	f.set("contradict.max_pairs", "0")
	f.prov.push(answerSupersedes, 0.01)

	res, err := f.det.Tick(t.Context(), 10)
	if err != nil || res.Scanned != 0 || f.prov.callCount() != 0 {
		t.Errorf("tick = %+v, %v, provider calls %d; want a no-op", res, err, f.prov.callCount())
	}
	queued, _ := f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if len(queued) != 2 {
		t.Errorf("queue = %d, want 2 cards left for later", len(queued))
	}
}

func TestTickCallNotReadyUsesNoAttempt(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.pushErr(carder.NotReady("sign in first"))

	res, err := f.det.Tick(t.Context(), 10)
	if !errors.Is(err, carder.ErrNotReady) || res.Failed != 0 || f.prov.callCount() != 1 {
		t.Fatalf("tick = %+v, error = %v, calls %d; want ErrNotReady after one call", res, err, f.prov.callCount())
	}
	queued, _ := f.st.ScanQueue(t.Context(), f.clock.Now(), 10)
	if len(queued) != 2 || queued[0].Attempts != 0 {
		t.Errorf("queue = %+v, want both cards with 0 attempts", queued)
	}
}

func TestTickProviderNotReady(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.readyErr = carder.NotReady("no key")
	_, err := f.det.Tick(t.Context(), 10)
	if !errors.Is(err, carder.ErrNotReady) {
		t.Fatalf("error = %v, want ErrNotReady", err)
	}
	if f.prov.callCount() != 0 {
		t.Error("a provider that is not ready was called")
	}
}

func TestTickStoresMaskedReasonAndFailureCause(t *testing.T) {
	secret := fakeSecret()
	f := newDetFix(t, 1)
	f.prov.push(`{"verdict":"supersedes","reason":"Key `+secret+` rotated."}`, 0.01)
	if _, err := f.det.Tick(t.Context(), 10); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	stored, _ := f.st.StoredVerdicts(t.Context(), f.newer.UID)
	if len(stored) != 1 || strings.Contains(stored[0].Reason, secret) {
		t.Errorf("stored reason = %+v", stored)
	}
}

func TestTickFollowsProviderSetting(t *testing.T) {
	f := newDetFix(t, 1)
	cli := (&scriptProvider{}).push(answerNone, 0.01)
	api := (&scriptProvider{name: "api"}).push(answerNone, 0.01)
	var asked []string
	f.det.Provider = nil
	f.det.Select = func(name string) carder.Provider {
		asked = append(asked, name)
		if name == "anthropic-api" {
			return api
		}
		return cli
	}

	f.set("llm.provider", "anthropic-api")
	if _, err := f.det.Tick(t.Context(), 10); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if api.callCount() != 1 || cli.callCount() != 0 {
		t.Fatalf("calls: api %d, cli %d; want the api provider only", api.callCount(), cli.callCount())
	}

	// A new card and a new setting value: the next Tick picks the other provider.
	storetest.SeedCards(t, f.st, []store.Card{{
		Namespace: "personal", Type: "note", Title: "Cache moves again", Summary: "The card cache moves to Valkey.",
		Keywords: "cache", AtomsJSON: "[]", Importance: 2, OccurredAt: detBase.Add(time.Minute),
	}}, "shop")
	f.set("llm.provider", "claude-cli")
	if _, err := f.det.Tick(t.Context(), 10); err != nil {
		t.Fatalf("Tick 2: %v", err)
	}
	if cli.callCount() == 0 {
		t.Errorf("claude-cli was not called after the setting changed (asked %v)", asked)
	}
	if len(asked) < 2 || asked[0] != "anthropic-api" || asked[len(asked)-1] != "claude-cli" {
		t.Errorf("selector asked %v, want anthropic-api first and claude-cli last", asked)
	}
}

func TestTickStoresLimitCall(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.script = append(f.prov.script, scriptedResult{
		resp: carder.Response{Model: "fake-model", CostUSD: 0.05, CostReported: true},
		err:  &carder.LimitError{RetryAt: f.clock.Now().Add(time.Hour)},
	})
	if _, err := f.det.Tick(t.Context(), 10); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	cost, _ := f.st.ContradictionCostForDay(t.Context(), f.today())
	if cost != 0.05 {
		t.Errorf("stored cost = %v, want the limit call 0.05 to be metered", cost)
	}
}

func TestTickMaxPairsZeroStillReappliesVerdicts(t *testing.T) {
	f := newDetFix(t, 1)
	f.prov.push(answerSupersedes, 0.01)
	if _, err := f.det.Tick(t.Context(), 10); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	// A re-process creates the older card again with the same text: its links are gone.
	old := f.older[0]
	if err := f.st.DeleteCard(t.Context(), old.ID); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	old.ID = 0
	again := storetest.SeedCards(t, f.st, []store.Card{old})
	links, _ := f.st.ListCardLinks(t.Context(), again[0].ID)
	if len(links) != 0 {
		t.Fatalf("links of the new card = %d, want 0", len(links))
	}

	f.set("contradict.max_pairs", "0")
	res, err := f.det.Tick(t.Context(), 10)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if res.Reapplied != 1 || res.Scanned != 0 || f.prov.callCount() != 1 {
		t.Errorf("tick = %+v, provider calls %d; want 1 link back and no scan", res, f.prov.callCount())
	}
	links, _ = f.st.ListCardLinks(t.Context(), again[0].ID)
	if len(links) != 1 {
		t.Errorf("links after the tick = %d, want 1", len(links))
	}
}

// namedScript records another model name than the llm.model setting.
type namedScript struct{ *scriptProvider }

func (namedScript) ModelName(string) string { return "own-model" }

// A failed call has no response: the row takes the model name of the provider,
// or the llm.model setting for a provider without one.
func TestScanOneFailedCallModel(t *testing.T) {
	for _, tc := range []struct {
		namer bool
		want  string
	}{{false, "haiku"}, {true, "own-model"}} {
		f := newDetFix(t, 1)
		f.prov.pushErr(&carder.CallError{Kind: "timeout", SafeMsg: "call timed out"})
		if tc.namer {
			f.det.Provider = namedScript{f.prov}
		}
		res, err := f.det.ScanOne(t.Context(), f.scanCard(0))
		var failed *FailedError
		if !errors.As(err, &failed) {
			t.Fatalf("error = %v, want *FailedError", err)
		}
		if len(res.Calls) != 1 || res.Calls[0].Model != tc.want {
			t.Errorf("namer %v: calls = %+v, want the model %q", tc.namer, res.Calls, tc.want)
		}
	}
}
