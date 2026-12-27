package carder

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T043
// @spec FR-005, SC-005

const reuseSession = "reuse-session"

// reuseText is the text of the segment that is carded first.
const reuseText = "USER: the webhook times out after 30 seconds\nASSISTANT: raise the timeout to 60 seconds"

// contentHash returns the hash of a segment text, like the collector does.
func contentHash(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// reuseUpdate builds a collector update for one segment of the reuse session.
// replaceFrom is the ReplaceFromSeq of the update (0 means no rebuild).
func (f *fixture) reuseUpdate(seq, replaceFrom int, text string) store.FileUpdate {
	end := carderBase.Add(-time.Duration(60-seq) * time.Minute)
	mtime := carderBase
	return store.FileUpdate{
		File: store.SourceFile{
			SourceID: f.src, Path: "/reuse.jsonl", SizeBytes: 100, MTime: &mtime,
			ByteOffset: 100, OpenOffset: 60, State: "active",
		},
		Item: store.Item{
			SourceID: f.src, ExternalID: reuseSession, Kind: "session", Title: "reuse",
			OccurredAt: carderBase.Add(-2 * time.Hour),
		},
		ReplaceFromSeq: replaceFrom,
		Segments: []store.Segment{{
			Seq: seq, Kind: "dialog", StartedAt: end.Add(-time.Minute), EndedAt: end,
			Text: text, ContentHash: contentHash(text), Status: "pending",
		}},
	}
}

// apply stores a collector update and returns the item ID.
func (f *fixture) apply(u store.FileUpdate) int64 {
	f.t.Helper()
	res, err := f.st.ApplyFileUpdate(f.t.Context(), u)
	if err != nil {
		f.t.Fatalf("ApplyFileUpdate: %v", err)
	}

	return res.ItemID
}

// segmentBySeq returns the stored segment of the item with the given seq.
func (f *fixture) segmentBySeq(itemID int64, seq int) store.Segment {
	f.t.Helper()
	segs, err := f.st.ListSegmentsByItem(f.t.Context(), itemID)
	if err != nil {
		f.t.Fatalf("ListSegments: %v", err)
	}
	for _, s := range segs {
		if s.Seq == seq {
			return s
		}
	}
	f.t.Fatalf("segment seq %d not found", seq)

	return store.Segment{}
}

// cardedOnce stores segment 1 through the collector API and cards it with one call.
func cardedOnce(t *testing.T) (*fixture, int64) {
	t.Helper()
	f := newFixture(t)
	item := f.apply(f.reuseUpdate(1, 0, reuseText))
	f.ok(readAnswer(t, "example.json"))
	f.once()
	if n := f.prov.callCount(); n != 1 {
		t.Fatalf("calls after the first batch = %d, want 1", n)
	}
	if g := f.segmentBySeq(item, 1); g.Status != "carded" {
		t.Fatalf("segment 1 status = %q, want carded", g.Status)
	}

	return f, item
}

func TestReuseRebuildWithSameTextMakesNoCall(t *testing.T) {
	f, item := cardedOnce(t)
	cardsBefore := len(f.cards(item))

	// The rebuild keeps the carded segment 1 and adds the same text as segment 2.
	f.apply(f.reuseUpdate(2, 2, reuseText))
	f.once()

	if n := f.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1 (no call for the rebuilt text)", n)
	}
	if g := f.segmentBySeq(item, 2); g.Status != "carded" {
		t.Errorf("rebuilt segment status = %q, want carded", g.Status)
	}
	if n := len(f.cards(item)); n != cardsBefore {
		t.Errorf("cards = %d, want %d (unchanged)", n, cardsBefore)
	}
}

func TestReuseRebuildWithChangedTextMakesOneCall(t *testing.T) {
	f, item := cardedOnce(t)

	f.apply(f.reuseUpdate(2, 2, reuseText+"\nUSER: and the retry count?"))
	f.ok(readAnswer(t, "example.json"))
	f.once()

	if n := f.prov.callCount(); n != 2 {
		t.Errorf("provider calls = %d, want 2 (one more for the changed text)", n)
	}
	if g := f.segmentBySeq(item, 2); g.Status != "carded" {
		t.Errorf("changed segment status = %q, want carded", g.Status)
	}
}

func TestReuseRestartWithoutFileChangeMakesNoCall(t *testing.T) {
	f, item := cardedOnce(t)
	cardsBefore := len(f.cards(item))

	// A restart is a new Carder over the same store; the files did not change.
	for range 2 {
		if f.once() {
			t.Error("RunOnce = true after a restart, want false (nothing pending)")
		}
	}

	if n := f.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1 (SC-005)", n)
	}
	if n := len(f.cards(item)); n != cardsBefore {
		t.Errorf("cards = %d, want %d", n, cardsBefore)
	}
}
