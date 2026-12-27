package queue

import "time"

// MaxAttempts is the number of tries an item gets before it is given up.
//
// @created-by T010
// @spec FR-012
const MaxAttempts = 4

// NextAttempt returns the time of the next try after a failed attempt.
//
// attempts is the number of failed attempts so far. The delay is 15 minutes
// after attempt 1, 1 hour after attempt 2 and 6 hours after attempt 3. After
// attempt 4 (MaxAttempts) it returns nil: no more tries. A value of 0 or less
// is treated like the first failure.
//
// @created-by T010
// @spec FR-012
func NextAttempt(attempts int, now time.Time) *time.Time {
	if attempts >= MaxAttempts {
		return nil
	}

	delays := [MaxAttempts - 1]time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour}
	next := now.Add(delays[max(attempts, 1)-1])

	return &next
}
