package contradict

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
)

// Setting keys and defaults of the contradiction detection.
//
// @created-by T016
// @spec FR-007
const (
	keyMaxPairs = "contradict.max_pairs"
	keyDailyUSD = "contradict.daily_usd"

	defMaxPairs = 3
	maxMaxPairs = 10
	defDailyUSD = 0.20
	maxDailyUSD = 100
)

// limitPause is the pause after a provider limit that names no reset time.
const limitPause = time.Hour

// Settings are the detection settings. The provider, model, timeout, prices and the
// total budget are the carder settings (research R6, R7).
//
// @created-by T016
// @spec FR-007
type Settings struct {
	carder.Settings
	MaxPairs int     // candidate pairs per card; 0 switches the detection off
	DailyUSD float64 // own daily cost cap; 0 stops the detection
}

// ReadSettings reads the detection settings. A missing or invalid value gives the default.
// It never logs the stored value, which could be a secret pasted by mistake.
//
// @created-by T016
// @spec FR-007
func ReadSettings(ctx context.Context, st *store.Store) Settings {
	set := Settings{
		Settings: carder.ReadSettings(ctx, st),
		MaxPairs: defMaxPairs,
		DailyUSD: defDailyUSD,
	}
	if v, ok, err := st.GetSetting(ctx, keyMaxPairs); err == nil && ok {
		if n, perr := strconv.Atoi(strings.TrimSpace(v)); perr == nil && n >= 0 && n <= maxMaxPairs {
			set.MaxPairs = n
		}
	}
	if v, ok, err := st.GetSetting(ctx, keyDailyUSD); err == nil && ok {
		if f, valid := queue.ParseDecimal(strings.TrimSpace(v)); valid && f <= maxDailyUSD {
			set.DailyUSD = f
		}
	}
	return set
}

// PausedError reports that the detection must stop until Until: the provider reached a
// usage limit, or the own daily cap or the total daily budget is reached. A paused scan
// is not a failed attempt.
//
// @created-by T016
// @spec FR-007
type PausedError struct {
	Until  time.Time
	Reason string // safe text: no card text and no provider output
}

// Error returns the reason and the reset time.
func (e *PausedError) Error() string {
	return "contradict: paused until " + e.Until.UTC().Format(time.RFC3339) + ": " + e.Reason
}

// budgetPause checks the own cap and the total budget of the budget day of now before a
// call. spent is the cost of the calls of the running scan that the store does not know yet.
// It returns paused false when a call is allowed.
//
// @created-by T016
// @spec FR-007, FR-013
func budgetPause(ctx context.Context, st *store.Store, set Settings, now time.Time, spent float64) (PausedError, bool, error) {
	day := queue.BudgetDay(now, time.Local)
	own, err := st.ContradictionCostForDay(ctx, day)
	if err != nil {
		return PausedError{}, false, fmt.Errorf("contradict: read own cost: %w", err)
	}
	if own+spent >= set.DailyUSD {
		return PausedError{
			Until:  queue.NextMidnight(now, time.Local),
			Reason: fmt.Sprintf("daily contradiction cost limit reached ($%.2f)", set.DailyUSD),
		}, true, nil
	}
	usage, err := st.BudgetUsage(ctx, day)
	if err != nil {
		return PausedError{}, false, fmt.Errorf("contradict: read budget usage: %w", err)
	}
	if usage.CostUSD+spent >= set.Limits.USD {
		return PausedError{
			Until:  queue.NextMidnight(now, time.Local),
			Reason: fmt.Sprintf("daily cost limit reached ($%.2f)", set.Limits.USD),
		}, true, nil
	}
	return PausedError{}, false, nil
}
