package mcpserver

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T021
// @spec FR-014

// mdFixture is a store with one markdown card and one plain card.
type mdFixture struct {
	st         *store.Store
	markdownID int64
	plainID    int64
}

// newMDFixture seeds the markdown source "markdown:notes" with the file "adr/0003.md". The batch
// of the markdown card has two doc segments; the first one has the heading "Decision".
//
// @created-by T021
func newMDFixture(t *testing.T) mdFixture {
	t.Helper()
	return newMDFixtureMeta(t, "{}")
}

// newMDFixtureMeta is newMDFixture with the given meta_json on the markdown item.
//
// @created-by T038
func newMDFixtureMeta(t *testing.T, meta string) mdFixture {
	t.Helper()
	ctx := t.Context()
	st := newStore(t)
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "markdown:notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	res, err := st.ApplyDocUpdate(ctx, store.DocUpdate{
		SourceID: srcID, ExternalID: "md:fixture-1", Path: "adr/0003.md", Title: "ADR 3",
		MetaJSON: meta, OccurredAt: now, File: store.SourceFile{Path: "adr/0003.md"},
		Parts: []store.DocPart{
			{Text: "Use SQLite FTS5 for search.", Heading: "Decision", Part: 1, Parts: 1},
			{Text: "Postgres was too heavy.", Heading: "Alternatives", Part: 1, Parts: 1},
		},
	})
	if err != nil {
		t.Fatalf("ApplyDocUpdate: %v", err)
	}
	batch, err := st.NextBatch(ctx, now, func(segs []store.Segment) []store.Segment { return segs })
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	if len(batch.Segments) != 2 {
		t.Fatalf("batch has %d segments, want 2", len(batch.Segments))
	}
	batchID := batch.ID
	mdID, err := st.CreateCard(ctx, store.Card{
		ItemID: res.ItemID, SegmentID: &batch.Segments[0].ID, BatchID: &batchID, Seq: 1,
		Namespace: "personal", Type: "decision", Title: "mdmcpword markdown decision",
		Summary: "mdmcpword stored in a file", AtomsJSON: "[]", Importance: 2, OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("create markdown card: %v", err)
	}
	plain := seedCards(t, st, []store.Card{{
		Namespace: "personal", Type: "note", Title: "mdmcpword plain note",
		Summary: "mdmcpword in a session", AtomsJSON: "[]", Importance: 2, OccurredAt: now,
	}})
	return mdFixture{st: st, markdownID: mdID, plainID: plain[0].ID}
}

// TestMarkdownSearchItems checks that a markdown item of the search tool carries path, section
// and source, and that another card carries none of them.
//
// @created-by T021
// @spec FR-014
func TestMarkdownSearchItems(t *testing.T) {
	f := newMDFixture(t)
	cs := connectStore(t, f.st)
	res := callTool(t, cs, "search", map[string]any{"query": "mdmcpword"})
	if res.IsError {
		t.Fatalf("search: isError; text %q", resultText(t, res))
	}
	var ans SearchAnswer
	decodeStructured(t, res, &ans)
	seen := map[int64]bool{}
	for _, c := range ans.Cards {
		switch c.ID {
		case f.markdownID:
			seen[c.ID] = true
			if c.Path != "adr/0003.md" || c.Section != "Decision" || c.Source != "markdown:notes" {
				t.Errorf("markdown item = path %q, section %q, source %q; want adr/0003.md, Decision, markdown:notes",
					c.Path, c.Section, c.Source)
			}
		case f.plainID:
			seen[c.ID] = true
			if c.Path != "" || c.Section != "" || c.Source != "" {
				t.Errorf("plain item = path %q, section %q, source %q; want all empty", c.Path, c.Section, c.Source)
			}
		}
	}
	if len(seen) != 2 {
		t.Fatalf("answer %+v lacks one of the cards %d, %d", ans.Cards, f.markdownID, f.plainID)
	}
}

// TestMarkdownGetCard checks that get_card of a markdown card carries path, section and the
// source "markdown:<name>".
//
// @created-by T021
// @spec FR-014
func TestMarkdownGetCard(t *testing.T) {
	f := newMDFixture(t)
	_, fc := getCard(t, f.st, f.markdownID)
	if fc.Path != "adr/0003.md" {
		t.Errorf("path = %q, want adr/0003.md", fc.Path)
	}
	if fc.Section != "Decision" {
		t.Errorf("section = %q, want Decision", fc.Section)
	}
	if fc.Source.Source != "markdown:notes" {
		t.Errorf("source = %q, want markdown:notes", fc.Source.Source)
	}

	_, plain := getCard(t, f.st, f.plainID)
	if plain.Path != "" || plain.Section != "" {
		t.Errorf("plain card path %q, section %q; want both empty", plain.Path, plain.Section)
	}
}

// TestGetCardFrontmatter checks that get_card of a markdown card carries the frontmatter object
// in the JSON and a sorted "Frontmatter:" block in the text, and that a plain card has none.
//
// @created-by T038
// @spec FR-022
func TestGetCardFrontmatter(t *testing.T) {
	f := newMDFixtureMeta(t, `{"frontmatter":{"title":"ADR 3","tags":["db","fts"],"draft":true}}`)
	text, fc := getCard(t, f.st, f.markdownID)
	want := map[string]any{"title": "ADR 3", "tags": []any{"db", "fts"}, "draft": true}
	if !reflect.DeepEqual(fc.Frontmatter, want) {
		t.Errorf("frontmatter = %#v, want %#v", fc.Frontmatter, want)
	}
	block := "Frontmatter:\n  draft: true\n  tags: db, fts\n  title: ADR 3\n"
	if !strings.Contains(text, block) {
		t.Errorf("text lacks the block %q:\n%s", block, text)
	}

	plainText, plain := getCard(t, f.st, f.plainID)
	if plain.Frontmatter != nil || strings.Contains(plainText, "Frontmatter:") {
		t.Errorf("plain card frontmatter = %v, text %q; want none", plain.Frontmatter, plainText)
	}
}
