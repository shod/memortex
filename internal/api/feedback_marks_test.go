package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// TestReadAnswersCarryFeedback checks the feedback object in GET /search and GET /cards/{id}
// for a marked card, and that a card without marks has no feedback key (FR-012, FR-013).
//
// @created-by T035
// @spec FR-012
// @spec FR-013
func TestReadAnswersCarryFeedback(t *testing.T) {
	e := newReadEnv(t)
	mk := func(title string, day int) int64 {
		c := store.Card{
			Type: "decision", Title: title, Summary: "fbkapiword " + title,
			Importance: 2, OccurredAt: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC),
		}
		return e.seed(t, c, store.Item{}, "fbk").ID
	}
	marked, plain := mk("Marked card", 10), mk("Neutral card", 11)
	for i, verdict := range []string{"wrong", "wrong", "wrong", "useful"} {
		in := store.FeedbackInput{CardID: marked, Verdict: verdict, Source: "agent", Client: fmt.Sprintf("c%d", i)}
		if _, err := e.st.AddFeedback(t.Context(), in); err != nil {
			t.Fatalf("AddFeedback: %v", err)
		}
	}
	want := apiproto.Feedback{Useful: 1, Wrong: 3, MarkedWrong: true}

	byID := map[int64]apiproto.SearchHit{}
	for _, h := range e.search(t, "q=fbkapiword").Hits {
		byID[h.ID] = h
	}
	if got := byID[marked].Feedback; got == nil || *got != want {
		t.Errorf("search hit feedback = %+v; want %+v", got, want)
	}
	if got := byID[plain].Feedback; got != nil {
		t.Errorf("neutral search hit has feedback: %+v", got)
	}

	rec := e.get(t, fmt.Sprintf("/cards/%d", marked))
	if rec.Code != 200 {
		t.Fatalf("GET /cards/%d = %d", marked, rec.Code)
	}
	if got := decodeJSON[apiproto.FullCard](t, rec).Feedback; got == nil || *got != want {
		t.Errorf("card feedback = %+v; want %+v", got, want)
	}
	if raw := e.get(t, fmt.Sprintf("/cards/%d", plain)).Body.String(); strings.Contains(raw, `"feedback"`) {
		t.Errorf("neutral card has a feedback key: %s", raw)
	}

	// GET /cards carries the object on the card summaries too (contracts/http-api.md).
	page := decodeJSON[apiproto.CardPage](t, e.get(t, "/cards?project=fbk"))
	seen := 0
	for _, c := range page.Cards {
		switch c.ID {
		case marked:
			seen++
			if c.Feedback == nil || *c.Feedback != want {
				t.Errorf("GET /cards feedback = %+v; want %+v", c.Feedback, want)
			}
		case plain:
			seen++
			if c.Feedback != nil {
				t.Errorf("GET /cards neutral card has feedback: %+v", c.Feedback)
			}
		}
	}
	if seen != 2 {
		t.Errorf("GET /cards listed %d of the 2 seeded cards", seen)
	}
}
