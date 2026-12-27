package carder

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/queue"
)

// @created-by T028
// @spec FR-031

// cardEventKeys are the only attributes of a card.created event (contracts/events.md).
var cardEventKeys = []string{"card_id", "title", "project", "type"}

// budgetEventKeys are the only attributes of a budget.exhausted event.
var budgetEventKeys = []string{"limit", "resume_at"}

// wantOnlyKeys fails the test when attrs has a key outside allowed, or lacks one of them.
func wantOnlyKeys(t *testing.T, event string, attrs map[string]any, allowed []string) {
	t.Helper()
	for k := range attrs {
		if !slices.Contains(allowed, k) {
			t.Errorf("%s has the attribute %q, want only %v", event, k, allowed)
		}
	}
	for _, k := range allowed {
		if _, ok := attrs[k]; !ok {
			t.Errorf("%s lacks the attribute %q; attrs = %v", event, k, attrs)
		}
	}
}

// TestCardCreatedEventFields checks FR-031: card.created carries card_id, title,
// project (the slug) and type of the stored card.
func TestCardCreatedEventFields(t *testing.T) {
	useWarsaw(t)
	r := newRetryFix(t)
	project := r.projects("tripbot", "tripbot")
	item := r.item("event-fields", project, carderBase.Add(-time.Hour))
	r.segment(item, 1, "dialog", exampleSegment, 30)
	card := baseCard()
	card["card_type"], card["title"] = "decision", "Event field title"
	r.prov.push(Response{Text: answerJSON(t, false, nil, card), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.01, CostReported: true})
	log := &eventLog{}

	r.drain(r.budgetCarder(log), 2)

	stored := r.cards(item)
	if len(stored) != 1 {
		t.Fatalf("cards = %d, want 1", len(stored))
	}
	if stored[0].ProjectID == nil {
		t.Fatal("test setup: the stored card has no project")
	}
	events := log.named("card.created")
	if len(events) != 1 {
		t.Fatalf("card.created events = %d, want 1", len(events))
	}
	attrs := events[0].Attrs
	wantOnlyKeys(t, "card.created", attrs, cardEventKeys)
	if got, want := fmt.Sprint(attrs["card_id"]), fmt.Sprint(stored[0].ID); got != want {
		t.Errorf("card_id = %s, want %s", got, want)
	}
	// The module hook of the app reads card_id as an int64 (moduleCardEmitter).
	if _, ok := attrs["card_id"].(int64); !ok {
		t.Errorf("card_id has type %T, want int64", attrs["card_id"])
	}
	if got := attrs["title"]; got != stored[0].Title {
		t.Errorf("title = %v, want %q", got, stored[0].Title)
	}
	if got := attrs["project"]; got != "tripbot" {
		t.Errorf("project = %v, want the slug %q", got, "tripbot")
	}
	if got := attrs["type"]; got != stored[0].Type || got != "decision" {
		t.Errorf("type = %v, want %q", got, "decision")
	}
}

// TestCardCreatedEventWithoutProject checks FR-031: a card with no project gives
// project "" (the key is present).
func TestCardCreatedEventWithoutProject(t *testing.T) {
	useWarsaw(t)
	r := newRetryFix(t)
	item := r.item("event-no-project", nil, carderBase.Add(-time.Hour))
	r.segment(item, 1, "dialog", exampleSegment, 30)
	r.prov.push(Response{Text: answerJSON(t, false, nil, baseCard()), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.01, CostReported: true})
	log := &eventLog{}

	r.drain(r.budgetCarder(log), 2)

	events := log.named("card.created")
	if len(events) != 1 {
		t.Fatalf("card.created events = %d, want 1", len(events))
	}
	attrs := events[0].Attrs
	wantOnlyKeys(t, "card.created", attrs, cardEventKeys)
	if got, ok := attrs["project"]; !ok || got != "" {
		t.Errorf("project = %#v, want the empty string", got)
	}
}

// TestCardCreatedEventHoldsNoCardText checks FR-031: the summary and the atoms
// of the card are in no attribute of the event.
func TestCardCreatedEventHoldsNoCardText(t *testing.T) {
	useWarsaw(t)
	r := newRetryFix(t)
	item := r.item("event-no-text", nil, carderBase.Add(-time.Hour))
	seg := r.segment(item, 1, "dialog", exampleSegment, 30)
	card := baseCard()
	const summary = "PLANTED-SUMMARY text that must stay out of the event."
	const atom = "PLANTED-ATOM fact that must stay out of the event."
	card["summary"] = summary
	card["atoms"] = []map[string]string{{"type": "fact", "text": atom}}
	r.prov.push(Response{Text: answerJSON(t, false, nil, card), Model: "test-model", TokensIn: 100, TokensOut: 20, CostUSD: 0.01, CostReported: true})
	log := &eventLog{}

	r.drain(r.budgetCarder(log), 2)

	text := r.status(seg).Text
	events := log.named("card.created")
	if len(events) != 1 {
		t.Fatalf("card.created events = %d, want 1", len(events))
	}
	for k, v := range events[0].Attrs {
		s := fmt.Sprint(v)
		for _, banned := range []string{"PLANTED-SUMMARY", "PLANTED-ATOM", summary, atom, text} {
			if banned != "" && strings.Contains(s, banned) {
				t.Errorf("attribute %q holds card or segment text: %q", k, s)
			}
		}
	}
}

// TestBudgetExhaustedEventFields checks FR-031: budget.exhausted carries limit
// (cards or usd) and resume_at, the next local midnight in RFC 3339, and nothing else.
func TestBudgetExhaustedEventFields(t *testing.T) {
	tests := []struct {
		name      string
		cards     string
		usd       string
		cost      float64
		wantLimit string
	}{
		{name: "card limit", cards: "1", usd: "100", cost: 0.001, wantLimit: "cards"},
		{name: "dollar limit", cards: "100", usd: "1.00", cost: 1.50, wantLimit: "usd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc := useWarsaw(t)
			r := newRetryFix(t)
			r.set("budget.daily_cards", tt.cards)
			r.set("budget.daily_usd", tt.usd)
			r.seedItems(3)
			r.pushCards(3, tt.cost)
			log := &eventLog{}

			r.drain(r.budgetCarder(log), 3)

			events := log.named("budget.exhausted")
			if len(events) != 1 {
				t.Fatalf("budget.exhausted events = %d, want 1", len(events))
			}
			attrs := events[0].Attrs
			wantOnlyKeys(t, "budget.exhausted", attrs, budgetEventKeys)
			if got := attrs["limit"]; got != tt.wantLimit {
				t.Errorf("limit = %v, want %q", got, tt.wantLimit)
			}
			text, ok := attrs["resume_at"].(string)
			if !ok {
				t.Fatalf("resume_at = %#v, want an RFC 3339 string", attrs["resume_at"])
			}
			got, err := time.Parse(time.RFC3339, text)
			if err != nil {
				t.Fatalf("resume_at %q is not RFC 3339: %v", text, err)
			}
			midnight := queue.NextMidnight(r.clock.Now(), loc)
			if !got.Equal(midnight) {
				t.Errorf("resume_at = %v, want the next local midnight %v", got, midnight)
			}
		})
	}
}
