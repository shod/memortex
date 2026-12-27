package store

import (
	"errors"
	"testing"
)

// seedTwoCards creates two cards on the same item and returns their IDs.
//
// @created-by T035
func seedTwoCards(t *testing.T, s *Store, itemID int64) (int64, int64) {
	t.Helper()
	ctx := t.Context()
	a := validCard(itemID)
	b := validCard(itemID)
	b.Seq = 1
	b.Title = "Beta title"
	idA, err := s.CreateCard(ctx, a)
	if err != nil {
		t.Fatalf("CreateCard a: %v", err)
	}
	idB, err := s.CreateCard(ctx, b)
	if err != nil {
		t.Fatalf("CreateCard b: %v", err)
	}
	return idA, idB
}

// countRows runs a COUNT query and returns the number.
//
// @created-by T035
func countRows(t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// TestUpsertEntityDedupesByNormalizedName checks that case and surrounding
// spaces do not create a second entity and that the kind is part of the key.
//
// @created-by T035
// @spec FR-006
func TestUpsertEntityDedupesByNormalizedName(t *testing.T) {
	ctx := t.Context()
	s, _ := openCardsStore(t)

	id1, err := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "SQLite", DisplayName: "SQLite"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	id2, err := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "  sqlite \t", DisplayName: "sqlite"})
	if err != nil {
		t.Fatalf("UpsertEntity again: %v", err)
	}
	if id1 != id2 {
		t.Errorf("same (kind, normalized name) gave ids %d and %d, want equal", id1, id2)
	}
	id3, err := s.UpsertEntity(ctx, Entity{Kind: "topic", Name: "sqlite"})
	if err != nil {
		t.Fatalf("UpsertEntity other kind: %v", err)
	}
	if id3 == id1 {
		t.Error("different kind reused the entity id")
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM entities`); n != 2 {
		t.Errorf("entities rows = %d, want 2", n)
	}

	var name, display string
	if err := s.db.QueryRowContext(ctx,
		`SELECT name, display_name FROM entities WHERE id = ?`, id1).Scan(&name, &display); err != nil {
		t.Fatalf("read entity: %v", err)
	}
	if name != "sqlite" {
		t.Errorf("stored name = %q, want normalized %q", name, "sqlite")
	}
	if display != "SQLite" {
		t.Errorf("display_name = %q, want the first one %q kept", display, "SQLite")
	}
}

// TestUpsertEntityValidation checks the rejected entities.
//
// @created-by T035
// @spec FR-006
func TestUpsertEntityValidation(t *testing.T) {
	ctx := t.Context()
	s, _ := openCardsStore(t)

	for name, e := range map[string]Entity{
		"empty name":   {Kind: "tech", Name: "   "},
		"unknown kind": {Kind: "animal", Name: "cat"},
		"empty kind":   {Name: "cat"},
	} {
		if _, err := s.UpsertEntity(ctx, e); !errors.Is(err, ErrInvalidEntity) {
			t.Errorf("%s: err = %v, want ErrInvalidEntity", name, err)
		}
	}
}

// TestLinkAndListCardEntities checks that linking is idempotent and listing works.
//
// @created-by T035
// @spec FR-006
func TestLinkAndListCardEntities(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	cardA, cardB := seedTwoCards(t, s, itemID)

	fts, _ := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "FTS5", DisplayName: "FTS5"})
	bob, _ := s.UpsertEntity(ctx, Entity{Kind: "person", Name: "Bob", DisplayName: "Bob"})

	for i := 0; i < 2; i++ {
		if err := s.LinkCardEntity(ctx, cardA, fts); err != nil {
			t.Fatalf("LinkCardEntity #%d: %v", i, err)
		}
	}
	if err := s.LinkCardEntity(ctx, cardA, bob); err != nil {
		t.Fatalf("LinkCardEntity bob: %v", err)
	}

	got, err := s.ListCardEntities(ctx, cardA)
	if err != nil {
		t.Fatalf("ListCardEntities: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListCardEntities = %d entities, want 2: %+v", len(got), got)
	}
	byName := map[string]Entity{}
	for _, e := range got {
		byName[e.Name] = e
	}
	if e := byName["fts5"]; e.ID != fts || e.Kind != "tech" || e.DisplayName != "FTS5" {
		t.Errorf("fts5 entity = %+v", e)
	}
	if e := byName["bob"]; e.ID != bob || e.Kind != "person" {
		t.Errorf("bob entity = %+v", e)
	}

	none, err := s.ListCardEntities(ctx, cardB)
	if err != nil || len(none) != 0 {
		t.Errorf("ListCardEntities for a card without entities = %v, %v; want empty", none, err)
	}
}

// TestLinkCardEntityMissing checks ErrNotFound for an unknown card or entity.
//
// @created-by T035
// @spec FR-006
func TestLinkCardEntityMissing(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	card, _ := seedTwoCards(t, s, itemID)
	ent, _ := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "go"})

	if err := s.LinkCardEntity(ctx, 9999, ent); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing card: err = %v, want ErrNotFound", err)
	}
	if err := s.LinkCardEntity(ctx, card, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing entity: err = %v, want ErrNotFound", err)
	}
}

// TestUpsertAndListCardLinks checks each allowed relation, rejection of an
// unknown relation and of a self-link, and listing from both ends.
//
// @created-by T035
// @spec FR-006
func TestUpsertAndListCardLinks(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	cardA, cardB := seedTwoCards(t, s, itemID)

	for _, rel := range []string{"related", "supersedes", "fixes", "continues"} {
		l := CardLink{SrcCardID: cardA, DstCardID: cardB, Relation: rel, Weight: 0.5, Origin: "manual"}
		if err := s.UpsertCardLink(ctx, l); err != nil {
			t.Errorf("UpsertCardLink(%s): %v", rel, err)
		}
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardA, DstCardID: cardB, Relation: "blocks"}); !errors.Is(err, ErrInvalidCardLink) {
		t.Errorf("unknown relation: err = %v, want ErrInvalidCardLink", err)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardA, DstCardID: cardA, Relation: "related"}); !errors.Is(err, ErrInvalidCardLink) {
		t.Errorf("self-link: err = %v, want ErrInvalidCardLink", err)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardA, DstCardID: 9999, Relation: "related"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing card: err = %v, want ErrNotFound", err)
	}

	// Upsert on the same key updates weight and origin; empty fields use defaults.
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardA, DstCardID: cardB, Relation: "related", Weight: 0.9, Origin: "auto"}); err != nil {
		t.Fatalf("UpsertCardLink update: %v", err)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardB, DstCardID: cardA}); err != nil {
		t.Fatalf("UpsertCardLink defaults: %v", err)
	}

	fromA, err := s.ListCardLinks(ctx, cardA)
	if err != nil {
		t.Fatalf("ListCardLinks: %v", err)
	}
	if len(fromA) != 5 {
		t.Fatalf("ListCardLinks(a) = %d links, want 5 (4 outgoing + 1 incoming): %+v", len(fromA), fromA)
	}
	var updated, def *CardLink
	for i := range fromA {
		l := &fromA[i]
		if l.SrcCardID == cardA && l.Relation == "related" {
			updated = l
		}
		if l.SrcCardID == cardB {
			def = l
		}
	}
	if updated == nil || updated.Weight != 0.9 || updated.Origin != "auto" {
		t.Errorf("updated link = %+v, want weight 0.9 origin auto", updated)
	}
	if def == nil || def.Relation != "related" || def.Weight != 1.0 || def.Origin != "auto" {
		t.Errorf("default link = %+v, want related, weight 1, origin auto", def)
	}

	fromB, err := s.ListCardLinks(ctx, cardB)
	if err != nil || len(fromB) != 5 {
		t.Errorf("ListCardLinks(b) = %d, %v; want 5 (links are listed from both ends)", len(fromB), err)
	}
}

// TestDeleteCardCascadesGraph checks that deleting a card removes its entity
// links and card links, and keeps the entity and the other card.
//
// @created-by T035
// @spec FR-006
func TestDeleteCardCascadesGraph(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	cardA, cardB := seedTwoCards(t, s, itemID)
	ent, _ := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "go"})
	if err := s.LinkCardEntity(ctx, cardA, ent); err != nil {
		t.Fatalf("LinkCardEntity: %v", err)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardA, DstCardID: cardB, Relation: "fixes"}); err != nil {
		t.Fatalf("UpsertCardLink: %v", err)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardB, DstCardID: cardA, Relation: "related"}); err != nil {
		t.Fatalf("UpsertCardLink: %v", err)
	}

	if err := s.DeleteCard(ctx, cardA); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_entities`); n != 0 {
		t.Errorf("card_entities rows = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_links`); n != 0 {
		t.Errorf("card_links rows = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM entities`); n != 1 {
		t.Errorf("entities rows = %d, want 1 (entity is kept)", n)
	}
	if _, err := s.GetCard(ctx, cardB); err != nil {
		t.Errorf("other card lost: %v", err)
	}
}

// TestGraphWritesReadOnly checks ErrReadOnly on a read-only store.
//
// @created-by T035
// @spec FR-006
func TestGraphWritesReadOnly(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	cardA, cardB := seedTwoCards(t, s, itemID)
	ent, _ := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "go"})
	s.mode = ReadOnly

	if _, err := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "x"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("UpsertEntity: %v", err)
	}
	if err := s.LinkCardEntity(ctx, cardA, ent); !errors.Is(err, ErrReadOnly) {
		t.Errorf("LinkCardEntity: %v", err)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: cardA, DstCardID: cardB}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("UpsertCardLink: %v", err)
	}
	if _, err := s.ListCardEntities(ctx, cardA); err != nil {
		t.Errorf("ListCardEntities on read-only: %v", err)
	}
}
