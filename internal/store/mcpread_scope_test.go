package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// Scope values used by the scope read tests. An empty scope and "all" read both scopes.
const (
	mscAll      = "all"
	mscPersonal = "personal"
	mscTeam     = "team"
)

// mscScopes lists the scope arguments that the data reads take.
var mscScopes = []string{"", mscAll, mscPersonal, mscTeam}

// mscDay returns a UTC time on the given day of November 2026 at noon.
func mscDay(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC) }

// mscSeed is the shared fixture of the scope read tests. Each card has its own item.
//
// @created-by T007
type mscSeed struct {
	s        *Store
	sourceID int64
	n        int
}

// newMscSeed opens a store and adds one source.
//
// @created-by T007
func newMscSeed(t *testing.T) *mscSeed {
	t.Helper()
	s := openProjectsStore(t)
	sourceID, err := s.UpsertSource(t.Context(), Source{Kind: "manual", Name: "mcpread-scope", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	return &mscSeed{s: s, sourceID: sourceID}
}

// project returns the id of the project with the slug, creating it when needed.
//
// @created-by T007
func (f *mscSeed) project(t *testing.T, slug string) int64 {
	t.Helper()
	id, err := f.s.UpsertProject(t.Context(), Project{Slug: slug, Name: slug})
	if err != nil {
		t.Fatalf("UpsertProject %q: %v", slug, err)
	}
	return id
}

// card adds a card of the given type, project slug ("" for none) and scope. It returns the card id.
//
// @created-by T007
func (f *mscSeed) card(t *testing.T, title, typ, slug, scope string, at time.Time) int64 {
	t.Helper()
	ctx := t.Context()
	f.n++
	c := Card{
		Namespace: "personal", Type: typ, Title: title, Summary: title + " summary",
		AtomsJSON: "[]", Importance: 2, OccurredAt: at,
	}
	if slug != "" {
		pid := f.project(t, slug)
		c.ProjectID = &pid
	}
	itemID, err := f.s.CreateItem(ctx, Item{
		SourceID: f.sourceID, ExternalID: fmt.Sprintf("msc-%d", f.n), Kind: "note",
		ProjectID: c.ProjectID, OccurredAt: at,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	c.ItemID, c.Seq = itemID, 1
	id, err := f.s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard %q: %v", title, err)
	}
	if err := execSQL(ctx, f.s, `UPDATE cards SET scope = ? WHERE id = ?`, scope, id); err != nil {
		t.Fatalf("set scope of card %d: %v", id, err)
	}
	return id
}

// link adds a card link with the relation.
//
// @created-by T007
func (f *mscSeed) link(t *testing.T, src, dst int64, relation string, weight float64) {
	t.Helper()
	if err := execSQL(t.Context(), f.s,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight) VALUES (?, ?, ?, ?)`,
		src, dst, relation, weight); err != nil {
		t.Fatalf("link %d -> %d: %v", src, dst, err)
	}
}

// mscWant returns the ids that a read with the scope may return, from the ids of each scope.
//
// @created-by T007
func mscWant(scope string, personal, team []int64) []int64 {
	switch scope {
	case mscPersonal:
		return personal
	case mscTeam:
		return team
	}
	return slices.Concat(personal, team)
}

// mscSorted returns a sorted copy of ids.
//
// @created-by T007
func mscSorted(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}

// mscIDs returns the card ids of short card rows, sorted.
//
// @created-by T007
func mscIDs(rows []ShortCardRow) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return mscSorted(out)
}

// mscCheckIDs fails when got differs from want as a sorted id list.
//
// @created-by T007
func mscCheckIDs(t *testing.T, what, scope string, got, want []int64) {
	t.Helper()
	if !slices.Equal(mscSorted(got), mscSorted(want)) {
		t.Errorf("%s scope %q: ids = %v, want %v", what, scope, mscSorted(got), mscSorted(want))
	}
}

// TestScopeRecentCardsFiltersByScope checks that RecentCards returns only rows of the
// scope and that the limit counts only rows of the scope.
//
// @created-by T007
func TestScopeRecentCardsFiltersByScope(t *testing.T) {
	f := newMscSeed(t)
	// The three newest cards are team, so a limit applied before the filter would starve personal.
	p1 := f.card(t, "p1", "note", "alpha", mscPersonal, mscDay(1))
	p2 := f.card(t, "p2", "note", "alpha", mscPersonal, mscDay(2))
	t1 := f.card(t, "t1", "note", "alpha", mscTeam, mscDay(3))
	t2 := f.card(t, "t2", "note", "alpha", mscTeam, mscDay(4))
	t3 := f.card(t, "t3", "note", "alpha", mscTeam, mscDay(5))
	since := mscDay(1).Add(-time.Hour)

	for _, scope := range mscScopes {
		rows, err := f.s.RecentCards(t.Context(), "personal", scope, "", since, 100)
		if err != nil {
			t.Fatalf("RecentCards %q: %v", scope, err)
		}
		mscCheckIDs(t, "RecentCards", scope, mscIDs(rows), mscWant(scope, []int64{p1, p2}, []int64{t1, t2, t3}))
	}

	rows, err := f.s.RecentCards(t.Context(), "personal", mscPersonal, "", since, 2)
	if err != nil {
		t.Fatalf("RecentCards limit: %v", err)
	}
	mscCheckIDs(t, "RecentCards limit 2", mscPersonal, mscIDs(rows), []int64{p1, p2})

	rows, err = f.s.RecentCards(t.Context(), "personal", mscTeam, "alpha", since, 2)
	if err != nil {
		t.Fatalf("RecentCards project: %v", err)
	}
	mscCheckIDs(t, "RecentCards project limit 2", mscTeam, mscIDs(rows), []int64{t2, t3})
}

// TestScopeShortCardsByIDFiltersByScope checks that ShortCardsByID skips ids of
// cards outside the scope, like missing ids, and keeps the order of the ids.
//
// @created-by T007
func TestScopeShortCardsByIDFiltersByScope(t *testing.T) {
	f := newMscSeed(t)
	p1 := f.card(t, "p1", "note", "", mscPersonal, mscDay(1))
	t1 := f.card(t, "t1", "note", "", mscTeam, mscDay(2))
	p2 := f.card(t, "p2", "note", "", mscPersonal, mscDay(3))
	ids := []int64{p2, t1, p1}

	for _, scope := range mscScopes {
		rows, err := f.s.ShortCardsByID(t.Context(), scope, ids)
		if err != nil {
			t.Fatalf("ShortCardsByID %q: %v", scope, err)
		}
		var got, want []int64
		for _, r := range rows {
			got = append(got, r.ID)
		}
		for _, id := range ids {
			inTeam := id == t1
			if scope == "" || scope == mscAll || (scope == mscTeam) == inTeam {
				want = append(want, id)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("ShortCardsByID scope %q: ids = %v, want %v", scope, got, want)
		}
	}
}

// TestScopeCardDetailHidesOutsideCards checks that CardDetail returns ErrNotFound for a
// card outside the scope and drops related cards outside the scope; the related limit
// counts only cards of the scope.
//
// @created-by T007
func TestScopeCardDetailHidesOutsideCards(t *testing.T) {
	f := newMscSeed(t)
	team := f.card(t, "team main", "note", "", mscTeam, mscDay(1))
	tRel := f.card(t, "team related", "note", "", mscTeam, mscDay(2))
	pRel1 := f.card(t, "personal related 1", "note", "", mscPersonal, mscDay(3))
	pRel2 := f.card(t, "personal related 2", "note", "", mscPersonal, mscDay(4))
	personal := f.card(t, "personal main", "note", "", mscPersonal, mscDay(5))
	// The personal links have the best weight, so a limit applied before the filter would starve the team.
	f.link(t, team, pRel1, "related", 0.9)
	f.link(t, pRel2, team, "related", 0.8)
	f.link(t, team, tRel, "related", 0.1)

	for _, scope := range mscScopes {
		d, err := f.s.CardDetail(t.Context(), scope, team, 10)
		if scope == mscPersonal {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("CardDetail team card, scope personal: err = %v, want ErrNotFound", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("CardDetail %q: %v", scope, err)
		}
		want := []int64{tRel}
		if scope != mscTeam {
			want = []int64{tRel, pRel1, pRel2}
		}
		mscCheckIDs(t, "CardDetail related", scope, mscIDs(d.Related), want)
	}

	d, err := f.s.CardDetail(t.Context(), mscTeam, team, 1)
	if err != nil {
		t.Fatalf("CardDetail limit: %v", err)
	}
	mscCheckIDs(t, "CardDetail related limit 1", mscTeam, mscIDs(d.Related), []int64{tRel})

	if _, err := f.s.CardDetail(t.Context(), mscTeam, personal, 10); !errors.Is(err, ErrNotFound) {
		t.Errorf("CardDetail personal card, scope team: err = %v, want ErrNotFound", err)
	}
}

// TestScopeLinkMarksHideOutsideCards checks that superseded_by and conflict marks that
// point to cards outside the scope are left out.
//
// @created-by T007
func TestScopeLinkMarksHideOutsideCards(t *testing.T) {
	f := newMscSeed(t)
	old := f.card(t, "old", "decision", "", mscTeam, mscDay(1))
	newTeam := f.card(t, "new team", "decision", "", mscTeam, mscDay(2))
	newPersonal := f.card(t, "new personal", "decision", "", mscPersonal, mscDay(3))
	conflictTeam := f.card(t, "conflict team", "decision", "", mscTeam, mscDay(4))
	conflictPersonal := f.card(t, "conflict personal", "decision", "", mscPersonal, mscDay(5))
	// "supersedes": src supersedes dst; the mark sits on dst. "conflicts": the mark sits on src.
	f.link(t, newTeam, old, "supersedes", 1)
	f.link(t, newPersonal, old, "supersedes", 1)
	f.link(t, old, conflictTeam, "conflicts", 1)
	f.link(t, old, conflictPersonal, "conflicts", 1)

	for _, scope := range mscScopes {
		marks, err := f.s.LinkMarks(t.Context(), scope, []int64{old})
		if err != nil {
			t.Fatalf("LinkMarks %q: %v", scope, err)
		}
		m := marks[old]
		mscCheckIDs(t, "SupersededBy", scope, m.SupersededBy,
			mscWant(scope, []int64{newPersonal}, []int64{newTeam}))
		mscCheckIDs(t, "ConflictsWith", scope, m.ConflictsWith,
			mscWant(scope, []int64{conflictPersonal}, []int64{conflictTeam}))
	}
}

// TestScopeActiveProjectsFiltersByScope checks that ActiveProjects counts and lists only
// cards of the scope, drops a project with no card in the scope, and that the project
// limit counts only projects of the scope.
//
// @created-by T007
func TestScopeActiveProjectsFiltersByScope(t *testing.T) {
	f := newMscSeed(t)
	// "teamonly" is the newest project, so a project limit applied before the filter would starve the others.
	mixedP := f.card(t, "mixed personal", "note", "mixed", mscPersonal, mscDay(1))
	mixedT := f.card(t, "mixed team", "note", "mixed", mscTeam, mscDay(2))
	persOnly := f.card(t, "personal only", "note", "persononly", mscPersonal, mscDay(3))
	teamOnly := f.card(t, "team only", "note", "teamonly", mscTeam, mscDay(4))
	since := mscDay(1).Add(-time.Hour)

	type proj struct {
		cards int
		ids   []int64
	}
	both := map[string]proj{
		"mixed": {2, mscSorted([]int64{mixedP, mixedT})}, "persononly": {1, []int64{persOnly}}, "teamonly": {1, []int64{teamOnly}},
	}
	wantBy := map[string]map[string]proj{
		"":          both,
		mscAll:      both,
		mscPersonal: {"mixed": {1, []int64{mixedP}}, "persononly": {1, []int64{persOnly}}},
		mscTeam:     {"mixed": {1, []int64{mixedT}}, "teamonly": {1, []int64{teamOnly}}},
	}
	for _, scope := range mscScopes {
		aps, err := f.s.ActiveProjects(t.Context(), "personal", scope, since, 10, 10)
		if err != nil {
			t.Fatalf("ActiveProjects %q: %v", scope, err)
		}
		got := map[string]proj{}
		for _, ap := range aps {
			got[ap.Slug] = proj{ap.Cards, mscIDs(ap.Latest)}
		}
		want := wantBy[scope]
		if len(got) != len(want) {
			t.Errorf("ActiveProjects scope %q: projects = %v, want %v", scope, got, want)
			continue
		}
		for slug, w := range want {
			if g, ok := got[slug]; !ok || g.cards != w.cards || !slices.Equal(g.ids, w.ids) {
				t.Errorf("ActiveProjects scope %q project %q = %+v, want %+v", scope, slug, g, w)
			}
		}
	}

	aps, err := f.s.ActiveProjects(t.Context(), "personal", mscPersonal, since, 1, 10)
	if err != nil {
		t.Fatalf("ActiveProjects limit: %v", err)
	}
	if len(aps) != 1 || aps[0].Slug != "persononly" {
		t.Errorf("ActiveProjects personal max 1 = %+v, want one project persononly", aps)
	}
}

// TestScopeProjectLookupNotFound checks that ProjectBySlugFold and ProjectSummary treat
// a project with no card in the scope as not found, and that the summary lists only cards
// of the scope.
//
// @created-by T007
func TestScopeProjectLookupNotFound(t *testing.T) {
	f := newMscSeed(t)
	now := mscDay(20)
	f.card(t, "team only", "decision", "teamproj", mscTeam, mscDay(10))
	mixedP := f.card(t, "mixed personal", "decision", "mixed", mscPersonal, mscDay(11))
	mixedT := f.card(t, "mixed team", "decision", "mixed", mscTeam, mscDay(12))
	mixedID := f.project(t, "mixed")
	teamProjID := f.project(t, "teamproj")

	if _, err := f.s.ProjectBySlugFold(t.Context(), mscPersonal, "TeamProj"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ProjectBySlugFold teamproj, scope personal: err = %v, want ErrNotFound", err)
	}
	if _, err := f.s.ProjectSummary(t.Context(), "personal", mscPersonal, teamProjID, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("ProjectSummary teamproj, scope personal: err = %v, want ErrNotFound", err)
	}
	for _, scope := range []string{"", mscAll, mscTeam} {
		if _, err := f.s.ProjectBySlugFold(t.Context(), scope, "TeamProj"); err != nil {
			t.Errorf("ProjectBySlugFold teamproj, scope %q: %v", scope, err)
		}
	}

	for _, scope := range mscScopes {
		p, err := f.s.ProjectBySlugFold(t.Context(), scope, "MIXED")
		if err != nil || p.ID != mixedID {
			t.Fatalf("ProjectBySlugFold mixed, scope %q = %+v, %v", scope, p, err)
		}
		sum, err := f.s.ProjectSummary(t.Context(), "personal", scope, mixedID, now)
		if err != nil {
			t.Fatalf("ProjectSummary %q: %v", scope, err)
		}
		want := mscWant(scope, []int64{mixedP}, []int64{mixedT})
		if sum.Cards != len(want) {
			t.Errorf("ProjectSummary scope %q: Cards = %d, want %d", scope, sum.Cards, len(want))
		}
		mscCheckIDs(t, "ProjectSummary agreements", scope, mscIDs(sum.Agreements), want)
		mscCheckIDs(t, "ProjectSummary latest work", scope, mscIDs(sum.LatestWork), want)
	}
}

// TestScopeDecisionRowsFiltersByScope checks that DecisionRows returns only rows of the
// scope, from decision cards and from decision atoms, and that the limit counts only
// rows of the scope.
//
// @created-by T007
func TestScopeDecisionRowsFiltersByScope(t *testing.T) {
	f := newMscSeed(t)
	pid := f.project(t, "proj")
	p1 := f.card(t, "personal decision 1", "decision", "proj", mscPersonal, mscDay(1))
	p2 := f.card(t, "personal decision 2", "decision", "proj", mscPersonal, mscDay(2))
	t1 := f.card(t, "team decision 1", "decision", "proj", mscTeam, mscDay(3))
	t2 := f.card(t, "team decision 2", "decision", "proj", mscTeam, mscDay(4))
	// A note with a decision atom gives a row too; its scope is the scope of the card.
	pAtom := f.card(t, "personal note", "note", "proj", mscPersonal, mscDay(5))
	tAtom := f.card(t, "team note", "note", "proj", mscTeam, mscDay(6))
	for _, id := range []int64{pAtom, tAtom} {
		if err := execSQL(t.Context(), f.s,
			`UPDATE cards SET atoms_json = ? WHERE id = ?`, `[{"type":"decision","text":"use sqlite"}]`, id); err != nil {
			t.Fatalf("set atoms of card %d: %v", id, err)
		}
	}

	ids := func(rows []DecisionRow) []int64 {
		out := make([]int64, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return out
	}
	for _, scope := range mscScopes {
		rows, err := f.s.DecisionRows(t.Context(), "personal", scope, pid, 100)
		if err != nil {
			t.Fatalf("DecisionRows %q: %v", scope, err)
		}
		mscCheckIDs(t, "DecisionRows", scope, ids(rows),
			mscWant(scope, []int64{p1, p2, pAtom}, []int64{t1, t2, tAtom}))
	}

	// The newest rows are team; with limit 2 the personal read must still give two rows.
	rows, err := f.s.DecisionRows(t.Context(), "personal", mscPersonal, pid, 2)
	if err != nil {
		t.Fatalf("DecisionRows limit: %v", err)
	}
	mscCheckIDs(t, "DecisionRows limit 2", mscPersonal, ids(rows), []int64{p2, pAtom})
}

// TestListProjectsInScope checks that a scoped project list holds only the projects with at
// least one card in the scope, and that an empty scope and "all" list every project.
//
// @created-by T012
// @spec FR-016
func TestListProjectsInScope(t *testing.T) {
	f := newMscSeed(t)
	f.card(t, "team card", "note", "alpha", mscTeam, mscDay(10))
	f.card(t, "personal card", "note", "beta", mscPersonal, mscDay(11))
	f.card(t, "team of mixed", "note", "gamma", mscTeam, mscDay(12))
	f.card(t, "personal of mixed", "note", "gamma", mscPersonal, mscDay(13))
	f.project(t, "empty") // a project with no card is in no scope
	want := map[string][]string{
		"":          {"alpha", "beta", "empty", "gamma"},
		mscAll:      {"alpha", "beta", "empty", "gamma"},
		mscTeam:     {"alpha", "gamma"},
		mscPersonal: {"beta", "gamma"},
	}
	for scope, slugs := range want {
		got, err := f.s.ListProjectsInScope(t.Context(), scope)
		if err != nil {
			t.Fatalf("ListProjectsInScope(%q): %v", scope, err)
		}
		var have []string
		for _, p := range got {
			have = append(have, p.Slug)
		}
		if !slices.Equal(have, slugs) {
			t.Errorf("ListProjectsInScope(%q) = %v; want %v", scope, have, slugs)
		}
	}
}
