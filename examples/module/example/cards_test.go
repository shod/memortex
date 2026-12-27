package example_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// startCards starts a daemon with the example module and a probe that gives the test the
// ext.Daemon view of the module.
func startCards(t *testing.T) (*exttest.Kit, ext.Daemon) {
	t.Helper()
	probe := &jobProbe{}
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New(), probe}})
	box := probe.daemon.Load()
	if box == nil {
		t.Fatal("the probe module got no daemon view")
	}
	return kit, box.d
}

// updatedOrder returns the ids of the cards in (updated_at, id) order, read from the database.
func updatedOrder(t *testing.T, kit *exttest.Kit) []int64 {
	t.Helper()
	var ids []int64
	for _, row := range kit.Query(`SELECT id FROM cards ORDER BY updated_at, id`) {
		id, ok := row[0].(int64)
		if !ok {
			t.Fatalf("card id has type %T", row[0])
		}
		ids = append(ids, id)
	}
	return ids
}

// TestCardsPageByUpdatedAcrossTwoPages checks that d.Cards().Page with ByUpdated returns the
// seeded cards in (updated_at, id) order, and that the cursor of page one starts page two.
//
// @created-by T026
// @spec FR-008
func TestCardsPageByUpdatedAcrossTwoPages(t *testing.T) {
	kit, d := startCards(t)
	seeds := make([]exttest.SeedCard, 5)
	for i := range seeds {
		seeds[i] = exttest.SeedCard{Title: fmt.Sprintf("card %d", i), Project: "alpha"}
	}
	kit.SeedCards(seeds...)
	want := updatedOrder(t, kit)

	first, err := d.Cards().Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 3})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(first) != 3 {
		t.Fatalf("page 1 has %d cards, want 3", len(first))
	}
	last := first[len(first)-1]
	second, err := d.Cards().Page(t.Context(), ext.CardPageQuery{
		Order: ext.ByUpdated, Limit: 3, After: ext.CardCursor{Time: last.UpdatedAt, ID: last.ID},
	})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	var got []int64
	for _, c := range append(slices.Clone(first), second...) {
		got = append(got, c.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("card ids over two pages = %v, want %v", got, want)
	}
	if len(second) != 2 || first[0].Project != "alpha" || first[0].UpdatedAt.IsZero() || first[0].CreatedAt.IsZero() {
		t.Fatalf("page 2 has %d cards, first card = %+v; want 2 cards and a full mapping", len(second), first[0])
	}
}

// TestCardsByIDsReturnsEntities checks that d.Cards().ByIDs returns the entities of each card.
//
// @created-by T026
// @spec FR-008
func TestCardsByIDsReturnsEntities(t *testing.T) {
	kit, d := startCards(t)
	ids := kit.SeedCards(
		exttest.SeedCard{Title: "one", Entities: map[string][]string{"tech": {"go", "sqlite"}, "person": {"anna"}}},
		exttest.SeedCard{Title: "two", Entities: map[string][]string{"topic": {"search"}}},
	)

	cards, err := d.Cards().ByIDs(t.Context(), ids)
	if err != nil {
		t.Fatalf("ByIDs: %v", err)
	}
	byID := map[int64]ext.Card{}
	for _, c := range cards {
		byID[c.ID] = c
	}
	if len(byID) != 2 {
		t.Fatalf("ByIDs returned %d cards, want 2", len(byID))
	}
	if got := byID[ids[0]].Entities; !slices.Equal(got["tech"], []string{"go", "sqlite"}) || !slices.Equal(got["person"], []string{"anna"}) {
		t.Fatalf("entities of card one = %v", got)
	}
	if got := byID[ids[1]].Entities; !slices.Equal(got["topic"], []string{"search"}) || len(got) != 1 {
		t.Fatalf("entities of card two = %v", got)
	}
}

// TestScopeOfCardsFailsClosed checks that d.Scope().OfCards returns personal for an id that does
// not exist, and the stored scope for a card that exists.
//
// @created-by T026
// @spec FR-008
func TestScopeOfCardsFailsClosed(t *testing.T) {
	kit, d := startCards(t)
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	const missing = int64(987654)

	got, err := d.Scope().OfCards(t.Context(), []int64{ids[0], missing})
	if err != nil {
		t.Fatalf("OfCards: %v", err)
	}
	if got[missing] != "personal" {
		t.Fatalf("scope of a missing card = %q, want personal", got[missing])
	}
	if got[ids[0]] != "personal" {
		t.Fatalf("scope of a new card = %q, want personal", got[ids[0]])
	}
}

// TestCardsReadInToolAndCommand checks that a tool and a command read the same cards through
// the read-only path, and that the module SQL join of example_notes with ext_cards returns
// the project slug.
//
// @created-by T026
// @spec FR-008
func TestCardsReadInToolAndCommand(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(
		exttest.SeedCard{Title: "first", Project: "alpha", Entities: map[string][]string{"tech": {"go"}}},
		exttest.SeedCard{Title: "second", Project: "beta"},
	)
	if ans := kit.CallTool("example_add", map[string]any{"card_id": ids[1], "text": "a note"}); ans.IsError {
		t.Fatalf("example_add: %s", ans.Text)
	}

	ans := kit.CallTool("example_cards", map[string]any{"limit": 10})
	if ans.IsError {
		t.Fatalf("example_cards: %s", ans.Text)
	}
	var out struct {
		Cards []struct {
			ID       int64               `json:"id"`
			Project  string              `json:"project"`
			Entities map[string][]string `json:"entities"`
		} `json:"cards"`
		Notes []struct {
			CardID  int64  `json:"card_id"`
			Project string `json:"project"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(ans.Text), &out); err != nil {
		t.Fatalf("answer %q: %v", ans.Text, err)
	}
	if len(out.Cards) != 2 || out.Cards[0].ID != ids[0] || out.Cards[0].Project != "alpha" ||
		!slices.Equal(out.Cards[0].Entities["tech"], []string{"go"}) {
		t.Fatalf("tool cards = %+v, want the two seeded cards in order", out.Cards)
	}
	if len(out.Notes) != 1 || out.Notes[0].CardID != ids[1] || out.Notes[0].Project != "beta" {
		t.Fatalf("tool notes = %+v, want one note with project beta", out.Notes)
	}

	res := kit.CLI("example", "cards", "--limit", "10")
	if res.Code != ext.ExitOK {
		t.Fatalf("example cards exit code = %d, stderr: %s", res.Code, res.Stderr)
	}
	for i, project := range []string{"alpha", "beta"} {
		row := strconv.FormatInt(ids[i], 10) + "\t" + project + "\t"
		if !strings.Contains(res.Stdout, row) {
			t.Fatalf("example cards stdout = %q, want a row with %q", res.Stdout, row)
		}
	}
	if res := kit.CLI("example", "cards", "--limit", "0"); res.Code != ext.ExitUsage {
		t.Fatalf("example cards --limit 0 exit code = %d, want %d", res.Code, ext.ExitUsage)
	}
}

// TestCardsPageKeepsOrderWithMovedClock checks that the order does not depend on the fake clock.
//
// @created-by T026
func TestCardsPageKeepsOrderWithMovedClock(t *testing.T) {
	kit, d := startCards(t)
	ids := kit.SeedCards(exttest.SeedCard{Title: "a"}, exttest.SeedCard{Title: "b"})
	kit.Clock().Advance(time.Hour)

	page, err := d.Cards().Page(t.Context(), ext.CardPageQuery{Order: ext.ByUpdated, Limit: 10})
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if len(page) != 2 || page[0].ID != ids[0] || page[1].ID != ids[1] {
		t.Fatalf("page = %+v, want cards %v in order", page, ids)
	}
}

// TestCardsToolFailsClosedUnderTeamCeiling checks that example_cards under a client profile with
// the ceiling team lists no personal card and no note of a personal card, while a call without
// a profile lists both. The core card reader and the SQL of the notes both apply the scope.
//
// @created-by T026
// @spec FR-012
// @spec FR-025
func TestCardsToolFailsClosedUnderTeamCeiling(t *testing.T) {
	m := example.New()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{m}, Config: teamCeilingConfig})
	personal := kit.SeedCards(exttest.SeedCard{Title: "personal card", Project: "alpha"})[0]
	d := example.DaemonOf(m)
	if d == nil {
		t.Fatal("the module got no daemon view")
	}
	var teamID int64
	err := d.Write(t.Context(), func(tx ext.Tx) error {
		ids, err := tx.UpsertDerivedCard(t.Context(), ext.DerivedCard{
			Kind: "example", ExternalID: "team-card", Title: "team card", Summary: "shared",
			OccurredAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Scope: "team",
		})
		if err != nil {
			return err
		}
		teamID = ids.CardID
		return nil
	})
	if err != nil {
		t.Fatalf("seed the team card: %v", err)
	}
	for _, id := range []int64{personal, teamID} {
		if ans := kit.CallTool("example_add", map[string]any{"card_id": id, "text": "note"}); ans.IsError {
			t.Fatalf("example_add %d: %s", id, ans.Text)
		}
	}

	type answer struct {
		Cards []struct {
			ID int64 `json:"id"`
		} `json:"cards"`
		Notes []struct {
			CardID int64 `json:"card_id"`
		} `json:"notes"`
	}
	call := func(opts ...exttest.CallOption) answer {
		ans := kit.CallTool("example_cards", nil, opts...)
		if ans.IsError {
			t.Fatalf("example_cards: %s", ans.Text)
		}
		var out answer
		if err := json.Unmarshal([]byte(ans.Text), &out); err != nil {
			t.Fatalf("example_cards answer %q: %v", ans.Text, err)
		}
		return out
	}

	got := call(exttest.WithProfile("team_only"))
	if len(got.Cards) != 1 || got.Cards[0].ID != teamID {
		t.Fatalf("cards under the team ceiling = %+v, want only card %d", got.Cards, teamID)
	}
	if len(got.Notes) != 1 || got.Notes[0].CardID != teamID {
		t.Fatalf("notes under the team ceiling = %+v, want only the note of card %d", got.Notes, teamID)
	}
	all := call()
	if len(all.Cards) != 2 || len(all.Notes) != 2 {
		t.Fatalf("cards without a profile = %+v, want both cards and both notes", all)
	}
}
