package search

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// An outcome card (importance 4) ranks above a session-derived card (importance 3)
// with the same title, summary and date (US3 scenario 4).
//
// @created-by T035
func TestSearchOutcomeCardBeatsSessionCard(t *testing.T) {
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	at := day(time.March, 10)
	mk := func(cardType string, importance int) store.Card {
		return store.Card{
			Namespace: "personal", Type: cardType, Title: "retry budget fix", Summary: "raised the retry budget for the queue",
			AtomsJSON: "[]", Importance: importance, OccurredAt: at, Model: "test-model", PromptVersion: 1,
		}
	}
	// The session card is created first, so a tie would rank it first.
	ids := seed(t, s, []fixtureCard{{Key: "session"}, {Key: "outcome"}},
		[]store.Card{mk("note", 3), mk("outcome", 4)}, []string{"alpha", "alpha"})
	res, err := New(s, WithClock(func() time.Time { return filterNow })).
		Search(t.Context(), Query{Text: "retry budget"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 2 || res[0].CardID != ids["outcome"] {
		t.Fatalf("results = %+v, want the outcome card first", res)
	}
}
