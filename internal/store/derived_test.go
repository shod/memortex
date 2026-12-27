package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// derivedBase is the occurred_at of the derived test cards.
var derivedBase = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// openDerivedStore opens a store with one registered derived kind "gizmo".
//
// @created-by T012
func openDerivedStore(t *testing.T) *Store {
	t.Helper()
	s := openProjectsStore(t)
	err := s.RegisterDerivedKinds([]DerivedKind{{SourceKind: "gizmo", SourceName: "gizmos", CardType: "gizmo"}})
	if err != nil {
		t.Fatalf("RegisterDerivedKinds: %v", err)
	}
	return s
}

// newDerivedCard builds a derived card with a unique search word.
//
// @created-by T012
func newDerivedCard(word string) DerivedCard {
	return DerivedCard{
		Module: "gizmod", Kind: "gizmo", ExternalID: "g-" + word, Title: "Gizmo " + word,
		Summary: "Summary about " + word, Keywords: []string{"gizmo-flow", word + "key"},
		OccurredAt: derivedBase, Scope: "team",
	}
}

// upsertDerived runs UpsertDerivedCardTx in WithTx.
//
// @created-by T012
func upsertDerived(t *testing.T, s *Store, c DerivedCard) (itemID, cardID int64) {
	t.Helper()
	err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		var err error
		itemID, cardID, err = s.UpsertDerivedCardTx(t.Context(), tx, c)
		return err
	})
	if err != nil {
		t.Fatalf("UpsertDerivedCardTx: %v", err)
	}
	return itemID, cardID
}

// searchDerived runs the FTS search for the gizmo card type.
//
// @created-by T012
func searchDerived(t *testing.T, s *Store, match string) []int64 {
	t.Helper()
	got, err := s.SearchCandidates(t.Context(), CandidateQuery{Match: match, Types: []string{"gizmo"}, Limit: 20})
	if err != nil {
		t.Fatalf("SearchCandidates %q: %v", match, err)
	}
	ids := make([]int64, 0, len(got))
	for _, c := range got {
		ids = append(ids, c.CardID)
	}
	return ids
}

// TestUpsertDerivedCardIsSearchable checks that a derived card has an item, a card with seq 0,
// a module_items row, and is found by full-text search.
//
// @created-by T012
// @spec FR-026b
func TestUpsertDerivedCardIsSearchable(t *testing.T) {
	s := openDerivedStore(t)
	itemID, cardID := upsertDerived(t, s, newDerivedCard("pomelo"))
	if itemID == 0 || cardID == 0 {
		t.Fatalf("ids = %d, %d", itemID, cardID)
	}
	ids := searchDerived(t, s, "pomelo")
	if len(ids) != 1 || ids[0] != cardID {
		t.Fatalf("search = %v, want [%d]", ids, cardID)
	}
	card, err := s.GetCard(t.Context(), cardID)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if card.Type != "gizmo" || card.Seq != 0 || card.Importance != 2 || card.ItemID != itemID {
		t.Errorf("card = type %q seq %d importance %d item %d", card.Type, card.Seq, card.Importance, card.ItemID)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM module_items WHERE item_id = ? AND module = 'gizmod'`, itemID); n != 1 {
		t.Errorf("module_items rows = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'gizmo' AND name = 'gizmos'`); n != 1 {
		t.Errorf("gizmo sources = %d, want 1", n)
	}
}

// TestUpsertDerivedCardUpdateChangesSearchText checks that a second upsert with the same
// external id updates the same card in place and the search text follows.
//
// @created-by T012
// @spec FR-026b
func TestUpsertDerivedCardUpdateChangesSearchText(t *testing.T) {
	s := openDerivedStore(t)
	c := newDerivedCard("pomelo")
	c.Summary = "Old text about mangosteen"
	itemID, cardID := upsertDerived(t, s, c)
	c.Summary = "Now about quince"
	itemID2, cardID2 := upsertDerived(t, s, c)
	if itemID2 != itemID || cardID2 != cardID {
		t.Fatalf("ids changed: %d,%d -> %d,%d", itemID, cardID, itemID2, cardID2)
	}
	if ids := searchDerived(t, s, "quince"); len(ids) != 1 || ids[0] != cardID {
		t.Errorf("search quince = %v, want [%d]", ids, cardID)
	}
	if ids := searchDerived(t, s, "mangosteen"); len(ids) != 0 {
		t.Errorf("search of the old summary text = %v, want none", ids)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE item_id = ?`, itemID); n != 1 {
		t.Errorf("cards of the item = %d, want 1", n)
	}
}

// TestUpsertDerivedCardSkipsUnchangedWrite checks that an upsert with the same text does not
// touch updated_at of the card.
//
// @created-by T012
func TestUpsertDerivedCardSkipsUnchangedWrite(t *testing.T) {
	s := openDerivedStore(t)
	now := derivedBase
	s.now = func() time.Time { return now }
	c := newDerivedCard("pomelo")
	_, cardID := upsertDerived(t, s, c)
	readUpdated := func() string {
		var v string
		if err := s.db.QueryRowContext(t.Context(), `SELECT updated_at FROM cards WHERE id = ?`, cardID).Scan(&v); err != nil {
			t.Fatalf("read updated_at: %v", err)
		}
		return v
	}
	first := readUpdated()
	now = now.Add(time.Hour)
	upsertDerived(t, s, c)
	if got := readUpdated(); got != first {
		t.Errorf("updated_at changed for an unchanged card: %q -> %q", first, got)
	}
	c.Title = "Gizmo renamed"
	upsertDerived(t, s, c)
	if got := readUpdated(); got != formatTime(now) {
		t.Errorf("updated_at = %q after a change, want %q", got, formatTime(now))
	}
}

// TestUpsertDerivedCardScope checks the scope of the item, the card and the module row.
//
// @created-by T012
// @spec FR-026b
func TestUpsertDerivedCardScope(t *testing.T) {
	s := openDerivedStore(t)
	empty := newDerivedCard("empty")
	empty.Scope = ""
	team := newDerivedCard("teamy")
	emptyItem, emptyCard := upsertDerived(t, s, empty)
	teamItem, teamCard := upsertDerived(t, s, team)
	for _, tc := range []struct {
		name       string
		item, card int64
		want       string
	}{
		{"empty scope", emptyItem, emptyCard, "personal"},
		{"team scope", teamItem, teamCard, "team"},
	} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE id = ? AND scope = ?`, tc.item, tc.want); n != 1 {
			t.Errorf("%s: item scope is not %s", tc.name, tc.want)
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE id = ? AND scope = ?`, tc.card, tc.want); n != 1 {
			t.Errorf("%s: card scope is not %s", tc.name, tc.want)
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM module_items WHERE item_id = ? AND scope = ?`, tc.item, tc.want); n != 1 {
			t.Errorf("%s: module_items scope is not %s", tc.name, tc.want)
		}
	}
	// A later upsert moves the scope of the item and the card together.
	team.Scope = "personal"
	upsertDerived(t, s, team)
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE id = ? AND scope = 'personal'`, teamCard); n != 1 {
		t.Errorf("card scope did not follow the new scope")
	}
}

// TestUpsertDerivedCardRejectsBadInput checks the validation errors.
//
// @created-by T012
func TestUpsertDerivedCardRejectsBadInput(t *testing.T) {
	s := openDerivedStore(t)
	for name, mut := range map[string]func(*DerivedCard){
		"unknown kind":  func(c *DerivedCard) { c.Kind = "nokind" },
		"core kind":     func(c *DerivedCard) { c.Kind = "note" },
		"bad scope":     func(c *DerivedCard) { c.Scope = "everyone" },
		"empty module":  func(c *DerivedCard) { c.Module = "" },
		"empty ext id":  func(c *DerivedCard) { c.ExternalID = " " },
		"empty title":   func(c *DerivedCard) { c.Title = "" },
		"zero occurred": func(c *DerivedCard) { c.OccurredAt = time.Time{} },
	} {
		c := newDerivedCard("bad")
		mut(&c)
		err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
			_, _, err := s.UpsertDerivedCardTx(t.Context(), tx, c)
			return err
		})
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'gizmo'`); n != 0 {
		t.Errorf("items after rejected input = %d, want 0", n)
	}
}

// TestUpsertDerivedCardRejectsOtherModule checks that a module cannot take over the item of
// another module.
//
// @created-by T012
func TestUpsertDerivedCardRejectsOtherModule(t *testing.T) {
	s := openDerivedStore(t)
	c := newDerivedCard("pomelo")
	upsertDerived(t, s, c)
	c.Module = "othermod"
	err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		_, _, err := s.UpsertDerivedCardTx(t.Context(), tx, c)
		return err
	})
	if err == nil {
		t.Fatal("second module took over the item")
	}
}

// TestDeleteDerivedRemovesAll checks that delete removes the item, the card, the search row
// and the module_items row, and that a second delete is not an error.
//
// @created-by T012
// @spec FR-026b
func TestDeleteDerivedRemovesAll(t *testing.T) {
	s := openDerivedStore(t)
	c := newDerivedCard("pomelo")
	other := newDerivedCard("quince")
	itemID, cardID := upsertDerived(t, s, c)
	otherItem, otherCard := upsertDerived(t, s, other)
	del := func() error {
		return s.WithTx(t.Context(), func(tx *sql.Tx) error {
			return s.DeleteDerivedTx(t.Context(), tx, "gizmo", c.ExternalID)
		})
	}
	if err := del(); err != nil {
		t.Fatalf("DeleteDerivedTx: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE id = ?`, itemID); n != 0 {
		t.Errorf("items left = %d", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE id = ?`, cardID); n != 0 {
		t.Errorf("cards left = %d", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM module_items WHERE item_id = ?`, itemID); n != 0 {
		t.Errorf("module_items left = %d", n)
	}
	if ids := searchDerived(t, s, "pomelo"); len(ids) != 0 {
		t.Errorf("search after delete = %v", ids)
	}
	if ids := searchDerived(t, s, "quince"); len(ids) != 1 || ids[0] != otherCard || otherItem == 0 {
		t.Errorf("other card lost: %v", ids)
	}
	if err := del(); err != nil {
		t.Errorf("second delete: %v", err)
	}
}

// TestWithTxRollsBack checks the rollback on an error and on a panic, the commit on success,
// and the read-only refusal.
//
// @created-by T012
func TestWithTxRollsBack(t *testing.T) {
	s := openDerivedStore(t)
	boom := errors.New("boom")
	err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		if _, _, err := s.UpsertDerivedCardTx(t.Context(), tx, newDerivedCard("pomelo")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithTx error = %v, want boom", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'gizmo'`); n != 0 {
		t.Errorf("items after an error = %d, want 0", n)
	}

	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic did not propagate")
			}
		}()
		_ = s.WithTx(t.Context(), func(tx *sql.Tx) error {
			if _, _, err := s.UpsertDerivedCardTx(t.Context(), tx, newDerivedCard("pomelo")); err != nil {
				return err
			}
			panic("boom")
		})
	}()
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'gizmo'`); n != 0 {
		t.Errorf("items after a panic = %d, want 0", n)
	}
	// The single connection must be free again.
	upsertDerived(t, s, newDerivedCard("quince"))

	ro := openReadOnlyOf(t, s)
	if err := ro.WithTx(t.Context(), func(*sql.Tx) error { return nil }); !errors.Is(err, ErrReadOnly) {
		t.Errorf("read-only WithTx = %v, want ErrReadOnly", err)
	}
}

// openReadOnlyOf opens the database file of s read-only.
//
// @created-by T012
func openReadOnlyOf(t *testing.T, s *Store) *Store {
	t.Helper()
	var path string
	if err := s.db.QueryRowContext(t.Context(), `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		t.Fatalf("database path: %v", err)
	}
	ro, err := Open(t.Context(), path, ReadOnly)
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	return ro
}

// TestRegisterDerivedKinds checks the duplicate rules, that a registration is per store, and
// that a registered source kind is accepted by UpsertSource of the same store only.
//
// @created-by T012
// @spec FR-026b
func TestRegisterDerivedKinds(t *testing.T) {
	ctx := context.Background()
	s := openDerivedStore(t)
	other := openProjectsStore(t)

	for name, k := range map[string]DerivedKind{
		"core source kind": {SourceKind: "github", SourceName: "x", CardType: "gizmo2"},
		"core item kind":   {SourceKind: "commit", SourceName: "x", CardType: "gizmo2"},
		"core card type":   {SourceKind: "gizmo2", SourceName: "x", CardType: "note"},
		"same kind again":  {SourceKind: "gizmo", SourceName: "x", CardType: "gizmo2"},
		"same type again":  {SourceKind: "gizmo2", SourceName: "x", CardType: "gizmo"},
		"empty name":       {SourceKind: "gizmo2", SourceName: "", CardType: "gizmo2"},
		"bad type id":      {SourceKind: "gizmo2", SourceName: "x", CardType: "Bad Type"},
	} {
		if err := s.RegisterDerivedKinds([]DerivedKind{k}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// A failed call registers nothing, also the valid kind of the same call.
	err := s.RegisterDerivedKinds([]DerivedKind{
		{SourceKind: "gizmo3", SourceName: "g3", CardType: "gizmo3"},
		{SourceKind: "note", SourceName: "n", CardType: "gizmo4"},
	})
	if err == nil {
		t.Fatal("no error for a list with a core kind")
	}
	if _, err := s.UpsertSource(ctx, Source{Kind: "gizmo3", Name: "g3", Enabled: true}); err == nil {
		t.Error("a kind of a failed registration was accepted")
	}

	if _, err := s.UpsertSource(ctx, Source{Kind: "gizmo", Name: "gizmos", Enabled: true}); err != nil {
		t.Errorf("registered source kind: %v", err)
	}
	if _, err := other.UpsertSource(ctx, Source{Kind: "gizmo", Name: "gizmos", Enabled: true}); err == nil {
		t.Error("another store accepts a kind that it did not register")
	}
	if ValidCardType("Bad Type") {
		t.Error("core ValidCardType changed")
	}
}
