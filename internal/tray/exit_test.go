package tray

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// @created-by T044
// @spec FR-030

// exitRig is a connected Controller whose shell mimics the real one: Quit
// ends the tray loop, and the exit hook (onExit) then calls Stop.
type exitRig struct {
	*ctlRig
	stopped chan struct{} // closed when Stop returned after Quit
}

// startExitRig starts a Controller on a connected daemon and wires Quit to Stop.
func startExitRig(t *testing.T) *exitRig {
	t.Helper()
	r := startController(t, idleDaemon(t))
	x := &exitRig{ctlRig: r, stopped: make(chan struct{})}
	r.sh.mu.Lock()
	var once sync.Once
	r.sh.onQuit = func() {
		// systray.Quit is asynchronous: onExit runs once, on another goroutine.
		once.Do(func() { go func() { r.c.Stop(); close(x.stopped) }() })
	}
	r.sh.mu.Unlock()
	r.waitIcon(t, IconIdle)
	r.waitStream(t, 0)
	settle(t, r.d)
	return x
}

// US4 scenario 1: the exit click stops the connection loop, closes the event
// stream and calls Quit once, without a Shutdown call.
func TestExitClickStopsLoopAndClosesStream(t *testing.T) {
	x := startExitRig(t)
	stream := x.d.Stream(0)
	if stream.Closed() {
		t.Fatal("the stream is closed before the click")
	}

	x.sh.Click(MenuExit)

	eventually(t, "Quit call", func() bool { return x.sh.Quits() >= 1 })
	select {
	case <-x.stopped:
	case <-time.After(ctlWait):
		t.Fatal("the loops did not stop after the exit click")
	}
	if !stream.Closed() {
		t.Error("the event stream is still open after the exit click")
	}
	if got := x.sh.Quits(); got != 1 {
		t.Errorf("Quit called %d times, want 1", got)
	}
	if n := x.d.Count("Shutdown"); n != 0 {
		t.Errorf("Shutdown called %d times, want 0: Exit must leave the daemon running", n)
	}
}

// US4 scenario 1: no more daemon calls after the exit click.
func TestExitClickEndsDaemonCalls(t *testing.T) {
	x := startExitRig(t)

	x.sh.Click(MenuExit)
	select {
	case <-x.stopped:
	case <-time.After(ctlWait):
		t.Fatal("the loops did not stop after the exit click")
	}
	before := len(x.d.Calls())
	x.clk.Advance(time.Minute)
	time.Sleep(20 * time.Millisecond)

	if after := len(x.d.Calls()); after != before {
		t.Errorf("daemon calls after the exit: %v", x.d.Calls()[before:])
	}
}

// A second exit click (or a late one) must not call Quit again and must not
// call Shutdown.
func TestExitClickTwiceCallsQuitOnce(t *testing.T) {
	x := startExitRig(t)

	x.sh.Click(MenuExit)
	x.sh.Click(MenuExit)
	select {
	case <-x.stopped:
	case <-time.After(ctlWait):
		t.Fatal("the loops did not stop after the exit click")
	}
	time.Sleep(20 * time.Millisecond)

	if got := x.sh.Quits(); got != 1 {
		t.Errorf("Quit called %d times after two clicks, want 1", got)
	}
	if n := x.d.Count("Shutdown"); n != 0 {
		t.Errorf("Shutdown called %d times, want 0", n)
	}
}

// The exit click works while the daemon is not running.
func TestExitClickWithoutDaemon(t *testing.T) {
	r := startController(t, downDaemon())
	r.waitIcon(t, IconNotAvailable)

	r.sh.Click(MenuExit)

	eventually(t, "Quit call", func() bool { return r.sh.Quits() == 1 })
	if n := r.d.Count("Shutdown"); n != 0 {
		t.Errorf("Shutdown called %d times, want 0", n)
	}
}

// US4 scenario 2: after the shell ends because of the exit click, Main
// returns 0 and tray.lock is free again.
func TestMainReturnsZeroAndReleasesLockAfterExit(t *testing.T) {
	dir := t.TempDir()
	old := runShell
	var sh *fakeShell
	runShell = func(ctx context.Context, c *Controller) error {
		sh = newFakeShell()
		quit := make(chan struct{})
		var once sync.Once
		sh.onQuit = func() { once.Do(func() { close(quit) }) }
		c.Start(ctx, sh)
		sh.Click(MenuExit)
		select {
		case <-quit:
		case <-time.After(ctlWait):
			c.Stop()
			t.Error("the exit click did not reach Quit")
			return nil
		}
		c.Stop() // the onExit hook of the real shell
		return nil
	}
	t.Cleanup(func() { runShell = old })

	code, _, stderr := runTray("--data-dir", dir)

	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr: %s", code, stderr)
	}
	if got := sh.Quits(); got != 1 {
		t.Errorf("Quit called %d times, want 1", got)
	}
	lock, err := platform.AcquireLock(config.TrayLockPath(dir))
	if err != nil {
		t.Fatalf("tray.lock is still held after Main returned: %v", err)
	}
	_ = lock.Release()
}
