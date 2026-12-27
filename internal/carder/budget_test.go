package carder

import (
	"fmt"
	"sync"
	"testing"
	"time"
	_ "time/tzdata" // the tests need the Europe/Warsaw rules also on a machine without a tz database

	"github.com/shod/memortex/internal/queue"
)

// @created-by T034
// @spec FR-019, FR-020, FR-024, FR-025

// recordedEvent is one event that the carder passed to its Emitter.
type recordedEvent struct {
	Name  string
	Attrs map[string]any
}

// eventLog is an Emitter that keeps the events.
type eventLog struct {
	mu     sync.Mutex
	events []recordedEvent
}

// emit is the Emitter func of the log.
func (l *eventLog) emit(name string, attrs map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, recordedEvent{Name: name, Attrs: attrs})
}

// named returns the events with the given name.
func (l *eventLog) named(name string) []recordedEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []recordedEvent
	for _, e := range l.events {
		if e.Name == name {
			out = append(out, e)
		}
	}

	return out
}

// useWarsaw sets time.Local to Europe/Warsaw for the test. It changes a
// package-wide value: a test that calls it must not run in parallel.
func useWarsaw(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatalf("load Europe/Warsaw: %v", err)
	}
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })

	return loc
}

// budgetCarder returns a Carder that reports its events to log.
func (r *retryFix) budgetCarder(log *eventLog) *Carder {
	return New(r.st, r.prov, WithClock(r.clock), WithEmitter(log.emit))
}

// seedItems creates n items with one pending segment each, so every item is its own batch.
func (r *retryFix) seedItems(n int) {
	r.t.Helper()
	for i := range n {
		item := r.item(fmt.Sprintf("budget-%d", i), nil, carderBase.Add(-time.Hour))
		r.segment(item, 1, "dialog", exampleSegment, 30+i)
	}
}

// pushCards scripts n one-card answers with the given reported cost.
func (r *retryFix) pushCards(n int, cost float64) {
	r.t.Helper()
	for i := range n {
		r.prov.push(Response{
			Text: partAnswer(r.t, i+1), Model: "test-model",
			TokensIn: 100, TokensOut: 20, CostUSD: cost, CostReported: true,
		})
	}
}

// drain makes passes until the carder takes no batch. It stops the test when
// the carder still takes batches after limit passes.
func (r *retryFix) drain(c *Carder, limit int) int {
	r.t.Helper()
	n := 0
	for r.run(c) {
		n++
		if n > limit {
			r.t.Fatalf("the carder took more than %d batches", limit)
		}
	}

	return n
}

// wantState checks the stored carder state.
func (r *retryFix) wantState(state, reason string, resume *time.Time) {
	r.t.Helper()
	status, err := r.st.CarderStatus(r.t.Context(), queue.BudgetDay(r.clock.Now(), time.Local))
	if err != nil {
		r.t.Fatalf("CarderStatus: %v", err)
	}
	got := status.State
	if got.State != state || got.Reason != reason {
		r.t.Errorf("state = %q / %q, want %q / %q", got.State, got.Reason, state, reason)
	}
	switch {
	case resume == nil && got.ResumeAt != nil:
		r.t.Errorf("resume_at = %v, want none", got.ResumeAt)
	case resume != nil && (got.ResumeAt == nil || !got.ResumeAt.Equal(*resume)):
		r.t.Errorf("resume_at = %v, want %v", got.ResumeAt, resume)
	}
}

// wantCards checks the number of cards in the whole database.
func (r *retryFix) wantCards(want int) {
	r.t.Helper()
	got := 0
	for i := range 20 {
		got += len(r.cards(int64(i + 1)))
	}
	if got != want {
		r.t.Errorf("cards = %d, want %d", got, want)
	}
}

// TestBudgetCardLimitPausesUntilLocalMidnight checks FR-019: with a limit of 3
// cards and 10 batches the carder makes 3 cards, pauses until the next local
// midnight, emits budget.exhausted once, makes no call before midnight and goes
// on after it.
func TestBudgetCardLimitPausesUntilLocalMidnight(t *testing.T) {
	loc := useWarsaw(t)
	r := newRetryFix(t)
	r.set("budget.daily_cards", "3")
	r.set("budget.daily_usd", "100")
	r.seedItems(10)
	r.pushCards(10, 0.001)
	log := &eventLog{}
	c := r.budgetCarder(log)

	if n := r.drain(c, 10); n != 3 {
		t.Fatalf("batches taken = %d, want 3 (the card limit)", n)
	}
	r.wantCards(3)
	midnight := queue.NextMidnight(carderBase, loc)
	if want := time.Date(2026, 11, 5, 23, 0, 0, 0, time.UTC); !midnight.Equal(want) {
		t.Fatalf("test setup: next local midnight = %v, want %v", midnight, want)
	}
	r.wantState("paused_budget", "daily card limit reached (3)", &midnight)
	if n := len(log.named("budget.exhausted")); n != 1 {
		t.Errorf("budget.exhausted events = %d, want 1", n)
	}

	// Paused: more passes make no call and no second event.
	r.clock.Advance(midnight.Sub(r.clock.Now()) - time.Minute)
	if r.run(c) || r.prov.callCount() != 3 {
		t.Fatalf("a call was made one minute before midnight (calls = %d, want 3)", r.prov.callCount())
	}
	if n := len(log.named("budget.exhausted")); n != 1 {
		t.Errorf("budget.exhausted events = %d while paused, want 1", n)
	}

	// Midnight: a new budget day, the work goes on until the limit is reached again.
	r.clock.Advance(time.Minute)
	if n := r.drain(c, 10); n != 3 {
		t.Fatalf("batches taken after midnight = %d, want 3", n)
	}
	r.wantCards(6)
	next := queue.NextMidnight(r.clock.Now(), loc)
	r.wantState("paused_budget", "daily card limit reached (3)", &next)
	if n := len(log.named("budget.exhausted")); n != 2 {
		t.Errorf("budget.exhausted events = %d after the second day, want 2 (one per budget day)", n)
	}
}

// TestBudgetDollarLimitStoresTheCallThatCrossesIt checks FR-019: the check runs
// before a call. The third call starts below the limit, ends above it and is
// stored; then the carder pauses.
func TestBudgetDollarLimitStoresTheCallThatCrossesIt(t *testing.T) {
	loc := useWarsaw(t)
	r := newRetryFix(t)
	r.set("budget.daily_cards", "100")
	r.set("budget.daily_usd", "1.00")
	r.seedItems(6)
	r.pushCards(6, 0.40)
	log := &eventLog{}
	c := r.budgetCarder(log)

	if n := r.drain(c, 6); n != 3 {
		t.Fatalf("batches taken = %d, want 3 (0.40 + 0.40 + 0.40 crosses 1.00)", n)
	}
	r.wantCards(3)
	usage, err := r.st.BudgetUsage(t.Context(), queue.BudgetDay(r.clock.Now(), loc))
	if err != nil {
		t.Fatalf("BudgetUsage: %v", err)
	}
	if usage.CostUSD < 1.19 || usage.CostUSD > 1.21 {
		t.Errorf("cost of the day = %.4f, want 1.20 (the crossing call is stored)", usage.CostUSD)
	}
	midnight := queue.NextMidnight(r.clock.Now(), loc)
	r.wantState("paused_budget", "daily cost limit reached ($1.00)", &midnight)
	if n := len(log.named("budget.exhausted")); n != 1 {
		t.Errorf("budget.exhausted events = %d, want 1", n)
	}
	if n := r.prov.callCount(); n != 3 {
		t.Errorf("provider calls = %d, want 3", n)
	}
}

// TestBudgetSkipAndFailedCallsCountTheirCost checks FR-019: a skip answer and an
// invalid answer have a cost and the cost counts toward the dollar limit.
func TestBudgetSkipAndFailedCallsCountTheirCost(t *testing.T) {
	loc := useWarsaw(t)
	r := newRetryFix(t)
	r.set("budget.daily_cards", "100")
	r.set("budget.daily_usd", "1.00")
	r.seedItems(3)
	// One batch gets the skip answer (0.50), another two invalid answers (0.30 each).
	r.prov.push(Response{Text: readAnswer(t, "skip.json"), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.50, CostReported: true})
	for range 2 {
		r.prov.push(Response{Text: invalidAnswer(t), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.30, CostReported: true})
	}
	r.pushCards(3, 0.01) // must stay unused
	log := &eventLog{}
	c := r.budgetCarder(log)

	if n := r.drain(c, 6); n != 2 {
		t.Fatalf("batches taken = %d, want 2 (skip, then the failed batch)", n)
	}

	if n := r.prov.callCount(); n != 3 {
		t.Errorf("provider calls = %d, want 3 (no call once 1.10 >= 1.00)", n)
	}
	usage, err := r.st.BudgetUsage(t.Context(), queue.BudgetDay(r.clock.Now(), loc))
	if err != nil {
		t.Fatalf("BudgetUsage: %v", err)
	}
	if usage.CostUSD < 1.09 || usage.CostUSD > 1.11 {
		t.Errorf("cost of the day = %.4f, want 1.10 (skip 0.50 + two invalid answers 0.30 each)", usage.CostUSD)
	}
	midnight := queue.NextMidnight(r.clock.Now(), loc)
	r.wantState("paused_budget", "daily cost limit reached ($1.00)", &midnight)
	if n := len(log.named("budget.exhausted")); n != 1 {
		t.Errorf("budget.exhausted events = %d, want 1", n)
	}
}

// TestBudgetRestartOnSameDayEmitsNoSecondEvent checks research R12: the
// exhausted_day column guards budget.exhausted across a restart. The new
// Carder stays paused until midnight too.
func TestBudgetRestartOnSameDayEmitsNoSecondEvent(t *testing.T) {
	loc := useWarsaw(t)
	r := newRetryFix(t)
	r.set("budget.daily_cards", "1")
	r.set("budget.daily_usd", "100")
	r.seedItems(4)
	r.pushCards(4, 0.001)
	first := &eventLog{}

	r.drain(r.budgetCarder(first), 4)
	if n := len(first.named("budget.exhausted")); n != 1 {
		t.Fatalf("budget.exhausted events before the restart = %d, want 1", n)
	}

	// Restart: a new Carder, the same database, the same day.
	second := &eventLog{}
	restarted := r.budgetCarder(second)
	r.clock.Advance(time.Hour)
	if r.run(restarted) {
		t.Error("the restarted carder took a batch on an exhausted day")
	}
	if n := r.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1", n)
	}
	if n := len(second.named("budget.exhausted")); n != 0 {
		t.Errorf("budget.exhausted events after the restart = %d, want 0", n)
	}
	midnight := queue.NextMidnight(r.clock.Now(), loc)
	r.wantState("paused_budget", "daily card limit reached (1)", &midnight)
}

// TestBudgetSettingChangeTakesEffectAtNextBatch checks FR-020: a new
// budget.daily_cards counts at the next batch, without a restart, in both directions.
func TestBudgetSettingChangeTakesEffectAtNextBatch(t *testing.T) {
	t.Run("raised", func(t *testing.T) {
		useWarsaw(t)
		r := newRetryFix(t)
		r.set("budget.daily_cards", "1")
		r.set("budget.daily_usd", "100")
		r.seedItems(6)
		r.pushCards(6, 0.001)
		c := r.budgetCarder(&eventLog{})

		if !r.run(c) {
			t.Fatal("first batch was not taken")
		}
		r.set("budget.daily_cards", "3") // no restart
		if n := r.drain(c, 6); n != 2 {
			t.Errorf("batches taken after the raise = %d, want 2 (3 cards in all)", n)
		}
		r.wantCards(3)
	})

	t.Run("lowered", func(t *testing.T) {
		useWarsaw(t)
		r := newRetryFix(t)
		r.set("budget.daily_cards", "5")
		r.set("budget.daily_usd", "100")
		r.seedItems(6)
		r.pushCards(6, 0.001)
		log := &eventLog{}
		c := r.budgetCarder(log)

		if !r.run(c) {
			t.Fatal("first batch was not taken")
		}
		r.set("budget.daily_cards", "1") // no restart
		if r.run(c) {
			t.Error("the carder took a batch after the limit was lowered to the cards already made")
		}
		r.wantCards(1)
		if n := len(log.named("budget.exhausted")); n != 1 {
			t.Errorf("budget.exhausted events = %d, want 1", n)
		}
	})
}

// TestCardCreatedEventPerStoredCard checks FR-024: card.created is emitted once
// per stored card, with the card id of that card, and not at all for a skip.
//
// @modified-by T028
func TestCardCreatedEventPerStoredCard(t *testing.T) {
	useWarsaw(t)
	r := newRetryFix(t)
	item := r.item("events", nil, carderBase.Add(-time.Hour))
	r.segment(item, 1, "dialog", exampleSegment, 30)
	skipItem := r.item("events-skip", nil, carderBase.Add(-time.Hour))
	r.segment(skipItem, 1, "dialog", "USER: hi", 40)
	first, second := baseCard(), baseCard()
	first["title"], first["summary"] = "First event title", "Summary of the first event card."
	second["title"], second["summary"] = "Second event title", "Summary of the second event card."
	r.prov.push(Response{Text: answerJSON(t, false, nil, first, second), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.01, CostReported: true})
	r.prov.push(Response{Text: readAnswer(t, "skip.json"), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.01, CostReported: true})
	log := &eventLog{}

	r.drain(r.budgetCarder(log), 4)

	stored := r.cards(item)
	if len(stored) != 2 {
		t.Fatalf("cards = %d, want 2", len(stored))
	}
	events := log.named("card.created")
	if len(events) != 2 {
		t.Fatalf("card.created events = %d, want 2 (one per stored card, none for the skip)", len(events))
	}
	want := map[string]bool{}
	for _, c := range stored {
		want[fmt.Sprint(c.ID)] = true
	}
	for _, e := range events {
		// The other fields of the event are checked in events_test.go (T028, FR-031).
		id := fmt.Sprint(e.Attrs["card_id"])
		if !want[id] {
			t.Errorf("card.created card_id = %v, want one of the stored card ids", e.Attrs["card_id"])
		}
		delete(want, id)
	}
	if len(want) != 0 {
		t.Errorf("no card.created event for the card ids %v", want)
	}
}
