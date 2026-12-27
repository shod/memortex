package codex

import (
	"reflect"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T025
// @spec FR-011

// backfillSessionCount is the number of generated sessions in the backfill tests.
const backfillSessionCount = 50

// backfillDays are the three day folders the generated sessions go to.
var backfillDays = []string{"2026/11/25", "2026/11/26", "2026/11/27"}

// putBackfillSessions writes backfillSessionCount generated sessions, spread over
// the three day folders, and returns their ids.
func (e *e2eEnv) putBackfillSessions() []string {
	e.t.Helper()
	ids := make([]string, 0, backfillSessionCount)
	for i := 1; i <= backfillSessionCount; i++ {
		id := uuid(i)
		e.put(backfillDays[i%len(backfillDays)], id, dialogRollout(id, fixtureCwd).all())
		ids = append(ids, id)
	}
	return ids
}

// progress returns the backfill progress of the env source.
func (e *e2eEnv) progress() store.Progress {
	e.t.Helper()
	all, err := e.st.BackfillProgress(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	return all[e.srcID]
}

// claudeSnapshot holds every stored row of the seeded Claude Code source.
type claudeSnapshot struct {
	Source   store.Source
	Item     store.Item
	Segments []store.Segment
	Card     store.Card
	Files    []store.SourceFile
}

// seedClaudeCode adds a claude_code source with one item, one carded segment,
// one card and one source file, and returns the source id and the card id.
func (e *e2eEnv) seedClaudeCode() (srcID, itemID, cardID int64) {
	e.t.Helper()
	ctx := e.t.Context()
	at := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	srcID, err := e.st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true})
	if err != nil {
		e.t.Fatal(err)
	}
	itemID, err = e.st.CreateItem(ctx, store.Item{
		SourceID: srcID, ExternalID: "claude-session-1", Kind: "session",
		Title: "Claude session", StartedAt: &at, OccurredAt: at,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	segID, err := e.st.CreateSegment(ctx, store.Segment{
		ItemID: itemID, Seq: 0, StartedAt: at, EndedAt: at, Text: "claude text",
		ContentHash: "hash-1", Status: "carded",
	})
	if err != nil {
		e.t.Fatal(err)
	}
	cardID, err = e.st.CreateCard(ctx, store.Card{
		ItemID: itemID, SegmentID: &segID, Type: "note", Title: "Claude card",
		Summary: "Claude summary", Importance: 2, OccurredAt: at,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err = e.st.UpsertSourceFile(ctx, store.SourceFile{
		SourceID: srcID, Path: "claude/session-1.jsonl", State: "active",
	}); err != nil {
		e.t.Fatal(err)
	}
	return srcID, itemID, cardID
}

// snapshotClaude reads every stored row of the seeded Claude Code source.
func (e *e2eEnv) snapshotClaude(srcID, itemID, cardID int64) claudeSnapshot {
	e.t.Helper()
	ctx := e.t.Context()
	var s claudeSnapshot
	sources, err := e.st.ListSources(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, src := range sources {
		if src.ID == srcID {
			s.Source = src
		}
	}
	if s.Item, err = e.st.GetItem(ctx, itemID); err != nil {
		e.t.Fatal(err)
	}
	s.Segments = e.segments(s.Item)
	if s.Card, err = e.st.GetCard(ctx, cardID); err != nil {
		e.t.Fatal(err)
	}
	if s.Files, err = e.st.ListSourceFiles(ctx, srcID); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// @created-by T025
// @spec FR-011
func TestBackfillFiftySessionsAcrossThreeDayFolders(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	ids := e.putBackfillSessions()

	res := e.syncRes()

	if res.Partial {
		t.Errorf("sync is partial, want every file processed: %+v", res)
	}
	if res.ItemsSeen != backfillSessionCount || res.ItemsNew != backfillSessionCount {
		t.Errorf("ItemsSeen/ItemsNew = %d/%d, want %d/%d",
			res.ItemsSeen, res.ItemsNew, backfillSessionCount, backfillSessionCount)
	}
	for _, id := range ids {
		it := e.item(id)
		if segs := e.segments(it); len(segs) == 0 {
			t.Errorf("session %s has no segments", id)
		}
	}
	if p := e.progress(); p.Total != backfillSessionCount || p.Processed != backfillSessionCount {
		t.Errorf("progress = %+v, want %d of %d", p, backfillSessionCount, backfillSessionCount)
	}

	// A second sync adds nothing and keeps the progress.
	again := e.syncRes()
	if again.ItemsNew != 0 || again.SegmentsNew != 0 {
		t.Errorf("second sync added data: %+v", again)
	}
	if p := e.progress(); p.Total != backfillSessionCount || p.Processed != backfillSessionCount {
		t.Errorf("progress after second sync = %+v, want %d of %d", p, backfillSessionCount, backfillSessionCount)
	}
}

// @created-by T025
// @spec FR-011
func TestBackfillLeavesClaudeCodeDataUnchanged(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	srcID, itemID, cardID := e.seedClaudeCode()
	before := e.snapshotClaude(srcID, itemID, cardID)
	e.putBackfillSessions()

	res := e.syncRes()

	if res.ItemsNew != backfillSessionCount {
		t.Fatalf("ItemsNew = %d, want %d", res.ItemsNew, backfillSessionCount)
	}
	after := e.snapshotClaude(srcID, itemID, cardID)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("Claude Code rows changed by the Codex backfill:\nbefore: %+v\nafter:  %+v", before, after)
	}
	all, err := e.st.BackfillProgress(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p := all[srcID]; p.Total != 1 || p.Processed != 0 {
		t.Errorf("Claude Code progress = %+v, want it untouched (1 file, 0 processed)", p)
	}
	if e.item(uuid(1)).SourceID == srcID {
		t.Error("Codex item is stored under the Claude Code source")
	}
}
