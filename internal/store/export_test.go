package store_test

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// seedExport fills a store with the fixture of the export tests: 3 cards
// (the first two in project "scribe"), entities "go" (cards 1 and 2) and "sqlite"
// (card 2), an entity "orphan" and a project "empty" without cards, and the links
// 1 -> 2 related and 3 -> 1 fixes.
func seedExport(t testing.TB, s *store.Store) []store.Card {
	t.Helper()
	ctx := t.Context()
	cards := seedCards(t, s, []store.Card{
		mcpCard("first", day(1)), mcpCard("second", day(2)), mcpCard("third", day(3)),
	}, "scribe", "scribe", "")

	ids := map[string]int64{}
	for _, e := range []store.Entity{
		{Kind: "tech", Name: "go", DisplayName: "Go"},
		{Kind: "tech", Name: "sqlite", DisplayName: "SQLite"},
		{Kind: "topic", Name: "orphan", DisplayName: "Orphan"},
	} {
		id, err := s.UpsertEntity(ctx, e)
		if err != nil {
			t.Fatalf("UpsertEntity: %v", err)
		}
		ids[e.Name] = id
	}
	// Link the sqlite entity first so the test shows that EntityIDs are sorted.
	for _, p := range [][2]int64{
		{cards[1].ID, ids["sqlite"]}, {cards[1].ID, ids["go"]}, {cards[0].ID, ids["go"]},
	} {
		if err := s.LinkCardEntity(ctx, p[0], p[1]); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	if _, err := s.UpsertProject(ctx, store.Project{Slug: "empty", Name: "empty"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	for _, l := range []store.CardLink{
		{SrcCardID: cards[0].ID, DstCardID: cards[1].ID, Relation: "related"},
		{SrcCardID: cards[2].ID, DstCardID: cards[0].ID, Relation: "fixes"},
	} {
		if err := s.UpsertCardLink(t.Context(), l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	return cards
}

// findExportCard returns the snapshot card with the given ID.
func findExportCard(t testing.TB, snap store.ExportSnapshot, id int64) store.ExportCard {
	t.Helper()
	for _, c := range snap.Cards {
		if c.Card.ID == id {
			return c
		}
	}
	t.Fatalf("card %d is not in the snapshot", id)
	return store.ExportCard{}
}

// TestExportSnapshot checks cards, projects, entities, links and sources.
//
// @created-by T002
// @spec FR-001
func TestExportSnapshot(t *testing.T) {
	s := newStore(t)
	cards := seedExport(t, s)

	snap, err := s.ExportSnapshot(t.Context())
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	checkExportSnapshot(t, snap, cards)
}

// checkExportSnapshot asserts the content of the snapshot built by seedExport.
func checkExportSnapshot(t *testing.T, snap store.ExportSnapshot, cards []store.Card) {
	t.Helper()
	if len(snap.Cards) != 3 {
		t.Fatalf("got %d cards, want 3", len(snap.Cards))
	}

	c1 := findExportCard(t, snap, cards[0].ID)
	c2 := findExportCard(t, snap, cards[1].ID)
	c3 := findExportCard(t, snap, cards[2].ID)

	t.Run("project id", func(t *testing.T) {
		if c1.ProjectID == nil || c2.ProjectID == nil || *c1.ProjectID != *c2.ProjectID {
			t.Errorf("cards 1 and 2 project ids: %v, %v; want the same non-nil id", c1.ProjectID, c2.ProjectID)
		}
		if c3.ProjectID != nil {
			t.Errorf("card 3 ProjectID = %d, want nil", *c3.ProjectID)
		}
	})

	t.Run("entity ids sorted", func(t *testing.T) {
		if len(c2.EntityIDs) != 2 || !slices.IsSorted(c2.EntityIDs) {
			t.Errorf("card 2 EntityIDs = %v, want 2 sorted ids", c2.EntityIDs)
		}
		if len(c1.EntityIDs) != 1 || len(c3.EntityIDs) != 0 {
			t.Errorf("EntityIDs card 1 = %v, card 3 = %v; want 1 and 0 ids", c1.EntityIDs, c3.EntityIDs)
		}
	})

	t.Run("links both directions", func(t *testing.T) {
		want1 := []store.ExportLink{
			{
				OtherID: cards[1].ID, OtherUID: cards[1].UID, OtherOrigin: cards[1].Origin,
				Relation: "related", Outgoing: true,
			},
			{
				OtherID: cards[2].ID, OtherUID: cards[2].UID, OtherOrigin: cards[2].Origin,
				Relation: "fixes", Outgoing: false,
			},
		}
		if !slices.Equal(c1.Links, want1) {
			t.Errorf("card 1 Links = %+v, want %+v", c1.Links, want1)
		}
		want2 := []store.ExportLink{{
			OtherID: cards[0].ID, OtherUID: cards[0].UID, OtherOrigin: cards[0].Origin,
			Relation: "related", Outgoing: false,
		}}
		if !slices.Equal(c2.Links, want2) {
			t.Errorf("card 2 Links = %+v, want %+v", c2.Links, want2)
		}
		want3 := []store.ExportLink{{
			OtherID: cards[0].ID, OtherUID: cards[0].UID, OtherOrigin: cards[0].Origin,
			Relation: "fixes", Outgoing: true,
		}}
		if !slices.Equal(c3.Links, want3) {
			t.Errorf("card 3 Links = %+v, want %+v", c3.Links, want3)
		}
	})

	t.Run("source", func(t *testing.T) {
		for i, c := range []store.ExportCard{c1, c2, c3} {
			if c.Source.SourceName != "mcpread-seed" || c.Source.RecordKind != "note" || c.Source.RecordID == "" {
				t.Errorf("card %d Source = %+v, want name mcpread-seed, kind note, non-empty record id", i+1, c.Source)
			}
		}
	})

	t.Run("entities with a card only", func(t *testing.T) {
		got := map[string]bool{}
		for _, e := range snap.Entities {
			got[e.Name] = true
		}
		if len(snap.Entities) != 2 || !got["go"] || !got["sqlite"] || got["orphan"] {
			t.Errorf("Entities = %+v, want go and sqlite only", snap.Entities)
		}
	})

	t.Run("projects with a card only", func(t *testing.T) {
		if len(snap.Projects) != 1 || snap.Projects[0].Slug != "scribe" {
			t.Fatalf("Projects = %+v, want only scribe", snap.Projects)
		}
		if c1.ProjectID == nil || snap.Projects[0].ID != *c1.ProjectID {
			t.Errorf("project id %d does not match card project id %v", snap.Projects[0].ID, c1.ProjectID)
		}
	})
}

// TestExportSnapshotReadOnly checks that the snapshot works on a ReadOnly store.
//
// @created-by T002
// @spec FR-001
func TestExportSnapshotReadOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	cards := seedExport(t, rw)
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := store.Open(ctx, path, store.ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	snap, err := ro.ExportSnapshot(ctx)
	if err != nil {
		t.Fatalf("ExportSnapshot on ReadOnly store: %v", err)
	}
	checkExportSnapshot(t, snap, cards)
}

// foreignOrigin is the instance id of a second instance in the OwnOnly tests.
const foreignOrigin = "01J0000000000000000000FRGN"

// ownOnlyFixture is the content of the store that seedOwnOnly builds.
type ownOnlyFixture struct {
	ownA, ownB, foreign store.Card
}

// seedOwnOnly fills a store with two own cards (project "scribe", entity "go" on
// the first one), one foreign card (project "foreignproj", entities "go" and
// "foreignonly") and the links ownA -> ownB (manual, related), ownB -> ownA
// (auto, fixes), ownA -> foreign (manual, continues) and foreign -> ownB
// (manual, related).
func seedOwnOnly(t testing.TB, s *store.Store) ownOnlyFixture {
	t.Helper()
	ctx := t.Context()
	foreign := mcpCard("foreign", day(3))
	foreign.UID, foreign.Origin = "01J000000000000000FOREIGN01", foreignOrigin
	cards := seedCards(t, s, []store.Card{mcpCard("own a", day(1)), mcpCard("own b", day(2)), foreign},
		"scribe", "scribe", "foreignproj")
	fx := ownOnlyFixture{ownA: cards[0], ownB: cards[1], foreign: cards[2]}

	ids := map[string]int64{}
	for _, e := range []store.Entity{
		{Kind: "tech", Name: "go", DisplayName: "Go"},
		{Kind: "tech", Name: "foreignonly", DisplayName: "Foreign only"},
	} {
		id, err := s.UpsertEntity(ctx, e)
		if err != nil {
			t.Fatalf("UpsertEntity: %v", err)
		}
		ids[e.Name] = id
	}
	for _, p := range [][2]int64{
		{fx.ownA.ID, ids["go"]}, {fx.foreign.ID, ids["go"]}, {fx.foreign.ID, ids["foreignonly"]},
	} {
		if err := s.LinkCardEntity(ctx, p[0], p[1]); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	for _, l := range []store.CardLink{
		{SrcCardID: fx.ownA.ID, DstCardID: fx.ownB.ID, Relation: "related", Origin: "manual"},
		{SrcCardID: fx.ownB.ID, DstCardID: fx.ownA.ID, Relation: "fixes", Origin: "auto"},
		{SrcCardID: fx.ownA.ID, DstCardID: fx.foreign.ID, Relation: "continues", Origin: "manual"},
		{SrcCardID: fx.foreign.ID, DstCardID: fx.ownB.ID, Relation: "related", Origin: "manual"},
	} {
		// The guard refuses manual links that touch a foreign card, so seed with SQL.
		store.SeedCardLink(ctx, t, s, l)
	}
	return fx
}

// TestExportSnapshotOwnOnlyCards checks that only the cards of the own instance are
// in Cards, and that each one carries its UID and Origin.
//
// @created-by T019
// @spec FR-005
func TestExportSnapshotOwnOnlyCards(t *testing.T) {
	s := newStore(t)
	fx := seedOwnOnly(t, s)

	snap, err := s.ExportSnapshot(t.Context(), store.ExportOptions{OwnOnly: true})
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	if len(snap.Cards) != 2 {
		t.Fatalf("got %d cards, want 2 (own only)", len(snap.Cards))
	}
	for _, want := range []store.Card{fx.ownA, fx.ownB} {
		got := findExportCard(t, snap, want.ID).Card
		if got.UID == "" || got.UID != want.UID {
			t.Errorf("card %d UID = %q, want %q", want.ID, got.UID, want.UID)
		}
		if got.Origin != storetest.InstanceID {
			t.Errorf("card %d Origin = %q, want own instance %q", want.ID, got.Origin, storetest.InstanceID)
		}
	}
	for _, c := range snap.Cards {
		if c.Card.ID == fx.foreign.ID || c.Card.Origin == foreignOrigin {
			t.Errorf("foreign card %d is in the own-only snapshot", c.Card.ID)
		}
	}
}

// TestExportSnapshotZeroOptionsKeepsAllCards checks that the zero options, and no
// options, still read every card, own and foreign.
//
// @created-by T019
func TestExportSnapshotZeroOptionsKeepsAllCards(t *testing.T) {
	s := newStore(t)
	fx := seedOwnOnly(t, s)

	calls := map[string]func() (store.ExportSnapshot, error){
		"no options":   func() (store.ExportSnapshot, error) { return s.ExportSnapshot(t.Context()) },
		"zero options": func() (store.ExportSnapshot, error) { return s.ExportSnapshot(t.Context(), store.ExportOptions{}) },
	}
	for name, call := range calls {
		snap, err := call()
		if err != nil {
			t.Fatalf("%s: ExportSnapshot: %v", name, err)
		}
		if len(snap.Cards) != 3 {
			t.Errorf("%s: got %d cards, want 3", name, len(snap.Cards))
		}
		if got := findExportCard(t, snap, fx.foreign.ID).Card; got.Origin != foreignOrigin || got.UID != fx.foreign.UID {
			t.Errorf("%s: foreign card identity = %q/%q, want %q/%q",
				name, got.UID, got.Origin, fx.foreign.UID, foreignOrigin)
		}
	}
}

// TestExportSnapshotOwnOnlyLinks checks OtherUID, OtherOrigin and Manual of the links
// of the own cards. A link to a foreign card stays, with the foreign uid and origin.
//
// @created-by T019
// @spec FR-005
// @spec FR-012
func TestExportSnapshotOwnOnlyLinks(t *testing.T) {
	s := newStore(t)
	fx := seedOwnOnly(t, s)

	snap, err := s.ExportSnapshot(t.Context(), store.ExportOptions{OwnOnly: true})
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}

	// Links are sorted by other ID, relation, direction.
	wantA := []store.ExportLink{
		{
			OtherID: fx.ownB.ID, OtherUID: fx.ownB.UID, OtherOrigin: storetest.InstanceID,
			Relation: "fixes", Outgoing: false, Manual: false,
		},
		{
			OtherID: fx.ownB.ID, OtherUID: fx.ownB.UID, OtherOrigin: storetest.InstanceID,
			Relation: "related", Outgoing: true, Manual: true,
		},
		{
			OtherID: fx.foreign.ID, OtherUID: fx.foreign.UID, OtherOrigin: foreignOrigin,
			Relation: "continues", Outgoing: true, Manual: true,
		},
	}
	if got := findExportCard(t, snap, fx.ownA.ID).Links; !slices.Equal(got, wantA) {
		t.Errorf("own a Links = %+v, want %+v", got, wantA)
	}

	wantB := []store.ExportLink{
		{
			OtherID: fx.ownA.ID, OtherUID: fx.ownA.UID, OtherOrigin: storetest.InstanceID,
			Relation: "fixes", Outgoing: true, Manual: false,
		},
		{
			OtherID: fx.ownA.ID, OtherUID: fx.ownA.UID, OtherOrigin: storetest.InstanceID,
			Relation: "related", Outgoing: false, Manual: true,
		},
		{
			OtherID: fx.foreign.ID, OtherUID: fx.foreign.UID, OtherOrigin: foreignOrigin,
			Relation: "related", Outgoing: false, Manual: true,
		},
	}
	if got := findExportCard(t, snap, fx.ownB.ID).Links; !slices.Equal(got, wantB) {
		t.Errorf("own b Links = %+v, want %+v", got, wantB)
	}
}

// TestExportSnapshotOwnOnlyEntitiesAndProjects checks that entities and projects are
// those of the selected cards only.
//
// @created-by T019
// @spec FR-005
func TestExportSnapshotOwnOnlyEntitiesAndProjects(t *testing.T) {
	s := newStore(t)
	fx := seedOwnOnly(t, s)

	snap, err := s.ExportSnapshot(t.Context(), store.ExportOptions{OwnOnly: true})
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}

	if len(snap.Entities) != 1 || snap.Entities[0].Name != "go" {
		t.Errorf("Entities = %+v, want only go (foreignonly belongs to the foreign card)", snap.Entities)
	}
	if len(snap.Projects) != 1 || snap.Projects[0].Slug != "scribe" {
		t.Fatalf("Projects = %+v, want only scribe (foreignproj belongs to the foreign card)", snap.Projects)
	}
	if a := findExportCard(t, snap, fx.ownA.ID); a.ProjectID == nil || *a.ProjectID != snap.Projects[0].ID {
		t.Errorf("own a ProjectID = %v, want %d", a.ProjectID, snap.Projects[0].ID)
	}
}

// TestExportSnapshotSkipsDerivedCaseCards checks that a card of the registered derived type
// `case` is not in the export snapshot: it is local data of a module and brain sync must never
// send it to another machine.
func TestExportSnapshotSkipsDerivedCaseCards(t *testing.T) {
	s := newStore(t)
	cards := seedExport(t, s)
	if err := s.RegisterDerivedKinds([]store.DerivedKind{{SourceKind: "case", SourceName: "cases", CardType: "case"}}); err != nil {
		t.Fatalf("RegisterDerivedKinds: %v", err)
	}
	var caseCardID int64
	err := s.WithTx(t.Context(), func(tx *sql.Tx) error {
		var err error
		_, caseCardID, err = s.UpsertDerivedCardTx(t.Context(), tx, store.DerivedCard{
			Module: "workflows", Kind: "case", ExternalID: "7", Title: "A personal case", Summary: "A case card.",
			Keywords: []string{"case"}, OccurredAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), Scope: "personal",
		})
		return err
	})
	if err != nil {
		t.Fatalf("UpsertDerivedCardTx: %v", err)
	}

	snap, err := s.ExportSnapshot(t.Context())
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	for _, c := range snap.Cards {
		if c.Card.ID == caseCardID || c.Card.Type == "case" {
			t.Errorf("export holds the case card %d (type %q)", c.Card.ID, c.Card.Type)
		}
	}
	checkExportSnapshot(t, snap, cards)
}

// excludedSource is the second source of the snapshot filter tests.
//
// @created-by T001
const excludedSource = "filter-excluded"

// seedFilter adds to the seedExport fixture a fourth card: project "scribe",
// source excludedSource, entity "go" and the link 4 -> 1 related.
//
// @created-by T001
func seedFilter(t testing.TB, s *store.Store) []store.Card {
	t.Helper()
	ctx := t.Context()
	cards := seedExport(t, s)

	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: excludedSource, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	projectID, err := s.UpsertProject(ctx, store.Project{Slug: "scribe", Name: "scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	card := mcpCard("fourth", day(4))
	card.ProjectID, card.Seq = &projectID, 1
	card.ItemID, err = s.CreateItem(ctx, store.Item{
		SourceID: sourceID, ExternalID: "filter-4", Kind: "note",
		ProjectID: &projectID, OccurredAt: card.OccurredAt,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	id, err := s.CreateCard(ctx, card)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if card, err = s.GetCard(ctx, id); err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	entityID, err := s.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: "go", DisplayName: "Go"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	if err := s.LinkCardEntity(ctx, id, entityID); err != nil {
		t.Fatalf("LinkCardEntity: %v", err)
	}
	if err := s.UpsertCardLink(ctx, store.CardLink{SrcCardID: id, DstCardID: cards[0].ID, Relation: "related"}); err != nil {
		t.Fatalf("UpsertCardLink: %v", err)
	}
	return append(cards, card)
}

// TestExportSnapshotFilter checks that only the selected cards carry entity IDs and
// links, the same as without a filter, and that every card row, entity and project
// stays. A selected card keeps its link to a card that is not selected.
//
// @created-by T001
func TestExportSnapshotFilter(t *testing.T) {
	s := newStore(t)
	cards := seedFilter(t, s)

	full, err := s.ExportSnapshot(t.Context())
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}

	// selected holds the indexes of the selected cards; card 3 has no project.
	tests := []struct {
		name     string
		opt      store.ExportOptions
		selected []int
	}{
		{name: "projects", opt: store.ExportOptions{Projects: []string{"scribe"}}, selected: []int{0, 1, 3}},
		{name: "exclude sources", opt: store.ExportOptions{ExcludeSources: []string{excludedSource}}, selected: []int{0, 1, 2}},
		{
			name:     "projects and exclude sources",
			opt:      store.ExportOptions{Projects: []string{"scribe"}, ExcludeSources: []string{excludedSource}},
			selected: []int{0, 1},
		},
		{name: "unknown project", opt: store.ExportOptions{Projects: []string{"missing"}}, selected: nil},
		{name: "empty lists", opt: store.ExportOptions{Projects: []string{}, ExcludeSources: []string{}}, selected: []int{0, 1, 2, 3}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			snap, err := s.ExportSnapshot(t.Context(), tc.opt)
			if err != nil {
				t.Fatalf("ExportSnapshot: %v", err)
			}
			if len(snap.Cards) != len(cards) {
				t.Fatalf("got %d cards, want %d (all card rows stay)", len(snap.Cards), len(cards))
			}
			for i, card := range cards {
				got, want := findExportCard(t, snap, card.ID), findExportCard(t, full, card.ID)
				if !slices.Contains(tc.selected, i) {
					want.EntityIDs, want.Links = nil, nil
				}
				if !slices.Equal(got.EntityIDs, want.EntityIDs) {
					t.Errorf("card %d EntityIDs = %v, want %v", i+1, got.EntityIDs, want.EntityIDs)
				}
				if !slices.Equal(got.Links, want.Links) {
					t.Errorf("card %d Links = %+v, want %+v", i+1, got.Links, want.Links)
				}
			}
			if !slices.Equal(snap.Entities, full.Entities) {
				t.Errorf("Entities = %+v, want %+v", snap.Entities, full.Entities)
			}
			if !slices.Equal(snap.Projects, full.Projects) {
				t.Errorf("Projects = %+v, want %+v", snap.Projects, full.Projects)
			}
		})
	}
}

// TestExportSnapshotSameOnBothQueryPaths checks that a selection under half of the
// cards (queries of the selected cards) and a selection of at least half (full-table
// queries) both give the entity IDs and links of a snapshot without a filter. An
// entity row that no reader can scan, on a card that is not selected, shows which
// queries ran: only the full-table queries read it.
//
// @created-by phase-1-review
func TestExportSnapshotSameOnBothQueryPaths(t *testing.T) {
	// The selection is always cards 1 and 2 of the seedFilter fixture.
	opt := store.ExportOptions{Projects: []string{"scribe"}, ExcludeSources: []string{excludedSource}}
	tests := []struct {
		name      string
		fillers   int // extra cards without a project, so not selected
		fullPath  bool
		wantCards int
	}{
		{name: "under half", fillers: 3, fullPath: false, wantCards: 7},
		{name: "half", fillers: 0, fullPath: true, wantCards: 4},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "brain.sqlite")
			s, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			t.Cleanup(func() { _ = s.Close() })
			cards := seedFilter(t, s)
			seedFillers(t, s, cards, tc.fillers)

			full, err := s.ExportSnapshot(ctx)
			if err != nil {
				t.Fatalf("ExportSnapshot: %v", err)
			}
			snap, err := s.ExportSnapshot(ctx, opt)
			if err != nil {
				t.Fatalf("ExportSnapshot with filter: %v", err)
			}
			if len(snap.Cards) != tc.wantCards {
				t.Fatalf("got %d cards, want %d", len(snap.Cards), tc.wantCards)
			}
			for _, got := range snap.Cards {
				want := findExportCard(t, full, got.Card.ID)
				if got.Card.ID != cards[0].ID && got.Card.ID != cards[1].ID {
					want.EntityIDs, want.Links = nil, nil
				}
				if !slices.Equal(got.EntityIDs, want.EntityIDs) {
					t.Errorf("card %d EntityIDs = %v, want %v", got.Card.ID, got.EntityIDs, want.EntityIDs)
				}
				if !slices.Equal(got.Links, want.Links) {
					t.Errorf("card %d Links = %+v, want %+v", got.Card.ID, got.Links, want.Links)
				}
			}
			if !slices.Equal(snap.Entities, full.Entities) {
				t.Errorf("Entities = %+v, want %+v", snap.Entities, full.Entities)
			}
			if !slices.Equal(snap.Projects, full.Projects) {
				t.Errorf("Projects = %+v, want %+v", snap.Projects, full.Projects)
			}

			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatalf("open raw: %v", err)
			}
			defer func() { _ = db.Close() }()
			if _, err := db.ExecContext(ctx,
				`INSERT INTO card_entities(card_id, entity_id) VALUES (?, 'not-a-number')`, cards[2].ID); err != nil {
				t.Fatalf("poison card_entities: %v", err)
			}
			if _, err := s.ExportSnapshot(ctx, opt); (err != nil) != tc.fullPath {
				t.Errorf("ExportSnapshot with a bad row = %v, want an error: %v", err, tc.fullPath)
			}
		})
	}
}

// seedFillers adds n cards without a project. Each one has a link to the first and
// from the second card of cards.
//
// @created-by phase-1-review
func seedFillers(t testing.TB, s *store.Store, cards []store.Card, n int) {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "filler", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	for i := range n {
		card := mcpCard("filler "+strconv.Itoa(i), day(5))
		card.Seq = 1
		if card.ItemID, err = s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: "filler-" + strconv.Itoa(i), Kind: "note", OccurredAt: card.OccurredAt,
		}); err != nil {
			t.Fatalf("CreateItem: %v", err)
		}
		id, err := s.CreateCard(ctx, card)
		if err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
		for _, l := range []store.CardLink{
			{SrcCardID: id, DstCardID: cards[0].ID, Relation: "related"},
			{SrcCardID: cards[1].ID, DstCardID: id, Relation: "related"},
		} {
			if err := s.UpsertCardLink(ctx, l); err != nil {
				t.Fatalf("UpsertCardLink: %v", err)
			}
		}
	}
}
