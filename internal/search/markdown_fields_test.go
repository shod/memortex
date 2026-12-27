package search

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T021
// @spec FR-014

// mdFieldsFixture is a store with one markdown card and one plain card. Both match the
// word "mdfieldword".
type mdFieldsFixture struct {
	searcher   *Searcher
	markdownID int64
	plainID    int64
}

// newMDFieldsFixture seeds the markdown source "markdown:notes" with the file
// "adr/0003.md". The batch of the card holds two doc segments; the first one has the
// heading "Decision". The plain card belongs to a manual source and has no markdown fields.
//
// @created-by T021
func newMDFieldsFixture(t *testing.T) mdFieldsFixture {
	t.Helper()
	ctx := t.Context()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	srcID, err := s.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "markdown:notes", Enabled: true})
	if err != nil {
		t.Fatalf("upsert markdown source: %v", err)
	}
	res, err := s.ApplyDocUpdate(ctx, store.DocUpdate{
		SourceID: srcID, ExternalID: "md:fixture-1", Path: "adr/0003.md", Title: "ADR 3",
		MetaJSON: "{}", OccurredAt: now, File: store.SourceFile{Path: "adr/0003.md"},
		Parts: []store.DocPart{
			{Text: "Use SQLite FTS5 for search.", Heading: "Decision", Part: 1, Parts: 1},
			{Text: "Postgres was too heavy.", Heading: "Alternatives", Part: 1, Parts: 1},
		},
	})
	if err != nil {
		t.Fatalf("ApplyDocUpdate: %v", err)
	}
	batch, err := s.NextBatch(ctx, now, func(segs []store.Segment) []store.Segment { return segs })
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	if len(batch.Segments) != 2 {
		t.Fatalf("batch has %d segments, want 2", len(batch.Segments))
	}
	batchID := batch.ID
	mdCard, err := s.CreateCard(ctx, store.Card{
		ItemID: res.ItemID, SegmentID: &batch.Segments[0].ID, BatchID: &batchID, Seq: 1,
		Namespace: "personal", Type: "decision", Title: "mdfieldword markdown decision",
		Summary: "mdfieldword stored in a file", AtomsJSON: "[]", Importance: 2, OccurredAt: now,
		Model: "test-model", PromptVersion: 1,
	})
	if err != nil {
		t.Fatalf("create markdown card: %v", err)
	}

	plainSrc, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "plain-source", Enabled: true})
	if err != nil {
		t.Fatalf("upsert plain source: %v", err)
	}
	plainItem, err := s.CreateItem(ctx, store.Item{SourceID: plainSrc, ExternalID: "plain-1", Kind: "note", OccurredAt: now})
	if err != nil {
		t.Fatalf("create plain item: %v", err)
	}
	plainCard, err := s.CreateCard(ctx, store.Card{
		ItemID: plainItem, Seq: 1, Namespace: "personal", Type: "note", Title: "mdfieldword plain note",
		Summary: "mdfieldword in a session", AtomsJSON: "[]", Importance: 2, OccurredAt: now,
		Model: "test-model", PromptVersion: 1,
	})
	if err != nil {
		t.Fatalf("create plain card: %v", err)
	}
	return mdFieldsFixture{
		searcher:   New(s, WithClock(func() time.Time { return now })),
		markdownID: mdCard, plainID: plainCard,
	}
}

// TestMarkdownResultFields checks that a markdown card carries the file path (the item url),
// the heading of the first segment of its batch and the source name.
//
// @created-by T021
// @spec FR-014
func TestMarkdownResultFields(t *testing.T) {
	f := newMDFieldsFixture(t)
	res, err := f.searcher.Search(t.Context(), Query{Text: "mdfieldword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var found bool
	for _, r := range res {
		if r.CardID != f.markdownID {
			continue
		}
		found = true
		if r.Path != "adr/0003.md" {
			t.Errorf("Path = %q, want %q", r.Path, "adr/0003.md")
		}
		if r.Section != "Decision" {
			t.Errorf("Section = %q, want %q", r.Section, "Decision")
		}
		if r.SourceName != "markdown:notes" {
			t.Errorf("SourceName = %q, want %q", r.SourceName, "markdown:notes")
		}
	}
	if !found {
		t.Fatalf("markdown card %d is not in the results %+v", f.markdownID, res)
	}
}

// TestMarkdownFieldsEmptyForOtherCards checks that a card of another source has empty Path and
// Section.
//
// @created-by T021
// @spec FR-014
func TestMarkdownFieldsEmptyForOtherCards(t *testing.T) {
	f := newMDFieldsFixture(t)
	res, err := f.searcher.Search(t.Context(), Query{Text: "mdfieldword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var found bool
	for _, r := range res {
		if r.CardID != f.plainID {
			continue
		}
		found = true
		if r.Path != "" || r.Section != "" {
			t.Errorf("plain card has Path %q and Section %q, want both empty", r.Path, r.Section)
		}
	}
	if !found {
		t.Fatalf("plain card %d is not in the results %+v", f.plainID, res)
	}
}
