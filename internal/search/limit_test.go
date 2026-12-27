package search

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T023
// @spec FR-016

// closedStore returns a store that is already closed: any store call fails.
func closedStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	return s
}

// TestSearchNoMatchSkipsStore proves that a query without searchable tokens returns an
// empty, non-nil result and no error without calling the store. The store is closed, so
// any store call would return an error.
func TestSearchNoMatchSkipsStore(t *testing.T) {
	s := New(closedStore(t))

	// Control: a searchable query does reach the store and fails on the closed store.
	if _, err := s.Search(context.Background(), Query{Text: "nginx"}); err == nil {
		t.Fatal("control: Search on a closed store must return an error")
	}

	for _, text := range []string{"", "   ", "!!! ???", `"" ()`} {
		res, err := s.Search(context.Background(), Query{Text: text})
		if err != nil {
			t.Errorf("Search(%q): err = %v, want nil (no store call)", text, err)
		}
		if res == nil || len(res) != 0 {
			t.Errorf("Search(%q) = %#v, want empty non-nil slice", text, res)
		}
	}
}

// seedMany creates n cards that all match the word "limitword".
func seedMany(t *testing.T, n int) *fixture {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	fcs := make([]fixtureCard, 0, n)
	cards := make([]store.Card, 0, n)
	slugs := make([]string, 0, n)
	for i := range n {
		fcs = append(fcs, fixtureCard{Key: fmt.Sprintf("many-%03d", i)})
		cards = append(cards, store.Card{
			Type: "note", Title: fmt.Sprintf("limitword card %d", i), Summary: "limitword",
			AtomsJSON: "[]", Importance: 2,
			OccurredAt: now.Add(-time.Duration(i) * time.Hour),
			Model:      "test-model", PromptVersion: 1,
		})
		slugs = append(slugs, "")
	}
	ids := seed(t, s, fcs, cards, slugs)
	return &fixture{store: s, now: now, ids: ids}
}

// TestSearchLimitBounds checks FR-016: Limit <= 0 gives the default top_k (8),
// Limit > 50 is capped at 50, and a valid Limit is honored.
func TestSearchLimitBounds(t *testing.T) {
	f := seedMany(t, 60)

	tests := []struct {
		name  string
		limit int
		want  int
	}{
		{"zero uses default", 0, 8},
		{"negative uses default", -5, 8},
		{"explicit limit", 3, 3},
		{"at the maximum", 50, 50},
		{"above maximum is capped", 51, 50},
		{"far above maximum is capped", 1000, 50},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// 100 candidates: the candidate cap must not hide the Limit cap.
			res := f.search(t, Query{Text: "limitword", Limit: tc.limit}, withCandidates(100))
			if len(res) != tc.want {
				t.Errorf("Limit %d: len(res) = %d, want %d", tc.limit, len(res), tc.want)
			}
		})
	}
}
