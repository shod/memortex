package store

import (
	"testing"
	"time"
)

// cardSeedBase is the fixed time of the seeded cards and items.
//
// @created-by T063
var cardSeedBase = time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)

// routerSeed describes one card for seedRouterCard. Zero fields take the defaults.
//
// @created-by T063
type routerSeed struct {
	Name      string
	Type      string // default "note"
	Path      string
	Project   string // project slug; empty means no project
	Scope     string // default "personal"
	Text      string // segment text; default "Text of <Name>"
	UpdatedAt string // forced cards.updated_at
	NoSegment bool
	Entities  map[string][]string
}

// seedRouterCard stores one source item, an optional segment, a card and its entities.
// It forces updated_at so the tests control the cursor order. It returns the card id.
//
// @created-by T063
func seedRouterCard(t *testing.T, s *Store, seed routerSeed) int64 {
	t.Helper()
	ctx := t.Context()
	if seed.Type == "" {
		seed.Type = "note"
	}
	srcID, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "router-src", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	var projectID *int64
	if seed.Project != "" {
		id, err := s.UpsertProject(ctx, Project{Slug: seed.Project, Name: seed.Project})
		if err != nil {
			t.Fatalf("UpsertProject: %v", err)
		}
		projectID = &id
	}
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: srcID, ExternalID: "router-" + seed.Name, Kind: "session", ProjectID: projectID,
		Title: "Title " + seed.Name, URL: seed.Path, OccurredAt: cardSeedBase,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", seed.Name, err)
	}
	card := Card{
		ItemID: itemID, Seq: 1, ProjectID: projectID, Type: seed.Type, Title: "Card " + seed.Name,
		Summary: "Summary " + seed.Name, Keywords: "kw-" + seed.Name, AtomsText: "atoms-" + seed.Name,
		Importance: 2, OccurredAt: cardSeedBase,
	}
	if !seed.NoSegment {
		text := seed.Text
		if text == "" {
			text = "Text of " + seed.Name
		}
		segID, err := s.CreateSegment(ctx, Segment{
			ItemID: itemID, Seq: 1, Text: text, ContentHash: sha256Hex(seed.Name),
			StartedAt: cardSeedBase.Add(-time.Hour), EndedAt: cardSeedBase, Status: "carded",
		})
		if err != nil {
			t.Fatalf("CreateSegment %s: %v", seed.Name, err)
		}
		card.SegmentID = &segID
	}
	cardID, err := s.CreateCard(ctx, card)
	if err != nil {
		t.Fatalf("CreateCard %s: %v", seed.Name, err)
	}
	if seed.Scope != "" {
		mustExec(t, s, `UPDATE cards SET scope = ? WHERE id = ?`, seed.Scope, cardID)
	}
	if seed.UpdatedAt != "" {
		setCardUpdatedAt(t, s, cardID, seed.UpdatedAt)
	}
	for kind, names := range seed.Entities {
		for _, name := range names {
			entityID, err := s.UpsertEntity(ctx, Entity{Kind: kind, Name: name})
			if err != nil {
				t.Fatalf("UpsertEntity %s: %v", name, err)
			}
			if err := s.LinkCardEntity(ctx, cardID, entityID); err != nil {
				t.Fatalf("LinkCardEntity %s: %v", name, err)
			}
		}
	}
	return cardID
}

// setCardUpdatedAt forces cards.updated_at, as an in-place change of a card does.
//
// @created-by T063
func setCardUpdatedAt(t *testing.T, s *Store, cardID int64, at string) {
	t.Helper()
	mustExec(t, s, `UPDATE cards SET updated_at = ? WHERE id = ?`, at, cardID)
}

// setCardOccurredAt forces cards.occurred_at.
//
// @created-by T063
func setCardOccurredAt(t *testing.T, s *Store, cardID int64, at string) {
	t.Helper()
	mustExec(t, s, `UPDATE cards SET occurred_at = ? WHERE id = ?`, at, cardID)
}

// mustExec runs one SQL statement and fails the test on an error.
//
// @created-by T063
func mustExec(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	if err := execSQL(t.Context(), s, query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// registerLegacyCaseKind registers the `case` kind as a derived kind, the way the workflows
// module does. The core does not list it, so tests use this to check that a module kind does
// not change what the core calls an internal source. A second call is a no-op.
//
// @created-by T063
func registerLegacyCaseKind(s *Store) {
	_ = s.RegisterDerivedKinds([]DerivedKind{{SourceKind: "case", SourceName: "cases", CardType: "case"}})
}
