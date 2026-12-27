package store

import (
	"slices"
	"testing"
)

// linkMarksSeed inserts one card link row directly.
//
// @created-by T006
func linkMarksSeed(t *testing.T, s *Store, src, dst int64, relation string) {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(),
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
		 VALUES (?, ?, ?, 1.0, 'auto')`, src, dst, relation); err != nil {
		t.Fatalf("insert link %d->%d %s: %v", src, dst, relation, err)
	}
}

// TestLinkMarksSupersededAndConflicts checks both mark kinds, ordering and absence.
//
// @created-by T006
func TestLinkMarksSupersededAndConflicts(t *testing.T) {
	g := newCDSeed(t)
	a := g.card("a", "sa", g.projectID, 1)
	b := g.card("b", "sb", g.projectID, 2)
	c := g.card("c", "sc", g.projectID, 3)
	d := g.card("d", "sd", g.projectID, 4)
	e := g.card("e", "se", g.projectID, 5)
	free := g.card("free", "sf", g.projectID, 6)

	// b and c supersede a (insert high id first to check sorting).
	linkMarksSeed(t, g.s, c.ID, a.ID, "supersedes")
	linkMarksSeed(t, g.s, b.ID, a.ID, "supersedes")
	// d and e conflict, stored both ways.
	linkMarksSeed(t, g.s, d.ID, e.ID, "conflicts")
	linkMarksSeed(t, g.s, e.ID, d.ID, "conflicts")
	// related is ignored.
	linkMarksSeed(t, g.s, free.ID, a.ID, "related")

	got, err := g.s.LinkMarks(t.Context(), "", []int64{e.ID, d.ID, a.ID, b.ID, free.ID})
	if err != nil {
		t.Fatalf("LinkMarks: %v", err)
	}
	if want := []int64{b.ID, c.ID}; !slices.Equal(got[a.ID].SupersededBy, want) {
		t.Errorf("SupersededBy(a) = %v, want %v", got[a.ID].SupersededBy, want)
	}
	if len(got[a.ID].ConflictsWith) != 0 {
		t.Errorf("ConflictsWith(a) = %v, want none", got[a.ID].ConflictsWith)
	}
	if want := []int64{e.ID}; !slices.Equal(got[d.ID].ConflictsWith, want) {
		t.Errorf("ConflictsWith(d) = %v, want %v", got[d.ID].ConflictsWith, want)
	}
	if want := []int64{d.ID}; !slices.Equal(got[e.ID].ConflictsWith, want) {
		t.Errorf("ConflictsWith(e) = %v, want %v", got[e.ID].ConflictsWith, want)
	}
	// b supersedes a, but b itself has no marks; free has only a related link.
	for _, id := range []int64{b.ID, free.ID} {
		if _, ok := got[id]; ok {
			t.Errorf("card %d should be absent, got %+v", id, got[id])
		}
	}
	if len(got) != 3 {
		t.Errorf("len(got) = %d, want 3: %+v", len(got), got)
	}
}

// TestLinkMarksOnlyRequestedIDs checks that cards outside ids get no entry.
//
// @created-by T006
func TestLinkMarksOnlyRequestedIDs(t *testing.T) {
	g := newCDSeed(t)
	a := g.card("a", "sa", g.projectID, 1)
	b := g.card("b", "sb", g.projectID, 2)
	linkMarksSeed(t, g.s, b.ID, a.ID, "supersedes")

	got, err := g.s.LinkMarks(t.Context(), "", []int64{b.ID})
	if err != nil {
		t.Fatalf("LinkMarks: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("got %+v, want empty", got)
	}
}

// TestLinkMarksEmptyIDs checks that empty input gives an empty map and no error.
//
// @created-by T006
func TestLinkMarksEmptyIDs(t *testing.T) {
	g := newCDSeed(t)
	got, err := g.s.LinkMarks(t.Context(), "", nil)
	if err != nil {
		t.Fatalf("LinkMarks: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("got %v, want empty non-nil map", got)
	}
}
