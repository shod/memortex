package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// outcomeAt is the call time of the outcomes in these tests.
var outcomeAt = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

// outcomeCard returns an outcome-path card: importance 4, no model, no tokens.
//
// @created-by T031
func outcomeCard(typ, title, summary string) CardInput {
	return CardInput{Card: Card{
		Type: typ, Title: title, Summary: summary, Keywords: "storage",
		AtomsJSON: `[{"type":"decision","text":"` + title + `"}]`, AtomsText: "decision: " + title,
		Importance: 4, OccurredAt: outcomeAt,
	}}
}

// outcomeRecord returns an outcome with one outcome card and one decision card.
// The key makes the external_id and the text unique.
//
// @created-by T031
func outcomeRecord(project, key string) OutcomeRecord {
	return OutcomeRecord{
		Project: project,
		Item: Item{
			ExternalID: "outcome:" + key, Kind: "outcome", Title: "Outcome " + key,
			MetaJSON:  `{"tags":["area:storage"],"decisions":1,"rejected":0,"problems":0}`,
			StartedAt: &outcomeAt, OccurredAt: outcomeAt,
		},
		Cards: []CardInput{
			outcomeCard("outcome", "Outcome "+key, "We chose SQLite for storage "+key+"."),
			outcomeCard("decision", "Decision "+key, "Use SQLite because it is simple."),
		},
		Entities: [][]EntityInput{
			{{Kind: "topic", Name: "storage"}},
			{{Kind: "topic", Name: "storage"}},
		},
	}
}

// seedSessionCard creates a session card of a project at the given time with
// the given entities, and returns the card id.
//
// @created-by T031
func seedSessionCard(ctx context.Context, t *testing.T, s *Store, projectID int64, ext string, at time.Time, ents ...Entity) int64 {
	t.Helper()
	src := seedQueueSource(ctx, t, s, "sess-"+ext)
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: src, ExternalID: ext, Kind: "session", ProjectID: &projectID, Title: ext, OccurredAt: at,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", ext, err)
	}
	c := validCard(itemID)
	c.ProjectID = &projectID
	c.Title = "Session " + ext
	c.OccurredAt = at
	id, err := s.CreateCard(ctx, c)
	if err != nil {
		t.Fatalf("CreateCard %s: %v", ext, err)
	}
	for _, e := range ents {
		eid, err := s.UpsertEntity(ctx, e)
		if err != nil {
			t.Fatalf("UpsertEntity %s: %v", e.Name, err)
		}
		if err := s.LinkCardEntity(ctx, id, eid); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	return id
}

// entityNames returns the "kind:name" strings of a card, as a set.
//
// @created-by T031
func entityNames(ctx context.Context, t *testing.T, s *Store, cardID int64) map[string]bool {
	t.Helper()
	ents, err := s.ListCardEntities(ctx, cardID)
	if err != nil {
		t.Fatalf("ListCardEntities: %v", err)
	}
	out := map[string]bool{}
	for _, e := range ents {
		out[e.Kind+":"+e.Name] = true
	}
	return out
}

// TestRecordOutcomeCreatesRows checks the first call: source, project, item,
// cards and the returned ids.
//
// @created-by T031
// @spec FR-043
func TestRecordOutcomeCreatesRows(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	ids, err := s.RecordOutcome(ctx, outcomeRecord("newproj", "a"))
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	if ids.Duplicate || ids.OutcomeCardID == 0 || len(ids.DecisionCardIDs) != 1 {
		t.Fatalf("ids = %+v, want new outcome card and 1 decision card", ids)
	}

	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'outcome' AND name = 'Agent outcomes' AND enabled = 1`); n != 1 {
		t.Errorf("outcome sources = %d, want 1", n)
	}
	p, err := s.GetProjectBySlug(ctx, "newproj")
	if err != nil {
		t.Fatalf("project was not created: %v", err)
	}
	if p.Name != "newproj" {
		t.Errorf("project name = %q, want the slug", p.Name)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'outcome' AND external_id = 'outcome:a' AND project_id = ?`, p.ID); n != 1 {
		t.Errorf("outcome items = %d, want 1", n)
	}
	oc, err := s.GetCard(ctx, ids.OutcomeCardID)
	if err != nil {
		t.Fatalf("GetCard outcome: %v", err)
	}
	if oc.Type != "outcome" || oc.Seq != 0 || oc.Importance != 4 || oc.ProjectID == nil || *oc.ProjectID != p.ID {
		t.Errorf("outcome card = %+v, want type outcome, seq 0, importance 4, project %d", oc, p.ID)
	}
	dc, err := s.GetCard(ctx, ids.DecisionCardIDs[0])
	if err != nil {
		t.Fatalf("GetCard decision: %v", err)
	}
	if dc.Type != "decision" || dc.Seq != 1 || dc.ItemID != oc.ItemID {
		t.Errorf("decision card = %+v, want type decision, seq 1, same item as the outcome card", dc)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 2 {
		t.Errorf("cards = %d, want 2", n)
	}
}

// TestRecordOutcomeUsesExistingProject checks that a known project is reused.
//
// @created-by T031
// @spec FR-043
func TestRecordOutcomeUsesExistingProject(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	pid, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	ids, err := s.RecordOutcome(ctx, outcomeRecord("scribe", "a"))
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	c, err := s.GetCard(ctx, ids.OutcomeCardID)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if c.ProjectID == nil || *c.ProjectID != pid {
		t.Errorf("card project = %v, want %d", c.ProjectID, pid)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM projects`); n != 1 {
		t.Errorf("projects = %d, want 1", n)
	}
}

// TestRecordOutcomeDuplicateReturnsSameIDs checks SC-005: the same external_id
// gives the same ids, Duplicate true and no new rows.
//
// @created-by T031
// @spec FR-043
func TestRecordOutcomeDuplicateReturnsSameIDs(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	first, err := s.RecordOutcome(ctx, outcomeRecord("scribe", "a"))
	if err != nil {
		t.Fatalf("first RecordOutcome: %v", err)
	}
	second, err := s.RecordOutcome(ctx, outcomeRecord("scribe", "a"))
	if err != nil {
		t.Fatalf("second RecordOutcome: %v", err)
	}
	if !second.Duplicate {
		t.Errorf("second call Duplicate = false, want true")
	}
	if second.OutcomeCardID != first.OutcomeCardID || fmt.Sprint(second.DecisionCardIDs) != fmt.Sprint(first.DecisionCardIDs) {
		t.Errorf("second ids = %+v, want the ids of the first call %+v", second, first)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 2 {
		t.Errorf("cards = %d, want 2 (no new cards)", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'outcome'`); n != 1 {
		t.Errorf("outcome items = %d, want 1", n)
	}
}

// TestRecordOutcomeParallel checks that parallel calls with different content
// both store, and parallel calls with the same content store once.
//
// @created-by T031
// @spec FR-043
func TestRecordOutcomeParallel(t *testing.T) {
	t.Run("different content", func(t *testing.T) {
		ctx := t.Context()
		s := openProjectsStore(t)
		var wg sync.WaitGroup
		res := make([]OutcomeIDs, 2)
		errs := make([]error, 2)
		for i, key := range []string{"one", "two"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[i], errs[i] = s.RecordOutcome(ctx, outcomeRecord("scribe", key))
			}()
		}
		wg.Wait()
		for i := range res {
			if errs[i] != nil || res[i].Duplicate || res[i].OutcomeCardID == 0 {
				t.Errorf("call %d: ids %+v, err %v, want a new outcome", i, res[i], errs[i])
			}
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 4 {
			t.Errorf("cards = %d, want 4", n)
		}
	})

	t.Run("same content", func(t *testing.T) {
		ctx := t.Context()
		s := openProjectsStore(t)
		const calls = 4
		var wg sync.WaitGroup
		res := make([]OutcomeIDs, calls)
		errs := make([]error, calls)
		for i := range calls {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[i], errs[i] = s.RecordOutcome(ctx, outcomeRecord("scribe", "same"))
			}()
		}
		wg.Wait()
		fresh := 0
		for i := range res {
			if errs[i] != nil {
				t.Fatalf("call %d: %v", i, errs[i])
			}
			if !res[i].Duplicate {
				fresh++
			}
			if res[i].OutcomeCardID != res[0].OutcomeCardID {
				t.Errorf("call %d outcome card = %d, want %d", i, res[i].OutcomeCardID, res[0].OutcomeCardID)
			}
		}
		if fresh != 1 {
			t.Errorf("calls with Duplicate false = %d, want 1", fresh)
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 2 {
			t.Errorf("cards = %d, want 2", n)
		}
	})
}

// TestRecordOutcomeEntities checks the entities of the outcome card: the
// record entities plus the existing tech/topic entities of the project whose
// name is a whole word of the outcome text.
//
// @created-by T031
// @spec FR-043
func TestRecordOutcomeEntities(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	scribe, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject scribe: %v", err)
	}
	other, err := s.UpsertProject(ctx, Project{Slug: "other", Name: "Other"})
	if err != nil {
		t.Fatalf("UpsertProject other: %v", err)
	}
	old := outcomeAt.Add(-30 * 24 * time.Hour)
	// Entities of the project: sqlite (whole word in the text), sql (only a part of "SQLite").
	seedSessionCard(ctx, t, s, scribe, "s1", old,
		Entity{Kind: "tech", Name: "SQLite"}, Entity{Kind: "tech", Name: "sql"})
	// An entity of another project must not be used.
	seedSessionCard(ctx, t, s, other, "s2", old, Entity{Kind: "tech", Name: "Redis"})

	rec := outcomeRecord("scribe", "a")
	rec.Cards[0].Card.Summary = "We chose SQLite over Redis for storage."
	ids, err := s.RecordOutcome(ctx, rec)
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	got := entityNames(ctx, t, s, ids.OutcomeCardID)
	for _, want := range []string{"topic:storage", "tech:sqlite"} {
		if !got[want] {
			t.Errorf("outcome card entities = %v, missing %s", got, want)
		}
	}
	for _, bad := range []string{"tech:sql", "tech:redis"} {
		if got[bad] {
			t.Errorf("outcome card entities = %v, must not contain %s", got, bad)
		}
	}
	if dec := entityNames(ctx, t, s, ids.DecisionCardIDs[0]); !dec["topic:storage"] {
		t.Errorf("decision card entities = %v, want topic:storage from the record", dec)
	}
}

// TestRecordOutcomeLinks checks the outcome <-> decision links and the auto
// link to a session card of the same project 2 days earlier with one shared
// entity (FR-045). The session card stays unchanged.
//
// @created-by T031
// @spec FR-045
func TestRecordOutcomeLinks(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	pid, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := seedSessionCard(ctx, t, s, pid, "s1", outcomeAt.Add(-48*time.Hour), Entity{Kind: "topic", Name: "storage"})
	before, err := s.GetCard(ctx, sess)
	if err != nil {
		t.Fatalf("GetCard before: %v", err)
	}
	entsBefore := entityNames(ctx, t, s, sess)

	ids, err := s.RecordOutcome(ctx, outcomeRecord("scribe", "a"))
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}

	links, err := s.ListCardLinks(ctx, ids.OutcomeCardID)
	if err != nil {
		t.Fatalf("ListCardLinks: %v", err)
	}
	has := func(src, dst int64) bool {
		for _, l := range links {
			if l.SrcCardID == src && l.DstCardID == dst && l.Relation == "related" && l.Origin == "auto" {
				return true
			}
		}
		return false
	}
	dec := ids.DecisionCardIDs[0]
	for _, p := range [][2]int64{
		{ids.OutcomeCardID, dec},
		{dec, ids.OutcomeCardID},
		{ids.OutcomeCardID, sess},
		{sess, ids.OutcomeCardID},
	} {
		if !has(p[0], p[1]) {
			t.Errorf("missing related/auto link %d -> %d in %+v", p[0], p[1], links)
		}
	}

	after, err := s.GetCard(ctx, sess)
	if err != nil {
		t.Fatalf("GetCard after: %v", err)
	}
	if after.Title != before.Title || after.Summary != before.Summary || after.Importance != before.Importance ||
		after.Type != before.Type || !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("session card changed: before %+v, after %+v", before, after)
	}
	if entsAfter := entityNames(ctx, t, s, sess); fmt.Sprint(entsAfter) != fmt.Sprint(entsBefore) {
		t.Errorf("session card entities changed: before %v, after %v", entsBefore, entsAfter)
	}
}

// TestRecordOutcomeRollsBack checks that a failure in the middle (the second
// card has an invalid type) leaves no item, card or source row of the call.
//
// @created-by T031
// @spec FR-043
func TestRecordOutcomeRollsBack(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	rec := outcomeRecord("scribe", "bad")
	rec.Cards[1].Card.Type = "no_such_type"
	if _, err := s.RecordOutcome(ctx, rec); err == nil {
		t.Fatal("RecordOutcome with an invalid second card returned nil error")
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM cards`,
		`SELECT COUNT(*) FROM items WHERE kind = 'outcome'`,
		`SELECT COUNT(*) FROM sources WHERE kind = 'outcome'`,
		`SELECT COUNT(*) FROM card_entities`,
		`SELECT COUNT(*) FROM card_links`,
	} {
		if n := countRows(t, s, q); n != 0 {
			t.Errorf("%s = %d, want 0 after rollback", q, n)
		}
	}

	// The same outcome with a valid second card is stored as new, not as a duplicate.
	rec.Cards[1].Card.Type = "decision"
	ids, err := s.RecordOutcome(ctx, rec)
	if err != nil {
		t.Fatalf("RecordOutcome retry: %v", err)
	}
	if ids.Duplicate || ids.OutcomeCardID == 0 {
		t.Errorf("retry ids = %+v, want a new outcome", ids)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 2 {
		t.Errorf("cards after retry = %d, want 2", n)
	}
}

// TestRecordOutcomeRejectsForeignSourceKind checks that a source named
// "Agent outcomes" with another kind is not reused.
//
// @spec FR-043
func TestRecordOutcomeRejectsForeignSourceKind(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sources(kind, name) VALUES ('manual', ?)`, outcomeSourceName); err != nil {
		t.Fatalf("insert source: %v", err)
	}
	if _, err := s.RecordOutcome(ctx, outcomeRecord("scribe", "x")); err == nil {
		t.Fatal("RecordOutcome with a foreign source kind returned nil error")
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items`); n != 0 {
		t.Errorf("items = %d, want 0", n)
	}
}

// TestContainsWholeWord covers the word boundaries of the entity match.
func TestContainsWholeWord(t *testing.T) {
	tests := []struct {
		text, name string
		want       bool
	}{
		{"We use SQLite here", "sqlite", true},
		{"sqlite", "SQLite", true},
		{"sqlite3 is new", "sqlite", false},
		{"my_sqlite", "sqlite", false},
		{"not sqlitex, but sqlite.", "sqlite", true},
		{"use go-arch-lint now", "go-arch-lint", true},
		{"a fts5 index", "fts5 index", true},
		{"Héllo, wörld!", "wörld", true},
		{"wörldly", "wörld", false},
		{"anything", "  ", false},
	}
	for _, tc := range tests {
		if got := containsWholeWord(tc.text, tc.name); got != tc.want {
			t.Errorf("containsWholeWord(%q, %q) = %v, want %v", tc.text, tc.name, got, tc.want)
		}
	}
}
