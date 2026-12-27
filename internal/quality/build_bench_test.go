package quality

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

// benchCards builds a deterministic set of 10 000 cards in 100 projects. The largest project
// holds 3 000 cards; the other 99 share the remaining 7 000. One card in 50 repeats the text
// of the card before it.
//
// @created-by T016
func benchCards() []CardInput {
	const total, projects, largest = 10000, 100, 3000
	rng := rand.New(rand.NewSource(1))
	cards := make([]CardInput, 0, total)
	prev := ""
	for i := 1; i <= total; i++ {
		project := 0
		if i > largest {
			project = 1 + (i-largest)%(projects-1)
		}
		text := fmt.Sprintf("topic%d area%d uniq%da uniq%db uniq%dc uniq%dd",
			rng.Intn(100), rng.Intn(40), i, i, i, i)
		if i%50 == 0 && prev != "" {
			text = prev
		}
		prev = text
		cards = append(cards, CardInput{
			ID: int64(i), Project: fmt.Sprintf("project%d", project), Namespace: "ns",
			Title: text, Summary: text + " longer summary text with some more words",
			Atoms: i % 3,
		})
	}
	return cards
}

// BenchmarkBuild measures Build on 10 000 cards in 100 projects (SC-006).
//
// @created-by T016
// @spec FR-002
func BenchmarkBuild(b *testing.B) {
	cards := benchCards()
	cfg := DefaultConfig()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Build(cards, cfg)
	}
}

// TestBuildTenThousandUnderFiveSeconds checks that 10 000 cards in 100 projects build in 5 s.
//
// @created-by T016
// @spec FR-002
func TestBuildTenThousandUnderFiveSeconds(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test is skipped in short mode")
	}
	cards := benchCards()
	start := time.Now()
	_, stats := Build(cards, DefaultConfig())
	elapsed := time.Since(start)
	if limit := perfslack.Scale(5 * time.Second); elapsed > limit {
		t.Errorf("Build took %v for %d cards, want at most %v", elapsed, len(cards), limit)
	}
	if stats.Checked != len(cards) || stats.DupCards == 0 {
		t.Errorf("unexpected stats: %+v", stats)
	}
}
