package search

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T026
// @spec FR-009, FR-010

var filterNow = time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)

// filterCard describes one card of the filter fixture.
type filterCard struct {
	key, project, typ, namespace, title string
	occurred                            time.Time
}

// filterFixture builds a store with cards from two projects, two types, two namespaces and
// two periods. Every card matches the query "zebra".
func filterFixture(t *testing.T, cards []filterCard) (*Searcher, map[string]int64) {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	fcs := make([]fixtureCard, 0, len(cards))
	scs := make([]store.Card, 0, len(cards))
	slugs := make([]string, 0, len(cards))
	for _, c := range cards {
		fcs = append(fcs, fixtureCard{Key: c.key})
		scs = append(scs, store.Card{
			Namespace: c.namespace, Type: c.typ, Title: c.title, Summary: "about a zebra",
			AtomsJSON: "[]", Importance: 2, OccurredAt: c.occurred,
			Model: "test-model", PromptVersion: 1,
		})
		slugs = append(slugs, c.project)
	}
	ids := seed(t, s, fcs, scs, slugs)
	return New(s, WithClock(func() time.Time { return filterNow })), ids
}

func day(month time.Month, d int) time.Time {
	return time.Date(2026, month, d, 10, 0, 0, 0, time.UTC)
}

func standardCards() []filterCard {
	return []filterCard{
		{"a-dec-mar", "alpha", "decision", "personal", "zebra alpha decision", day(time.March, 10)},
		{"a-fix-jan", "alpha", "error_fix", "personal", "zebra alpha fix", day(time.January, 10)},
		{"b-dec-mar", "beta", "decision", "personal", "zebra beta decision", day(time.March, 20)},
		{"b-fix-jan", "beta", "error_fix", "personal", "zebra beta fix", day(time.January, 20)},
		{"w-dec-mar", "alpha", "decision", "work", "zebra work decision", day(time.March, 15)},
	}
}

func search(t *testing.T, s *Searcher, q Query) []Result {
	t.Helper()
	res, err := s.Search(context.Background(), q)
	if err != nil {
		t.Fatalf("Search(%+v): %v", q, err)
	}
	return res
}

func keysOf(ids map[string]int64, res []Result) map[string]bool {
	byID := make(map[int64]string, len(ids))
	for k, id := range ids {
		byID[id] = k
	}
	out := make(map[string]bool, len(res))
	for _, r := range res {
		out[byID[r.CardID]] = true
	}
	return out
}

func assertKeys(t *testing.T, ids map[string]int64, res []Result, want ...string) {
	t.Helper()
	got := keysOf(ids, res)
	if len(got) != len(want) || len(res) != len(want) {
		t.Fatalf("results = %v, want %v", got, want)
	}
	for _, k := range want {
		if !got[k] {
			t.Fatalf("results = %v, want %v", got, want)
		}
	}
}

// US3 scenario 1: project filter.
func TestFilterByProject(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	res := search(t, s, Query{Text: "zebra", Project: "alpha"})
	assertKeys(t, ids, res, "a-dec-mar", "a-fix-jan")
	for _, r := range res {
		if r.Project != "alpha" {
			t.Errorf("result project = %q, want alpha", r.Project)
		}
	}
}

// US3 scenario 2: type filter.
func TestFilterByType(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	res := search(t, s, Query{Text: "zebra", Type: "decision"})
	assertKeys(t, ids, res, "a-dec-mar", "b-dec-mar")
}

// US3 scenario 3: period filter, including both inclusive bounds.
func TestFilterByPeriod(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	march := Query{Text: "zebra", From: day(time.March, 1), To: day(time.March, 31)}
	assertKeys(t, ids, search(t, s, march), "a-dec-mar", "b-dec-mar")

	onlyFrom := Query{Text: "zebra", From: day(time.March, 15)}
	assertKeys(t, ids, search(t, s, onlyFrom), "b-dec-mar")

	onlyTo := Query{Text: "zebra", To: day(time.January, 10)}
	assertKeys(t, ids, search(t, s, onlyTo), "a-fix-jan")
}

// US3 scenario 4: an empty namespace means "personal"; an explicit one is honored.
func TestFilterDefaultNamespace(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	res := search(t, s, Query{Text: "zebra", Type: "decision", Project: "alpha"})
	assertKeys(t, ids, res, "a-dec-mar")

	work := search(t, s, Query{Text: "zebra", Namespace: "work"})
	assertKeys(t, ids, work, "w-dec-mar")
}

// Filters combine with AND.
func TestFilterCombined(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	res := search(t, s, Query{
		Text: "zebra", Project: "beta", Type: "decision",
		From: day(time.March, 1), To: day(time.March, 31),
	})
	assertKeys(t, ids, res, "b-dec-mar")
}

// US3 scenario 5: unknown project or type gives an empty list and no error.
func TestFilterUnknownValuesEmpty(t *testing.T) {
	s, _ := filterFixture(t, standardCards())
	for _, q := range []Query{
		{Text: "zebra", Project: "no-such-project"},
		{Text: "zebra", Type: "no-such-type"},
		{Text: "zebra", Namespace: "no-such-namespace"},
	} {
		res := search(t, s, q)
		if res == nil || len(res) != 0 {
			t.Errorf("Search(%+v) = %v, want empty non-nil list", q, res)
		}
	}
}

// From after To gives an empty list and no error.
func TestFilterFromAfterToEmpty(t *testing.T) {
	s, _ := filterFixture(t, standardCards())
	res := search(t, s, Query{Text: "zebra", From: day(time.March, 31), To: day(time.March, 1)})
	if res == nil || len(res) != 0 {
		t.Fatalf("From > To: got %v, want empty non-nil list", res)
	}
}

// Filters must apply before the BM25 candidate cap (T027): a filter-matching card with a weak
// BM25 score must not be pushed out by better-scoring cards from other projects.
func TestFilterAppliesBeforeCandidateCap(t *testing.T) {
	cards := []filterCard{
		{"b-strong-1", "beta", "decision", "personal", "zebra zebra zebra", day(time.March, 1)},
		{"b-strong-2", "beta", "decision", "personal", "zebra zebra", day(time.March, 2)},
		{"a-weak", "alpha", "error_fix", "personal", "plain title", day(time.January, 5)},
	}
	s, ids := filterFixture(t, cards)
	s.candidates = 1 // the cap is smaller than the number of matching cards

	assertKeys(t, ids, search(t, s, Query{Text: "zebra", Project: "alpha"}), "a-weak")
	assertKeys(t, ids, search(t, s, Query{Text: "zebra", Type: "error_fix"}), "a-weak")
	assertKeys(t, ids, search(t, s, Query{Text: "zebra", To: day(time.February, 1)}), "a-weak")
}
