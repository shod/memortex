package store

import (
	"testing"
	"time"
)

// TestNewestSegmentEndEmpty checks that a store without segments reports none.
//
// @created-by fix-029-review
// @spec FR-010
func TestNewestSegmentEndEmpty(t *testing.T) {
	s, _, _ := openItemsStore(t)

	_, ok, err := s.NewestSegmentEnd(t.Context())
	if err != nil {
		t.Fatalf("NewestSegmentEnd: %v", err)
	}
	if ok {
		t.Fatal("ok = true for a store without segments, want false")
	}
}

// TestNewestSegmentEndPicksNewestOfEnabledSources checks that the newest end
// time wins and that a segment of a disabled source does not count.
//
// @created-by fix-029-review
// @spec FR-010
func TestNewestSegmentEndPicksNewestOfEnabledSources(t *testing.T) {
	ctx := t.Context()
	s, sourceID, _ := openItemsStore(t)

	itemID, err := s.CreateItem(ctx, validItem(sourceID, "sess-1"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	older := validSegment(itemID, 1)
	newer := validSegment(itemID, 2)
	newer.StartedAt = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	newer.EndedAt = time.Date(2026, 3, 2, 9, 30, 0, 0, time.UTC)
	newer.ContentHash = "def456"
	for _, g := range []Segment{older, newer} {
		if _, err := s.CreateSegment(ctx, g); err != nil {
			t.Fatalf("CreateSegment: %v", err)
		}
	}

	res, err := s.db.ExecContext(ctx, `INSERT INTO sources(kind, name, enabled) VALUES ('manual', 'off', 0)`)
	if err != nil {
		t.Fatalf("insert disabled source: %v", err)
	}
	offID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("source id: %v", err)
	}
	offItem, err := s.CreateItem(ctx, validItem(offID, "sess-off"))
	if err != nil {
		t.Fatalf("CreateItem disabled: %v", err)
	}
	newest := validSegment(offItem, 1)
	newest.StartedAt = time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	newest.EndedAt = time.Date(2026, 4, 1, 9, 30, 0, 0, time.UTC)
	if _, err := s.CreateSegment(ctx, newest); err != nil {
		t.Fatalf("CreateSegment disabled: %v", err)
	}

	got, ok, err := s.NewestSegmentEnd(ctx)
	if err != nil {
		t.Fatalf("NewestSegmentEnd: %v", err)
	}
	if !ok || !got.Equal(newer.EndedAt) {
		t.Fatalf("NewestSegmentEnd = %v, %v; want %v, true", got, ok, newer.EndedAt)
	}
}
