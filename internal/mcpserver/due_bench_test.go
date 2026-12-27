package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
)

// @created-by T027
// @spec SC-003

// Due speed test layout: dueBenchNotes markdown notes with frontmatter. The next action date
// of a note moves over dueBenchSpread days around today, so overdue, today, upcoming and far
// notes all appear. Every dueBenchClosedEvery-th note has a closed status.
const (
	dueBenchNotes       = 10_000
	dueBenchSpread      = 60
	dueBenchClosedEvery = 10
	dueBenchLimit       = time.Second
)

// seedDueBench stores dueBenchNotes markdown notes through the public store API. The dates
// are local dates, the same as the server clock reads.
//
// @created-by T027
// @spec SC-003
func seedDueBench(ctx context.Context, tb testing.TB, st *store.Store, now time.Time) {
	tb.Helper()
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "due-bench", Enabled: true})
	if err != nil {
		tb.Fatalf("UpsertSource: %v", err)
	}
	owners := []string{"anna", "oleg", "ivan", "maria"}
	for i := range dueBenchNotes {
		path := fmt.Sprintf("notes/note-%05d.md", i)
		date := now.AddDate(0, 0, i%dueBenchSpread-dueBenchSpread/2).Format(time.DateOnly)
		fm := map[string]any{
			"owner":            owners[i%len(owners)],
			"next_action":      fmt.Sprintf("do step %d", i),
			"next_action_date": date,
			"status":           "open",
		}
		if i%dueBenchClosedEvery == 0 {
			fm["status"] = "done"
		}
		meta, err := json.Marshal(map[string]any{"frontmatter": fm})
		if err != nil {
			tb.Fatalf("encode frontmatter of %q: %v", path, err)
		}
		sum := sha256.Sum256([]byte(path))
		_, err = st.ApplyDocUpdate(ctx, store.DocUpdate{
			SourceID: srcID, Path: path, Title: fmt.Sprintf("Note %d", i), MetaJSON: string(meta), OccurredAt: now,
			File: store.SourceFile{
				SourceID: srcID, Path: path, SizeBytes: 64, State: "active",
				FileHash: "sha256:" + hex.EncodeToString(sum[:]),
			},
			Parts: []store.DocPart{{Text: fmt.Sprintf("Body of note %d", i), Heading: "Note", Part: 1, Parts: 1}},
		})
		if err != nil {
			tb.Fatalf("ApplyDocUpdate %q: %v", path, err)
		}
	}
}

// TestDueSpeed checks that Server.Due over 10 000 markdown notes with frontmatter returns in
// one second or less (SC-003). It is skipped with -short.
//
// @created-by T027
// @spec SC-003
func TestDueSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	ctx := t.Context()
	st := newStore(t)
	now := time.Now()
	seedDueBench(ctx, t, st, now)

	open := func(context.Context) (*store.Store, error) { return st, nil }
	srv := New(open, "brain.sqlite", "test", WithClock(func() time.Time { return now }))
	days := 30
	args := DueArgs{Scope: "all", Days: &days}

	if _, _, err := srv.Due(ctx, args); err != nil { // warm-up
		t.Fatalf("Due warm-up: %v", err)
	}
	start := time.Now()
	ans, _, err := srv.Due(ctx, args)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Due: %v", err)
	}
	limit := perfslack.Scale(dueBenchLimit)
	t.Logf("Due over %d notes: total=%d took %v (budget %v)", dueBenchNotes, ans.Total, elapsed, limit)
	if ans.Total == 0 {
		t.Fatalf("Due returned no items; the seed does not reach the query")
	}
	if elapsed > limit {
		t.Errorf("Due took %v, want <= %v", elapsed, limit)
	}
}
