package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// openItemsStore opens a fresh ReadWrite store and seeds one source and one project.
// It returns the store, the source ID and the project ID.
//
// @created-by T012
func openItemsStore(t *testing.T) (*Store, int64, int64) {
	t.Helper()
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	res, err := s.db.ExecContext(ctx,
		`INSERT INTO sources(kind, name) VALUES ('manual', 'items-test')`)
	if err != nil {
		t.Fatalf("insert source: %v", err)
	}
	sourceID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("source id: %v", err)
	}
	projectID, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	return s, sourceID, projectID
}

// validItem returns an item that passes all validation rules.
//
// @created-by T012
func validItem(sourceID int64, external string) Item {
	return Item{
		SourceID:   sourceID,
		ExternalID: external,
		Kind:       "session",
		OccurredAt: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
	}
}

// validSegment returns a segment that passes all validation rules.
//
// @created-by T012
func validSegment(itemID int64, seq int) Segment {
	return Segment{
		ItemID:      itemID,
		Seq:         seq,
		StartedAt:   time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC),
		EndedAt:     time.Date(2026, 3, 1, 12, 5, 0, 0, time.UTC),
		Text:        "user asked about FTS5",
		ContentHash: "abc123",
	}
}

// TestItemCreateAndGet checks that every item field round-trips.
//
// @created-by T012
// @spec FR-007
func TestItemCreateAndGet(t *testing.T) {
	ctx := t.Context()
	s, sourceID, projectID := openItemsStore(t)

	started := time.Date(2026, 3, 1, 11, 0, 0, 0, time.FixedZone("CET", 3600))
	in := validItem(sourceID, "sess-1")
	in.ProjectID = &projectID
	in.Title = "How to set up FTS5"
	in.URL = "file:///tmp/sess-1.jsonl"
	in.Author = "alex"
	in.MetaJSON = `{"cwd":"/p/scribe"}`
	in.StartedAt = &started

	id, err := s.CreateItem(ctx, in)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	got, err := s.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if got.ID != id || got.SourceID != sourceID || got.ExternalID != "sess-1" ||
		got.Kind != "session" || got.Title != in.Title || got.URL != in.URL ||
		got.Author != "alex" || got.MetaJSON != in.MetaJSON {
		t.Errorf("unexpected item: %+v", got)
	}
	if got.ProjectID == nil || *got.ProjectID != projectID {
		t.Errorf("ProjectID = %v, want %d", got.ProjectID, projectID)
	}
	if got.StartedAt == nil || !got.StartedAt.Equal(started) || got.StartedAt.Location() != time.UTC {
		t.Errorf("StartedAt = %v, want %v in UTC", got.StartedAt, started)
	}
	if !got.OccurredAt.Equal(in.OccurredAt) || got.OccurredAt.Location() != time.UTC {
		t.Errorf("OccurredAt = %v, want %v in UTC", got.OccurredAt, in.OccurredAt)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Error("CreatedAt or UpdatedAt is zero")
	}
}

// TestItemDefaults checks optional fields: nil project, nil start, default meta.
//
// @created-by T012
// @spec FR-007
func TestItemDefaults(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)

	id, err := s.CreateItem(ctx, validItem(sourceID, "min"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	got, err := s.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if got.ProjectID != nil || got.StartedAt != nil {
		t.Errorf("want nil ProjectID and StartedAt, got %v and %v", got.ProjectID, got.StartedAt)
	}
	if got.MetaJSON != "{}" || got.Title != "" || got.URL != "" || got.Author != "" {
		t.Errorf("unexpected defaults: %+v", got)
	}
}

// TestItemGetMissing checks that a missing item wraps ErrNotFound.
//
// @created-by T012
// @spec FR-007
func TestItemGetMissing(t *testing.T) {
	s, _, _ := openItemsStore(t)
	if _, err := s.GetItem(t.Context(), 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetItem err = %v, want ErrNotFound", err)
	}
}

// TestItemUpdate checks that UpdateItem changes fields and bumps updated_at.
//
// @created-by T012
// @spec FR-007
func TestItemUpdate(t *testing.T) {
	ctx := t.Context()
	s, sourceID, projectID := openItemsStore(t)

	id, err := s.CreateItem(ctx, validItem(sourceID, "upd"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE items SET updated_at = '2000-01-01T00:00:00Z' WHERE id = ?`, id); err != nil {
		t.Fatalf("age updated_at: %v", err)
	}

	in, err := s.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	in.Title = "new title"
	in.ProjectID = &projectID
	in.OccurredAt = time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	if err := s.UpdateItem(ctx, in); err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}

	got, err := s.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if got.Title != "new title" || got.ProjectID == nil || *got.ProjectID != projectID ||
		!got.OccurredAt.Equal(in.OccurredAt) {
		t.Errorf("update not applied: %+v", got)
	}
	if !got.UpdatedAt.After(time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("UpdatedAt = %v, want bumped", got.UpdatedAt)
	}
}

// TestItemUpdateMissing checks that updating a missing item wraps ErrNotFound.
//
// @created-by T012
// @spec FR-007
func TestItemUpdateMissing(t *testing.T) {
	s, sourceID, _ := openItemsStore(t)
	it := validItem(sourceID, "ghost")
	it.ID = 999
	if err := s.UpdateItem(t.Context(), it); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateItem err = %v, want ErrNotFound", err)
	}
}

// TestItemCaseKind checks that the item kind case is not a core kind: it is refused until a
// module registers it as a derived kind, and accepted after that (T052).
//
// @created-by T005
// @modified-by T052
// @spec FR-020
func TestItemCaseKind(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)

	it := validItem(sourceID, "42")
	it.Kind = "case"
	if _, err := s.CreateItem(ctx, it); err == nil {
		t.Fatal("CreateItem case before the registration: err = nil, want an invalid item error")
	}
	registerLegacyCaseKind(s)
	id, err := s.CreateItem(ctx, it)
	if err != nil {
		t.Fatalf("CreateItem case: %v", err)
	}
	got, err := s.GetItem(ctx, id)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if got.Kind != "case" {
		t.Errorf("Kind = %q, want case", got.Kind)
	}
}

// TestItemRejectsInvalid checks validation and the unique (source, external ID) rule.
//
// @created-by T012
// @spec FR-007
func TestItemRejectsInvalid(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)

	cases := map[string]func(*Item){
		"empty external id": func(i *Item) { i.ExternalID = " " },
		"unknown kind":      func(i *Item) { i.Kind = "tweet" },
		"zero occurred_at":  func(i *Item) { i.OccurredAt = time.Time{} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			it := validItem(sourceID, "bad")
			mutate(&it)
			if _, err := s.CreateItem(ctx, it); !errors.Is(err, ErrInvalidItem) {
				t.Errorf("CreateItem err = %v, want ErrInvalidItem", err)
			}
			it.ID = 1
			if err := s.UpdateItem(ctx, it); !errors.Is(err, ErrInvalidItem) {
				t.Errorf("UpdateItem err = %v, want ErrInvalidItem", err)
			}
		})
	}

	if _, err := s.CreateItem(ctx, validItem(sourceID, "dup")); err != nil {
		t.Fatalf("first CreateItem: %v", err)
	}
	if _, err := s.CreateItem(ctx, validItem(sourceID, "dup")); err == nil {
		t.Error("duplicate (source_id, external_id) was accepted")
	}
}

// TestSegmentCreateAndGet checks that every segment field round-trips.
//
// @created-by T012
// @spec FR-007
func TestSegmentCreateAndGet(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)
	itemID, err := s.CreateItem(ctx, validItem(sourceID, "seg"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	batch := int64(7)
	next := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	in := validSegment(itemID, 0)
	in.Kind = "run"
	in.FromUUID = "u1"
	in.ToUUID = "u2"
	in.StatsJSON = `{"tool_calls":3}`
	in.Redactions = 2
	in.BatchID = &batch
	in.Status = "failed"
	in.SkipReason = "too short"
	in.Attempts = 3
	in.NextAttemptAt = &next
	in.LastError = "boom"

	id, err := s.CreateSegment(ctx, in)
	if err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	got, err := s.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("GetSegment: %v", err)
	}
	if got.ID != id || got.ItemID != itemID || got.Seq != 0 || got.Kind != "run" ||
		got.FromUUID != "u1" || got.ToUUID != "u2" || got.Text != in.Text ||
		got.StatsJSON != in.StatsJSON || got.ContentHash != "abc123" ||
		got.Redactions != 2 || got.Status != "failed" || got.SkipReason != "too short" ||
		got.Attempts != 3 || got.LastError != "boom" {
		t.Errorf("unexpected segment: %+v", got)
	}
	if got.BatchID == nil || *got.BatchID != batch {
		t.Errorf("BatchID = %v, want %d", got.BatchID, batch)
	}
	if got.NextAttemptAt == nil || !got.NextAttemptAt.Equal(next) {
		t.Errorf("NextAttemptAt = %v, want %v", got.NextAttemptAt, next)
	}
	if !got.StartedAt.Equal(in.StartedAt) || !got.EndedAt.Equal(in.EndedAt) || got.CreatedAt.IsZero() {
		t.Errorf("unexpected times: %+v", got)
	}
}

// TestSegmentDefaults checks the default kind, status, stats and text length.
//
// @created-by T012
// @spec FR-007
func TestSegmentDefaults(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)
	itemID, err := s.CreateItem(ctx, validItem(sourceID, "segdef"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	in := validSegment(itemID, 0)
	in.Text = "héllo wörl"
	id, err := s.CreateSegment(ctx, in)
	if err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	got, err := s.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("GetSegment: %v", err)
	}
	if got.Kind != "dialog" || got.Status != "pending" || got.StatsJSON != "{}" {
		t.Errorf("unexpected defaults: %+v", got)
	}
	if got.TextChars != 10 {
		t.Errorf("TextChars = %d, want 10 (runes)", got.TextChars)
	}
	if got.BatchID != nil || got.NextAttemptAt != nil {
		t.Errorf("want nil BatchID and NextAttemptAt, got %v and %v", got.BatchID, got.NextAttemptAt)
	}
}

// TestSegmentGetMissing checks that a missing segment wraps ErrNotFound.
//
// @created-by T012
// @spec FR-007
func TestSegmentGetMissing(t *testing.T) {
	s, _, _ := openItemsStore(t)
	if _, err := s.GetSegment(t.Context(), 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSegment err = %v, want ErrNotFound", err)
	}
}

// TestSegmentRejectsInvalid checks validation and the unique (item, seq) rule.
//
// @created-by T012
// @spec FR-007
func TestSegmentRejectsInvalid(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)
	itemID, err := s.CreateItem(ctx, validItem(sourceID, "segbad"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	cases := map[string]func(*Segment){
		"unknown kind":   func(g *Segment) { g.Kind = "chat" },
		"unknown status": func(g *Segment) { g.Status = "done" },
		"empty text":     func(g *Segment) { g.Text = "" },
		"empty hash":     func(g *Segment) { g.ContentHash = "" },
		"zero started":   func(g *Segment) { g.StartedAt = time.Time{} },
		"zero ended":     func(g *Segment) { g.EndedAt = time.Time{} },
		"negative seq":   func(g *Segment) { g.Seq = -1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			g := validSegment(itemID, 0)
			mutate(&g)
			if _, err := s.CreateSegment(ctx, g); !errors.Is(err, ErrInvalidSegment) {
				t.Errorf("CreateSegment err = %v, want ErrInvalidSegment", err)
			}
		})
	}

	if _, err := s.CreateSegment(ctx, validSegment(itemID, 0)); err != nil {
		t.Fatalf("first CreateSegment: %v", err)
	}
	if _, err := s.CreateSegment(ctx, validSegment(itemID, 0)); err == nil {
		t.Error("duplicate (item_id, seq) was accepted")
	}
	if _, err := s.CreateSegment(ctx, validSegment(999, 5)); err == nil {
		t.Error("segment with a missing item was accepted")
	}
}

// TestListSegmentsByItem checks the order by seq and the item filter.
//
// @created-by T012
// @spec FR-007
func TestListSegmentsByItem(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)
	a, err := s.CreateItem(ctx, validItem(sourceID, "a"))
	if err != nil {
		t.Fatalf("CreateItem a: %v", err)
	}
	b, err := s.CreateItem(ctx, validItem(sourceID, "b"))
	if err != nil {
		t.Fatalf("CreateItem b: %v", err)
	}
	for _, seq := range []int{2, 0, 1} {
		if _, err := s.CreateSegment(ctx, validSegment(a, seq)); err != nil {
			t.Fatalf("CreateSegment a/%d: %v", seq, err)
		}
	}
	if _, err := s.CreateSegment(ctx, validSegment(b, 0)); err != nil {
		t.Fatalf("CreateSegment b: %v", err)
	}

	got, err := s.ListSegmentsByItem(ctx, a)
	if err != nil {
		t.Fatalf("ListSegmentsByItem: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for i, g := range got {
		if g.Seq != i || g.ItemID != a {
			t.Errorf("got[%d] = seq %d item %d, want seq %d item %d", i, g.Seq, g.ItemID, i, a)
		}
	}

	empty, err := s.ListSegmentsByItem(ctx, 999)
	if err != nil {
		t.Fatalf("ListSegmentsByItem missing: %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("len = %d, want 0", len(empty))
	}
}

// TestItemsReadOnly checks that writes fail with ErrReadOnly in read-only mode.
//
// @created-by T012
// @spec FR-007
func TestItemsReadOnly(t *testing.T) {
	ctx := t.Context()
	ro, _, _ := openItemsStore(t)
	ro.mode = ReadOnly

	if _, err := ro.CreateItem(ctx, validItem(1, "x")); !errors.Is(err, ErrReadOnly) {
		t.Errorf("CreateItem err = %v, want ErrReadOnly", err)
	}
	it := validItem(1, "x")
	it.ID = 1
	if err := ro.UpdateItem(ctx, it); !errors.Is(err, ErrReadOnly) {
		t.Errorf("UpdateItem err = %v, want ErrReadOnly", err)
	}
	if _, err := ro.CreateSegment(ctx, validSegment(1, 0)); !errors.Is(err, ErrReadOnly) {
		t.Errorf("CreateSegment err = %v, want ErrReadOnly", err)
	}
}
