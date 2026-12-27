package search

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T031
// @spec FR-018, FR-019

// seedHalfLifePair stores two cards with the same text. The old card has higher
// importance, so the order of the two depends only on the half-life setting.
func seedHalfLifePair(t *testing.T) (*fixture, int64, int64) {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	fcs := []fixtureCard{{Key: "old"}, {Key: "new"}}
	cards := []store.Card{
		{
			Type: "note", Title: "halflife alpha", Summary: "halflife", AtomsJSON: "[]",
			Importance: 3, OccurredAt: now.Add(-100 * 24 * time.Hour),
			Model: "test-model", PromptVersion: 1,
		},
		{
			Type: "note", Title: "halflife bravo", Summary: "halflife", AtomsJSON: "[]",
			Importance: 1, OccurredAt: now,
			Model: "test-model", PromptVersion: 1,
		},
	}
	ids := seed(t, s, fcs, cards, []string{"", ""})
	return &fixture{store: s, now: now, ids: ids}, ids["old"], ids["new"]
}

func firstID(t *testing.T, s *Searcher) int64 {
	t.Helper()
	res, err := s.Search(context.Background(), Query{Text: "halflife"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2", len(res))
	}
	return res[0].CardID
}

// TestSearchHalfLifeSettingFlipsOrder checks SC-005: a half-life change applies to the
// next Search call on the same open store, and invalid values fall back to the default.
func TestSearchHalfLifeSettingFlipsOrder(t *testing.T) {
	f, oldID, newID := seedHalfLifePair(t)
	ctx := t.Context()
	s := New(f.store, WithClock(func() time.Time { return f.now }))

	if got := firstID(t, s); got != newID {
		t.Fatalf("default half-life: first = %d, want new card %d", got, newID)
	}
	if err := f.store.SetSetting(ctx, "search.half_life_days", "3650"); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	if got := firstID(t, s); got != oldID {
		t.Fatalf("half-life 3650: first = %d, want old card %d", got, oldID)
	}
	for _, bad := range []string{"abc", "0", "-5", "99999"} {
		if err := f.store.SetSetting(ctx, "search.half_life_days", bad); err != nil {
			t.Fatalf("set setting: %v", err)
		}
		if got := firstID(t, s); got != newID {
			t.Errorf("invalid half-life %q: first = %d, want default order (new card %d)", bad, got, newID)
		}
	}
}

// TestSearchTopKSetting checks that search.top_k is read per call and Query.Limit overrides it.
func TestSearchTopKSetting(t *testing.T) {
	f := seedMany(t, 20)
	ctx := t.Context()
	s := New(f.store, WithClock(func() time.Time { return f.now }))
	if err := f.store.SetSetting(ctx, "search.top_k", "3"); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	res, err := s.Search(ctx, Query{Text: "limitword"})
	if err != nil || len(res) != 3 {
		t.Fatalf("top_k=3: got %d results, err %v", len(res), err)
	}
	res, err = s.Search(ctx, Query{Text: "limitword", Limit: 5})
	if err != nil || len(res) != 5 {
		t.Fatalf("explicit limit 5: got %d results, err %v", len(res), err)
	}
	if err := f.store.SetSetting(ctx, "search.top_k", "abc"); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	res, err = s.Search(ctx, Query{Text: "limitword"})
	if err != nil || len(res) != defaultTopK {
		t.Fatalf("invalid top_k: got %d results, want %d, err %v", len(res), defaultTopK, err)
	}
}

// TestSearchCandidatesSetting checks that search.candidates is read per call.
func TestSearchCandidatesSetting(t *testing.T) {
	f := seedMany(t, 20)
	ctx := t.Context()
	s := New(f.store, WithClock(func() time.Time { return f.now }))
	if err := f.store.SetSetting(ctx, "search.candidates", "4"); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	res, err := s.Search(ctx, Query{Text: "limitword", Limit: 50})
	if err != nil || len(res) != 4 {
		t.Fatalf("candidates=4: got %d results, err %v", len(res), err)
	}
}
