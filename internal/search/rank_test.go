package search

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T015
// @spec FR-009, FR-010

var rankNow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

const rankEps = 1e-9

func TestScore(t *testing.T) {
	const halfLife = 100.0
	day := 24 * time.Hour

	tests := []struct {
		name string
		c    store.Candidate
		want float64
	}{
		{"importance 1 factor 1.0, fresh", store.Candidate{BM25: 2, Importance: 1, OccurredAt: rankNow}, 2},
		{"importance 2 factor 1.25", store.Candidate{BM25: 2, Importance: 2, OccurredAt: rankNow}, 2.5},
		{"importance 3 factor 1.5", store.Candidate{BM25: 2, Importance: 3, OccurredAt: rankNow}, 3},
		{"one half-life halves the score", store.Candidate{BM25: 2, Importance: 1, OccurredAt: rankNow.Add(-100 * day)}, 1},
		{"two half-lives quarter the score", store.Candidate{BM25: 2, Importance: 1, OccurredAt: rankNow.Add(-200 * day)}, 0.5},
		{"half a half-life", store.Candidate{BM25: 2, Importance: 1, OccurredAt: rankNow.Add(-50 * day)}, 2 * math.Pow(0.5, 0.5)},
		{"pinned ignores age", store.Candidate{BM25: 2, Importance: 1, Pinned: true, OccurredAt: rankNow.Add(-1000 * day)}, 2},
		{"pinned keeps importance factor", store.Candidate{BM25: 2, Importance: 3, Pinned: true, OccurredAt: rankNow.Add(-1000 * day)}, 3},
		{"future occurred_at counts as age 0", store.Candidate{BM25: 2, Importance: 1, OccurredAt: rankNow.Add(30 * day)}, 2},
		{"importance and age combine", store.Candidate{BM25: 4, Importance: 3, OccurredAt: rankNow.Add(-100 * day)}, 4 * 1.5 * 0.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Score(tt.c, rankNow, halfLife)
			if math.Abs(got-tt.want) > rankEps {
				t.Errorf("Score() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSortCandidatesTieBreaks(t *testing.T) {
	older := rankNow.Add(-48 * time.Hour)
	newer := rankNow.Add(-24 * time.Hour)
	// Pinned cards have freshness 1, so equal BM25 and importance give equal scores
	// regardless of age. Only the tie-breaks decide the order.
	mk := func(id int64, at time.Time) store.Candidate {
		return store.Candidate{CardID: id, BM25: 1, Importance: 1, Pinned: true, OccurredAt: at}
	}

	tests := []struct {
		name string
		in   []store.Candidate
		want []int64
	}{
		{"higher score first", []store.Candidate{
			{CardID: 1, BM25: 1, Importance: 1, Pinned: true, OccurredAt: rankNow},
			{CardID: 2, BM25: 3, Importance: 1, Pinned: true, OccurredAt: rankNow},
		}, []int64{2, 1}},
		{"tie: newer occurred_at first", []store.Candidate{mk(1, older), mk(2, newer)}, []int64{2, 1}},
		{"tie and same time: lower id first", []store.Candidate{mk(5, newer), mk(3, newer), mk(4, newer)}, []int64{3, 4, 5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := append([]store.Candidate(nil), tt.in...)
			sortCandidates(in, rankNow, 100)
			for i, id := range tt.want {
				if in[i].CardID != id {
					t.Fatalf("order = %v, want %v", ids(in), tt.want)
				}
			}
		})
	}
}

func ids(cs []store.Candidate) []int64 {
	out := make([]int64, len(cs))
	for i, c := range cs {
		out[i] = c.CardID
	}
	return out
}

// R6: outcome cards use importance 4 and 5 and rank above importance 3.
//
// @created-by T008
// @spec FR-045
func TestImportanceFactorAboveThree(t *testing.T) {
	tests := []struct {
		importance int
		want       float64
	}{
		{1, 1.0}, {2, 1.25}, {3, 1.5}, {4, 1.75}, {5, 1.75},
	}
	for _, tt := range tests {
		if got := importanceFactor(tt.importance); math.Abs(got-tt.want) > rankEps {
			t.Errorf("importanceFactor(%d) = %v, want %v", tt.importance, got, tt.want)
		}
	}
}

// With equal BM25 and date, an importance-4 card ranks above an importance-3 card.
// The importance-3 card has the lower id, so a tie would put it first.
//
// @created-by T008
func TestSortCandidatesImportance4BeatsImportance3(t *testing.T) {
	in := []store.Candidate{
		{CardID: 1, BM25: 2, Importance: 3, OccurredAt: rankNow},
		{CardID: 2, BM25: 2, Importance: 4, OccurredAt: rankNow},
	}
	sortCandidates(in, rankNow, 100)
	if in[0].CardID != 2 {
		t.Fatalf("order = %v, want importance-4 card (2) first", ids(in))
	}
}

// TestFeedbackFactor checks the feedback multiplier of research R5.
//
// @created-by T033
func TestFeedbackFactor(t *testing.T) {
	cfg := feedbackConfig{WrongPct: 30, UsefulPct: 120}
	tests := []struct {
		name          string
		useful, wrong int
		cfg           feedbackConfig
		want          float64
	}{
		{"no feedback is neutral", 0, 0, cfg, 1},
		{"equal counters are neutral", 2, 2, cfg, 1},
		{"wrong beats useful", 1, 2, cfg, 0.3},
		{"wrong only", 0, 1, cfg, 0.3},
		{"useful beats wrong", 3, 1, cfg, 1.2},
		{"useful only", 1, 0, cfg, 1.2},
		{"custom wrong pct", 0, 1, feedbackConfig{WrongPct: 50, UsefulPct: 120}, 0.5},
		{"custom useful pct", 1, 0, feedbackConfig{WrongPct: 30, UsefulPct: 150}, 1.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := feedbackFactor(tt.useful, tt.wrong, tt.cfg)
			if math.Abs(got-tt.want) > rankEps {
				t.Errorf("feedbackFactor(%d, %d) = %v, want %v", tt.useful, tt.wrong, got, tt.want)
			}
		})
	}
}

// TestScoreFeedback checks that Score multiplies the feedback factor, also for pinned cards.
//
// @created-by T033
func TestScoreFeedback(t *testing.T) {
	day := 24 * time.Hour
	tests := []struct {
		name string
		c    store.Candidate
		want float64
	}{
		{"wrong lowers the score", store.Candidate{BM25: 2, Importance: 1, Wrong: 1, OccurredAt: rankNow}, 0.6},
		{"useful raises the score", store.Candidate{BM25: 2, Importance: 1, Useful: 1, OccurredAt: rankNow}, 2.4},
		{"equal counters keep the score", store.Candidate{BM25: 2, Importance: 1, Useful: 1, Wrong: 1, OccurredAt: rankNow}, 2},
		{"pinned card gets the wrong factor", store.Candidate{BM25: 2, Importance: 1, Pinned: true, Wrong: 3, Useful: 1, OccurredAt: rankNow.Add(-1000 * day)}, 0.6},
		{"pinned card gets the useful factor", store.Candidate{BM25: 2, Importance: 1, Pinned: true, Useful: 2, OccurredAt: rankNow.Add(-1000 * day)}, 2.4},
		{"all factors combine", store.Candidate{BM25: 4, Importance: 3, Wrong: 1, OccurredAt: rankNow.Add(-100 * day)}, 4 * 1.5 * 0.5 * 0.3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Score(tt.c, rankNow, 100)
			if math.Abs(got-tt.want) > rankEps {
				t.Errorf("Score() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestReadFeedbackConfig checks the defaults and the settings keys of research R5.
//
// @created-by T033
func TestReadFeedbackConfig(t *testing.T) {
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := t.Context()

	if got, want := readFeedbackConfig(ctx, s), (feedbackConfig{WrongPct: 30, UsefulPct: 120}); got != want {
		t.Errorf("defaults = %+v, want %+v", got, want)
	}
	if err := s.SetSetting(ctx, keyFeedbackWrongPct, "10"); err != nil {
		t.Fatalf("set wrong pct: %v", err)
	}
	if err := s.SetSetting(ctx, keyFeedbackUsefulPct, "150"); err != nil {
		t.Fatalf("set useful pct: %v", err)
	}
	if got, want := readFeedbackConfig(ctx, s), (feedbackConfig{WrongPct: 10, UsefulPct: 150}); got != want {
		t.Errorf("configured = %+v, want %+v", got, want)
	}
}
