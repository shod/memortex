package storetest

import (
	"slices"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// TestSeedCardsCreatesCards checks that seeded cards can be read back.
//
// @created-by T013
func TestSeedCardsCreatesCards(t *testing.T) {
	ctx := t.Context()
	s := New(t)

	cards := []store.Card{
		{Type: "note", Title: "First", Summary: "first summary", Importance: 1},
		{Type: "decision", Title: "Second", Summary: "second summary", Importance: 2},
		{Type: "howto", Title: "Third", Summary: "third summary", Importance: 3},
	}
	seeded := SeedCards(t, s, cards, "", "scribe", "scribe")
	if len(seeded) != len(cards) {
		t.Fatalf("seeded %d cards, want %d", len(seeded), len(cards))
	}

	items := map[int64]bool{}
	for i, c := range seeded {
		if c.ID <= 0 || c.ItemID <= 0 {
			t.Fatalf("card %d has no IDs: %+v", i, c)
		}
		items[c.ItemID] = true
		got, err := s.GetCard(ctx, c.ID)
		if err != nil {
			t.Fatalf("GetCard(%d): %v", c.ID, err)
		}
		if got.Title != cards[i].Title || got.ItemID != c.ItemID || got.Namespace != "personal" {
			t.Errorf("card %d mismatch: %+v", i, got)
		}
	}
	if len(items) != len(cards) {
		t.Errorf("items = %d, want one per card (%d)", len(items), len(cards))
	}

	if seeded[0].ProjectID != nil {
		t.Error("first card must have no project")
	}
	proj, err := s.GetProjectBySlug(ctx, "scribe")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	for _, c := range seeded[1:] {
		if c.ProjectID == nil || *c.ProjectID != proj.ID {
			t.Errorf("card %q project = %v, want %d", c.Title, c.ProjectID, proj.ID)
		}
	}
	projects, err := s.ListProjects(ctx)
	if err != nil || len(projects) != 1 {
		t.Errorf("ListProjects = %v, %v; want exactly one project", projects, err)
	}

	listed, err := s.ListCards(ctx, store.CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	if len(listed) != len(cards) {
		t.Errorf("ListCards = %d cards, want %d", len(listed), len(cards))
	}
}

// TestSeedProjectSpread checks the counts and that the newest page holds only p01..p04.
//
// @created-by T001
func TestSeedProjectSpread(t *testing.T) {
	ctx := t.Context()
	s := New(t)

	all, newest := SeedProjectSpread(t, s)
	if len(all) != 12 || len(newest) != 4 {
		t.Fatalf("got %d all, %d newest slugs; want 12 and 4", len(all), len(newest))
	}
	if !slices.IsSorted(all) {
		t.Errorf("all slugs are not sorted: %v", all)
	}

	projects, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 13 {
		t.Errorf("projects = %d, want 13 (12 with cards + empty)", len(projects))
	}
	cards, err := s.ListCards(ctx, store.CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	perProject := map[string]int{}
	for _, c := range cards {
		for _, p := range projects {
			if c.ProjectID != nil && *c.ProjectID == p.ID {
				perProject[p.Slug]++
			}
		}
	}
	if perProject["empty"] != 0 || len(perProject) != 12 {
		t.Errorf("cards per project = %v; want 12 projects and none for empty", perProject)
	}
	for _, slug := range all[4:] {
		if n := perProject[slug]; n < 1 || n > 3 {
			t.Errorf("%s has %d cards, want 1..3", slug, n)
		}
	}

	page, _, err := s.CardPage(ctx, store.CardPageQuery{Limit: 100})
	if err != nil {
		t.Fatalf("CardPage: %v", err)
	}
	if len(page) != 100 {
		t.Fatalf("page = %d cards, want 100", len(page))
	}
	seen := map[string]bool{}
	for _, r := range page {
		seen[r.Project] = true
	}
	got := make([]string, 0, len(seen))
	for slug := range seen {
		got = append(got, slug)
	}
	slices.Sort(got)
	if !slices.Equal(got, newest) {
		t.Errorf("projects on the newest page = %v, want %v", got, newest)
	}
}
