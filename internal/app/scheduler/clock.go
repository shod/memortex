package scheduler

import "time"

// Clock is the time source of the scheduler. Mono counts only monotonic time;
// Wall is the wall clock without a monotonic reading. The two can differ after
// a sleep or a clock change, and the due rule uses both.
//
// @created-by T031
// @spec FR-030
type Clock interface {
	// Mono returns the monotonic time elapsed since a fixed origin.
	Mono() time.Duration
	// Wall returns the wall-clock time (no monotonic reading).
	Wall() time.Time
	// NewTicker returns a ticker with the period d.
	NewTicker(d time.Duration) Ticker
}

// Ticker is a stoppable periodic signal.
//
// @created-by T031
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

type realClock struct{ origin time.Time }

// RealClock returns the system clock.
//
// @created-by T031
func RealClock() Clock { return realClock{origin: time.Now()} }

func (c realClock) Mono() time.Duration { return time.Since(c.origin) }

func (realClock) Wall() time.Time { return time.Now().Round(0) }

func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }

func (r realTicker) Stop() { r.t.Stop() }
