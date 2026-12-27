package contradict

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// fakeSource is an in-memory CandidateSource. Hits come back in the order given.
type fakeSource struct {
	hits     []store.Candidate
	cards    map[int64]store.Card
	verdicts []store.PairVerdict
	queries  []store.CandidateQuery
	searchEr error
}

func (f *fakeSource) SearchCandidates(_ context.Context, q store.CandidateQuery) ([]store.Candidate, error) {
	f.queries = append(f.queries, q)
	return f.hits, f.searchEr
}

func (f *fakeSource) StoredVerdicts(context.Context, string) ([]store.PairVerdict, error) {
	return f.verdicts, nil
}

func (f *fakeSource) GetCard(_ context.Context, id int64) (store.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return store.Card{}, store.ErrNotFound
	}
	return c, nil
}

var baseTime = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

func decision(id int64, at time.Time) store.Card {
	return store.Card{
		ID: id, UID: fmt.Sprintf("uid-%d", id), Type: "decision",
		Title: fmt.Sprintf("Title %d", id), Summary: "Summary text", OccurredAt: at,
	}
}

// newSource lists the cards as BM25 hits in the given order.
func newSource(newer store.Card, olds ...store.Card) *fakeSource {
	f := &fakeSource{cards: map[int64]store.Card{newer.ID: newer}}
	for _, c := range olds {
		f.cards[c.ID] = c
		f.hits = append(f.hits, store.Candidate{CardID: c.ID, Type: c.Type, OccurredAt: c.OccurredAt})
	}
	return f
}

func ids(cards []store.Card) []int64 {
	out := make([]int64, len(cards))
	for i, c := range cards {
		out[i] = c.ID
	}
	return out
}

func newerCard() store.Card {
	c := decision(100, baseTime)
	c.Type = "session"
	c.Title = "Move the card cache to Redis"
	c.Keywords = "cache, redis"
	return c
}

// @created-by T009
func TestFindCandidatesQuery(t *testing.T) {
	newer := newerCard()
	src := newSource(newer, decision(1, baseTime.Add(-time.Hour)))
	got, err := FindCandidates(t.Context(), src, newer, "shop", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(got), []int64{1}) {
		t.Fatalf("ids = %v, want [1]", ids(got))
	}
	q := src.queries[0]
	if q.ProjectSlug != "shop" || q.CardType != "decision" || !q.To.Equal(newer.OccurredAt) || q.Limit != 10 || q.Match == "" {
		t.Errorf("query = %+v", q)
	}
}

// @created-by T009
func TestFindCandidatesOrderFilters(t *testing.T) {
	newer := newerCard()
	older := decision(5, baseTime.Add(-time.Hour))
	sameTimeLower := decision(50, baseTime) // same time, lower id than 100
	sameTimeHigher := decision(150, baseTime)
	later := decision(60, baseTime.Add(time.Hour))
	self := newer
	self.Type = "decision" // the scanned card can be a decision itself
	src := newSource(newer, older, self, sameTimeHigher, later, sameTimeLower)

	got, err := FindCandidates(t.Context(), src, newer, "shop", 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{5, 50}; !slices.Equal(ids(got), want) {
		t.Errorf("ids = %v, want %v (BM25 order, no self, no newer)", ids(got), want)
	}
}

// @created-by T009
func TestFindCandidatesVerdicts(t *testing.T) {
	newer := newerCard()
	same := decision(1, baseTime.Add(-time.Hour))
	changed := decision(2, baseTime.Add(-time.Hour))
	rejected := decision(3, baseTime.Add(-time.Hour))
	fresh := decision(4, baseTime.Add(-time.Hour))
	src := newSource(newer, same, changed, rejected, fresh)
	nh := store.TextHash(newer.Title, newer.Summary)
	src.verdicts = []store.PairVerdict{
		{OlderUID: same.UID, OlderHash: store.TextHash(same.Title, same.Summary), NewerHash: nh, Verdict: "none"},
		{OlderUID: changed.UID, OlderHash: "old-hash", NewerHash: nh, Verdict: "none"},
		{OlderUID: rejected.UID, OlderHash: "old-hash", NewerHash: "other", Verdict: "rejected"},
	}
	got, err := FindCandidates(t.Context(), src, newer, "shop", 10)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{2, 4}; !slices.Equal(ids(got), want) {
		t.Errorf("ids = %v, want %v", ids(got), want)
	}
}

// @created-by T009
func TestFindCandidatesMaxPairs(t *testing.T) {
	newer := newerCard()
	var olds []store.Card
	for i := int64(1); i <= 6; i++ {
		olds = append(olds, decision(i, baseTime.Add(-time.Duration(i)*time.Hour)))
	}
	src := newSource(newer, olds...)
	got, err := FindCandidates(t.Context(), src, newer, "shop", 3)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{1, 2, 3}; !slices.Equal(ids(got), want) {
		t.Errorf("ids = %v, want %v", ids(got), want)
	}

	for _, tc := range []struct {
		name string
		slug string
		max  int
	}{{"max_pairs 0", "shop", 0}, {"no project", "", 3}} {
		src := newSource(newer, olds...)
		got, err := FindCandidates(t.Context(), src, newer, tc.slug, tc.max)
		if err != nil || len(got) != 0 {
			t.Errorf("%s: got %v, err %v; want none", tc.name, ids(got), err)
		}
		if len(src.queries) != 0 {
			t.Errorf("%s: the search must not run", tc.name)
		}
	}
}

// @created-by T009
func TestFindCandidatesSearchError(t *testing.T) {
	newer := newerCard()
	src := newSource(newer)
	src.searchEr = errors.New("boom")
	if _, err := FindCandidates(t.Context(), src, newer, "shop", 3); !errors.Is(err, src.searchEr) {
		t.Errorf("err = %v, want the search error", err)
	}
}
