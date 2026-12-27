package example

import (
	"context"
	"time"

	"github.com/shod/memortex/ext"
)

// sweepEvent is the event that the sweep job publishes after each pass.
const sweepEvent = "example.sweep"

// sweepInterval is the period of the sweep job.
const sweepInterval = time.Minute

// sweepJob returns the job that counts the notes of the module and publishes the count. It
// skips the pass while the daemon is paused.
//
// @created-by T023
func sweepJob() ext.Job {
	return ext.Job{Name: "sweep", Interval: sweepInterval, Pause: ext.PauseSkip, Run: sweep}
}

// sweep counts the notes and publishes the sweep event.
//
// @created-by T023
func sweep(ctx context.Context, d ext.Daemon) error {
	var n int
	err := d.Read(ctx, func(q ext.Queryer) error {
		return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM example_notes`).Scan(&n)
	})
	if err != nil {
		return &ext.SafeError{Text: "could not count the notes", Err: err}
	}
	d.Publish(sweepEvent, map[string]int{"notes": n})
	return nil
}
