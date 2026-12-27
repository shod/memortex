package mcpserver

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// sessionSource and sessionItem describe the Claude Code session of the main card.
var (
	sessionSource = store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true}
	sessionItem   = store.Item{
		ExternalID: "5f1c0000-session", Kind: "session", Title: "Pick a database",
		URL: "/home/user/.claude/projects/p/5f1c0000-session.jsonl",
	}
	getCardTime = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
)

// mainCard returns the card most get_card tests read.
func mainCard(summary string) store.Card {
	return store.Card{
		Namespace: "personal", Type: "decision", Title: "SQLite chosen over Postgres",
		Summary: summary, Keywords: "sqlite, postgres, database",
		AtomsJSON: `[{"type":"decision","text":"Use SQLite with WAL; only the daemon writes."},` +
			`{"type":"command","text":"go test ./internal/store/..."},` +
			`{"type":"fact","text":"FTS5 ships with the driver."},` +
			`{"type":"error","text":"database is locked"}]`,
		Importance: 3, Pinned: true, OccurredAt: getCardTime,
	}
}

// relatedCard returns a plain card for the related list.
func relatedCard(title string, day int) store.Card {
	return store.Card{
		Namespace: "personal", Type: "note", Title: title, Summary: "summary of " + title,
		Importance: 2, OccurredAt: time.Date(2026, 10, day, 9, 0, 0, 0, time.UTC),
	}
}

// linkEntities creates the entities (kind tech) and links them to the card.
func linkEntities(t *testing.T, st *store.Store, cardID int64, names ...string) {
	t.Helper()
	for _, name := range names {
		eid, err := st.UpsertEntity(t.Context(), store.Entity{Kind: "tech", Name: name})
		if err != nil {
			t.Fatalf("UpsertEntity: %v", err)
		}
		if err := st.LinkCardEntity(t.Context(), cardID, eid); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
}

// getCard calls get_card and returns the result text and the decoded card.
func getCard(t *testing.T, st *store.Store, id int64) (string, FullCard) {
	t.Helper()
	cs := connectStore(t, st)
	res := callTool(t, cs, "get_card", map[string]any{"id": id})
	if res.IsError {
		t.Fatalf("get_card %d: isError; text %q", id, resultText(t, res))
	}
	var fc FullCard
	decodeStructured(t, res, &fc)
	return resultText(t, res), fc
}

// TestGetCardFull checks FR-002: the full summary, all atoms in order,
// keywords, importance, pinned, entities and the source of a session card.
//
// @created-by T023
// @spec FR-002
func TestGetCardFull(t *testing.T) {
	st := newStore(t)
	summary := strings.Repeat("Long summary sentence. ", 40) // 920 runes, over the 400 cut
	main := seedCardFrom(t, st, sessionSource, sessionItem, mainCard(summary), "acme-store")
	linkEntities(t, st, main.ID, "sqlite", "postgres")

	_, got := getCard(t, st, main.ID)

	if got.ID != main.ID || got.Title != main.Title || got.Type != "decision" ||
		got.Project != "acme-store" || got.Date != "2026-11-03" {
		t.Errorf("short fields = %+v; want card %d decision acme-store 2026-11-03", got.ShortCard, main.ID)
	}
	if got.Summary != summary {
		t.Errorf("summary has %d runes; want the full %d", utf8.RuneCountInString(got.Summary), utf8.RuneCountInString(summary))
	}
	wantAtoms := []Atom{
		{Type: "decision", Text: "Use SQLite with WAL; only the daemon writes."},
		{Type: "command", Text: "go test ./internal/store/..."},
		{Type: "fact", Text: "FTS5 ships with the driver."},
		{Type: "error", Text: "database is locked"},
	}
	if !reflect.DeepEqual(got.Atoms, wantAtoms) {
		t.Errorf("atoms = %+v; want %+v", got.Atoms, wantAtoms)
	}
	if got.Keywords != "sqlite, postgres, database" || got.Importance != 3 || !got.Pinned {
		t.Errorf("keywords/importance/pinned = %q/%d/%v", got.Keywords, got.Importance, got.Pinned)
	}
	wantEntities := []EntityRef{{Kind: "tech", Name: "postgres"}, {Kind: "tech", Name: "sqlite"}}
	if !reflect.DeepEqual(got.Entities, wantEntities) {
		t.Errorf("entities = %+v; want %+v", got.Entities, wantEntities)
	}
	wantSource := SourceRef{
		Source: "claude-code", RecordKind: "session", RecordID: "5f1c0000-session",
		RecordTitle: "Pick a database", Location: "/home/user/.claude/projects/p/5f1c0000-session.jsonl",
	}
	if got.Source != wantSource {
		t.Errorf("source = %+v; want %+v", got.Source, wantSource)
	}
}

// TestGetCardRelatedLimit checks that 7 links give 5 related short cards, best
// weight first, from links in both directions.
//
// @created-by T023
// @spec FR-002
func TestGetCardRelatedLimit(t *testing.T) {
	st := newStore(t)
	main := seedCardFrom(t, st, sessionSource, sessionItem, mainCard("main summary"), "acme-store")
	others := make([]store.Card, 7)
	for i := range others {
		others[i] = relatedCard("related "+string(rune('A'+i)), i+1)
	}
	others = seedCards(t, st, others)
	// Weight 0.1*(i+1): the cards G, F, E, D, C are the best five. Even
	// indexes link out of the main card, odd indexes link into it.
	for i, o := range others {
		l := store.CardLink{SrcCardID: main.ID, DstCardID: o.ID, Weight: 0.1 * float64(i+1)}
		if i%2 == 1 {
			l.SrcCardID, l.DstCardID = o.ID, main.ID
		}
		if err := st.UpsertCardLink(t.Context(), l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}

	_, got := getCard(t, st, main.ID)

	if len(got.Related) != 5 {
		t.Fatalf("related = %d cards; want 5", len(got.Related))
	}
	for i, r := range got.Related {
		if want := others[6-i]; r.ID != want.ID || r.Title != want.Title || r.Summary != want.Summary {
			t.Errorf("related[%d] = %+v; want card %d %q", i, r, want.ID, want.Title)
		}
	}
}

// TestGetCardNotFound checks the error text of an unknown id.
//
// @created-by T023
// @spec FR-005
func TestGetCardNotFound(t *testing.T) {
	cs := connectStore(t, newStore(t))
	isErr, text := callText(t, cs, "get_card", map[string]any{"id": 4242})
	if !isErr || text != "card not found: 4242" {
		t.Fatalf("isError = %v, text = %q; want an error with %q", isErr, text, "card not found: 4242")
	}
}

// TestGetCardInputErrors checks that id 0 and -1 are input errors.
//
// @created-by T023
// @spec FR-005
func TestGetCardInputErrors(t *testing.T) {
	cs := connectStore(t, newStore(t))
	for _, id := range []int{0, -1} {
		isErr, text := callText(t, cs, "get_card", map[string]any{"id": id})
		if !isErr || text != "invalid id: must be at least 1" {
			t.Errorf("id %d: isError = %v, text = %q; want the id input error", id, isErr, text)
		}
	}
}

// TestGetCardTextGolden pins the text form of a full card with all sections.
//
// @created-by T023
// @spec FR-002
func TestGetCardTextGolden(t *testing.T) {
	st := newStore(t)
	c := mainCard("One-file database, no server, FTS5 for search.")
	c.AtomsJSON = `[{"type":"decision","text":"Use SQLite with WAL; only the daemon writes."},` +
		`{"type":"command","text":"go test ./internal/store/..."}]`
	main := seedCardFrom(t, st, sessionSource, sessionItem, c, "acme-store")
	linkEntities(t, st, main.ID, "sqlite", "postgres")
	rel := seedCards(t, st, []store.Card{{
		Namespace: "personal", Type: "note", Title: "FTS5 tokenizer for Russian",
		Summary: "unicode61 with remove_diacritics; no stemming.", Importance: 2,
		OccurredAt: time.Date(2026, 10, 30, 9, 0, 0, 0, time.UTC),
	}}, "acme-store")[0]
	if err := st.UpsertCardLink(t.Context(), store.CardLink{SrcCardID: main.ID, DstCardID: rel.ID}); err != nil {
		t.Fatalf("UpsertCardLink: %v", err)
	}

	text, _ := getCard(t, st, main.ID)

	if want := golden(t, "get_card.golden"); text != want {
		t.Fatalf("text:\n%s\nwant:\n%s", text, want)
	}
}

// TestGetCardEmptySections checks that Atoms, Entities and Related are left
// out of the text when the card has none.
//
// @created-by T023
// @spec FR-002
func TestGetCardEmptySections(t *testing.T) {
	st := newStore(t)
	c := mainCard("Only a summary.")
	c.AtomsJSON = "[]"
	main := seedCardFrom(t, st, sessionSource, sessionItem, c, "acme-store")

	text, got := getCard(t, st, main.ID)

	for _, section := range []string{"Atoms:", "Entities:", "Related:"} {
		if strings.Contains(text, section) {
			t.Errorf("text has %q; want it left out:\n%s", section, text)
		}
	}
	if !strings.Contains(text, "Keywords:") || !strings.Contains(text, "Source:") {
		t.Errorf("text misses Keywords or Source:\n%s", text)
	}
	if len(got.Atoms) != 0 || len(got.Entities) != 0 || len(got.Related) != 0 {
		t.Errorf("lists = %d/%d/%d; want all empty", len(got.Atoms), len(got.Entities), len(got.Related))
	}
}

// TestGetCardMalformedAtoms checks that a broken atoms_json gives an empty atom
// list and not a failed call. The store keeps atoms_json as it is given, so the
// test writes the broken value through CreateCard and needs no raw SQL.
//
// @created-by T023
// @spec FR-002
func TestGetCardMalformedAtoms(t *testing.T) {
	st := newStore(t)
	c := mainCard("Summary of a card with broken atoms.")
	c.AtomsJSON = `[{"type":"decision","text":`
	main := seedCardFrom(t, st, sessionSource, sessionItem, c, "acme-store")

	text, got := getCard(t, st, main.ID)

	if len(got.Atoms) != 0 {
		t.Errorf("atoms = %+v; want empty", got.Atoms)
	}
	if got.ID != main.ID || got.Summary != c.Summary {
		t.Errorf("card = %+v; want the card to be answered in full", got.ShortCard)
	}
	if strings.Contains(text, "Atoms:") {
		t.Errorf("text has an Atoms section:\n%s", text)
	}
}
