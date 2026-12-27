// Package schedtest has test helpers for the scheduler: a fake clock.
//
// @created-by T031
package schedtest

import (
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// FakeClock is a manual clock. AdvanceMono moves monotonic and wall time like
// real time; JumpWall moves only the wall time like a sleep or a clock change.
// It implements scheduler.Clock.
//
// @created-by T031
// @spec FR-030
type FakeClock struct {
	mu      sync.Mutex
	mono    time.Duration
	wall    time.Time
	tickers []*fakeTicker
}

var _ scheduler.Clock = (*FakeClock)(nil)

// NewFakeClock returns a clock whose wall time is start and whose monotonic
// time is zero.
//
// @created-by T031
func NewFakeClock(start time.Time) *FakeClock { return &FakeClock{wall: start.Round(0)} }

// Mono returns the monotonic time elapsed since the clock was created.
//
// @created-by T031
func (c *FakeClock) Mono() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mono
}

// Wall returns the wall-clock time.
//
// @created-by T031
func (c *FakeClock) Wall() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wall
}

// AdvanceMono moves both the monotonic and the wall time by d.
//
// @created-by T031
func (c *FakeClock) AdvanceMono(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.mono += d
	c.wall = c.wall.Add(d)
}

// JumpWall moves only the wall time by d (negative d moves it back).
//
// @created-by T031
func (c *FakeClock) JumpWall(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(d)
}

// NewTicker returns a ticker that fires only when Tick is called. The period is
// ignored.
//
// @created-by T031
func (c *FakeClock) NewTicker(time.Duration) scheduler.Ticker {
	c.mu.Lock()
	defer c.mu.Unlock()
	tk := &fakeTicker{ch: make(chan time.Time, 1)}
	c.tickers = append(c.tickers, tk)
	return tk
}

// Tick fires every live ticker once. It waits (up to two seconds) for a ticker
// to exist, so a test can call it right after starting Run. The test then waits
// for the scheduler hook scheduler.WithAfterTick to know that the tick was
// processed.
//
// @created-by T031
func (c *FakeClock) Tick(t testing.TB) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		live := make([]*fakeTicker, 0, len(c.tickers))
		for _, tk := range c.tickers {
			if !tk.isStopped() {
				live = append(live, tk)
			}
		}
		now := c.wall
		c.mu.Unlock()
		if len(live) > 0 {
			for _, tk := range live {
				select {
				case tk.ch <- now:
				case <-time.After(2 * time.Second):
					t.Fatal("schedtest: ticker channel is full: the previous tick was not read")
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("schedtest: no ticker was created: the scheduler did not start its loop")
		}
		time.Sleep(time.Millisecond)
	}
}

type fakeTicker struct {
	ch      chan time.Time
	mu      sync.Mutex
	stopped bool
}

func (f *fakeTicker) C() <-chan time.Time { return f.ch }

func (f *fakeTicker) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
}

func (f *fakeTicker) isStopped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}
