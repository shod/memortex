package obsidian

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
)

const (
	// perfCards, perfEntities, perfProjects and perfLinks are the sizes of
	// the snapshot of spec SC-006.
	perfCards    = 10000
	perfEntities = 300
	perfProjects = 20
	perfLinks    = 20000
	// perfFirstLimit and perfUnchangedLimit are the limits of spec SC-006.
	perfFirstLimit     = 2 * time.Minute
	perfUnchangedLimit = 5 * time.Second
	// perfSeed makes the generated snapshot the same on every run.
	perfSeed = 20261112
	// perfForceEnv must be "1" for the perf test to run (same name as in internal/brainsync).
	perfForceEnv = "MEMORTEX_PERF"
)

// skipPerfUnlessForced skips a perf test with -short and when MEMORTEX_PERF is
// not "1". The test exports 10,000 cards: in the full suite (`mise run check`)
// other packages load the machine and the 2-minute limit fails. Run it alone
// with `mise run test:perf`.
//
// @created-by T025
func skipPerfUnlessForced(tb testing.TB) {
	tb.Helper()
	if testing.Short() {
		tb.Skip("perf test skipped with -short")
	}
	if os.Getenv(perfForceEnv) != "1" {
		tb.Skipf("perf test runs only with %s=1 (mise run test:perf): timing is not stable in the full suite", perfForceEnv)
	}
}

// perfTitles are title stems of different lengths; some are non-ASCII.
var perfTitles = []string{
	"Choose FTS5 for search",
	"Fix flaky test in the scheduler after a long debugging session with the team",
	"Choose SQLite for storing cards",
	"Fix the Obsidian export error for long note titles and nested folders",
	"Plan the release",
	"How to rotate the API token without downtime",
	"Decision on the task queue",
	"Review notes",
}

// perfSnapshot builds a snapshot with perfCards cards, perfEntities entities,
// perfProjects projects and perfLinks distinct links. Every entity and every
// project has at least one card. Some titles repeat, some are non-ASCII.
// The snapshot is the same on every call (fixed seed).
//
// @created-by T025
// @spec SC-006
func perfSnapshot() store.ExportSnapshot {
	rng := rand.New(rand.NewSource(perfSeed))
	snap := store.ExportSnapshot{}
	for k := int64(1); k <= perfProjects; k++ {
		snap.Projects = append(snap.Projects, store.ExportProject{
			ID: k, Slug: fmt.Sprintf("p%d", k), Name: fmt.Sprintf("Project %d", k), Namespace: "personal",
		})
	}
	for k := int64(1); k <= perfEntities; k++ {
		snap.Entities = append(snap.Entities, store.Entity{
			ID: k, Kind: "tech", Name: fmt.Sprintf("entity %d", k), DisplayName: fmt.Sprintf("Entity %d", k),
		})
	}
	for i := int64(1); i <= perfCards; i++ {
		// Titles repeat on purpose: only 1 in 3 gets a unique number.
		title := perfTitles[rng.Intn(len(perfTitles))]
		if i%3 == 0 {
			title = fmt.Sprintf("%s %d", title, i)
		}
		var project *int64
		if i%7 != 0 { // 1 in 7 cards has no project; i%20 still covers every project
			pid := i%perfProjects + 1
			project = &pid
		}
		c := snapCard(i, title, project)
		c.Card.Keywords = "export, obsidian, perf"
		c.EntityIDs = []int64{i%perfEntities + 1}
		if i%4 == 0 {
			c.EntityIDs = append(c.EntityIDs, (i*7)%perfEntities+1)
			if c.EntityIDs[1] == c.EntityIDs[0] {
				c.EntityIDs = c.EntityIDs[:1]
			}
		}
		snap.Cards = append(snap.Cards, c)
	}
	type pair struct{ a, b int64 }
	seen := make(map[pair]bool, perfLinks)
	for len(seen) < perfLinks {
		a, b := rng.Int63n(perfCards)+1, rng.Int63n(perfCards)+1
		if a == b || seen[pair{a, b}] || seen[pair{b, a}] {
			continue
		}
		seen[pair{a, b}] = true
		from, to := &snap.Cards[a-1], &snap.Cards[b-1]
		from.Links = append(from.Links, store.ExportLink{OtherID: b, Relation: "related", Outgoing: true})
		to.Links = append(to.Links, store.ExportLink{OtherID: a, Relation: "related", Outgoing: false})
	}
	return snap
}

// TestPerfExportSC006 checks that the first export of a large snapshot
// finishes in under 2 minutes and a run with no changes in under 5 seconds.
//
// @created-by T025
// @spec SC-006
func TestPerfExportSC006(t *testing.T) {
	skipPerfUnlessForced(t)
	snap := perfSnapshot()
	dir := t.TempDir()

	start := time.Now()
	first := mustExport(t, snap, dir)
	firstTime := time.Since(start)
	t.Logf("first export: %v, written %d, failed %d", firstTime.Round(time.Millisecond), first.Written, first.Failed)
	if want := perfCards + perfEntities + perfProjects; first.Written != want || first.Failed != 0 {
		t.Fatalf("first export written %d failed %d, want %d written and 0 failed", first.Written, first.Failed, want)
	}
	if firstTime > perfslack.Scale(perfFirstLimit) {
		t.Errorf("first export took %v, limit %v", firstTime, perfslack.Scale(perfFirstLimit))
	}

	start = time.Now()
	second := mustExport(t, snap, dir)
	secondTime := time.Since(start)
	t.Logf("unchanged export: %v, unchanged %d", secondTime.Round(time.Millisecond), second.Unchanged)
	wantCounts(t, second, 0, 0, 0, perfCards+perfEntities+perfProjects, 0)
	if secondTime > perfslack.Scale(perfUnchangedLimit) {
		t.Errorf("unchanged export took %v, limit %v", secondTime, perfslack.Scale(perfUnchangedLimit))
	}
}

// BenchmarkExportUnchanged measures an export run when nothing changed.
//
// @created-by T025
// @spec SC-006
func BenchmarkExportUnchanged(b *testing.B) {
	skipPerfUnlessForced(b)
	snap := perfSnapshot()
	dir := b.TempDir()
	if _, err := Export(context.Background(), snap, dir); err != nil {
		b.Fatalf("first export: %v", err)
	}
	b.ResetTimer()
	for b.Loop() {
		rep, err := Export(context.Background(), snap, dir)
		if err != nil {
			b.Fatalf("Export: %v", err)
		}
		if rep.Written+rep.Updated+rep.Removed+rep.Failed != 0 {
			b.Fatalf("run changed files: %+v", rep)
		}
	}
}
