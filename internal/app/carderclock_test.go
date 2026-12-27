package app

import (
	"runtime"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// TestCarderClockAfterEndsOnDone checks that a pending After does not keep a
// goroutine alive after the daemon stops (done is closed).
//
// @created-by T027
// @spec FR-001
func TestCarderClockAfterEndsOnDone(t *testing.T) {
	done := make(chan struct{})
	clk := newCarderClock(scheduler.RealClock(), done)
	base := runtime.NumGoroutine()

	ch := clk.After(time.Hour)
	if got := runtime.NumGoroutine(); got <= base {
		t.Fatalf("goroutines = %d after After, want > %d", got, base)
	}
	close(done)

	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > base {
		if time.Now().After(deadline) {
			t.Fatalf("goroutines = %d 5s after done, want <= %d", runtime.NumGoroutine(), base)
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-ch:
		t.Fatal("After fired after done, want no value")
	default:
	}
}

// TestCarderClockAfterFires checks that After still delivers one value.
//
// @created-by T027
// @spec FR-001
func TestCarderClockAfterFires(t *testing.T) {
	clk := newCarderClock(scheduler.RealClock(), make(chan struct{}))
	select {
	case <-clk.After(20 * time.Millisecond):
	case <-time.After(5 * time.Second):
		t.Fatal("After did not fire within 5s")
	}
}
