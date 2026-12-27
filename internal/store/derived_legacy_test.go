package store

import (
	"errors"
	"testing"
)

// seedLegacyCaseCard writes a card of the old built-in `case` type with raw SQL, the way a
// database from before the open-core split holds it: a source of kind `case`, one item and
// one card. The core does not list `case` any more, so the store API cannot create it. It
// returns the card id.
//
// @created-by T071
func seedLegacyCaseCard(t *testing.T, s *Store) int64 {
	t.Helper()
	mustExec(t, s, `INSERT INTO sources(kind, name) VALUES ('case', 'cases')`)
	mustExec(t, s, `INSERT INTO items(source_id, external_id, kind, occurred_at)
		SELECT id, 'legacy-case-1', 'case', '2026-11-10T09:00:00.000Z' FROM sources WHERE kind = 'case'`)
	mustExec(t, s, `INSERT INTO cards(item_id, seq, card_type, title, summary, keywords, occurred_at)
		SELECT id, 0, 'case', 'Legacy quokka case', 'An old case card about a quokka.', 'quokka',
		       '2026-11-10T09:00:00.000Z' FROM items WHERE external_id = 'legacy-case-1'`)
	var id int64
	row := s.db.QueryRowContext(t.Context(), `SELECT id FROM cards WHERE card_type = 'case'`)
	if err := row.Scan(&id); err != nil {
		t.Fatalf("read legacy case card id: %v", err)
	}
	return id
}

// TestLegacyCaseCardSearchAndRead checks the edge case "old `case` cards stay ordinary cards":
// search finds the card and GetCard reads it, although the core does not list the type.
//
// @created-by T071
// @spec FR-016, FR-022
func TestLegacyCaseCardSearchAndRead(t *testing.T) {
	s, _ := openCardsStore(t)
	id := seedLegacyCaseCard(t, s)

	got, err := s.SearchCandidates(t.Context(), CandidateQuery{Match: "quokka", Limit: 10})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(got) != 1 || got[0].CardID != id {
		t.Fatalf("SearchCandidates = %+v, want the legacy case card %d", got, id)
	}
	byType, err := s.SearchCandidates(t.Context(), CandidateQuery{Match: "quokka", CardType: "case", Limit: 10})
	if err != nil {
		t.Fatalf("SearchCandidates with type: %v", err)
	}
	if len(byType) != 1 || byType[0].CardID != id {
		t.Errorf("SearchCandidates(type case) = %+v, want the legacy case card %d", byType, id)
	}

	card, err := s.GetCard(t.Context(), id)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if card.Type != "case" || card.Title != "Legacy quokka case" {
		t.Errorf("GetCard = type %q title %q, want the legacy case card", card.Type, card.Title)
	}
	if _, err := s.GetCard(t.Context(), id+1000); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetCard of a missing id: err = %v, want ErrNotFound", err)
	}
}

// TestLegacyCaseCardSkippedByExportAndExchange checks that the export snapshot and the card
// exchange (brain sync, which reads the own-only snapshot) skip a card whose source kind is
// not a core kind, and keep a card of a core source kind. No module registers `case` here.
//
// @created-by T071
// @spec FR-016, FR-022
func TestLegacyCaseCardSkippedByExportAndExchange(t *testing.T) {
	s, itemID := openCardsStore(t)
	keep := validCard(itemID)
	keepID, err := s.CreateCard(t.Context(), keep)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	caseID := seedLegacyCaseCard(t, s)

	for name, opt := range map[string]ExportOptions{
		"export":   {},
		"exchange": {OwnOnly: true},
	} {
		t.Run(name, func(t *testing.T) {
			snap, err := s.ExportSnapshot(t.Context(), opt)
			if err != nil {
				t.Fatalf("ExportSnapshot: %v", err)
			}
			var sawKeep bool
			for _, c := range snap.Cards {
				if c.Card.ID == caseID {
					t.Errorf("snapshot holds the legacy case card %d", caseID)
				}
				if c.Card.ID == keepID {
					sawKeep = true
				}
			}
			if !sawKeep {
				t.Errorf("snapshot lacks the card %d of a core source kind", keepID)
			}
		})
	}
}

// TestExportSkipsCardsOfModuleSourceKinds checks the generic rule: a card whose source kind is
// not a core kind is never exported, whatever its card type is. This covers cards of a module
// that is not in the build (fail closed).
//
// @created-by T071
// @spec FR-016
func TestExportSkipsCardsOfModuleSourceKinds(t *testing.T) {
	s, _ := openCardsStore(t)
	mustExec(t, s, `INSERT INTO sources(kind, name) VALUES ('widget', 'widgets')`)
	mustExec(t, s, `INSERT INTO items(source_id, external_id, kind, occurred_at)
		SELECT id, 'widget-1', 'widget', '2026-11-10T09:00:00.000Z' FROM sources WHERE kind = 'widget'`)
	mustExec(t, s, `INSERT INTO cards(item_id, seq, card_type, title, summary, occurred_at)
		SELECT id, 0, 'note', 'Widget card', 'A card of a module kind.', '2026-11-10T09:00:00.000Z'
		FROM items WHERE external_id = 'widget-1'`)
	snap, err := s.ExportSnapshot(t.Context())
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	for _, c := range snap.Cards {
		if c.Card.Title == "Widget card" {
			t.Errorf("snapshot holds the card of a non-core source kind: %+v", c.Card)
		}
	}
}
