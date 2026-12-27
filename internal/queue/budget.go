package queue

import (
	"fmt"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Limits are the daily budget limits of the carder.
//
// A limit of 0 means "no cards today" (a stop switch), not "no limit".
//
// @created-by T011
// @spec FR-019
type Limits struct {
	Cards int
	USD   float64
}

// BudgetDay returns the budget day of t: the local date YYYY-MM-DD in loc.
//
// @created-by T011
// @spec FR-019
func BudgetDay(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(time.DateOnly)
}

// NextMidnight returns the next local midnight in loc after t. It is the end
// of the budget day of t, also on a day when the clocks change.
//
// @created-by T011
// @spec FR-019
func NextMidnight(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()

	return time.Date(y, m, d+1, 0, 0, 0, 0, loc)
}

// Exceeded reports whether the usage of a budget day reached a limit. It
// returns true when Cards >= l.Cards or CostUSD >= l.USD. The card limit is
// checked first. The reason is safe to log and show:
// "daily card limit reached (N)" or "daily cost limit reached ($X.XX)".
//
// @created-by T011
// @spec FR-019
func Exceeded(day store.BudgetDay, l Limits) (bool, string) {
	if day.Cards >= l.Cards {
		return true, fmt.Sprintf("daily card limit reached (%d)", l.Cards)
	}

	if day.CostUSD >= l.USD {
		return true, fmt.Sprintf("daily cost limit reached ($%.2f)", l.USD)
	}

	return false, ""
}
