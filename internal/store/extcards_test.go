package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// extCardIDs returns the card ids of an ExtCardPage result.
//
// @created-by T013
func extCardIDs(cards []ExtCard) []int64 {
	ids := make([]int64, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.CardID)
	}
	return ids
}

// seedExtCards stores n cards. Card i has updated_at hour i and occurred_at hour n-i, so the two
// orders are opposite. It returns the ids in creation order.
//
// @created-by T013
func seedExtCards(t *testing.T, s *Store, n int) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := range n {
		id := seedRouterCard(t, s, routerSeed{
			Name: fmt.Sprintf("x%d", i), UpdatedAt: fmt.Sprintf("2026-11-10T%02d:00:00.000Z", i+1),
		})
		setCardOccurredAt(t, s, id, fmt.Sprintf("2026-11-01T%02d:00:00.000Z", n-i))
		ids = append(ids, id)
	}
	return ids
}

// TestExtCardPageByUpdatedPages checks the (updated_at, id) order and the cursor over two pages.
//
// @created-by T013
// @spec FR-007
func TestExtCardPageByUpdatedPages(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	ids := seedExtCards(t, s, 5)

	first, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: ExtCardByUpdated, Limit: 3})
	if err != nil {
		t.Fatalf("ExtCardPage first: %v", err)
	}
	if got := extCardIDs(first); !slices.Equal(got, ids[:3]) {
		t.Fatalf("first page = %v, want %v", got, ids[:3])
	}
	last := first[len(first)-1]
	second, err := s.ExtCardPage(ctx, ExtCardPageQuery{
		Order: ExtCardByUpdated, After: ExtCardCursor{Time: last.UpdatedAt, ID: last.CardID}, Limit: 3,
	})
	if err != nil {
		t.Fatalf("ExtCardPage second: %v", err)
	}
	if got := extCardIDs(second); !slices.Equal(got, ids[3:]) {
		t.Errorf("second page = %v, want %v", got, ids[3:])
	}
	if first[0].ItemID == 0 || first[0].SourceKind == "" {
		t.Errorf("first card has no item id or source kind: %+v", first[0])
	}
}

// TestExtCardPageByOccurredPages checks the (occurred_at, id) order, the cursor over two pages and
// the inclusive (updated_at, id) limit.
//
// @created-by T013
// @spec FR-007
func TestExtCardPageByOccurredPages(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	ids := seedExtCards(t, s, 5)
	want := []int64{ids[4], ids[3], ids[2], ids[1], ids[0]} // occurred_at runs backwards

	first, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: ExtCardByOccurred, Limit: 2})
	if err != nil {
		t.Fatalf("ExtCardPage first: %v", err)
	}
	if got := extCardIDs(first); !slices.Equal(got, want[:2]) {
		t.Fatalf("first page = %v, want %v", got, want[:2])
	}
	last := first[len(first)-1]
	second, err := s.ExtCardPage(ctx, ExtCardPageQuery{
		Order: ExtCardByOccurred, After: ExtCardCursor{Time: last.OccurredAt, ID: last.CardID}, Limit: 10,
	})
	if err != nil {
		t.Fatalf("ExtCardPage second: %v", err)
	}
	if got := extCardIDs(second); !slices.Equal(got, want[2:]) {
		t.Errorf("second page = %v, want %v", got, want[2:])
	}

	// The limit is inclusive: the card with the limit position stays, later cards leave.
	limited, err := s.ExtCardPage(ctx, ExtCardPageQuery{
		Order: ExtCardByOccurred, UpTo: ExtCardCursor{Time: "2026-11-10T03:00:00.000Z", ID: ids[2]}, Limit: 10,
	})
	if err != nil {
		t.Fatalf("ExtCardPage limited: %v", err)
	}
	if got := extCardIDs(limited); !slices.Equal(got, []int64{ids[2], ids[1], ids[0]}) {
		t.Errorf("limited page = %v, want %v", got, []int64{ids[2], ids[1], ids[0]})
	}
}

// TestExtCardPageExcludeTypes checks that the excluded types leave the page in both orders.
//
// @created-by T013
// @spec FR-007
func TestExtCardPageExcludeTypes(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	note := seedRouterCard(t, s, routerSeed{Name: "n", Type: "note", UpdatedAt: "2026-11-10T01:00:00.000Z"})
	caseCard := seedRouterCard(t, s, routerSeed{Name: "c", Type: "case", UpdatedAt: "2026-11-10T02:00:00.000Z"})
	decision := seedRouterCard(t, s, routerSeed{Name: "d", Type: "decision", UpdatedAt: "2026-11-10T03:00:00.000Z"})

	for _, order := range []ExtCardOrder{ExtCardByUpdated, ExtCardByOccurred} {
		all, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: order, Limit: 10})
		if err != nil {
			t.Fatalf("order %d all: %v", order, err)
		}
		if len(all) != 3 {
			t.Errorf("order %d without exclusion has %d cards, want 3 (%v)", order, len(all), extCardIDs(all))
		}
		got, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: order, ExcludeTypes: []string{"case", "decision"}, Limit: 10})
		if err != nil {
			t.Fatalf("order %d excluded: %v", order, err)
		}
		if ids := extCardIDs(got); !slices.Equal(ids, []int64{note}) {
			t.Errorf("order %d excluded = %v, want %v (case %d, decision %d out)", order, ids, []int64{note}, caseCard, decision)
		}
	}
}

// TestExtCardPageLimitBounds checks that a limit outside 1..500 is an error and the bounds work.
//
// @created-by T013
// @spec FR-007
func TestExtCardPageLimitBounds(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedExtCards(t, s, 2)

	for _, limit := range []int{-1, 0, 501} {
		if _, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: ExtCardByUpdated, Limit: limit}); err == nil {
			t.Errorf("limit %d: no error", limit)
		}
	}
	for _, limit := range []int{1, 500} {
		if _, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: ExtCardByUpdated, Limit: limit}); err != nil {
			t.Errorf("limit %d: %v", limit, err)
		}
	}
	if _, err := s.ExtCardPage(ctx, ExtCardPageQuery{Order: ExtCardOrder(9), Limit: 1}); err == nil {
		t.Error("unknown order: no error")
	}
}

// TestExtCardsByIDsWithEntities checks the fields, the entities, the skip of an unknown id and the
// empty input.
//
// @created-by T013
// @spec FR-007
func TestExtCardsByIDsWithEntities(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	a := seedRouterCard(t, s, routerSeed{
		Name: "a", Project: "alpha", Path: "/p/a.md", UpdatedAt: "2026-11-10T01:00:00.000Z",
		Entities: map[string][]string{"tech": {"git", "go"}, "person": {"ann"}},
	})
	b := seedRouterCard(t, s, routerSeed{Name: "b", NoSegment: true, UpdatedAt: "2026-11-10T02:00:00.000Z"})
	setCardOccurredAt(t, s, a, "2026-11-01T05:00:00.000Z")
	setCardOccurredAt(t, s, b, "2026-11-01T04:00:00.000Z")

	got, err := s.ExtCardsByIDs(ctx, []int64{a, b, 99999})
	if err != nil {
		t.Fatalf("ExtCardsByIDs: %v", err)
	}
	if ids := extCardIDs(got); !slices.Equal(ids, []int64{b, a}) {
		t.Fatalf("ids = %v, want %v in (occurred_at, id) order, unknown id skipped", ids, []int64{b, a})
	}
	if got[0].SegmentID != 0 || got[0].SegmentText != "" || got[0].StartedAt != "" || got[0].CreatedAt == "" || got[0].Entities == nil {
		t.Errorf("card without segment = %+v", got[0])
	}
	ca := got[1]
	if ca.Project != "alpha" || ca.ItemPath != "/p/a.md" || ca.ItemID == 0 || ca.SegmentText != "Text of a" || ca.StartedAt == "" || ca.CreatedAt == "" {
		t.Errorf("card a = %+v", ca)
	}
	if !slices.Equal(ca.Entities["tech"], []string{"git", "go"}) || !slices.Equal(ca.Entities["person"], []string{"ann"}) {
		t.Errorf("entities of a = %v", ca.Entities)
	}
	none, err := s.ExtCardsByIDs(ctx, nil)
	if err != nil || len(none) != 0 {
		t.Errorf("empty ids = %v, %v; want no cards and no error", none, err)
	}
}

// TestCardScopesMissingIsPersonal checks the scope of a team card, a personal card and an id that
// does not exist.
//
// @created-by T013
// @spec FR-007
func TestCardScopesMissingIsPersonal(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	team := seedRouterCard(t, s, routerSeed{Name: "t", Scope: "team"})
	personal := seedRouterCard(t, s, routerSeed{Name: "p"})

	got, err := s.CardScopes(ctx, []int64{team, personal, 99999})
	if err != nil {
		t.Fatalf("CardScopes: %v", err)
	}
	want := map[int64]string{team: "team", personal: "personal", 99999: "personal"}
	if len(got) != len(want) {
		t.Fatalf("scopes = %v, want %v", got, want)
	}
	for id, scope := range want {
		if got[id] != scope {
			t.Errorf("scope of %d = %q, want %q", id, got[id], scope)
		}
	}
	empty, err := s.CardScopes(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Errorf("empty ids = %v, %v", empty, err)
	}
}

// TestExtCardsSegmentTextCut checks that segment text over 64 KiB is cut on a UTF-8 border.
//
// @created-by T013
// @spec FR-007
func TestExtCardsSegmentTextCut(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	// "a" then two-byte runes: the 65536-byte cut lands inside a rune.
	text := "a" + strings.Repeat("é", 40000)
	id := seedRouterCard(t, s, routerSeed{Name: "big", Text: text})

	got, err := s.ExtCardsByIDs(ctx, []int64{id})
	if err != nil || len(got) != 1 {
		t.Fatalf("ExtCardsByIDs = %v, %v", got, err)
	}
	cut := got[0].SegmentText
	if len(cut) > 64*1024 || len(cut) < 64*1024-4 {
		t.Errorf("cut length = %d, want just under %d", len(cut), 64*1024)
	}
	if !strings.HasPrefix(text, cut) || strings.ContainsRune(cut, '�') {
		t.Error("cut text is not a clean prefix of the segment text")
	}
}
