package mcpserver

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T024
// @spec SC-005

// Marks benchmark layout: benchCards cards in agentBenchProjects projects, dated in
// ascending order. In the marked store, marksBenchLinks cards carry a "superseded by"
// mark, placed on the newest cards so that get_decisions and get_card read them.
const (
	marksBenchLinks = 500
	// marksBenchStep is the distance (in cards) between a marked card and the card that
	// supersedes it; a multiple of agentBenchProjects keeps both in one project.
	marksBenchStep = agentBenchProjects
)

var (
	marksBenchOnce  [2]sync.Once
	marksBenchPath  [2]string
	marksBenchErr   [2]error
	marksBenchCards [2][]int64 // card ids by creation order
	marksBenchMu    sync.Mutex
)

// seedMarksBench fills a store file with benchCards cards. With marks it also adds
// marksBenchLinks "supersedes" links from the cards benchCards-marksBenchStep-... upwards.
//
// @created-by T024
func seedMarksBench(path string, withMarks bool) ([]int64, error) {
	ctx := context.Background()
	rw, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rw.Close() }()
	sourceID, err := rw.UpsertSource(ctx, store.Source{Kind: "manual", Name: "mcpserver-marks-bench", Enabled: true})
	if err != nil {
		return nil, err
	}
	pids := make([]int64, agentBenchProjects)
	for i := range pids {
		pids[i], err = rw.UpsertProject(ctx, store.Project{Slug: agentBenchSlug(i), Name: agentBenchSlug(i)})
		if err != nil {
			return nil, err
		}
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rng := rand.New(rand.NewPCG(5, 6))
	ids := make([]int64, 0, benchCards)
	for i := range benchCards {
		at := base.Add(time.Duration(i) * time.Hour)
		itemID, err := rw.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("marks-bench-%d", i), Kind: "note", OccurredAt: at,
		})
		if err != nil {
			return nil, fmt.Errorf("create item %d: %w", i, err)
		}
		typ := benchTypes[rng.IntN(len(benchTypes))]
		atoms := "[]"
		if typ == "decision" {
			atoms = fmt.Sprintf(`[{"type":"decision","text":"module %s uses %s"},{"type":"reason","text":%q}]`,
				benchPick(rng, 1), benchPick(rng, 2), benchPick(rng, 6))
		}
		id, err := rw.CreateCard(ctx, store.Card{
			ItemID: itemID, Seq: 1, Namespace: "personal", ProjectID: &pids[i%agentBenchProjects],
			Type: typ, Title: fmt.Sprintf("%s %d", benchPick(rng, 3), i), Summary: benchPick(rng, 25),
			Keywords: benchPick(rng, 5), Questions: benchPick(rng, 8), AtomsJSON: atoms,
			AtomsText: benchPick(rng, 12), Importance: 1 + rng.IntN(3), OccurredAt: at,
			Model: "bench-model", PromptVersion: 1,
		})
		if err != nil {
			return nil, fmt.Errorf("create card %d: %w", i, err)
		}
		ids = append(ids, id)
	}
	if !withMarks {
		return ids, nil
	}
	// Card i+step (newer) supersedes card i (older), for the marksBenchLinks cards below
	// the newest marksBenchStep ones.
	first := benchCards - marksBenchStep - marksBenchLinks
	for i := first; i < first+marksBenchLinks; i++ {
		link := store.CardLink{SrcCardID: ids[i+marksBenchStep], DstCardID: ids[i], Relation: "supersedes", Origin: "auto"}
		if err := rw.UpsertCardLink(ctx, link); err != nil {
			return nil, fmt.Errorf("link %d: %w", i, err)
		}
	}
	return ids, nil
}

// marksBenchClient returns a client session over a copy of the store without marks
// (variant 0) or with marksBenchLinks marks (variant 1), and the card ids.
//
// @created-by T024
func marksBenchClient(tb testing.TB, variant int) (*mcp.ClientSession, []int64) {
	tb.Helper()
	marksBenchOnce[variant].Do(func() {
		marksBenchPath[variant], marksBenchErr[variant] = seedTemplateFile(func(path string) error {
			ids, err := seedMarksBench(path, variant == 1)
			marksBenchMu.Lock()
			marksBenchCards[variant] = ids
			marksBenchMu.Unlock()
			return err
		})
	})
	marksBenchMu.Lock()
	ids := marksBenchCards[variant]
	marksBenchMu.Unlock()
	return clientOverTemplate(tb, marksBenchPath[variant], marksBenchErr[variant]), ids
}

// BenchmarkMarks measures get_card and get_decisions over 10 000 cards, with and
// without 500 marks (SC-005: marks add at most 10% to a call). The marked card is
// a card with a mark; get_decisions reads the project of that card.
//
// Run: go test -run '^$' -bench Marks -benchtime 3x ./internal/mcpserver/
//
// @created-by T024
// @spec SC-005
func BenchmarkMarks(b *testing.B) {
	for _, tc := range []struct {
		name    string
		variant int
	}{{"nomarks", 0}, {"marks", 1}} {
		cs, ids := marksBenchClient(b, tc.variant)
		marked := benchCards - marksBenchStep - 1 // inside the marked range
		cardArgs := map[string]any{"id": ids[marked]}
		projArgs := map[string]any{"project": agentBenchSlug(marked % agentBenchProjects)}
		for _, tool := range []struct {
			name string
			args map[string]any
		}{{"get_card", cardArgs}, {"get_decisions", projArgs}} {
			b.Run(tool.name+"/"+tc.name, func(b *testing.B) {
				call := func() {
					res, err := cs.CallTool(b.Context(), &mcp.CallToolParams{Name: tool.name, Arguments: tool.args})
					if err != nil || res.IsError {
						b.Fatalf("%s: err=%v result=%+v", tool.name, err, res)
					}
				}
				call() // warm-up
				b.ResetTimer()
				for range b.N {
					call()
				}
			})
		}
	}
}
