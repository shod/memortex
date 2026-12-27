package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// openCardsStore opens a fresh ReadWrite store and seeds one source and one item.
// It returns the store and the item ID that cards can reference.
//
// @created-by T009
func openCardsStore(t *testing.T) (*Store, int64) {
	t.Helper()
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	res, err := s.db.ExecContext(ctx,
		`INSERT INTO sources(kind, name) VALUES ('manual', 'cards-test')`)
	if err != nil {
		t.Fatalf("insert source: %v", err)
	}
	sourceID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("source id: %v", err)
	}
	return s, insertItem(ctx, t, s, sourceID, "item-1")
}

// insertItem adds an item row with raw SQL and returns its ID.
//
// @created-by T009
func insertItem(ctx context.Context, t *testing.T, s *Store, sourceID int64, external string) int64 {
	t.Helper()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO items(source_id, external_id, kind, occurred_at)
		 VALUES (?, ?, 'note', '2026-01-01T00:00:00Z')`, sourceID, external)
	if err != nil {
		t.Fatalf("insert item: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("item id: %v", err)
	}
	return id
}

// validCard returns a card that passes all validation rules.
//
// @created-by T009
func validCard(itemID int64) Card {
	return Card{
		ItemID:     itemID,
		Seq:        0,
		Namespace:  "personal",
		Type:       "note",
		Title:      "Alpha title",
		Summary:    "Alpha summary text",
		Keywords:   "alpha, beta",
		AtomsJSON:  "[]",
		Importance: 2,
		OccurredAt: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	}
}

// ftsMatch returns the rowids that cards_fts finds for the MATCH query.
//
// @created-by T009
func ftsMatch(ctx context.Context, t *testing.T, s *Store, query string) []int64 {
	t.Helper()
	rows, err := s.db.QueryContext(ctx,
		`SELECT rowid FROM cards_fts WHERE cards_fts MATCH ?`, query)
	if err != nil {
		t.Fatalf("MATCH %q: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return ids
}

// TestCardCreateAndGet checks that a created card is read back unchanged.
//
// @created-by T009
// @spec FR-007
func TestCardCreateAndGet(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	in := validCard(itemID)
	in.Pinned = true
	in.Questions = "what is alpha?"
	in.AtomsText = "decision alpha"
	id, err := s.CreateCard(ctx, in)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if id <= 0 {
		t.Fatalf("CreateCard id = %d; want > 0", id)
	}

	got, err := s.GetCard(ctx, id)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if got.ID != id || got.ItemID != itemID {
		t.Errorf("ids = (%d, %d); want (%d, %d)", got.ID, got.ItemID, id, itemID)
	}
	if got.Title != in.Title || got.Summary != in.Summary || got.Keywords != in.Keywords {
		t.Errorf("text fields differ: %+v", got)
	}
	if got.Type != "note" || got.Namespace != "personal" || got.Importance != 2 || !got.Pinned {
		t.Errorf("type/namespace/importance/pinned differ: %+v", got)
	}
	if !got.OccurredAt.Equal(in.OccurredAt) {
		t.Errorf("OccurredAt = %v; want %v", got.OccurredAt, in.OccurredAt)
	}
}

// TestCardGetMissing checks that an unknown ID gives ErrNotFound.
//
// @created-by T009
// @spec FR-007
func TestCardGetMissing(t *testing.T) {
	s, _ := openCardsStore(t)
	if _, err := s.GetCard(t.Context(), 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetCard(missing) error = %v; want ErrNotFound", err)
	}
}

// TestCardUpdate checks that update changes the stored fields.
//
// @created-by T009
// @spec FR-007
func TestCardUpdate(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	id, err := s.CreateCard(ctx, validCard(itemID))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}

	upd := validCard(itemID)
	upd.ID = id
	upd.Title = "Gamma title"
	upd.Importance = 3
	upd.Type = "decision"
	if err := s.UpdateCard(ctx, upd); err != nil {
		t.Fatalf("UpdateCard: %v", err)
	}

	got, err := s.GetCard(ctx, id)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if got.Title != "Gamma title" || got.Importance != 3 || got.Type != "decision" {
		t.Errorf("after update: %+v", got)
	}
}

// TestCardUpdateMissing checks that updating an unknown ID gives ErrNotFound.
//
// @created-by T009
// @spec FR-007
func TestCardUpdateMissing(t *testing.T) {
	s, itemID := openCardsStore(t)
	c := validCard(itemID)
	c.ID = 9999
	if err := s.UpdateCard(t.Context(), c); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateCard(missing) error = %v; want ErrNotFound", err)
	}
}

// TestCardDelete checks that a deleted card is gone.
//
// @created-by T009
// @spec FR-007
func TestCardDelete(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	id, err := s.CreateCard(ctx, validCard(itemID))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if err := s.DeleteCard(ctx, id); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	if _, err := s.GetCard(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetCard after delete error = %v; want ErrNotFound", err)
	}
}

// TestCardList checks filtering by item, type and namespace, and the limit.
//
// @created-by T009
// @spec FR-007
func TestCardList(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	var sourceID int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM sources LIMIT 1`).Scan(&sourceID); err != nil {
		t.Fatalf("source id: %v", err)
	}
	otherItem := insertItem(ctx, t, s, sourceID, "item-2")

	a := validCard(itemID)
	b := validCard(itemID)
	b.Seq, b.Type, b.Title = 1, "decision", "Beta title"
	c := validCard(otherItem)
	c.Namespace, c.Title = "work", "Delta title"
	c.OccurredAt = a.OccurredAt.Add(-time.Hour)
	var ids []int64
	for _, card := range []Card{a, b, c} {
		id, err := s.CreateCard(ctx, card)
		if err != nil {
			t.Fatalf("CreateCard(%q): %v", card.Title, err)
		}
		ids = append(ids, id)
	}

	// Order: occurred_at DESC, then id DESC. a and b share a time; c is older.
	all, err := s.ListCards(ctx, CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	if got, want := cardIDs(all), []int64{ids[1], ids[0], ids[2]}; !slices.Equal(got, want) {
		t.Errorf("ListCards order = %v; want %v", got, want)
	}

	tests := []struct {
		name   string
		filter CardFilter
		want   int
	}{
		{"all", CardFilter{}, 3},
		{"by item", CardFilter{ItemID: itemID}, 2},
		{"by type", CardFilter{Type: "decision"}, 1},
		{"by namespace", CardFilter{Namespace: "work"}, 1},
		{"limit", CardFilter{Limit: 2}, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.ListCards(ctx, tc.filter)
			if err != nil {
				t.Fatalf("ListCards: %v", err)
			}
			if len(got) != tc.want {
				t.Errorf("len = %d; want %d", len(got), tc.want)
			}
		})
	}
}

// TestCardRejectsInvalid checks the validation rules of data-model.md.
//
// @created-by T009
// @spec FR-007
func TestCardRejectsInvalid(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	tests := []struct {
		name   string
		mutate func(*Card)
	}{
		{"importance zero", func(c *Card) { c.Importance = 0 }},
		{"importance five", func(c *Card) { c.Importance = 5 }},
		{"importance negative", func(c *Card) { c.Importance = -1 }},
		{"empty title", func(c *Card) { c.Title = "" }},
		{"empty summary", func(c *Card) { c.Summary = "" }},
		{"unknown type", func(c *Card) { c.Type = "Bogus Type" }},
		{"zero occurred_at", func(c *Card) { c.OccurredAt = time.Time{} }},
		{"negative seq", func(c *Card) { c.Seq = -1 }},
		{"zero item id", func(c *Card) { c.ItemID = 0 }},
	}
	for _, tc := range tests {
		t.Run("create "+tc.name, func(t *testing.T) {
			c := validCard(itemID)
			tc.mutate(&c)
			if _, err := s.CreateCard(ctx, c); !errors.Is(err, ErrInvalidCard) {
				t.Errorf("CreateCard error = %v; want ErrInvalidCard", err)
			}
		})
		t.Run("update "+tc.name, func(t *testing.T) {
			id, err := s.CreateCard(ctx, validCard(itemID))
			if err != nil {
				t.Fatalf("CreateCard: %v", err)
			}
			c := validCard(itemID)
			c.ID = id
			tc.mutate(&c)
			if err := s.UpdateCard(ctx, c); !errors.Is(err, ErrInvalidCard) {
				t.Errorf("UpdateCard error = %v; want ErrInvalidCard", err)
			}
			if err := s.DeleteCard(ctx, id); err != nil {
				t.Fatalf("DeleteCard cleanup: %v", err)
			}
		})
	}
}

// TestCardDuplicateItemSeq checks that (item_id, seq) is unique.
//
// @created-by T009
// @spec FR-007
func TestCardDuplicateItemSeq(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	if _, err := s.CreateCard(ctx, validCard(itemID)); err != nil {
		t.Fatalf("first CreateCard: %v", err)
	}
	_, err := s.CreateCard(ctx, validCard(itemID))
	if err == nil {
		t.Fatal("second CreateCard with the same (item_id, seq) returned nil error")
	}
	if !strings.Contains(err.Error(), "UNIQUE") {
		t.Errorf("second CreateCard error = %v; want a UNIQUE constraint error", err)
	}
}

// TestCardsReadOnly checks that card writes fail with ErrReadOnly in read-only mode.
//
// @spec FR-007
func TestCardsReadOnly(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	s.mode = ReadOnly

	if _, err := s.CreateCard(ctx, validCard(itemID)); !errors.Is(err, ErrReadOnly) {
		t.Errorf("CreateCard err = %v, want ErrReadOnly", err)
	}
	c := validCard(itemID)
	c.ID = 1
	if err := s.UpdateCard(ctx, c); !errors.Is(err, ErrReadOnly) {
		t.Errorf("UpdateCard err = %v, want ErrReadOnly", err)
	}
	if err := s.DeleteCard(ctx, 1); !errors.Is(err, ErrReadOnly) {
		t.Errorf("DeleteCard err = %v, want ErrReadOnly", err)
	}
}

// TestCardListTimeOrderMixedPrecision checks that cards in the same second sort by
// time when one time has a fraction and the other has none.
//
// @spec FR-007
func TestCardListTimeOrderMixedPrecision(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	whole := validCard(itemID)
	whole.Title = "Whole second"
	whole.OccurredAt = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	frac := validCard(itemID)
	frac.Seq, frac.Title = 1, "Half second later"
	frac.OccurredAt = whole.OccurredAt.Add(500 * time.Millisecond)

	// Insert the later card first, so id order is the opposite of time order.
	fracID, err := s.CreateCard(ctx, frac)
	if err != nil {
		t.Fatalf("CreateCard(frac): %v", err)
	}
	wholeID, err := s.CreateCard(ctx, whole)
	if err != nil {
		t.Fatalf("CreateCard(whole): %v", err)
	}

	got, err := s.ListCards(ctx, CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	if len(got) != 2 || got[0].ID != fracID || got[1].ID != wholeID {
		t.Fatalf("ListCards order = %v; want [%d %d]", cardIDs(got), fracID, wholeID)
	}
	if !got[0].OccurredAt.Equal(frac.OccurredAt) {
		t.Errorf("OccurredAt = %v; want %v", got[0].OccurredAt, frac.OccurredAt)
	}
}

// cardIDs returns the IDs of the cards in order.
func cardIDs(cards []Card) []int64 {
	ids := make([]int64, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	return ids
}

// ftsIntegrityCheck runs the FTS5 integrity check on cards_fts.
func ftsIntegrityCheck(ctx context.Context, t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO cards_fts(cards_fts) VALUES('integrity-check')`); err != nil {
		t.Errorf("cards_fts integrity-check: %v", err)
	}
}

// TestCardFTSFoldsYo checks that the store triggers fold ё/Ё to е/Е on insert,
// update and delete, and that the index stays consistent.
// Cyrillic on purpose: this feature is about Russian text.
//
// @spec FR-007
func TestCardFTSFoldsYo(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	c := validCard(itemID)
	c.Title = "Новая ёлка"
	c.Keywords = "Ёж, клён"
	id, err := s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	// Only indexed text is folded; the search layer folds the query text.
	for _, q := range []string{`"елка"`, `"еж"`, `"клен"`} {
		if got := ftsMatch(ctx, t, s, q); len(got) != 1 || got[0] != id {
			t.Errorf("MATCH %s after create = %v; want [%d]", q, got, id)
		}
	}

	c.ID = id
	c.Title = "Старая сосна"
	c.Keywords = "сосна"
	if err := s.UpdateCard(ctx, c); err != nil {
		t.Fatalf("UpdateCard: %v", err)
	}
	for _, q := range []string{`"елка"`, `"еж"`, `"клен"`} {
		if got := ftsMatch(ctx, t, s, q); len(got) != 0 {
			t.Errorf("MATCH %s after update = %v; want none", q, got)
		}
	}
	if got := ftsMatch(ctx, t, s, `"сосна"`); len(got) != 1 {
		t.Errorf("MATCH сосна after update = %v; want one hit", got)
	}

	// Put ё text back, then delete: the 'delete' row must match the indexed tokens.
	c.Title = "Ёлка снова"
	if err := s.UpdateCard(ctx, c); err != nil {
		t.Fatalf("UpdateCard(back): %v", err)
	}
	if err := s.DeleteCard(ctx, id); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	if got := ftsMatch(ctx, t, s, `"елка"`); len(got) != 0 {
		t.Errorf("MATCH елка after delete = %v; want none", got)
	}
	ftsIntegrityCheck(ctx, t, s)
}

// TestCardFTSFollowsUpdate checks that after an update the index finds the
// new title and no longer finds the old one.
//
// @created-by T009
// @spec FR-007
func TestCardFTSFollowsUpdate(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	c := validCard(itemID)
	c.Title = "Oldtitle marker"
	id, err := s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if got := ftsMatch(ctx, t, s, "Oldtitle"); len(got) != 1 || got[0] != id {
		t.Fatalf("MATCH Oldtitle after create = %v; want [%d]", got, id)
	}

	c.ID = id
	c.Title = "Newtitle marker"
	if err := s.UpdateCard(ctx, c); err != nil {
		t.Fatalf("UpdateCard: %v", err)
	}
	if got := ftsMatch(ctx, t, s, "Newtitle"); len(got) != 1 || got[0] != id {
		t.Errorf("MATCH Newtitle after update = %v; want [%d]", got, id)
	}
	if got := ftsMatch(ctx, t, s, "Oldtitle"); len(got) != 0 {
		t.Errorf("MATCH Oldtitle after update = %v; want none", got)
	}
}

// TestCardFTSFollowsDelete checks that a deleted card is not found by MATCH.
//
// @created-by T009
// @spec FR-007
func TestCardFTSFollowsDelete(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	c := validCard(itemID)
	c.Title = "Vanishing marker"
	id, err := s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if got := ftsMatch(ctx, t, s, "Vanishing"); len(got) != 1 {
		t.Fatalf("MATCH Vanishing after create = %v; want one hit", got)
	}
	if err := s.DeleteCard(ctx, id); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	if got := ftsMatch(ctx, t, s, "Vanishing"); len(got) != 0 {
		t.Errorf("MATCH Vanishing after delete = %v; want none", got)
	}
}

// TestCardOutcomeTypeAndImportanceFour checks that CreateCard accepts the card
// type outcome and importance 4, and rejects importance 0 and 5.
//
// @created-by T004
func TestCardOutcomeTypeAndImportanceFour(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	c := validCard(itemID)
	c.Type = "outcome"
	c.Importance = 4
	if _, err := s.CreateCard(ctx, c); err != nil {
		t.Fatalf("CreateCard outcome with importance 4: %v", err)
	}

	for _, imp := range []int{0, 5} {
		c := validCard(itemID)
		c.Seq = imp + 1
		c.Importance = imp
		_, err := s.CreateCard(ctx, c)
		if !errors.Is(err, ErrInvalidCard) {
			t.Errorf("importance %d: error = %v; want ErrInvalidCard", imp, err)
			continue
		}
		want := fmt.Sprintf("importance %d is not in 1..4", imp)
		if !strings.Contains(err.Error(), want) {
			t.Errorf("importance %d: error = %q; want it to contain %q", imp, err, want)
		}
	}
}

// TestValidCardTypeCustomIDs checks that ValidCardType accepts the built-in types,
// outcome and any id that matches ^[a-z][a-z0-9-]{1,39}$, and rejects the rest.
//
// @created-by T025
// @spec FR-017
func TestValidCardTypeCustomIDs(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{"built-in note", "note", true},
		{"built-in error_fix", "error_fix", true},
		{"built-in outcome", "outcome", true},
		{"built-in case", "case", true},
		{"custom incident", "incident", true},
		{"custom with digit and hyphen", "post-mortem-2", true},
		{"custom shortest", "ab", true},
		{"custom longest 40", "a" + strings.Repeat("b", 39), true},
		{"empty", "", false},
		{"upper case", "Incident", false},
		{"underscore not built-in", "post_mortem", false},
		{"too long 41", "a" + strings.Repeat("b", 40), false},
		{"single character", "a", false},
		{"starts with digit", "1incident", false},
		{"starts with hyphen", "-incident", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidCardType(tc.id); got != tc.want {
				t.Errorf("ValidCardType(%q) = %v; want %v", tc.id, got, tc.want)
			}
		})
	}
}

// TestCardCustomTypeStoredAndSearched checks that a card of the custom type
// incident is saved, found by FTS search and found by the type filter.
//
// @created-by T025
// @spec FR-017
func TestCardCustomTypeStoredAndSearched(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)

	c := validCard(itemID)
	c.Type = "incident"
	c.Title = "Zebrafish outage"
	id, err := s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard custom type incident: %v", err)
	}

	if got := ftsMatch(ctx, t, s, "zebrafish"); !slices.Equal(got, []int64{id}) {
		t.Errorf("FTS match = %v; want [%d]", got, id)
	}

	got, err := s.ListCards(ctx, CardFilter{Type: "incident"})
	if err != nil {
		t.Fatalf("ListCards by type: %v", err)
	}
	if want := []int64{id}; !slices.Equal(cardIDs(got), want) {
		t.Errorf("ListCards type=incident = %v; want %v", cardIDs(got), want)
	}
}
