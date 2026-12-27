package store

import (
	"strings"
	"testing"
	"time"
)

// noteAt is the call time of the notes in these tests.
var noteAt = time.Date(2026, 11, 12, 9, 30, 0, 0, time.UTC)

// noteRecord returns a valid note record; the key makes the external_id unique.
//
// @created-by T002
func noteRecord(key string) NoteRecord {
	return NoteRecord{
		Key: "note:" + key, Type: "note", Title: "Note " + key, Summary: "Remember the " + key + " rule.",
		AtomsJSON: `[]`, Keywords: "alpha beta", At: noteAt,
	}
}

// TestRecordNoteCreatesRows checks the first call: source, item, card and fields.
//
// @created-by T002
// @spec FR-001
func TestRecordNoteCreatesRows(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	rec := noteRecord("a")
	rec.Type, rec.AtomsJSON = "decision", `[{"type":"reason","text":"because"}]`
	ids, err := s.RecordNote(ctx, rec)
	if err != nil {
		t.Fatalf("RecordNote: %v", err)
	}
	if ids.Duplicate || ids.CardID == 0 {
		t.Fatalf("ids = %+v, want a new card", ids)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'manual' AND name = 'manual'`); n != 1 {
		t.Errorf("manual sources = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'note' AND external_id = 'note:a'`); n != 1 {
		t.Errorf("note items = %d, want 1", n)
	}
	c, err := s.GetCard(ctx, ids.CardID)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if c.Type != "decision" || c.Title != rec.Title || c.Summary != rec.Summary || c.Keywords != rec.Keywords ||
		c.AtomsJSON != rec.AtomsJSON || c.Importance != 4 || !c.OccurredAt.Equal(noteAt) {
		t.Errorf("card = %+v, want the fields of the record, importance 4, occurred_at %v", c, noteAt)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}

	// A second note reuses the source.
	if _, err := s.RecordNote(ctx, noteRecord("b")); err != nil {
		t.Fatalf("second RecordNote: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'manual'`); n != 1 {
		t.Errorf("manual sources after two notes = %d, want 1", n)
	}
}

// TestRecordNoteProject checks a nil project, an unknown slug and a known slug.
//
// @created-by T002
// @spec FR-001
func TestRecordNoteProject(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	none, err := s.RecordNote(ctx, noteRecord("none"))
	if err != nil {
		t.Fatalf("RecordNote without project: %v", err)
	}
	if c, err := s.GetCard(ctx, none.CardID); err != nil || c.ProjectID != nil {
		t.Errorf("card without project: project = %v, err = %v, want NULL", c.ProjectID, err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE project_id IS NULL AND kind = 'note'`); n != 1 {
		t.Errorf("items with NULL project = %d, want 1", n)
	}

	rec := noteRecord("proj")
	rec.Project = "newproj"
	ids, err := s.RecordNote(ctx, rec)
	if err != nil {
		t.Fatalf("RecordNote with new project: %v", err)
	}
	p, err := s.GetProjectBySlug(ctx, "newproj")
	if err != nil {
		t.Fatalf("project was not created: %v", err)
	}
	if c, err := s.GetCard(ctx, ids.CardID); err != nil || c.ProjectID == nil || *c.ProjectID != p.ID {
		t.Errorf("card project = %v, err = %v, want %d", c.ProjectID, err, p.ID)
	}

	rec2 := noteRecord("proj2")
	rec2.Project = "newproj"
	if _, err := s.RecordNote(ctx, rec2); err != nil {
		t.Fatalf("RecordNote with known project: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM projects`); n != 1 {
		t.Errorf("projects = %d, want 1", n)
	}
}

// TestRecordNoteDuplicate checks that the same key returns the existing card
// and adds no row.
//
// @created-by T002
// @spec FR-001
func TestRecordNoteDuplicate(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	first, err := s.RecordNote(ctx, noteRecord("a"))
	if err != nil {
		t.Fatalf("first RecordNote: %v", err)
	}
	second, err := s.RecordNote(ctx, noteRecord("a"))
	if err != nil {
		t.Fatalf("second RecordNote: %v", err)
	}
	if !second.Duplicate || second.CardID != first.CardID {
		t.Errorf("second = %+v, want Duplicate true and card %d", second, first.CardID)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE kind = 'note'`); n != 1 {
		t.Errorf("note items = %d, want 1", n)
	}
}

// TestRecordNoteTags checks that each tag becomes a topic entity of the card.
//
// @created-by T002
// @spec FR-001
func TestRecordNoteTags(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	rec := noteRecord("tags")
	rec.Tags = []string{"storage", "area:sync"}
	ids, err := s.RecordNote(ctx, rec)
	if err != nil {
		t.Fatalf("RecordNote: %v", err)
	}
	got := entityNames(ctx, t, s, ids.CardID)
	for _, want := range []string{"topic:storage", "topic:area:sync"} {
		if !got[want] {
			t.Errorf("card entities = %v, missing %s", got, want)
		}
	}
	if len(got) != 2 {
		t.Errorf("card entities = %v, want exactly 2", got)
	}
}

// TestRecordNoteLinks checks the existing link rule: a card of the same project
// 2 days earlier gets a related/auto link in both directions.
//
// @created-by T002
// @spec FR-001
func TestRecordNoteLinks(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	pid, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := seedSessionCard(ctx, t, s, pid, "s1", noteAt.Add(-48*time.Hour), Entity{Kind: "topic", Name: "storage"})

	rec := noteRecord("link")
	rec.Project, rec.Tags = "scribe", []string{"storage"}
	ids, err := s.RecordNote(ctx, rec)
	if err != nil {
		t.Fatalf("RecordNote: %v", err)
	}
	links, err := s.ListCardLinks(ctx, ids.CardID)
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
	if !has(ids.CardID, sess) || !has(sess, ids.CardID) {
		t.Errorf("links = %+v, want related/auto in both directions with card %d", links, sess)
	}
}

// TestRecordNoteTextEntities checks that a note without tags gets the project
// entities named in its text, so the link rule can link it (FR-008). Entities
// of another project are not used.
//
// @created-by T002
// @spec FR-008
func TestRecordNoteTextEntities(t *testing.T) {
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
	sess := seedSessionCard(ctx, t, s, scribe, "s1", noteAt.Add(-48*time.Hour), Entity{Kind: "tech", Name: "SQLite"})
	seedSessionCard(ctx, t, s, other, "s2", noteAt.Add(-48*time.Hour), Entity{Kind: "tech", Name: "Redis"})

	rec := noteRecord("text")
	rec.Project, rec.Summary = "scribe", "We chose SQLite over Redis."
	ids, err := s.RecordNote(ctx, rec)
	if err != nil {
		t.Fatalf("RecordNote: %v", err)
	}
	got := entityNames(ctx, t, s, ids.CardID)
	if !got["tech:sqlite"] || got["tech:redis"] {
		t.Errorf("card entities = %v, want tech:sqlite and no tech:redis", got)
	}
	links, err := s.ListCardLinks(ctx, ids.CardID)
	if err != nil {
		t.Fatalf("ListCardLinks: %v", err)
	}
	linked := false
	for _, l := range links {
		if l.SrcCardID == ids.CardID && l.DstCardID == sess {
			linked = true
		}
	}
	if !linked {
		t.Errorf("links = %+v, want a link to the session card %d", links, sess)
	}
}

// TestRecordNoteSourceKindConflict checks that a source named manual with
// another kind gives an error and stores nothing.
//
// @created-by T002
// @spec FR-001
func TestRecordNoteSourceKindConflict(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if _, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "manual", Namespace: "personal", Enabled: true}); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	_, err := s.RecordNote(ctx, noteRecord("a"))
	if err == nil || !strings.Contains(err.Error(), "manual") {
		t.Fatalf("RecordNote error = %v, want an error that names the source manual", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
}
