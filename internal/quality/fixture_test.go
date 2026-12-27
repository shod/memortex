package quality

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// labeledCard is one card of testdata/cards_labeled.json.
type labeledCard struct {
	ID        int64    `json:"id"`
	Project   string   `json:"project"`
	Namespace string   `json:"namespace"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Atoms     []string `json:"atoms"`
	Pinned    bool     `json:"pinned"`
	Expected  string   `json:"expected"`
	DupOf     *int64   `json:"dup_of"`
}

// TestFixtureBuildRecall checks the targets of SC-001 on the labeled cards.
//
// @created-by T012
// @spec FR-001
// @spec FR-002
func TestFixtureBuildRecall(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "cards_labeled.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture struct {
		Cards []labeledCard `json:"cards"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	inputs := make([]CardInput, 0, len(fixture.Cards))
	for _, c := range fixture.Cards {
		inputs = append(inputs, CardInput{
			ID: c.ID, Project: c.Project, Namespace: c.Namespace,
			Title: c.Title, Summary: c.Summary, Atoms: len(c.Atoms), Pinned: c.Pinned,
		})
	}
	results, _ := Build(inputs, DefaultConfig())
	byID := make(map[int64]CardResult, len(results))
	for _, r := range results {
		byID[r.ID] = r
	}

	var thinTotal, thinHit, normalTotal, normalFlagged int
	var pairTotal, pairHit int
	for _, c := range fixture.Cards {
		r := byID[c.ID]
		switch c.Expected {
		case "thin":
			thinTotal++
			if r.Thin {
				thinHit++
			}
		case "normal":
			normalTotal++
			if r.Thin || r.DupGroup != 0 {
				normalFlagged++
			}
		case "duplicate":
			// Count each pair once, from the smaller id.
			if c.DupOf == nil || c.ID > *c.DupOf {
				continue
			}
			pairTotal++
			other := byID[*c.DupOf]
			if r.DupGroup != 0 && r.DupGroup == other.DupGroup {
				pairHit++
			}
		}
	}
	if thinTotal == 0 || pairTotal == 0 || normalTotal == 0 {
		t.Fatalf("fixture has no labels: thin=%d pairs=%d normal=%d", thinTotal, pairTotal, normalTotal)
	}

	thinRecall := float64(thinHit) / float64(thinTotal)
	pairRecall := float64(pairHit) / float64(pairTotal)
	falseRate := float64(normalFlagged) / float64(normalTotal)
	t.Logf("thin recall %.3f (%d/%d), pair recall %.3f (%d/%d), false flag rate %.3f (%d/%d)",
		thinRecall, thinHit, thinTotal, pairRecall, pairHit, pairTotal, falseRate, normalFlagged, normalTotal)

	if thinRecall < 0.90 {
		t.Errorf("thin recall = %.3f, want >= 0.90", thinRecall)
	}
	if pairRecall < 0.90 {
		t.Errorf("duplicate pair recall = %.3f, want >= 0.90", pairRecall)
	}
	if falseRate > 0.05 {
		t.Errorf("false flag rate = %.3f, want <= 0.05", falseRate)
	}
}
