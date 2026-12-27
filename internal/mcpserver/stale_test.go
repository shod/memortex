package mcpserver

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, to set items.stale_at directly

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T026
// @spec FR-016

// staleMCPFixture is a store with one active card and one stale card. Both match "stalemcpword".
type staleMCPFixture struct {
	st       *store.Store
	activeID int64
	staleID  int64
}

// newStaleMCPFixture seeds the cards and sets items.stale_at of the second one with raw SQL.
//
// @created-by T026
func newStaleMCPFixture(t *testing.T) staleMCPFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	st, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	card := func(title string) store.Card {
		return store.Card{
			Namespace: "personal", Type: "note", Title: title, Summary: "stalemcpword in a file",
			AtomsJSON: "[]", Importance: 2, OccurredAt: now,
		}
	}
	cards := seedCards(t, st, []store.Card{card("stalemcpword active note"), card("stalemcpword stale note")})

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(t.Context(),
		`UPDATE items SET stale_at = ? WHERE id = (SELECT item_id FROM cards WHERE id = ?)`,
		"2026-11-20T10:00:00Z", cards[1].ID); err != nil {
		t.Fatalf("set stale_at: %v", err)
	}
	return staleMCPFixture{st: st, activeID: cards[0].ID, staleID: cards[1].ID}
}

// TestSearchIncludeStale checks that the search tool keeps stale cards by default and with
// include_stale true, marks them with stale_since (UTC RFC 3339) and drops them with
// include_stale false.
//
// @created-by T026
// @spec FR-016
func TestSearchIncludeStale(t *testing.T) {
	f := newStaleMCPFixture(t)
	cs := connectStore(t, f.st)

	search := func(args map[string]any) map[int64]ShortCard {
		t.Helper()
		args["query"] = "stalemcpword"
		res := callTool(t, cs, "search", args)
		if res.IsError {
			t.Fatalf("search %v: isError; text %q", args, resultText(t, res))
		}
		var ans SearchAnswer
		decodeStructured(t, res, &ans)
		got := map[int64]ShortCard{}
		for _, c := range ans.Cards {
			got[c.ID] = c
		}
		return got
	}

	for name, args := range map[string]map[string]any{
		"default":            {},
		"include_stale true": {"include_stale": true},
	} {
		got := search(args)
		if len(got) != 2 {
			t.Errorf("%s: got cards %v, want both cards", name, got)
			continue
		}
		if s := got[f.activeID].StaleSince; s != "" {
			t.Errorf("%s: active card stale_since = %q, want empty", name, s)
		}
		if s := got[f.staleID].StaleSince; s != "2026-11-20T10:00:00Z" {
			t.Errorf("%s: stale card stale_since = %q, want 2026-11-20T10:00:00Z", name, s)
		}
	}

	got := search(map[string]any{"include_stale": false})
	if _, ok := got[f.staleID]; ok || len(got) != 1 {
		t.Errorf("include_stale false: got cards %v, want only the active card %d", got, f.activeID)
	}
}
