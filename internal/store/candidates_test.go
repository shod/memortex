package store

import (
	"slices"
	"testing"
	"time"
)

// candidateFixture seeds cards that all match "zebra" and returns their IDs by key.
//
// @created-by T027
func candidateFixture(t *testing.T) (*Store, map[string]int64) {
	t.Helper()
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	alpha, err := s.UpsertProject(ctx, Project{Slug: "alpha", Name: "Alpha"})
	if err != nil {
		t.Fatalf("UpsertProject alpha: %v", err)
	}
	beta, err := s.UpsertProject(ctx, Project{Slug: "beta", Name: "Beta"})
	if err != nil {
		t.Fatalf("UpsertProject beta: %v", err)
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 10, 0, 0, 0, time.UTC) }
	specs := []struct {
		key, typ string
		project  *int64
		at       time.Time
	}{
		{"a-note-mar", "note", &alpha, day(time.March, 10)},
		{"a-fix-jan", "error_fix", &alpha, day(time.January, 10)},
		{"b-note-mar", "note", &beta, day(time.March, 20)},
		{"b-fix-jan", "error_fix", &beta, day(time.January, 20)},
		{"none-note-mar", "note", nil, day(time.March, 25)},
	}
	ids := make(map[string]int64)
	for i, sp := range specs {
		c := validCard(itemID)
		c.Seq, c.Type, c.ProjectID, c.OccurredAt = i, sp.typ, sp.project, sp.at
		c.Title, c.Summary = "zebra "+sp.key, "about a zebra"
		id, err := s.CreateCard(ctx, c)
		if err != nil {
			t.Fatalf("CreateCard %s: %v", sp.key, err)
		}
		ids[sp.key] = id
	}
	return s, ids
}

// candidateKeys returns the sorted fixture keys of the found candidates.
//
// @created-by T027
func candidateKeys(ids map[string]int64, got []Candidate) []string {
	byID := make(map[int64]string, len(ids))
	for k, id := range ids {
		byID[id] = k
	}
	keys := make([]string, 0, len(got))
	for _, c := range got {
		keys = append(keys, byID[c.CardID])
	}
	slices.Sort(keys)
	return keys
}

// TestSearchCandidatesFilters checks each filter alone and combined with AND.
//
// @created-by T027
// @spec FR-009, FR-010
func TestSearchCandidatesFilters(t *testing.T) {
	s, ids := candidateFixture(t)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 10, 0, 0, 0, time.UTC) }
	tests := []struct {
		name string
		q    CandidateQuery
		want []string
	}{
		{"no filter", CandidateQuery{}, []string{"a-fix-jan", "a-note-mar", "b-fix-jan", "b-note-mar", "none-note-mar"}},
		{"project", CandidateQuery{ProjectSlug: "alpha"}, []string{"a-fix-jan", "a-note-mar"}},
		{"unknown project", CandidateQuery{ProjectSlug: "nope"}, []string{}},
		{"type", CandidateQuery{CardType: "error_fix"}, []string{"a-fix-jan", "b-fix-jan"}},
		{"from", CandidateQuery{From: day(time.March, 20)}, []string{"b-note-mar", "none-note-mar"}},
		{"to", CandidateQuery{To: day(time.January, 10)}, []string{"a-fix-jan"}},
		{"period inclusive", CandidateQuery{From: day(time.March, 10), To: day(time.March, 20)}, []string{"a-note-mar", "b-note-mar"}},
		{"from after to", CandidateQuery{From: day(time.March, 31), To: day(time.March, 1)}, []string{}},
		{"project and type", CandidateQuery{ProjectSlug: "beta", CardType: "note"}, []string{"b-note-mar"}},
		{"all filters", CandidateQuery{
			ProjectSlug: "alpha", CardType: "note",
			From: day(time.March, 1), To: day(time.March, 31),
		}, []string{"a-note-mar"}},
		{"disjoint filters", CandidateQuery{ProjectSlug: "alpha", CardType: "error_fix", From: day(time.March, 1)}, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := tc.q
			q.Match, q.Limit = "zebra", 50
			got, err := s.SearchCandidates(t.Context(), q)
			if err != nil {
				t.Fatalf("SearchCandidates: %v", err)
			}
			if keys := candidateKeys(ids, got); !slices.Equal(keys, tc.want) {
				t.Errorf("got %v, want %v", keys, tc.want)
			}
		})
	}
}

// TestSearchCandidatesFilterBeforeLimit checks that filters apply before LIMIT: a small
// limit still returns the matching cards, not the best cards that the filter then drops.
//
// @created-by T027
// @spec FR-009, FR-010
func TestSearchCandidatesFilterBeforeLimit(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	proj, err := s.UpsertProject(ctx, Project{Slug: "target", Name: "Target"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	// Three strong cards without the project; one weak card in the project.
	for i := 0; i < 3; i++ {
		c := validCard(itemID)
		c.Seq, c.Title, c.Summary, c.OccurredAt = i, "zebra zebra zebra", "zebra zebra", at
		if _, err := s.CreateCard(ctx, c); err != nil {
			t.Fatalf("CreateCard strong: %v", err)
		}
	}
	weak := validCard(itemID)
	weak.Seq, weak.Title, weak.Summary, weak.OccurredAt, weak.ProjectID = 3, "zebra", "other words here", at, &proj
	weakID, err := s.CreateCard(ctx, weak)
	if err != nil {
		t.Fatalf("CreateCard weak: %v", err)
	}

	got, err := s.SearchCandidates(ctx, CandidateQuery{Match: "zebra", Limit: 2, ProjectSlug: "target"})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(got) != 1 || got[0].CardID != weakID {
		t.Fatalf("got %+v, want only the weak card %d", got, weakID)
	}
}

// TestSearchCandidatesTypesAndExcludeProject checks the Types and ExcludeProject filters.
//
// @created-by T006
// @spec FR-009, FR-010
func TestSearchCandidatesTypesAndExcludeProject(t *testing.T) {
	ctx := t.Context()
	s, itemID := openCardsStore(t)
	stargazer, err := s.UpsertProject(ctx, Project{Slug: "stargazer", Name: "Stargazer"})
	if err != nil {
		t.Fatalf("UpsertProject stargazer: %v", err)
	}
	other, err := s.UpsertProject(ctx, Project{Slug: "other", Name: "Other"})
	if err != nil {
		t.Fatalf("UpsertProject other: %v", err)
	}
	specs := []struct {
		key, typ string
		project  *int64
	}{
		{"h-task", "task", &stargazer},
		{"h-note", "note", &stargazer},
		{"o-task", "task", &other},
		{"o-decision", "decision", &other},
		{"o-note", "note", &other},
		{"n-fix", "error_fix", nil},
	}
	ids := make(map[string]int64)
	for i, sp := range specs {
		c := validCard(itemID)
		c.Seq, c.Type, c.ProjectID = i, sp.typ, sp.project
		c.Title, c.Summary = "zebra "+sp.key, "about a zebra"
		id, err := s.CreateCard(ctx, c)
		if err != nil {
			t.Fatalf("CreateCard %s: %v", sp.key, err)
		}
		ids[sp.key] = id
	}

	tests := []struct {
		name string
		q    CandidateQuery
		want []string
	}{
		{"types", CandidateQuery{Types: []string{"task", "decision"}}, []string{"h-task", "o-decision", "o-task"}},
		{"exclude project other case", CandidateQuery{ExcludeProject: "Stargazer"}, []string{"n-fix", "o-decision", "o-note", "o-task"}},
		{"exclude unknown project", CandidateQuery{ExcludeProject: "nope"}, []string{"h-note", "h-task", "n-fix", "o-decision", "o-note", "o-task"}},
		{"old CardType still works", CandidateQuery{CardType: "note"}, []string{"h-note", "o-note"}},
		{"types and CardType intersect", CandidateQuery{Types: []string{"task", "note"}, CardType: "task"}, []string{"h-task", "o-task"}},
		{"types and CardType disjoint", CandidateQuery{Types: []string{"decision"}, CardType: "task"}, []string{}},
		{"types and exclude project", CandidateQuery{Types: []string{"task"}, ExcludeProject: "stargazer"}, []string{"o-task"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			q := tc.q
			q.Match, q.Limit = "zebra", 50
			got, err := s.SearchCandidates(ctx, q)
			if err != nil {
				t.Fatalf("SearchCandidates: %v", err)
			}
			if keys := candidateKeys(ids, got); !slices.Equal(keys, tc.want) {
				t.Errorf("got %v, want %v", keys, tc.want)
			}
		})
	}
}

// TestSearchCandidatesFeedbackCounts checks that the candidates carry the counters of
// card_feedback_counts, and 0 for a card without a row.
//
// @created-by T034
// @spec FR-009
func TestSearchCandidatesFeedbackCounts(t *testing.T) {
	s, ids := candidateFixture(t)
	ctx := t.Context()
	for key, counts := range map[string][2]int{"a-note-mar": {3, 1}, "b-note-mar": {0, 2}} {
		card, err := s.GetCard(ctx, ids[key])
		if err != nil {
			t.Fatalf("GetCard %s: %v", key, err)
		}
		feedbackCountsSeed(t, s, card.UID, counts[0], counts[1])
	}
	got, err := s.SearchCandidates(ctx, CandidateQuery{Match: "zebra", Namespace: "personal", Limit: 50})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	want := map[string][2]int{"a-note-mar": {3, 1}, "b-note-mar": {0, 2}}
	if len(got) != len(ids) {
		t.Fatalf("got %d candidates, want %d", len(got), len(ids))
	}
	for key, id := range ids {
		for _, c := range got {
			if c.CardID != id {
				continue
			}
			if have := [2]int{c.Useful, c.Wrong}; have != want[key] {
				t.Errorf("%s: useful/wrong = %v, want %v", key, have, want[key])
			}
		}
	}
}

// TestSearchCandidatesScope checks the scope filter: "" and "all" keep every card, "personal"
// and "team" keep only cards of that scope, and the filter applies before LIMIT.
//
// @created-by T021
// @spec FR-023
func TestSearchCandidatesScope(t *testing.T) {
	s, ids := candidateFixture(t)
	for _, key := range []string{"a-fix-jan", "b-note-mar"} {
		if _, err := s.db.ExecContext(t.Context(), `UPDATE cards SET scope = 'team' WHERE id = ?`, ids[key]); err != nil {
			t.Fatalf("set scope of %s: %v", key, err)
		}
	}
	every := []string{"a-fix-jan", "a-note-mar", "b-fix-jan", "b-note-mar", "none-note-mar"}
	tests := []struct {
		scope string
		limit int
		want  []string
	}{
		{"", 50, every},
		{"all", 50, every},
		{"team", 50, []string{"a-fix-jan", "b-note-mar"}},
		{"personal", 50, []string{"a-note-mar", "b-fix-jan", "none-note-mar"}},
		{"team", 2, []string{"a-fix-jan", "b-note-mar"}},
	}
	for _, tc := range tests {
		t.Run(tc.scope, func(t *testing.T) {
			got, err := s.SearchCandidates(t.Context(), CandidateQuery{Match: "zebra", Limit: tc.limit, Scope: tc.scope})
			if err != nil {
				t.Fatalf("SearchCandidates: %v", err)
			}
			if keys := candidateKeys(ids, got); !slices.Equal(keys, tc.want) {
				t.Errorf("got %v, want %v", keys, tc.want)
			}
		})
	}
}
