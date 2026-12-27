package storetest

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// The perf fixture: one deterministic card set that the p95 tests of the local
// API (feature 007, SC-001) and of the panel (feature 009, SC-002) both use, so
// they measure the same data.

// PerfSourceName is the name of the source that SeedPerfCards creates.
//
// @created-by T040
const PerfSourceName = "perf"

// PerfProjects is the number of projects that SeedPerfCards spreads the cards over.
//
// @created-by T040
const PerfProjects = 8

// perfWords is the vocabulary of the fixture text: English words.
var perfWords = []string{
	"search", "index", "storage", "session", "daemon", "backup", "migration", "schema",
	"ranking", "filter", "project", "settings", "reader", "writer", "pool", "snapshot",
	"lookup", "catalog", "warehouse", "login", "service", "spare", "upgrade", "layout",
	"scoring", "selector", "preferences", "consumer", "producer", "buffer", "checkpoint", "latch",
}

// perfTypes are the card types of the fixture.
var perfTypes = []string{"note", "decision", "task", "error_fix", "howto", "idea"}

// perfQueries are the control queries: single words, multi-word and prefix.
var perfQueries = []string{
	"search index", "storage backup", "session daemon", "migration schema", "ranking filter",
	"project settings", "reader writer", "pool snapshot", "lookup catalog", "warehouse spare",
	"login service", "upgrade layout", "scoring selector", "preferences consumer",
	"producer buffer", "checkpoint latch", "search lookup", "daemon service", "schema layout", "stor ware",
}

// PerfQueries returns a copy of the control queries of the perf fixture. Every
// query finds cards in a store that SeedPerfCards filled with 10 000 cards.
//
// @created-by T040
func PerfQueries() []string { return append([]string(nil), perfQueries...) }

// perfRand is a small deterministic generator (MINSTD, Park and Miller). The
// fixture needs the same cards on every run, not good or secure numbers, and
// this keeps math/rand (gosec G404) out of a non-test file.
type perfRand struct{ state int64 }

// IntN returns a value in [0, n) for n > 0.
func (r *perfRand) IntN(n int) int {
	r.state = r.state * 48271 % 2147483647
	return int(r.state % int64(n))
}

// perfPick joins n random words from the vocabulary.
func perfPick(rng *perfRand, n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = perfWords[rng.IntN(len(perfWords))]
	}
	return strings.Join(parts, " ")
}

// SeedPerfCards fills s with n deterministic cards over PerfProjects projects
// (slugs perf-0 … perf-7). The same n gives the same cards on every run. Call
// it once per store: the item IDs do not change between calls.
//
// @created-by T040
func SeedPerfCards(t testing.TB, s *store.Store, n int) {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: PerfSourceName, Enabled: true})
	if err != nil {
		t.Fatalf("storetest: upsert perf source: %v", err)
	}
	projects := make([]int64, PerfProjects)
	for i := range projects {
		slug := fmt.Sprintf("perf-%d", i)
		if projects[i], err = s.UpsertProject(ctx, store.Project{Slug: slug, Name: slug}); err != nil {
			t.Fatalf("storetest: upsert perf project: %v", err)
		}
	}
	rng := &perfRand{state: 1}
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for i := range n {
		at := base.Add(-time.Duration(rng.IntN(365*24)) * time.Hour)
		itemID, err := s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("perf-%d", i), Kind: "note", OccurredAt: at,
		})
		if err != nil {
			t.Fatalf("storetest: create perf item %d: %v", i, err)
		}
		_, err = s.CreateCard(ctx, store.Card{
			ItemID: itemID, Seq: 1, Namespace: "personal", ProjectID: &projects[i%len(projects)],
			Type:       perfTypes[rng.IntN(len(perfTypes))],
			Title:      fmt.Sprintf("%s %d", perfPick(rng, 3), i),
			Summary:    perfPick(rng, 25),
			Keywords:   perfPick(rng, 5),
			Questions:  perfPick(rng, 8),
			AtomsJSON:  "[]",
			AtomsText:  perfPick(rng, 12),
			Importance: 1 + rng.IntN(3),
			OccurredAt: at,
			Model:      "perf-model", PromptVersion: 1,
		})
		if err != nil {
			t.Fatalf("storetest: create perf card %d: %v", i, err)
		}
	}
}
