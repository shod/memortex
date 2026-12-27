package store

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

const (
	// exportPerfProjects is the number of projects of the export perf fixture.
	exportPerfProjects = 100
	// exportPerfExtraLinks is the number of scattered links that each card gets on top of the
	// links of seedScopePerf.
	exportPerfExtraLinks = 32
	// exportPerfLimit is the budget of one filtered ExportSnapshot call. A full read of the
	// links of this fixture takes about three times the budget.
	exportPerfLimit = time.Second
)

// seedExportPerf fills the store with the fixture of seedScopePerf (10,000 cards, 20,000
// card-entity rows, 9,999 links) and adds 100 projects of 100 cards each, the own instance
// origin on every card and 320,000 links that cross the projects. Card c belongs to project
// (c-1)/100+1. It uses bulk SQL in one transaction.
//
// @created-by T004
func seedExportPerf(t *testing.T, s *Store) {
	t.Helper()
	seedScopePerf(t, s)
	cards := strconv.Itoa(scopePerfRepos * scopePerfItemsPerRepo * scopePerfCardsPerItem)
	perProject := strconv.Itoa(scopePerfRepos * scopePerfItemsPerRepo * scopePerfCardsPerItem / exportPerfProjects)

	ctx := t.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin seed: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	exec := func(q string, args ...any) {
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("seed %.60q: %v", q, err)
		}
	}
	exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ` + strconv.Itoa(exportPerfProjects) + `)
	      INSERT INTO projects(id, slug, name) SELECT i, 'p' || i, 'P' || i FROM n`)
	exec(`UPDATE cards SET project_id = (id - 1) / `+perProject+` + 1, origin = ?`, s.instanceID)
	// The step 301 keeps the k-th targets of one card different from each other and from id + 1.
	exec(`WITH RECURSIVE k(k) AS (SELECT 1 UNION ALL SELECT k + 1 FROM k WHERE k < ` + strconv.Itoa(exportPerfExtraLinks) + `)
	      INSERT INTO card_links(src_card_id, dst_card_id)
	      SELECT c.id, (c.id - 1 + k.k * 301) % ` + cards + ` + 1 FROM cards c CROSS JOIN k`)
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
}

// TestPerfExportSnapshotSmallFilter checks that ExportSnapshot with OwnOnly and a filter of
// one project out of 100 reads only the links of the selected cards: on 10,000 cards and about
// 330,000 links it finishes in the budget. The time of the same snapshot without the filter is
// logged only. The limit is scaled with MEMORTEX_PERF_SLACK. The test is skipped with -short,
// and in CI unless MEMORTEX_PERF=1 (shared runners have unstable timing).
//
// @created-by T004
func TestPerfExportSnapshotSmallFilter(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv(scopePerfForceEnv) != "1" {
		t.Skipf("perf test skipped in CI: shared runner timing is not stable; set %s=1 to run it", scopePerfForceEnv)
	}
	ctx := t.Context()
	s := openScopeStore(t)
	seedExportPerf(t, s)
	const totalCards = scopePerfRepos * scopePerfItemsPerRepo * scopePerfCardsPerItem

	start := time.Now()
	full, err := s.ExportSnapshot(ctx, ExportOptions{OwnOnly: true})
	fullElapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ExportSnapshot without filter: %v", err)
	}
	fullLinks := 0
	for _, c := range full.Cards {
		fullLinks += len(c.Links)
	}

	start = time.Now()
	snap, err := s.ExportSnapshot(ctx, ExportOptions{OwnOnly: true, Projects: []string{"p2"}})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ExportSnapshot with filter: %v", err)
	}
	t.Logf("ExportSnapshot of %d cards: one project of %d %v, no filter %v (%d card links)",
		totalCards, exportPerfProjects, elapsed, fullElapsed, fullLinks)

	if len(snap.Cards) != totalCards {
		t.Fatalf("got %d cards, want %d (all card rows stay)", len(snap.Cards), totalCards)
	}
	// Project p2 holds the cards 101 to 200. Each of them has its links in both directions.
	const wantLinks = 2 * (exportPerfExtraLinks + 1)
	selected := 0
	for _, c := range snap.Cards {
		want := 0
		if c.Card.ID > 100 && c.Card.ID <= 200 {
			want = wantLinks
			selected++
		}
		if len(c.Links) != want {
			t.Fatalf("card %d has %d links, want %d", c.Card.ID, len(c.Links), want)
		}
		if (len(c.EntityIDs) > 0) != (want > 0) {
			t.Fatalf("card %d has %d entity ids, selected: %v", c.Card.ID, len(c.EntityIDs), want > 0)
		}
	}
	if selected != totalCards/exportPerfProjects {
		t.Errorf("got %d selected cards, want %d", selected, totalCards/exportPerfProjects)
	}

	if limit := perfslack.Scale(exportPerfLimit); elapsed > limit {
		t.Errorf("filtered ExportSnapshot took %v, limit %v", elapsed, limit)
	}
}

// TestUseSelectedCardQueries checks the choice between the queries of the selected
// cards and the full-table queries.
//
// @created-by phase-1-review
func TestUseSelectedCardQueries(t *testing.T) {
	tests := []struct {
		selected, total int
		want            bool
	}{
		{selected: 0, total: 10, want: true},
		{selected: 4, total: 10, want: true},
		{selected: 5, total: 10, want: false},
		{selected: 10, total: 10, want: false},
		{selected: 0, total: 0, want: false},
	}
	for _, tc := range tests {
		if got := useSelectedCardQueries(tc.selected, tc.total); got != tc.want {
			t.Errorf("useSelectedCardQueries(%d, %d) = %v, want %v", tc.selected, tc.total, got, tc.want)
		}
	}
}
