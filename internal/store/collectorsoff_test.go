package store_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// offCountsBase is the fixed time of the rows that the collector count tests seed.
//
// @created-by T018
var offCountsBase = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

// offSegment describes one seeded segment.
//
// @created-by T018
type offSegment struct {
	status   string
	attempts int
	next     time.Duration // offset of the next attempt from offCountsBase; 0 means none
	batched  bool          // the segment belongs to a batch
}

// offItem describes one seeded item with its segments and its number of cards.
//
// @created-by T018
type offItem struct {
	segments []offSegment
	cards    int
}

// openOffCountsStore opens a fresh ReadWrite store at path.
//
// @created-by T018
func openOffCountsStore(t *testing.T, path string) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// seedOffSource creates a source of the kind with the given items.
//
// @created-by T018
func seedOffSource(t *testing.T, s *store.Store, kind, name string, enabled bool, items ...offItem) {
	t.Helper()
	sourceID, err := s.UpsertSource(t.Context(), store.Source{Kind: kind, Name: name, Enabled: enabled})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", name, err)
	}
	for i, item := range items {
		seedOffItem(t, s, sourceID, fmt.Sprintf("%s-%d", name, i), item)
	}
}

// seedOffItem creates one session item with its segments and cards.
//
// @created-by T018
func seedOffItem(t *testing.T, s *store.Store, sourceID int64, external string, item offItem) {
	t.Helper()
	ctx := t.Context()
	itemID, err := s.CreateItem(ctx, store.Item{
		SourceID: sourceID, ExternalID: external, Kind: "session", OccurredAt: offCountsBase,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", external, err)
	}
	for seq, g := range item.segments {
		segment := store.Segment{
			ItemID: itemID, Seq: seq + 1, StartedAt: offCountsBase, EndedAt: offCountsBase,
			Text: "segment text", ContentHash: fmt.Sprintf("%s-%d", external, seq),
			Status: g.status, Attempts: g.attempts,
		}
		if g.next != 0 {
			next := offCountsBase.Add(g.next)
			segment.NextAttemptAt = &next
		}
		if g.batched {
			batchID := int64(seq + 1)
			segment.BatchID = &batchID
		}
		if _, err := s.CreateSegment(ctx, segment); err != nil {
			t.Fatalf("CreateSegment %s/%d: %v", external, seq+1, err)
		}
	}
	for n := range item.cards {
		if _, err := s.CreateCard(ctx, store.Card{
			ItemID: itemID, Seq: n + 1, Type: "note", Title: "card title", Summary: "card summary",
			Importance: 1, OccurredAt: offCountsBase,
		}); err != nil {
			t.Fatalf("CreateCard %s/%d: %v", external, n+1, err)
		}
	}
}

// seedOffCounts seeds two codex sources (one disabled), one claude_code source with
// every segment state and one manual source that no request asks for.
//
// @created-by T018
func seedOffCounts(t *testing.T, s *store.Store) {
	t.Helper()
	pending := offSegment{status: "pending"}
	carded := offSegment{status: "carded"}
	seedOffSource(t, s, "codex", "codex", true,
		// Several segments and several cards on one item must not multiply the counts.
		offItem{segments: []offSegment{pending, pending, carded}, cards: 2},
		offItem{cards: 1},
		offItem{},
	)
	seedOffSource(t, s, "codex", "codex-old", false,
		offItem{segments: []offSegment{pending, carded}, cards: 3},
	)
	seedOffSource(t, s, "claude_code", "claude", true,
		offItem{segments: []offSegment{
			pending,
			// A requeued batch and a delayed pending segment still wait.
			{status: "pending", batched: true},
			{status: "pending", next: time.Hour},
			// A failed segment with a next attempt waits, due or not.
			{status: "failed", attempts: 1, next: -time.Hour, batched: true},
			{status: "failed", attempts: 2, next: 24 * 365 * time.Hour, batched: true},
			// A failed segment with no next attempt does not wait.
			{status: "failed", attempts: 4, batched: true},
			{status: "processing", batched: true},
			carded,
			{status: "skipped"},
		}},
	)
	seedOffSource(t, s, "manual", "manual", true,
		offItem{segments: []offSegment{pending}, cards: 1},
	)
}

// checkCollectorCounts compares the counts of the kinds with want.
//
// @created-by T018
func checkCollectorCounts(t *testing.T, s *store.Store, kinds []string, want []store.CollectorCount) {
	t.Helper()
	got, err := s.CollectorCounts(t.Context(), kinds)
	if err != nil {
		t.Fatalf("CollectorCounts(%v): %v", kinds, err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("CollectorCounts(%v)\n got %+v\nwant %+v", kinds, got, want)
	}
}

// wantOffCounts is the expected result for the data of seedOffCounts, in the order
// claude_code, codex, cursor.
//
// @created-by T018
func wantOffCounts() []store.CollectorCount {
	return []store.CollectorCount{
		{Kind: "claude_code", Sources: 1, Sessions: 1, Segments: 9, Cards: 0, Waiting: 5},
		{Kind: "codex", Sources: 2, Sessions: 4, Segments: 5, Cards: 6, Waiting: 3},
		{Kind: "cursor"},
	}
}

// TestCollectorCounts checks the counts per source kind: all sources of a kind add
// up, waiting holds pending segments and failed segments with a next attempt, and a
// kind with no source gives zeros.
//
// @created-by T018
// @spec FR-009
func TestCollectorCounts(t *testing.T) {
	s := openOffCountsStore(t, filepath.Join(t.TempDir(), "brain.sqlite"))
	seedOffCounts(t, s)

	checkCollectorCounts(t, s, []string{"claude_code", "codex", "cursor"}, wantOffCounts())
}

// TestCollectorCountsRequestedKinds checks that the result holds only the requested
// kinds, in the requested order, and is empty without kinds.
//
// @created-by T018
// @spec FR-009
func TestCollectorCountsRequestedKinds(t *testing.T) {
	s := openOffCountsStore(t, filepath.Join(t.TempDir(), "brain.sqlite"))
	seedOffCounts(t, s)
	all := wantOffCounts()

	checkCollectorCounts(t, s, []string{"cursor", "codex"}, []store.CollectorCount{all[2], all[1]})
	checkCollectorCounts(t, s, nil, nil)
}

// TestCollectorCountsEmptyStore checks that a store with no source gives one zero
// entry per requested kind.
//
// @created-by T018
// @spec FR-009
func TestCollectorCountsEmptyStore(t *testing.T) {
	s := openOffCountsStore(t, filepath.Join(t.TempDir(), "brain.sqlite"))

	checkCollectorCounts(t, s, []string{"claude_code", "codex"},
		[]store.CollectorCount{{Kind: "claude_code"}, {Kind: "codex"}})
}

// TestCollectorCountsReadOnly checks that a read-only store gives the same counts.
//
// @created-by T018
// @spec FR-009
func TestCollectorCountsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw := openOffCountsStore(t, path)
	seedOffCounts(t, rw)
	if err := rw.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	ro, err := store.Open(t.Context(), path, store.ReadOnly)
	if err != nil {
		t.Fatalf("open read-only store: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	checkCollectorCounts(t, ro, []string{"claude_code", "codex", "cursor"}, wantOffCounts())
}
