package search

import (
	"math"
	"sort"
	"time"

	"github.com/shod/memortex/internal/store"
)

// importanceFactor maps card importance to a score multiplier: 1 -> 1.0,
// 2 -> 1.25, 3 -> 1.5, 4 and above -> 1.75 (outcome cards, research R6).
// Values below 1 fall back to level 1.
// @modified-by T009
func importanceFactor(importance int) float64 {
	switch {
	case importance <= 1:
		return 1.0
	case importance == 2:
		return 1.25
	case importance == 3:
		return 1.5
	default:
		return 1.75
	}
}

// freshness returns 0.5^(age_days/halfLifeDays). Pinned cards never decay.
// A future occurred_at counts as age 0. When halfLifeDays <= 0 the decay is
// disabled (freshness 1), so a bad config value cannot produce NaN or Inf.
func freshness(c store.Candidate, now time.Time, halfLifeDays float64) float64 {
	if c.Pinned || halfLifeDays <= 0 {
		return 1.0
	}
	ageDays := now.Sub(c.OccurredAt).Hours() / 24
	if ageDays <= 0 {
		return 1.0
	}
	return math.Pow(0.5, ageDays/halfLifeDays)
}

// feedbackConfig holds the search.feedback_* settings as percents (research R5).
//
// @created-by T033
type feedbackConfig struct {
	WrongPct  int
	UsefulPct int
}

// defaultFeedbackConfig is the config used when no settings are given.
//
// @created-by T033
var defaultFeedbackConfig = feedbackConfig{WrongPct: 30, UsefulPct: 120}

// defaultStalePct is the default of search.stale_pct: a stale card keeps 30 percent of its score.
//
// @created-by T031
const defaultStalePct = 30

// feedbackFactor maps the feedback counters to a score multiplier.
// More wrong than useful marks give WrongPct/100, more useful than wrong give
// UsefulPct/100, equal counters give 1.
//
// @created-by T033
// @modified-by T036
func feedbackFactor(useful, wrong int, cfg feedbackConfig) float64 {
	switch {
	case wrong > useful:
		return float64(cfg.WrongPct) / 100
	case useful > wrong:
		return float64(cfg.UsefulPct) / 100
	default:
		return 1.0
	}
}

// staleFactor returns StalePct/100 for a card of a stale item and 1 for an active card.
//
// @created-by T031
// @spec FR-016
func staleFactor(c store.Candidate, stalePct int) float64 {
	if c.StaleAt == nil {
		return 1.0
	}
	return float64(stalePct) / 100
}

// Score returns bm25 x importance factor x freshness x feedback factor x stale factor for a
// candidate.
// It uses the default feedback config.
//
// @created-by T015
// @modified-by T033
// @modified-by T036
// @modified-by T031
// @spec FR-009, FR-010
func Score(c store.Candidate, now time.Time, halfLifeDays float64) float64 {
	return scoreWith(c, now, halfLifeDays, defaultFeedbackConfig, defaultStalePct)
}

// scoreWith is Score with an explicit feedback config.
//
// @created-by T036
// @modified-by T031
func scoreWith(c store.Candidate, now time.Time, halfLifeDays float64, cfg feedbackConfig, stalePct int) float64 {
	return c.BM25 * importanceFactor(c.Importance) * freshness(c, now, halfLifeDays) *
		feedbackFactor(c.Useful, c.Wrong, cfg) * staleFactor(c, stalePct)
}

// sortCandidates orders candidates by score, then newer occurred_at, then lower card id.
// The sort is stable, so fully equal candidates keep their input order.
//
// @created-by T015
// @modified-by T018
// @spec FR-009, FR-010
func sortCandidates(cands []store.Candidate, now time.Time, halfLifeDays float64) {
	sortCandidatesWith(cands, now, halfLifeDays, defaultFeedbackConfig, defaultStalePct)
}

// sortCandidatesWith is sortCandidates with an explicit feedback config and stale percent.
//
// @created-by T036
// @modified-by T031
func sortCandidatesWith(cands []store.Candidate, now time.Time, halfLifeDays float64, cfg feedbackConfig, stalePct int) {
	scores := make(map[int64]float64, len(cands))
	for _, c := range cands {
		scores[c.CardID] = scoreWith(c, now, halfLifeDays, cfg, stalePct)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if sa, sb := scores[a.CardID], scores[b.CardID]; sa != sb {
			return sa > sb
		}
		if !a.OccurredAt.Equal(b.OccurredAt) {
			return a.OccurredAt.After(b.OccurredAt)
		}
		return a.CardID < b.CardID
	})
}
