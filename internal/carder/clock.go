package carder

import "time"

// idleWait is how long the carder waits on an empty queue before it looks
// again (SC-001).
const idleWait = 60 * time.Second

// Clock is the time source of the carder. The carder has its own interface so
// it never imports internal/app/scheduler (research R2).
//
// @created-by T018
// @spec FR-001
type Clock interface {
	// Now returns the current time.
	Now() time.Time
	// After returns a channel that gets one value after d.
	After(d time.Duration) <-chan time.Time
}

// systemClock is the Clock of the real time.
type systemClock struct{}

// Now returns time.Now.
func (systemClock) Now() time.Time { return time.Now() }

// After returns time.After(d).
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
