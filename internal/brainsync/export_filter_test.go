package brainsync

import (
	"reflect"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// TestExportFilterZeroValueKeepsSnapshot checks that a zero filter (empty
// Projects, no limit) keeps the whole snapshot and drops nothing.
//
// @created-by T001
// @spec FR-003
func TestExportFilterZeroValueKeepsSnapshot(t *testing.T) {
	t.Parallel()

	snap := store.ExportSnapshot{
		Cards: []store.ExportCard{{}},
	}

	got, dropped := ExportFilter{}.apply(snap)

	if !reflect.DeepEqual(got, snap) {
		t.Errorf("snapshot changed by a zero filter: got %+v, want %+v", got, snap)
	}
	if dropped == nil {
		t.Fatal("dropped set is nil, want an empty non-nil set")
	}
	if len(dropped) != 0 {
		t.Errorf("dropped set = %v, want empty", dropped)
	}
}

// filterFixture builds a snapshot with three own cards (projects a and b, and
// no project), one project without cards in the list, and entities.
//
// @created-by T008
func filterFixture() store.ExportSnapshot {
	idA, idB := int64(1), int64(2)
	return store.ExportSnapshot{
		Cards: []store.ExportCard{
			{
				Card:      store.Card{ID: 10, UID: "uid-a", ProjectID: &idA},
				ProjectID: &idA,
				EntityIDs: []int64{100},
				Links: []store.ExportLink{
					{OtherID: 11, OtherUID: "uid-b", Relation: "related", Outgoing: true},
					{OtherID: 12, OtherUID: "uid-none", Relation: "related", Outgoing: true},
					{OtherID: 14, OtherUID: "uid-a2", Relation: "related", Outgoing: true},
					{OtherID: 13, OtherUID: "uid-foreign", OtherOrigin: "other", Relation: "related"},
				},
			},
			{
				Card:      store.Card{ID: 14, UID: "uid-a2", ProjectID: &idA},
				ProjectID: &idA,
			},
			{
				Card:      store.Card{ID: 11, UID: "uid-b", ProjectID: &idB},
				ProjectID: &idB,
				EntityIDs: []int64{101},
				Links:     []store.ExportLink{{OtherID: 10, OtherUID: "uid-a", Relation: "related"}},
			},
			{
				Card:      store.Card{ID: 12, UID: "uid-none"},
				EntityIDs: []int64{102},
			},
		},
		Entities: []store.Entity{
			{ID: 100, Kind: "tech", Name: "go"},
			{ID: 101, Kind: "tech", Name: "sql"},
			{ID: 102, Kind: "topic", Name: "ideas"},
		},
		Projects: []store.ExportProject{
			{ID: 1, Slug: "a", Name: "A"},
			{ID: 2, Slug: "b", Name: "B"},
			{ID: 3, Slug: "c", Name: "C"},
		},
	}
}

// cardUIDs returns the uids of the cards of a snapshot, in order.
//
// @created-by T008
func cardUIDs(snap store.ExportSnapshot) []string {
	out := []string{}
	for _, c := range snap.Cards {
		out = append(out, c.Card.UID)
	}
	return out
}

// TestExportFilterApply checks which cards, projects and entities stay and
// which uids are dropped (research R4).
//
// @created-by T008
// @spec FR-001, FR-002
func TestExportFilterApply(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		projects     []string
		wantCards    []string
		wantDropped  []string
		wantProjects []string
		wantEntities []int64
	}{
		{
			name:         "empty list keeps everything",
			projects:     nil,
			wantCards:    []string{"uid-a", "uid-a2", "uid-b", "uid-none"},
			wantDropped:  []string{},
			wantProjects: []string{"a", "b", "c"},
			wantEntities: []int64{100, 101, 102},
		},
		{
			name:         "one project keeps its cards only",
			projects:     []string{"a"},
			wantCards:    []string{"uid-a", "uid-a2"},
			wantDropped:  []string{"uid-b", "uid-none"},
			wantProjects: []string{"a"},
			wantEntities: []int64{100},
		},
		{
			name:         "listed project without cards is dropped",
			projects:     []string{"a", "c"},
			wantCards:    []string{"uid-a", "uid-a2"},
			wantDropped:  []string{"uid-b", "uid-none"},
			wantProjects: []string{"a"},
			wantEntities: []int64{100},
		},
		{
			name:         "uppercase slug is exact and keeps nothing",
			projects:     []string{"A"},
			wantCards:    []string{},
			wantDropped:  []string{"uid-a", "uid-a2", "uid-b", "uid-none"},
			wantProjects: []string{},
			wantEntities: []int64{},
		},
		{
			name:         "slug with a space is exact and keeps nothing",
			projects:     []string{" a"},
			wantCards:    []string{},
			wantDropped:  []string{"uid-a", "uid-a2", "uid-b", "uid-none"},
			wantProjects: []string{},
			wantEntities: []int64{},
		},
		{
			name:         "empty slug keeps no card, even without a project",
			projects:     []string{""},
			wantCards:    []string{},
			wantDropped:  []string{"uid-a", "uid-a2", "uid-b", "uid-none"},
			wantProjects: []string{},
			wantEntities: []int64{},
		},
		{
			name:         "unknown slug keeps nothing and is no error",
			projects:     []string{"zzz"},
			wantCards:    []string{},
			wantDropped:  []string{"uid-a", "uid-a2", "uid-b", "uid-none"},
			wantProjects: []string{},
			wantEntities: []int64{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, dropped := ExportFilter{Projects: tc.projects}.apply(filterFixture())

			if g := cardUIDs(got); !reflect.DeepEqual(g, tc.wantCards) {
				t.Errorf("kept cards = %v, want %v", g, tc.wantCards)
			}

			wantDropped := map[string]bool{}
			for _, uid := range tc.wantDropped {
				wantDropped[uid] = true
			}
			if !reflect.DeepEqual(dropped, wantDropped) {
				t.Errorf("dropped = %v, want %v", dropped, wantDropped)
			}

			slugs := []string{}
			for _, p := range got.Projects {
				slugs = append(slugs, p.Slug)
			}
			if !reflect.DeepEqual(slugs, tc.wantProjects) {
				t.Errorf("projects = %v, want %v", slugs, tc.wantProjects)
			}

			ids := []int64{}
			for _, e := range got.Entities {
				ids = append(ids, e.ID)
			}
			if !reflect.DeepEqual(ids, tc.wantEntities) {
				t.Errorf("entities = %v, want %v", ids, tc.wantEntities)
			}
		})
	}
}

// TestExportFilterApplyLinks checks the links of a kept card: a link to a
// dropped own card is removed; a link to a kept card or to a card that is not
// in the snapshot stays.
//
// @created-by T008
// @spec FR-001
func TestExportFilterApplyLinks(t *testing.T) {
	t.Parallel()

	got, _ := ExportFilter{Projects: []string{"a"}}.apply(filterFixture())

	if len(got.Cards) == 0 {
		t.Fatal("no card kept, want uid-a")
	}
	var kept *store.ExportCard
	for i := range got.Cards {
		if got.Cards[i].Card.UID == "uid-a" {
			kept = &got.Cards[i]
		}
	}
	if kept == nil {
		t.Fatal("card uid-a is not kept")
	}

	links := []string{}
	for _, l := range kept.Links {
		links = append(links, l.OtherUID)
	}
	want := []string{"uid-a2", "uid-foreign"}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("links of uid-a = %v, want %v (dropped own cards removed)", links, want)
	}
}

// TestExportFilterApplyDoesNotChangeInput checks that apply leaves the input
// snapshot unchanged.
//
// @created-by T008
// @spec FR-001
func TestExportFilterApplyDoesNotChangeInput(t *testing.T) {
	t.Parallel()

	snap := filterFixture()
	before := filterFixture()

	ExportFilter{Projects: []string{"a"}}.apply(snap)

	if !reflect.DeepEqual(snap, before) {
		t.Errorf("input snapshot changed: got %+v, want %+v", snap, before)
	}
}

// excludeFixture is filterFixture with source names: uid-a and uid-b come from
// the source "markdown:private", the other cards from "markdown:public".
//
// @created-by T002
func excludeFixture() store.ExportSnapshot {
	snap := filterFixture()
	for i := range snap.Cards {
		name := "markdown:public"
		if uid := snap.Cards[i].Card.UID; uid == "uid-a" || uid == "uid-b" {
			name = "markdown:private"
		}
		snap.Cards[i].Source = store.SourceRef{SourceName: name}
	}
	return snap
}

// TestExportFilterExcludeSources checks that cards of an excluded source are
// dropped with and without a project list, and that links, projects and
// entities follow the kept cards.
//
// @created-by T002
// @spec FR-003, FR-004
func TestExportFilterExcludeSources(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		filter       ExportFilter
		wantCards    []string
		wantDropped  []string
		wantProjects []string
		wantEntities []int64
	}{
		{
			name:         "empty project list still drops the source",
			filter:       ExportFilter{ExcludeSources: []string{"markdown:private"}},
			wantCards:    []string{"uid-a2", "uid-none"},
			wantDropped:  []string{"uid-a", "uid-b"},
			wantProjects: []string{"a"},
			wantEntities: []int64{102},
		},
		{
			name: "listed project does not save an excluded source",
			filter: ExportFilter{
				Projects:       []string{"a", "b"},
				ExcludeSources: []string{"markdown:private"},
			},
			wantCards:    []string{"uid-a2"},
			wantDropped:  []string{"uid-a", "uid-b", "uid-none"},
			wantProjects: []string{"a"},
			wantEntities: []int64{},
		},
		{
			name:         "source name is an exact match",
			filter:       ExportFilter{ExcludeSources: []string{"markdown:Private", "markdown:priv", "private"}},
			wantCards:    []string{"uid-a", "uid-a2", "uid-b", "uid-none"},
			wantDropped:  []string{},
			wantProjects: []string{"a", "b"},
			wantEntities: []int64{100, 101, 102},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, dropped := tc.filter.apply(excludeFixture())

			if g := cardUIDs(got); !reflect.DeepEqual(g, tc.wantCards) {
				t.Errorf("kept cards = %v, want %v", g, tc.wantCards)
			}
			wantDropped := map[string]bool{}
			for _, uid := range tc.wantDropped {
				wantDropped[uid] = true
			}
			if !reflect.DeepEqual(dropped, wantDropped) {
				t.Errorf("dropped = %v, want %v", dropped, wantDropped)
			}
			slugs := []string{}
			for _, p := range got.Projects {
				slugs = append(slugs, p.Slug)
			}
			if !reflect.DeepEqual(slugs, tc.wantProjects) {
				t.Errorf("projects = %v, want %v", slugs, tc.wantProjects)
			}
			ids := []int64{}
			for _, e := range got.Entities {
				ids = append(ids, e.ID)
			}
			if !reflect.DeepEqual(ids, tc.wantEntities) {
				t.Errorf("entities = %v, want %v", ids, tc.wantEntities)
			}
		})
	}
}

// TestExportFilterExcludeSourcesLinks checks that a kept card loses its link
// to a card of an excluded source.
//
// @created-by T002
// @spec FR-004
func TestExportFilterExcludeSourcesLinks(t *testing.T) {
	t.Parallel()

	snap := excludeFixture()
	// uid-a2 becomes the private card; uid-a keeps a link to it.
	for i := range snap.Cards {
		if snap.Cards[i].Card.UID == "uid-a2" {
			snap.Cards[i].Source = store.SourceRef{SourceName: "markdown:secret"}
		}
	}
	snap.Cards[0].Source = store.SourceRef{SourceName: "markdown:public"}

	got, _ := ExportFilter{ExcludeSources: []string{"markdown:secret"}}.apply(snap)

	var links []string
	for _, c := range got.Cards {
		if c.Card.UID == "uid-a" {
			for _, l := range c.Links {
				links = append(links, l.OtherUID)
			}
		}
	}
	want := []string{"uid-b", "uid-none", "uid-foreign"}
	if !reflect.DeepEqual(links, want) {
		t.Errorf("links of uid-a = %v, want %v (link to excluded card removed)", links, want)
	}
}
