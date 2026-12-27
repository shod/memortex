package store

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

const (
	// scopePerfRepos is the number of repositories of the scope perf fixture.
	scopePerfRepos = 100
	// scopePerfItemsPerRepo is the number of items of each repository.
	scopePerfItemsPerRepo = 50
	// scopePerfCardsPerItem is the number of cards of each item: 100 x 50 x 2 = 10,000 cards.
	scopePerfCardsPerItem = 2
	// scopePerfLimit is the budget of one ApplyScope call that flips one repository
	// (plan.md Performance Goals).
	scopePerfLimit = time.Second
	// scopePerfForceEnv makes the test run in CI too (same name as in internal/api).
	scopePerfForceEnv = "MEMORTEX_PERF"
)

// seedScopePerf fills the store with 100 repositories, 5,000 items, 5,000 segments, 10,000 cards,
// 1,000 entities (10 for each repository), 20,000 card-entity rows and about 10,000 card links.
// Everything is personal, so one team target flips exactly one repository. It uses bulk SQL
// in one transaction, because 10,000 API calls would be slow. Item i belongs to repository
// (i-1)/50+1; the cards of item i are 2i-1 and 2i; card c belongs to repository (c-1)/100+1.
//
// @created-by T035
func seedScopePerf(t *testing.T, s *Store) {
	t.Helper()
	items := scopePerfRepos * scopePerfItemsPerRepo
	cards := items * scopePerfCardsPerItem
	itemMax := strconv.Itoa(items)
	repoMax := strconv.Itoa(scopePerfRepos)
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'claude_code', 'cc')`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ` + repoMax + `)
		 INSERT INTO scope_repos(id, root_path, origin, first_seen_at, checked_at, reason)
		 SELECT i, '/w/r' || i, 'github.com/acme/r' || i, '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', 'no bundle' FROM n`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ` + itemMax + `)
		 INSERT INTO items(id, source_id, external_id, kind, occurred_at, repo_id)
		 SELECT i, 1, 'e' || i, 'session', '2026-11-01T10:00:00Z', (i - 1) / ` + strconv.Itoa(scopePerfItemsPerRepo) + ` + 1 FROM n`,
		`INSERT INTO item_repos(item_id, repo_id) SELECT id, repo_id FROM items`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ` + itemMax + `)
		 INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash)
		 SELECT i, i, 0, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 't', 1, 'h' || i FROM n`,
		`WITH RECURSIVE n(c) AS (SELECT 1 UNION ALL SELECT c + 1 FROM n WHERE c < ` + strconv.Itoa(cards) + `)
		 INSERT INTO cards(id, item_id, segment_id, seq, title, summary, occurred_at)
		 SELECT c, (c + 1) / 2, (c + 1) / 2, (c + 1) % 2, 'C' || c, 's', '2026-11-01T10:05:00Z' FROM n`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ` + strconv.Itoa(scopePerfRepos*10) + `)
		 INSERT INTO entities(id, kind, name, display_name) SELECT i, 'tech', 'e' || i, 'E' || i FROM n`,
		// Each card has two entities of its own repository (ids (r-1)*10+1 .. r*10).
		`INSERT OR IGNORE INTO card_entities(card_id, entity_id)
		 SELECT id, ((id - 1) / 100) * 10 + (id % 10) + 1 FROM cards`,
		`INSERT OR IGNORE INTO card_entities(card_id, entity_id)
		 SELECT id, ((id - 1) / 100) * 10 + ((id + 3) % 10) + 1 FROM cards`,
		// One link inside each item, and one from the last card of an item to the next item
		// (the last one of a repository crosses to the next repository).
		`INSERT INTO card_links(src_card_id, dst_card_id) SELECT id, id + 1 FROM cards WHERE id < ` + strconv.Itoa(cards),
	}
	ctx := t.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin seed: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range steps {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %.60q: %v", q, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
}

// TestPerfApplyScopeFlipOneRepo checks that ApplyScope on 10,000 cards and 100 repositories
// that flips one repository finishes in 1 second. Only the ApplyScope call is measured. The
// limit is scaled with MEMORTEX_PERF_SLACK. The test is skipped with -short, and in CI unless
// MEMORTEX_PERF=1 (shared runners have unstable timing).
//
// @created-by T035
func TestPerfApplyScopeFlipOneRepo(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv(scopePerfForceEnv) != "1" {
		t.Skipf("perf test skipped in CI: shared runner timing is not stable; set %s=1 to run it", scopePerfForceEnv)
	}
	ctx := t.Context()
	s := openScopeStore(t)
	seedScopePerf(t, s)

	targets := make([]ScopeTarget, 0, scopePerfRepos)
	for id := 1; id <= scopePerfRepos; id++ {
		scope := "personal"
		if id == 1 {
			scope = "team"
		}
		targets = append(targets, ScopeTarget{
			ID: int64(id), Origin: "github.com/acme/r" + strconv.Itoa(id), Scope: scope, Reason: "perf",
		})
	}

	start := time.Now()
	res, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", Repos: targets})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	t.Logf("ApplyScope flipping 1 of %d repositories (%d cards): %v, result %+v",
		scopePerfRepos, scopePerfRepos*scopePerfItemsPerRepo*scopePerfCardsPerItem, elapsed, res)

	// Only repository 1 flipped: its 50 items, 100 cards, 10 entities, 99 internal links.
	if want := (ScopeResult{Repos: 1, Items: 50, Cards: 100, Entities: 10, Links: 99}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	for table, want := range map[string]int{
		"scope_repos": 1, "items": 50, "segments": 50, "cards": 100,
		"entities": 10, "card_links": 99, "scope_changes": 1,
	} {
		q := `SELECT COUNT(*) FROM ` + table + ` WHERE scope = 'team'`
		if table == "scope_changes" {
			q = `SELECT COUNT(*) FROM scope_changes`
		}
		if got := scopeCount(ctx, t, s, q); got != want {
			t.Errorf("%s: %d rows (team), want %d", table, got, want)
		}
	}

	if limit := perfslack.Scale(scopePerfLimit); elapsed > limit {
		t.Errorf("ApplyScope took %v, limit %v", elapsed, limit)
	}
}
