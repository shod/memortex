package search

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, to set items.stale_at directly

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Tests of stale cards in the ranked search (contracts/status-search-mcp.md "Ranking", research
// R13). The tests set items.stale_at with raw SQL, so they do not depend on MarkDocsStale.
//
// @created-by T026
// @spec FR-016

const staleAt = "2026-11-20T10:00:00Z"

// staleFixture is a store with an active card, a stale card and a second stale card.
type staleFixture struct {
	st       *store.Store
	path     string
	searcher *Searcher
	active   int64 // active card
	stale    int64 // stale card with the same text as the active card
	other    int64 // stale card with a different text
}

// newStaleFixture seeds two cards with the same text and the word "stalefixword" (one of them is
// stale), and one stale card that holds the word "loneliestword" only.
//
// @created-by T026
func newStaleFixture(t *testing.T) staleFixture {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

	card := func(title, summary string) store.Card {
		return store.Card{
			Namespace: "personal", Type: "note", Title: title, Summary: summary, AtomsJSON: "[]",
			Importance: 2, OccurredAt: now.Add(-24 * time.Hour), Model: "test-model", PromptVersion: 1,
		}
	}
	cards := storetest.SeedCards(t, s, []store.Card{
		card("stalefixword rule", "stalefixword explained in one file"),
		card("stalefixword rule", "stalefixword explained in one file"),
		card("loneliestword rule", "loneliestword explained in one file"),
	})
	f := staleFixture{
		st: s, path: path, searcher: New(s, WithClock(func() time.Time { return now })),
		active: cards[0].ID, stale: cards[1].ID, other: cards[2].ID,
	}
	markStale(t, path, f.stale, staleAt)
	markStale(t, path, f.other, staleAt)
	return f
}

// markStale sets items.stale_at of the item of a card with raw SQL.
//
// @created-by T026
func markStale(t *testing.T, path string, cardID int64, at string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(t.Context(),
		`UPDATE items SET stale_at = ? WHERE id = (SELECT item_id FROM cards WHERE id = ?)`, at, cardID); err != nil {
		t.Fatalf("set stale_at of card %d: %v", cardID, err)
	}
}

// byID returns the result of the card, or fails the test.
//
// @created-by T026
func byID(t *testing.T, res []Result, id int64) Result {
	t.Helper()
	for _, r := range res {
		if r.CardID == id {
			return r
		}
	}
	t.Fatalf("card %d is not in the results %+v", id, res)
	return Result{}
}

// TestStaleCardScoresDefaultPct checks that a stale card scores search.stale_pct / 100 (default
// 0.30) of the same active card, and ranks below it.
//
// @created-by T026
// @spec FR-016
func TestStaleCardScoresDefaultPct(t *testing.T) {
	f := newStaleFixture(t)
	res, err := f.searcher.Search(t.Context(), Query{Text: "stalefixword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(res), res)
	}
	active, stale := byID(t, res, f.active), byID(t, res, f.stale)
	if active.Score <= 0 {
		t.Fatalf("active score = %v, want > 0", active.Score)
	}
	if got, want := stale.Score/active.Score, 0.30; got < want-1e-9 || got > want+1e-9 {
		t.Errorf("stale/active score = %v, want %v", got, want)
	}
	if res[0].CardID != f.active {
		t.Errorf("first result is card %d, want the active card %d", res[0].CardID, f.active)
	}
}

// TestStaleCardScoresCustomPct checks that a changed search.stale_pct applies on the next call.
//
// @created-by T026
// @spec FR-016
func TestStaleCardScoresCustomPct(t *testing.T) {
	f := newStaleFixture(t)
	if err := f.st.SetSetting(t.Context(), "search.stale_pct", "50"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	res, err := f.searcher.Search(t.Context(), Query{Text: "stalefixword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	active, stale := byID(t, res, f.active), byID(t, res, f.stale)
	if got, want := stale.Score/active.Score, 0.50; got < want-1e-9 || got > want+1e-9 {
		t.Errorf("stale/active score = %v, want %v", got, want)
	}
}

// TestStaleCardReturnedWhenOnlyMatch checks that a stale card is still returned when it is the
// only match.
//
// @created-by T026
// @spec FR-016
func TestStaleCardReturnedWhenOnlyMatch(t *testing.T) {
	f := newStaleFixture(t)
	res, err := f.searcher.Search(t.Context(), Query{Text: "loneliestword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 1 || res[0].CardID != f.other {
		t.Fatalf("results = %+v, want only the stale card %d", res, f.other)
	}
	if res[0].Score <= 0 {
		t.Errorf("score = %v, want > 0", res[0].Score)
	}
}

// TestExcludeStaleDropsBeforeLimit checks that Query.ExcludeStale drops stale cards before the
// limit: with Limit 1 the active card is returned even when the stale card would be cut anyway,
// and a query that only matches a stale card returns nothing.
//
// @created-by T026
// @spec FR-016
func TestExcludeStaleDropsBeforeLimit(t *testing.T) {
	f := newStaleFixture(t)
	res, err := f.searcher.Search(t.Context(), Query{Text: "stalefixword", ExcludeStale: true, Limit: 1})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 1 || res[0].CardID != f.active {
		t.Fatalf("results = %+v, want only the active card %d", res, f.active)
	}

	res, err = f.searcher.Search(t.Context(), Query{Text: "loneliestword", ExcludeStale: true})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 0 {
		t.Errorf("results = %+v, want none: the only match is stale", res)
	}
}

// TestExcludeStaleKeepsLimitFull checks that stale cards do not use the slots of the limit when
// ExcludeStale is set: the candidate cap applies after the stale filter.
//
// @created-by T026
// @spec FR-016
func TestExcludeStaleKeepsLimitFull(t *testing.T) {
	f := newStaleFixture(t)
	// One candidate only: the cap must count active cards, not stale ones.
	f.searcher = New(f.st, WithClock(f.searcher.now), withCandidates(1))
	res, err := f.searcher.Search(t.Context(), Query{Text: "stalefixword", ExcludeStale: true})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 1 || res[0].CardID != f.active {
		t.Fatalf("results = %+v, want only the active card %d", res, f.active)
	}
}

// TestResultStaleSince checks that Result.StaleSince is set for stale cards only, and holds the
// stale_at time in UTC.
//
// @created-by T026
// @spec FR-016
func TestResultStaleSince(t *testing.T) {
	f := newStaleFixture(t)
	res, err := f.searcher.Search(t.Context(), Query{Text: "stalefixword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if got := byID(t, res, f.active).StaleSince; got != nil {
		t.Errorf("active card StaleSince = %v, want nil", got)
	}
	got := byID(t, res, f.stale).StaleSince
	want := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	if got == nil || !got.Equal(want) || got.Location() != time.UTC {
		t.Errorf("stale card StaleSince = %v, want %v in UTC", got, want)
	}
}
