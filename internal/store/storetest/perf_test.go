package storetest

import (
	"testing"
)

// TestSeedPerfCardsIsDeterministic checks that two stores get the same cards,
// spread over PerfProjects projects.
//
// @created-by T040
func TestSeedPerfCardsIsDeterministic(t *testing.T) {
	const n = 2 * PerfProjects
	a, b := New(t), New(t)
	SeedPerfCards(t, a, n)
	SeedPerfCards(t, b, n)

	projects := map[int64]bool{}
	for id := int64(1); id <= n; id++ {
		ca, err := a.GetCard(t.Context(), id)
		if err != nil {
			t.Fatalf("GetCard(%d) in a: %v", id, err)
		}
		cb, err := b.GetCard(t.Context(), id)
		if err != nil {
			t.Fatalf("GetCard(%d) in b: %v", id, err)
		}
		if ca.Title != cb.Title || ca.Summary != cb.Summary || ca.Type != cb.Type {
			t.Errorf("card %d differs: %q vs %q", id, ca.Title, cb.Title)
		}
		if ca.ProjectID == nil {
			t.Fatalf("card %d has no project", id)
		}
		projects[*ca.ProjectID] = true
	}
	if len(projects) != PerfProjects {
		t.Errorf("cards use %d projects, want %d", len(projects), PerfProjects)
	}
}

// TestPerfQueriesReturnsACopy checks the size of the query list and that a
// caller cannot change it.
//
// @created-by T040
func TestPerfQueriesReturnsACopy(t *testing.T) {
	q := PerfQueries()
	if len(q) != 20 {
		t.Fatalf("PerfQueries has %d queries, want 20", len(q))
	}
	q[0] = "changed"
	if PerfQueries()[0] == "changed" {
		t.Error("PerfQueries returns the shared slice")
	}
}
