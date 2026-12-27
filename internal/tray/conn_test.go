package tray

import (
	"context"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T013
// @spec FR-004, FR-005, FR-006

const connWait = 2 * time.Second

// startLoop runs a connLoop on the fakes and stops it at the end of the test.
func startLoop(t *testing.T, d *fakeDaemon, clk *fakeClock) (*connLoop, chan Input) {
	t.Helper()
	out := make(chan Input, 256)
	l := newConnLoop(d, clk, out)
	ctx, cancel := context.WithCancel(context.Background())
	go l.Run(ctx)
	t.Cleanup(func() {
		cancel()
		stopWithin(t, l, time.Second)
	})
	return l, out
}

// stopWithin calls Stop and fails when it takes longer than limit.
func stopWithin(t *testing.T, l *connLoop, limit time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() { l.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Errorf("Stop did not return within %v", limit)
	}
}

// waitPhase reads inputs until a ConnChanged with the phase arrives.
func waitPhase(t *testing.T, out <-chan Input, phase ConnPhase) Conn {
	t.Helper()
	deadline := time.After(connWait)
	for {
		select {
		case in := <-out:
			if cc, ok := in.(ConnChanged); ok && cc.Conn.Phase == phase {
				return cc.Conn
			}
		case <-deadline:
			t.Fatalf("no ConnChanged{%s} within %v", phase, connWait)
		}
	}
}

// noInput fails when anything arrives within d.
func noInput(t *testing.T, out <-chan Input, d time.Duration) {
	t.Helper()
	select {
	case in := <-out:
		t.Fatalf("unexpected input %#v", in)
	case <-time.After(d):
	}
}

// waitWaiters waits until the loop waits on n fake timers.
func waitWaiters(t *testing.T, clk *fakeClock, n int) {
	t.Helper()
	waitUntil(t, "clock waiters", func() bool { return clk.Waiters() == n })
}

// waitUntil polls cond for connWait.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(connWait)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func countCalls(d *fakeDaemon, name string) int {
	n := 0
	for _, c := range d.Calls() {
		if c == name {
			n++
		}
	}
	return n
}

func setStatusErr(d *fakeDaemon, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.statusErr = err
}

func openStreams(d *fakeDaemon) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, s := range d.streams {
		s.mu.Lock()
		if !s.done {
			n++
		}
		s.mu.Unlock()
	}
	return n
}

func TestConnLoopConnects(t *testing.T) {
	d := newFakeDaemon()
	_, out := startLoop(t, d, newFakeClock())

	waitPhase(t, out, ConnConnecting)
	c := waitPhase(t, out, ConnConnected)
	if c.Attempt != 0 || c.LastError != "" {
		t.Errorf("connected state = %+v", c)
	}
	waitUntil(t, "one Events call", func() bool { return countCalls(d, "Events") == 1 })
	if got := countCalls(d, "Status"); got != 1 {
		t.Errorf("Status calls = %d, want 1", got)
	}
	if n := d.Rediscovers(); n != 0 {
		t.Errorf("Rediscover ran %d times on a good start", n)
	}
}

func TestConnLoopForwardsEvents(t *testing.T) {
	d := newFakeDaemon()
	_, out := startLoop(t, d, newFakeClock())
	waitPhase(t, out, ConnConnected)
	waitUntil(t, "stream", func() bool { return d.Stream(0) != nil })

	d.Stream(0).Send(apiproto.Event{Name: apiproto.EventSyncStarted})
	deadline := time.After(connWait)
	for {
		select {
		case in := <-out:
			if ev, ok := in.(EventIn); ok && ev.Event.Name == apiproto.EventSyncStarted {
				return
			}
		case <-deadline:
			t.Fatal("event sync.started was not forwarded as EventIn")
		}
	}
}

func TestConnLoopBackoffNotRunning(t *testing.T) {
	d := newFakeDaemon()
	setStatusErr(d, apiclient.ErrNotRunning)
	clk := newFakeClock()
	_, out := startLoop(t, d, clk)

	waitPhase(t, out, ConnConnecting)
	delays := []time.Duration{1, 2, 4, 8, 15, 15}
	for i, sec := range delays {
		want := sec * time.Second
		c := waitPhase(t, out, ConnNotRunning)
		if !c.NextRetry.Equal(clk.Now().Add(want)) {
			t.Errorf("retry %d: NextRetry = %v, want now+%v", i, c.NextRetry, want)
		}
		if c.Attempt != i {
			t.Errorf("retry %d: Attempt = %d", i, c.Attempt)
		}
		if c.LastError == "" {
			t.Errorf("retry %d: LastError is empty", i)
		}
		if n := d.Rediscovers(); n != i {
			t.Errorf("retry %d: Rediscover count = %d, want %d", i, n, i)
		}
		waitWaiters(t, clk, 1)
		clk.Advance(want - time.Millisecond)
		noInput(t, out, 30*time.Millisecond)
		if n := d.Rediscovers(); n != i {
			t.Fatalf("retry %d fired early (Rediscover count %d)", i, n)
		}
		clk.Advance(time.Millisecond)
	}
	waitPhase(t, out, ConnNotRunning)
}

// A daemon that starts after the tray is found only through Rediscover
// (the real adapter has no client until then).
func TestConnLoopRediscoversBeforeRetryNotRunning(t *testing.T) {
	d := newFakeDaemon()
	setStatusErr(d, apiclient.ErrNotRunning)
	clk := newFakeClock()
	_, out := startLoop(t, d, clk)

	waitPhase(t, out, ConnNotRunning)
	waitWaiters(t, clk, 1)
	// The daemon "starts": the next Status works.
	setStatusErr(d, nil)
	clk.Advance(time.Second)

	c := waitPhase(t, out, ConnConnected)
	if c.Attempt != 0 {
		t.Errorf("Attempt after success = %d, want 0", c.Attempt)
	}
	if n := d.Rediscovers(); n < 1 {
		t.Errorf("Rediscover ran %d times before the retry, want at least 1", n)
	}
	// Order: Rediscover must come before the second Status call.
	calls := d.Calls()
	seenRediscover := false
	statuses := 0
	for _, name := range calls {
		switch name {
		case "Rediscover":
			seenRediscover = true
		case "Status":
			statuses++
			if statuses == 2 && !seenRediscover {
				t.Errorf("second Status ran before Rediscover: %v", calls)
			}
		}
	}
}

func TestConnLoopUnauthorizedRediscoversThenRefused(t *testing.T) {
	d := newFakeDaemon()
	setStatusErr(d, apiclient.ErrUnauthorized)
	_, out := startLoop(t, d, newFakeClock())

	c := waitPhase(t, out, ConnRefused)
	if n := d.Rediscovers(); n < 1 {
		t.Errorf("Rediscover ran %d times before refused, want at least 1", n)
	}
	if c.LastError == "" {
		t.Error("refused state has no LastError")
	}
	if c.NextRetry.IsZero() {
		t.Error("refused state has no NextRetry")
	}
	if got := countCalls(d, "Events"); got != 0 {
		t.Errorf("Events called %d times while refused", got)
	}
}

func TestConnLoopStreamEndReconnects(t *testing.T) {
	d := newFakeDaemon()
	clk := newFakeClock()
	_, out := startLoop(t, d, clk)
	waitPhase(t, out, ConnConnected)
	waitUntil(t, "first stream", func() bool { return d.Stream(0) != nil })

	// While the stream is open, time passing opens nothing.
	clk.Advance(time.Minute)
	time.Sleep(30 * time.Millisecond)
	if got := countCalls(d, "Events"); got != 1 {
		t.Fatalf("Events calls = %d while the stream is open, want 1", got)
	}

	d.Stream(0).End(nil)
	waitUntil(t, "second stream", func() bool { return d.Stream(1) != nil })
	if got := countCalls(d, "Status"); got != 2 {
		t.Errorf("Status calls = %d after stream end, want 2 (re-read)", got)
	}
	if n := openStreams(d); n != 1 {
		t.Errorf("open streams = %d, want exactly 1", n)
	}
	waitPhase(t, out, ConnConnected)
}

func TestConnLoopDroppedEventRereads(t *testing.T) {
	d := newFakeDaemon()
	_, out := startLoop(t, d, newFakeClock())
	waitPhase(t, out, ConnConnected)
	waitUntil(t, "stream", func() bool { return d.Stream(0) != nil })

	d.Stream(0).Send(apiproto.Event{Name: apiproto.EventDropped})
	waitUntil(t, "second Status", func() bool { return countCalls(d, "Status") >= 2 })
	if n := openStreams(d); n > 1 {
		t.Errorf("open streams = %d, want at most 1", n)
	}
}

func TestConnLoopStopWhenConnected(t *testing.T) {
	d := newFakeDaemon()
	l, out := startLoop(t, d, newFakeClock())
	waitPhase(t, out, ConnConnected)
	waitUntil(t, "stream", func() bool { return d.Stream(0) != nil })
	stopWithin(t, l, time.Second)
}

func TestConnLoopStopWhileWaiting(t *testing.T) {
	d := newFakeDaemon()
	setStatusErr(d, apiclient.ErrNotRunning)
	clk := newFakeClock()
	l, out := startLoop(t, d, clk)
	waitPhase(t, out, ConnNotRunning)
	waitWaiters(t, clk, 1)
	stopWithin(t, l, time.Second)
	before := len(d.Calls())
	clk.Advance(time.Minute)
	time.Sleep(30 * time.Millisecond)
	if after := len(d.Calls()); after != before {
		t.Errorf("daemon called %d more times after Stop", after-before)
	}
}
