package scheduler_test

import (
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// TestRealClock: Mono grows, Wall has no monotonic reading, the ticker fires.
//
// @created-by T034
// @spec FR-030
func TestRealClock(t *testing.T) {
	c := scheduler.RealClock()

	m1 := c.Mono()
	time.Sleep(5 * time.Millisecond)
	if m2 := c.Mono(); m2 <= m1 {
		t.Fatalf("Mono did not grow: %v then %v", m1, m2)
	}

	if w := c.Wall(); strings.Contains(w.String(), "m=") {
		t.Fatalf("Wall has a monotonic reading: %s", w)
	}

	tk := c.NewTicker(5 * time.Millisecond)
	defer tk.Stop()
	select {
	case <-tk.C():
	case <-time.After(2 * time.Second):
		t.Fatal("ticker did not fire")
	}
}
