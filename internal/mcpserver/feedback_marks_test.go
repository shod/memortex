package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// feedbackLine is the text line of a card marked wrong by three wrong and one useful mark.
const feedbackLine = "Marked wrong by feedback (useful 1, wrong 3)."

// markCard adds the given marks of one verdict to a card. Each mark has its own client, so the
// store keeps all of them.
func markCard(t *testing.T, st *store.Store, id int64, verdict string, n int) {
	t.Helper()
	for i := range n {
		in := store.FeedbackInput{CardID: id, Verdict: verdict, Source: "agent", Client: verdict + string(rune('a'+i))}
		if _, err := st.AddFeedback(t.Context(), in); err != nil {
			t.Fatalf("AddFeedback %d %s: %v", id, verdict, err)
		}
	}
}

// TestFeedbackMarksInTools checks the feedback object and the text line of a marked-wrong card in
// every card tool, and that a neutral card carries neither (FR-012, FR-013).
//
// @created-by T035
// @spec FR-012
// @spec FR-013
func TestFeedbackMarksInTools(t *testing.T) {
	st := newStore(t)
	mk := func(title string, day int) store.Card {
		return store.Card{
			Namespace: "personal", Type: "decision", Title: title, Summary: "fbkword " + title,
			Importance: 2, OccurredAt: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC),
		}
	}
	cards := seedCards(t, st, []store.Card{mk("Marked card", 10), mk("Neutral card", 11)}, "fbk", "fbk")
	marked := cards[0]
	markCard(t, st, marked.ID, "wrong", 3)
	markCard(t, st, marked.ID, "useful", 1)

	cs := connectWith(t, st, WithClock(func() time.Time { return time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC) }))
	tools := []struct {
		name string
		args map[string]any
	}{
		{"search", map[string]any{"query": "fbkword"}},
		{"search_context", map[string]any{"query": "fbkword"}},
		{"recent", map[string]any{"days": 30, "limit": 20}},
		{"get_decisions", map[string]any{"project": "fbk"}},
		{"find_similar_features", map[string]any{"query": "fbkword"}},
		{"get_project_summary", map[string]any{"project": "fbk"}},
		{"get_card", map[string]any{"id": marked.ID}},
	}
	// structuredJSON re-marshals a decoded map, so the keys come out in sorted order.
	const wantJSON = `"feedback":{"marked_wrong":true,"useful":1,"wrong":3}`
	for _, tc := range tools {
		t.Run(tc.name, func(t *testing.T) {
			res := callTool(t, cs, tc.name, tc.args)
			if res.IsError {
				t.Fatalf("%s: isError: %s", tc.name, resultText(t, res))
			}
			if raw := structuredJSON(t, res); !strings.Contains(raw, wantJSON) {
				t.Errorf("JSON lacks %s:\n%s", wantJSON, raw)
			}
			text := resultText(t, res)
			// get_project_summary lists the card in two sections, so the line can repeat.
			if got := strings.Count(text, feedbackLine); got < 1 || (tc.name != "get_project_summary" && got != 1) {
				t.Errorf("text has the feedback line %d times, want 1:\n%s", got, text)
			}
		})
	}

	// The neutral card has no feedback key and no line.
	res := callTool(t, cs, "get_card", map[string]any{"id": cards[1].ID})
	if raw := structuredJSON(t, res); strings.Contains(raw, `"feedback"`) {
		t.Errorf("neutral card JSON has feedback: %s", raw)
	}
	if text := resultText(t, res); strings.Contains(text, "Marked wrong") {
		t.Errorf("neutral card text has the line:\n%s", text)
	}
}
