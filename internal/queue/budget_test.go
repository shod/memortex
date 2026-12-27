package queue

import (
	"testing"
	"time"
	_ "time/tzdata" // zone database for Windows runners without system zones

	"github.com/shod/memortex/internal/store"
)

func loadZone(t *testing.T, name string) *time.Location {
	t.Helper()

	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}

	return loc
}

// TestBudgetDay covers the local date of an instant in different zones.
//
// @created-by T011
// @spec FR-019
func TestBudgetDay(t *testing.T) {
	t.Parallel()

	warsaw := loadZone(t, "Europe/Warsaw")

	tests := []struct {
		name string
		at   time.Time
		loc  *time.Location
		want string
	}{
		{"utc noon", time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC), time.UTC, "2026-05-10"},
		{"warsaw late evening utc is next day", time.Date(2026, 5, 10, 22, 30, 0, 0, time.UTC), warsaw, "2026-05-11"},
		{"warsaw just before midnight", time.Date(2026, 5, 10, 21, 59, 59, 0, time.UTC), warsaw, "2026-05-10"},
		{"warsaw winter midnight", time.Date(2026, 1, 14, 23, 0, 0, 0, time.UTC), warsaw, "2026-01-15"},
		{"zero padded", time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC), time.UTC, "2026-03-04"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := BudgetDay(tc.at, tc.loc); got != tc.want {
				t.Fatalf("BudgetDay = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestNextMidnight covers the end of the budget day, including DST days.
//
// @created-by T011
// @spec FR-019
func TestNextMidnight(t *testing.T) {
	t.Parallel()

	warsaw := loadZone(t, "Europe/Warsaw")

	tests := []struct {
		name string
		at   time.Time
		loc  *time.Location
		want time.Time
	}{
		{
			"utc ordinary day",
			time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC),
			time.UTC,
			time.Date(2026, 5, 11, 0, 0, 0, 0, time.UTC),
		},
		{
			"exactly midnight moves to the next one",
			time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC),
			time.UTC,
			time.Date(2026, 5, 11, 0, 0, 0, 0, time.UTC),
		},
		{
			"month end",
			time.Date(2026, 1, 31, 23, 59, 0, 0, time.UTC),
			time.UTC,
			time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			"warsaw ordinary day",
			time.Date(2026, 5, 10, 10, 0, 0, 0, warsaw),
			warsaw,
			time.Date(2026, 5, 11, 0, 0, 0, 0, warsaw),
		},
		{
			"warsaw spring change day (23 h)",
			time.Date(2026, 3, 29, 10, 0, 0, 0, warsaw),
			warsaw,
			time.Date(2026, 3, 30, 0, 0, 0, 0, warsaw),
		},
		{
			"warsaw autumn change day (25 h)",
			time.Date(2026, 10, 25, 10, 0, 0, 0, warsaw),
			warsaw,
			time.Date(2026, 10, 26, 0, 0, 0, 0, warsaw),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := NextMidnight(tc.at, tc.loc)
			if !got.Equal(tc.want) {
				t.Fatalf("NextMidnight = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestNextMidnightDSTLength checks the length of the DST days: the budget day
// lasts 23 h in spring and 25 h in autumn.
//
// @created-by T011
// @spec FR-019
func TestNextMidnightDSTLength(t *testing.T) {
	t.Parallel()

	warsaw := loadZone(t, "Europe/Warsaw")

	tests := []struct {
		name  string
		start time.Time // local midnight of the DST day
		want  time.Duration
		// offset is the UTC offset in seconds after the change.
		offset int
	}{
		{"spring 2026-03-29", time.Date(2026, 3, 29, 0, 0, 0, 0, warsaw), 23 * time.Hour, 2 * 3600},
		{"autumn 2026-10-25", time.Date(2026, 10, 25, 0, 0, 0, 0, warsaw), 25 * time.Hour, 1 * 3600},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := NextMidnight(tc.start.Add(time.Minute), warsaw)
			if d := got.Sub(tc.start); d != tc.want {
				t.Fatalf("day length = %v, want %v", d, tc.want)
			}

			h, m, s := got.In(warsaw).Clock()
			if h != 0 || m != 0 || s != 0 {
				t.Fatalf("result clock = %02d:%02d:%02d, want 00:00:00", h, m, s)
			}

			if _, off := got.In(warsaw).Zone(); off != tc.offset {
				t.Fatalf("offset = %d, want %d", off, tc.offset)
			}
		})
	}
}

// TestExceeded covers the limit check and the safe reason texts.
//
// @created-by T011
// @spec FR-019
func TestExceeded(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		day        store.BudgetDay
		limits     Limits
		want       bool
		wantReason string
	}{
		{"below both", store.BudgetDay{Cards: 5, CostUSD: 0.5}, Limits{Cards: 10, USD: 1}, false, ""},
		{"empty day", store.BudgetDay{}, Limits{Cards: 300, USD: 1}, false, ""},
		{"cards equal limit", store.BudgetDay{Cards: 10, CostUSD: 0.1}, Limits{Cards: 10, USD: 1}, true, "daily card limit reached (10)"},
		{"cards above limit", store.BudgetDay{Cards: 12}, Limits{Cards: 10, USD: 1}, true, "daily card limit reached (10)"},
		{"cost equal limit", store.BudgetDay{Cards: 1, CostUSD: 1.00}, Limits{Cards: 10, USD: 1.00}, true, "daily cost limit reached ($1.00)"},
		{"cost above limit", store.BudgetDay{Cards: 1, CostUSD: 2.5}, Limits{Cards: 10, USD: 1.25}, true, "daily cost limit reached ($1.25)"},
		{"cards limit zero means none today", store.BudgetDay{}, Limits{Cards: 0, USD: 1}, true, "daily card limit reached (0)"},
		{"usd limit zero means none today", store.BudgetDay{}, Limits{Cards: 10, USD: 0}, true, "daily cost limit reached ($0.00)"},
		{"both exceeded reports cards first", store.BudgetDay{Cards: 10, CostUSD: 2}, Limits{Cards: 10, USD: 1}, true, "daily card limit reached (10)"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, reason := Exceeded(tc.day, tc.limits)
			if got != tc.want || reason != tc.wantReason {
				t.Fatalf("Exceeded = (%v, %q), want (%v, %q)", got, reason, tc.want, tc.wantReason)
			}
		})
	}
}
