package app

import (
	"context"
	"errors"
	"sync"
	"time"
)

// runnerGroup runs several Runners as one. Run starts all of them and returns
// when all have ended; Wait waits for all of them. A failed Runner does not
// stop the others: the group returns the joined errors after all have ended.
//
// @created-by T026
// @spec FR-001
type runnerGroup []Runner

// Run runs every Runner in its own goroutine with ctx and returns when all
// have returned. It returns the joined non-nil errors, or nil.
//
// @created-by T026
func (g runnerGroup) Run(ctx context.Context) error {
	errs := make([]error, len(g))
	var wg sync.WaitGroup
	for i, r := range g {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = r.Run(ctx)
		}()
	}
	wg.Wait()

	return errors.Join(errs...)
}

// Wait reports whether all Runners ended before the timeout. The timeout is
// shared: each Runner gets the time that is left.
//
// @created-by T026
func (g runnerGroup) Wait(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	ok := true
	for _, r := range g {
		left := max(time.Until(deadline), 0)
		if !r.Wait(left) {
			ok = false
		}
	}

	return ok
}
