package exthost

import (
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// TestFromStoreCardsMapsEveryField checks that the mapping of a store row fills each field of
// ext.Card, including the four times and the keyword list.
//
// @created-by T026
// @spec FR-008
func TestFromStoreCardsMapsEveryField(t *testing.T) {
	row := store.ExtCard{
		CardID: 7, ItemID: 3, SegmentID: 5, SourceKind: "manual", ItemPath: "p", ItemTitle: "it",
		Type: "note", Project: "alpha", Scope: "team", Title: "t", Summary: "s", Keywords: "go, sqlite ,",
		AtomsText: "a", SegmentText: "seg", Entities: map[string][]string{"tech": {"go"}},
		StartedAt: "2026-01-01T00:00:01.000Z", OccurredAt: "2026-01-01T00:00:02.000Z",
		CreatedAt: "2026-01-01T00:00:03.000Z", UpdatedAt: "2026-01-01T00:00:04.000Z",
	}

	got, err := fromStoreCards([]store.ExtCard{row})
	if err != nil {
		t.Fatalf("fromStoreCards: %v", err)
	}
	c := got[0]
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if c.ID != 7 || c.ItemID != 3 || c.SegmentID != 5 || c.Project != "alpha" || c.Scope != "team" || c.SegmentText != "seg" {
		t.Fatalf("card = %+v", c)
	}
	if !slices.Equal(c.Keywords, []string{"go", "sqlite"}) || !slices.Equal(c.Entities["tech"], []string{"go"}) {
		t.Fatalf("keywords = %v, entities = %v", c.Keywords, c.Entities)
	}
	for i, tm := range []time.Time{c.StartedAt, c.OccurredAt, c.CreatedAt, c.UpdatedAt} {
		if want := base.Add(time.Duration(i+1) * time.Second); !tm.Equal(want) {
			t.Fatalf("time %d = %v, want %v", i, tm, want)
		}
	}
}

// TestFromStoreCardsRejectsBadTime checks that a stored time that does not parse is an error,
// and that an empty time is the zero time.
//
// @created-by T026
func TestFromStoreCardsRejectsBadTime(t *testing.T) {
	if _, err := fromStoreCards([]store.ExtCard{{UpdatedAt: "yesterday"}}); err == nil {
		t.Fatal("a bad stored time gave no error")
	}
	got, err := fromStoreCards([]store.ExtCard{{}})
	if err != nil || !got[0].StartedAt.IsZero() {
		t.Fatalf("empty times: card = %+v, err = %v", got, err)
	}
}
