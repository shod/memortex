package search

import (
	"context"

	"github.com/shod/memortex/internal/store"
)

// Settings are the search settings read from the settings table.
//
// @created-by T049
// @spec FR-022
type Settings struct {
	TopK         int
	HalfLifeDays int
	// FeedbackWrongPct and FeedbackUsefulPct are the search.feedback_* settings.
	//
	// @created-by T036
	FeedbackWrongPct  int
	FeedbackUsefulPct int
}

// ReadSettings reads search.top_k and search.half_life_days from st with the
// same readers that Search uses, so the settings drift test (research R10) can
// compare them with the registry of internal/api.
//
// @created-by T049
// @spec FR-022
func ReadSettings(ctx context.Context, st *store.Store) Settings {
	fb := readFeedbackConfig(ctx, st)
	return Settings{
		TopK: readTopK(ctx, st), HalfLifeDays: readHalfLifeDays(ctx, st),
		FeedbackWrongPct: fb.WrongPct, FeedbackUsefulPct: fb.UsefulPct,
	}
}

// Feedback setting keys and defaults (research R5).
//
// @created-by T033
const (
	keyFeedbackWrongPct  = "search.feedback_wrong_pct"
	keyFeedbackUsefulPct = "search.feedback_useful_pct"
	// keyStalePct is the score percent kept by a card of a deleted file (default 30).
	//
	// @created-by T031
	keyStalePct = "search.stale_pct"
)

// readFeedbackConfig reads search.feedback_wrong_pct and search.feedback_useful_pct.
// A missing or out-of-range value falls back to the default (30 and 120).
//
// @created-by T033
// @modified-by T036
func readFeedbackConfig(ctx context.Context, st *store.Store) feedbackConfig {
	return feedbackConfig{
		WrongPct:  st.SettingInt(ctx, keyFeedbackWrongPct, defaultFeedbackConfig.WrongPct, 0, 100),
		UsefulPct: st.SettingInt(ctx, keyFeedbackUsefulPct, defaultFeedbackConfig.UsefulPct, 100, 300),
	}
}

// readStalePct reads search.stale_pct: the percent of the score that a stale card keeps.
// A missing or out-of-range value falls back to 30.
//
// @created-by T031
// @spec FR-016
func readStalePct(ctx context.Context, st *store.Store) int {
	return st.SettingInt(ctx, keyStalePct, defaultStalePct, 0, 100)
}

// readTopK reads search.top_k.
//
// @created-by T049
func readTopK(ctx context.Context, st *store.Store) int {
	return st.SettingInt(ctx, keyTopK, defaultTopK, 1, maxLimit)
}

// readHalfLifeDays reads search.half_life_days.
//
// @created-by T049
func readHalfLifeDays(ctx context.Context, st *store.Store) int {
	return st.SettingInt(ctx, keyHalfLifeDays, defaultHalfLifeDays, 1, 3650)
}
