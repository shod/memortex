package queue

import (
	"testing"
	"time"
)

// TestMaxAttempts pins the retry limit.
//
// @created-by T010
// @spec FR-012
func TestMaxAttempts(t *testing.T) {
	t.Parallel()

	if MaxAttempts != 4 {
		t.Fatalf("MaxAttempts = %d, want 4", MaxAttempts)
	}
}

// TestNextAttempt covers the backoff schedule: 15 min, 1 h, 6 h, then give up.
//
// @created-by T010
// @spec FR-012
func TestNextAttempt(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	in := func(d time.Duration) *time.Time {
		v := now.Add(d)
		return &v
	}

	tests := []struct {
		name     string
		attempts int
		want     *time.Time
	}{
		{"attempt 1 waits 15 minutes", 1, in(15 * time.Minute)},
		{"attempt 2 waits 1 hour", 2, in(time.Hour)},
		{"attempt 3 waits 6 hours", 3, in(6 * time.Hour)},
		{"attempt 4 gives up", 4, nil},
		{"attempt 5 gives up", 5, nil},
		{"zero attempts counts as the first", 0, in(15 * time.Minute)},
		{"negative attempts counts as the first", -2, in(15 * time.Minute)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := NextAttempt(tc.attempts, now)
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("NextAttempt(%d) = %v, want nil", tc.attempts, *got)
			case tc.want != nil && got == nil:
				t.Fatalf("NextAttempt(%d) = nil, want %v", tc.attempts, *tc.want)
			case tc.want != nil && !got.Equal(*tc.want):
				t.Fatalf("NextAttempt(%d) = %v, want %v", tc.attempts, *got, *tc.want)
			}
		})
	}
}
