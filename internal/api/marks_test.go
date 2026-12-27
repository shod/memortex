package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// marksAPIEnv holds cards linked by supersedes and conflicts links. old1 and
// old2 are superseded by fresh; fresh and clash conflict both ways; plain has
// no marks.
type marksAPIEnv struct {
	*readEnv
	old1, old2, fresh, clash, plain int64
}

// newMarksAPIEnv seeds the cards and the links.
//
// @created-by T021
func newMarksAPIEnv(t *testing.T) *marksAPIEnv {
	t.Helper()
	e := &marksAPIEnv{readEnv: newReadEnv(t)}
	mk := func(title string, day int) int64 {
		c := store.Card{
			Type: "decision", Title: title, Summary: "markapiword " + title,
			Importance: 2, OccurredAt: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC),
		}
		return e.seed(t, c, store.Item{}, "marks").ID
	}
	e.old1, e.old2 = mk("Use Postgres", 1), mk("Use MySQL", 2)
	e.fresh, e.clash, e.plain = mk("Use SQLite", 20), mk("Use Mongo", 21), mk("Use files", 10)
	link := func(src, dst int64, relation string) {
		t.Helper()
		if err := e.st.UpsertCardLink(t.Context(), store.CardLink{SrcCardID: src, DstCardID: dst, Relation: relation}); err != nil {
			t.Fatalf("UpsertCardLink %d->%d %s: %v", src, dst, relation, err)
		}
	}
	link(e.fresh, e.old1, "supersedes")
	link(e.fresh, e.old2, "supersedes")
	link(e.fresh, e.clash, "conflicts")
	link(e.clash, e.fresh, "conflicts")
	return e
}

// TestSearchHitsCarryMarks checks the marks in GET /search and that a hit
// without marks has no mark keys in the JSON (FR-009, FR-010).
//
// @created-by T021
// @spec FR-009
// @spec FR-010
func TestSearchHitsCarryMarks(t *testing.T) {
	e := newMarksAPIEnv(t)
	ans := e.search(t, "q=markapiword")
	byID := map[int64]apiproto.SearchHit{}
	for _, h := range ans.Hits {
		byID[h.ID] = h
	}
	if len(byID) != 5 {
		t.Fatalf("got %d hits, want 5", len(byID))
	}
	if got := byID[e.old1].SupersededBy; !slices.Equal(got, []int64{e.fresh}) {
		t.Errorf("old1 superseded_by = %v; want [%d]", got, e.fresh)
	}
	if got := byID[e.old2].SupersededBy; !slices.Equal(got, []int64{e.fresh}) {
		t.Errorf("old2 superseded_by = %v; want [%d]", got, e.fresh)
	}
	if got := byID[e.fresh]; len(got.SupersededBy) != 0 || !slices.Equal(got.ConflictsWith, []int64{e.clash}) {
		t.Errorf("fresh marks = %v / %v; want none / [%d]", got.SupersededBy, got.ConflictsWith, e.clash)
	}
	if got := byID[e.clash].ConflictsWith; !slices.Equal(got, []int64{e.fresh}) {
		t.Errorf("clash conflicts_with = %v; want [%d]", got, e.fresh)
	}
	if got := byID[e.plain]; got.SupersededBy != nil || got.ConflictsWith != nil {
		t.Errorf("plain hit has marks: %+v", got)
	}

	// A search that finds only the plain card has no mark keys at all.
	raw := e.get(t, "/search?q=files").Body.String()
	if strings.Contains(raw, "superseded_by") || strings.Contains(raw, "conflicts_with") {
		t.Errorf("answer without marks has mark keys: %s", raw)
	}
}

// TestCardCarriesMarks checks the marks in GET /cards/{id}.
//
// @created-by T021
// @spec FR-009
// @spec FR-010
func TestCardCarriesMarks(t *testing.T) {
	e := newMarksAPIEnv(t)
	card := func(id int64) apiproto.FullCard {
		t.Helper()
		rec := e.get(t, fmt.Sprintf("/cards/%d", id))
		if rec.Code != 200 {
			t.Fatalf("GET /cards/%d = %d", id, rec.Code)
		}
		return decodeJSON[apiproto.FullCard](t, rec)
	}
	if got := card(e.old1).SupersededBy; !slices.Equal(got, []int64{e.fresh}) {
		t.Errorf("old1 superseded_by = %v; want [%d]", got, e.fresh)
	}
	if got := card(e.fresh).ConflictsWith; !slices.Equal(got, []int64{e.clash}) {
		t.Errorf("fresh conflicts_with = %v; want [%d]", got, e.clash)
	}
	if got := card(e.plain); got.SupersededBy != nil || got.ConflictsWith != nil {
		t.Errorf("plain card has marks: %+v", got)
	}
	raw := e.get(t, fmt.Sprintf("/cards/%d", e.plain)).Body.String()
	if strings.Contains(raw, "superseded_by") || strings.Contains(raw, "conflicts_with") {
		t.Errorf("card without marks has mark keys: %s", raw)
	}
}
