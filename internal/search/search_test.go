package search

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T016
// @spec FR-009, FR-010, FR-011

type fixtureCard struct {
	Key        string   `json:"key"`
	Project    string   `json:"project"`
	Type       string   `json:"type"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Keywords   string   `json:"keywords"`
	Questions  string   `json:"questions"`
	Atoms      []string `json:"atoms"`
	Importance int      `json:"importance"`
	Pinned     bool     `json:"pinned"`
	AgeDays    float64  `json:"age_days"`
}

type fixtureFile struct {
	Now   time.Time     `json:"now"`
	Cards []fixtureCard `json:"cards"`
}

type fixtureQueries struct {
	Queries []struct {
		Text       string `json:"text"`
		TargetCard string `json:"target_card"`
	} `json:"queries"`
}

// fixture is a store seeded from testdata/cards.json with a fixed clock.
type fixture struct {
	store *store.Store
	now   time.Time
	ids   map[string]int64 // fixture key -> card ID
}

func readJSON(t *testing.T, name string, v any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
}

func loadFixture(t *testing.T) *fixture {
	t.Helper()
	var f fixtureFile
	readJSON(t, "cards.json", &f)
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	cards := make([]store.Card, 0, len(f.Cards))
	slugs := make([]string, 0, len(f.Cards))
	for _, fc := range f.Cards {
		atomsJSON, err := json.Marshal(fc.Atoms)
		if err != nil {
			t.Fatalf("marshal atoms of %s: %v", fc.Key, err)
		}
		cards = append(cards, store.Card{
			Type: fc.Type, Title: fc.Title, Summary: fc.Summary,
			Keywords: fc.Keywords, Questions: fc.Questions,
			AtomsJSON: string(atomsJSON), AtomsText: strings.Join(fc.Atoms, "\n"),
			Importance: fc.Importance, Pinned: fc.Pinned,
			OccurredAt: f.Now.Add(-time.Duration(fc.AgeDays * 24 * float64(time.Hour))),
			Model:      "test-model", PromptVersion: 1,
		})
		slugs = append(slugs, fc.Project)
	}
	ids := seed(t, s, f.Cards, cards, slugs)
	return &fixture{store: s, now: f.Now, ids: ids}
}

// seed writes the cards through the exported store API and returns fixture key -> card ID.
// It does not use internal/store/storetest: the architecture rules do not let the search
// component import it.
func seed(t *testing.T, s *store.Store, fcs []fixtureCard, cards []store.Card, slugs []string) map[string]int64 {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "search-test", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	projects := map[string]int64{}
	ids := make(map[string]int64, len(cards))
	for i, c := range cards {
		var projectID *int64
		if slug := slugs[i]; slug != "" {
			id, ok := projects[slug]
			if !ok {
				if id, err = s.UpsertProject(ctx, store.Project{Slug: slug, Name: slug}); err != nil {
					t.Fatalf("upsert project %q: %v", slug, err)
				}
				projects[slug] = id
			}
			projectID = &id
		}
		itemID, err := s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fcs[i].Key, Kind: "note",
			ProjectID: projectID, OccurredAt: c.OccurredAt,
		})
		if err != nil {
			t.Fatalf("create item %s: %v", fcs[i].Key, err)
		}
		c.ItemID, c.Seq, c.ProjectID = itemID, 1, projectID
		if ids[fcs[i].Key], err = s.CreateCard(ctx, c); err != nil {
			t.Fatalf("create card %s: %v", fcs[i].Key, err)
		}
	}
	return ids
}

func (f *fixture) searcher(opts ...Option) *Searcher {
	opts = append([]Option{WithClock(func() time.Time { return f.now })}, opts...)
	return New(f.store, opts...)
}

func (f *fixture) search(t *testing.T, q Query, opts ...Option) []Result {
	t.Helper()
	res, err := f.searcher(opts...).Search(context.Background(), q)
	if err != nil {
		t.Fatalf("Search(%q): %v", q.Text, err)
	}
	return res
}

// rankOf returns the 0-based position of the fixture card in res, or -1.
func (f *fixture) rankOf(res []Result, key string) int {
	for i, r := range res {
		if r.CardID == f.ids[key] {
			return i
		}
	}
	return -1
}

// assertAbove fails unless both cards are found and hi ranks before lo.
func (f *fixture) assertAbove(t *testing.T, res []Result, hi, lo string) {
	t.Helper()
	h, l := f.rankOf(res, hi), f.rankOf(res, lo)
	if h < 0 || l < 0 {
		t.Fatalf("both %s (pos %d) and %s (pos %d) must be found", hi, h, lo, l)
	}
	if h >= l {
		t.Errorf("%s (pos %d) must rank above %s (pos %d)", hi, h, lo, l)
	}
}

func TestSearchTitleMatchBeatsAtomsMatch(t *testing.T) { // US1 scenario 3
	f := loadFixture(t)
	res := f.search(t, Query{Text: "collector"})
	f.assertAbove(t, res, "brain-title-hit", "brain-atoms-only")
}

func TestSearchNewerCardBeatsOlder(t *testing.T) { // US1 scenario 4: 10 days vs 400 days
	f := loadFixture(t)
	res := f.search(t, Query{Text: "reranking experiment"})
	f.assertAbove(t, res, "brain-fresh-recent", "brain-fresh-stale")
}

func TestSearchPinnedOldCardKeepsRank(t *testing.T) { // US1 scenario 5
	f := loadFixture(t)
	res := f.search(t, Query{Text: "redacted first principle"})
	f.assertAbove(t, res, "brain-pinned-old", "brain-unpinned-old")
}

func TestSearchHigherImportanceBeatsLower(t *testing.T) { // US1 scenario 6
	f := loadFixture(t)
	res := f.search(t, Query{Text: "tie-break rule"})
	f.assertAbove(t, res, "brain-imp3", "brain-imp1")
}

func TestSearchDefaultLimit(t *testing.T) { // US1 scenario 7: 10 cards match "nginx"
	f := loadFixture(t)
	res := f.search(t, Query{Text: "nginx"})
	if len(res) != 8 {
		t.Errorf("len(res) = %d, want default limit 8", len(res))
	}
}

func TestSearchExplicitLimit(t *testing.T) {
	f := loadFixture(t)
	if got := len(f.search(t, Query{Text: "nginx", Limit: 3})); got != 3 {
		t.Errorf("len(res) = %d, want 3", got)
	}
}

func TestSearchPrefixMatch(t *testing.T) { // US1 scenario 2
	f := loadFixture(t)
	res := f.search(t, Query{Text: "authoriz"})
	if f.rankOf(res, "club-auth-fix") < 0 {
		t.Errorf("card club-auth-fix not found by prefix %q", "authoriz")
	}
}

// TestSearchPrefixMatchRussian checks the prefix star on a Russian word.
// Cyrillic on purpose: prefix search for Russian is a feature of the search package.
func TestSearchPrefixMatchRussian(t *testing.T) {
	f := loadFixture(t)
	res := f.search(t, Query{Text: "авториз"})
	if f.rankOf(res, "brain-prefix") < 0 {
		t.Errorf("card brain-prefix not found by prefix %q", "авториз")
	}
}

func TestSearchResultFields(t *testing.T) {
	f := loadFixture(t)
	res := f.search(t, Query{Text: "collector"})
	i := f.rankOf(res, "brain-title-hit")
	if i < 0 {
		t.Fatal("brain-title-hit not found")
	}
	r := res[i]
	if r.Title != "Collector stages overview" || r.Type != "note" || r.Project != "acme-store" {
		t.Errorf("result fields = %+v", r)
	}
	if r.BM25 <= 0 || r.Score <= 0 {
		t.Errorf("BM25 = %v, Score = %v, want both positive", r.BM25, r.Score)
	}
	if r.AgeDays < 13.9 || r.AgeDays > 14.1 {
		t.Errorf("AgeDays = %v, want about 14", r.AgeDays)
	}
}

// TestCandidateCap checks FR-011: with 10 matching cards and a candidate count of 3,
// the store returns 3 candidates and the search result has at most 3 cards.
func TestCandidateCap(t *testing.T) {
	f := loadFixture(t)

	cands, err := f.store.SearchCandidates(context.Background(),
		store.CandidateQuery{Match: `"nginx"*`, Namespace: "personal", Limit: 3})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(cands) != 3 {
		t.Errorf("SearchCandidates returned %d candidates, want 3", len(cands))
	}

	res := f.search(t, Query{Text: "nginx", Limit: 50}, withCandidates(3))
	if len(res) == 0 || len(res) > 3 {
		t.Errorf("len(res) = %d, want 1..3 with candidate count 3", len(res))
	}
}

// TestFixtureHitRate runs every control query; the target card must be in the top 8
// for at least 90% of them.
func TestFixtureHitRate(t *testing.T) {
	f := loadFixture(t)
	var qs fixtureQueries
	readJSON(t, "queries.json", &qs)
	if len(qs.Queries) == 0 {
		t.Fatal("queries.json has no queries")
	}
	s := f.searcher()
	hits := 0
	var missed []string
	for _, q := range qs.Queries {
		if _, ok := f.ids[q.TargetCard]; !ok {
			t.Fatalf("query %q: unknown target card %q", q.Text, q.TargetCard)
		}
		res, err := s.Search(context.Background(), Query{Text: q.Text, Limit: 8})
		if err != nil {
			t.Fatalf("Search(%q): %v", q.Text, err)
		}
		if f.rankOf(res, q.TargetCard) >= 0 {
			hits++
		} else {
			missed = append(missed, q.Text+" -> "+q.TargetCard)
		}
	}
	rate := float64(hits) / float64(len(qs.Queries))
	if rate < 0.9 {
		t.Errorf("hit rate %.2f (%d/%d) < 0.90; missed:\n%s",
			rate, hits, len(qs.Queries), strings.Join(missed, "\n"))
	}
}

// Query.Types reaches the store: any of the listed types matches.
//
// @created-by T008
func TestSearchTypesFilterPassesToStore(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	assertKeys(t, ids, search(t, s, Query{Text: "zebra", Types: []string{"decision"}}),
		"a-dec-mar", "b-dec-mar")
	assertKeys(t, ids, search(t, s, Query{Text: "zebra", Types: []string{"decision", "error_fix"}}),
		"a-dec-mar", "a-fix-jan", "b-dec-mar", "b-fix-jan")
}

// Query.ExcludeProject reaches the store: cards of that project are dropped.
//
// @created-by T008
func TestSearchExcludeProjectPassesToStore(t *testing.T) {
	s, ids := filterFixture(t, standardCards())
	assertKeys(t, ids, search(t, s, Query{Text: "zebra", ExcludeProject: "alpha"}),
		"b-dec-mar", "b-fix-jan")
}

// Importance 4 beats importance 3 through the whole search path.
//
// @created-by T008
func TestSearchImportance4BeatsImportance3(t *testing.T) {
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	at := day(time.March, 10)
	mk := func(imp int) store.Card {
		return store.Card{
			Namespace: "personal", Type: "decision", Title: "zebra twin", Summary: "about a zebra",
			AtomsJSON: "[]", Importance: imp, OccurredAt: at, Model: "test-model", PromptVersion: 1,
		}
	}
	// The importance-3 card is created first, so a tie would rank it first.
	ids := seed(t, s, []fixtureCard{{Key: "imp3"}, {Key: "imp4"}},
		[]store.Card{mk(3), mk(4)}, []string{"alpha", "alpha"})
	res, err := New(s, WithClock(func() time.Time { return filterNow })).
		Search(t.Context(), Query{Text: "zebra"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 2 || res[0].CardID != ids["imp4"] {
		t.Fatalf("results = %+v, want importance-4 card first", res)
	}
}

// TestSearchFeedbackRanking checks that a net-wrong card ranks below and a net-useful card
// above an equal card, and that the result carries the counters (US3 scenarios 1-2).
//
// @created-by T034
// @spec FR-009
func TestSearchFeedbackRanking(t *testing.T) {
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	at := day(time.March, 10)
	mk := func() store.Card {
		return store.Card{
			Namespace: "personal", Type: "decision", Title: "zebra twin", Summary: "about a zebra",
			AtomsJSON: "[]", Importance: 2, OccurredAt: at, Model: "test-model", PromptVersion: 1,
		}
	}
	// Creation order wrong, plain, useful: a tie would rank "wrong" first.
	ids := seed(t, s, []fixtureCard{{Key: "wrong"}, {Key: "plain"}, {Key: "useful"}},
		[]store.Card{mk(), mk(), mk()}, []string{"alpha", "alpha", "alpha"})
	for key, verdict := range map[string]string{"wrong": "wrong", "useful": "useful"} {
		if _, err := s.AddFeedback(t.Context(), store.FeedbackInput{
			CardID: ids[key], Verdict: verdict, Source: "user", Client: "cli",
		}); err != nil {
			t.Fatalf("AddFeedback %s: %v", key, err)
		}
	}
	res, err := New(s, WithClock(func() time.Time { return filterNow })).
		Search(t.Context(), Query{Text: "zebra"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 3 {
		t.Fatalf("got %d results, want 3", len(res))
	}
	want := []int64{ids["useful"], ids["plain"], ids["wrong"]}
	for i, id := range want {
		if res[i].CardID != id {
			t.Fatalf("order = %+v, want useful, plain, wrong", res)
		}
	}
	for i, counts := range [][2]int{{1, 0}, {0, 0}, {0, 1}} {
		if have := [2]int{res[i].Useful, res[i].Wrong}; have != counts {
			t.Errorf("result %d: useful/wrong = %v, want %v", i, have, counts)
		}
	}
}
