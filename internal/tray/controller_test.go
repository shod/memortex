package tray

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T018
// @spec FR-006, FR-010, FR-011, FR-012

const ctlWait = 2 * time.Second

// ctlRig is a Controller on the fakes.
type ctlRig struct {
	c   *Controller
	d   *fakeDaemon
	sh  *fakeShell
	clk *fakeClock
}

// startController builds a Controller over the fakes, starts it and stops it
// at the end of the test.
func startController(t *testing.T, d *fakeDaemon) *ctlRig {
	t.Helper()
	r := &ctlRig{d: d, sh: newFakeShell(), clk: newFakeClock()}
	r.c = newController(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.c.clock = r.clk
	r.c.Start(context.Background(), r.sh)
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { r.c.Stop(); close(done) }()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("Stop did not return within 1s")
		}
	})
	return r
}

// eventually polls cond until it is true or ctlWait ends.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(ctlWait)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timeout: %s", what)
}

// waitTooltip waits until the tooltip holds the text.
func (r *ctlRig) waitTooltip(t *testing.T, want string) {
	t.Helper()
	eventually(t, "tooltip with "+want+", got "+r.sh.Tooltip(), func() bool {
		return strings.Contains(r.sh.Tooltip(), want)
	})
}

// waitIcon waits until the icon has the state.
func (r *ctlRig) waitIcon(t *testing.T, want IconState) {
	t.Helper()
	eventually(t, "icon "+string(want)+", got "+string(r.sh.Icon()), func() bool {
		return r.sh.Icon() == want
	})
}

// waitStream waits for the n-th event stream and returns it.
func (r *ctlRig) waitStream(t *testing.T, n int) *fakeStream {
	t.Helper()
	eventually(t, "event stream", func() bool { return r.d.Stream(n) != nil })
	return r.d.Stream(n)
}

// advanceWhenWaiting moves the clock once something waits on it.
func (r *ctlRig) advanceWhenWaiting(t *testing.T, d time.Duration) {
	t.Helper()
	eventually(t, "a timer on the clock", func() bool { return r.clk.Waiters() > 0 })
	r.clk.Advance(d)
}

// sendEvent sends one event with a JSON payload.
func sendEvent(s *fakeStream, name, data string) {
	ev := apiproto.Event{Name: name}
	if data != "" {
		ev.Data = json.RawMessage(data)
	}
	s.Send(ev)
}

// idleStatus loads status_idle.json.
func idleStatus(t *testing.T) apiproto.Status {
	t.Helper()
	var st apiproto.Status
	loadJSON(t, "status_idle.json", &st)
	return st
}

// idleDaemon returns a fake daemon that answers with status_idle.json.
func idleDaemon(t *testing.T) *fakeDaemon {
	t.Helper()
	d := newFakeDaemon()
	d.SetStatus(idleStatus(t), nil)
	return d
}

// settle waits until the reads that follow a connect are done.
func settle(t *testing.T, d *fakeDaemon) {
	t.Helper()
	eventually(t, "connect reads", func() bool { return d.Count("Sources") >= 1 && d.Count("Status") >= 2 })
}

// US1 scenario 1: idle daemon -> idle icon, tooltip with the counts.
func TestControllerIdleTooltip(t *testing.T) {
	r := startController(t, idleDaemon(t))

	r.waitIcon(t, IconIdle)
	r.waitTooltip(t, "cards 120 · queue 0 · today $0.02")
	if tip := r.sh.Tooltip(); !strings.Contains(tip, "idle") {
		t.Errorf("tooltip = %q, want the word idle", tip)
	}
	if len(r.sh.Menu().Items) == 0 {
		t.Error("the menu was never set")
	}
}

// US1 scenario 2: sync.started -> syncing; sync.finished -> idle, new counts.
func TestControllerSyncStartedAndFinished(t *testing.T) {
	d := idleDaemon(t)
	r := startController(t, d)
	r.waitIcon(t, IconIdle)
	stream := r.waitStream(t, 0)
	settle(t, d)

	sendEvent(stream, apiproto.EventSyncStarted, `{"source":"claude-code"}`)
	r.waitIcon(t, IconSyncing)

	st := idleStatus(t)
	st.CardsTotal = 125
	d.SetStatus(st, nil)
	sendEvent(stream, apiproto.EventSyncFinished, `{"source":"claude-code"}`)
	r.waitIcon(t, IconIdle)
	// The re-read of /status is throttled (R5): it waits for the clock.
	r.advanceWhenWaiting(t, time.Second)
	r.waitTooltip(t, "cards 125")
}

// US1 scenario 3: a warning event -> warning icon, the tooltip names the cause.
func TestControllerWarningEvent(t *testing.T) {
	d := idleDaemon(t)
	r := startController(t, d)
	r.waitIcon(t, IconIdle)
	stream := r.waitStream(t, 0)
	settle(t, d)

	sendEvent(stream, apiproto.EventFormatWarning, `{"source":"claude-code","message":"unknown record format"}`)

	r.waitIcon(t, IconWarning)
	r.waitTooltip(t, "claude-code: unknown record format")
}

// US1 scenario 3: budget.exhausted -> warning icon, the tooltip names the cause.
func TestControllerBudgetExhausted(t *testing.T) {
	d := idleDaemon(t)
	r := startController(t, d)
	r.waitIcon(t, IconIdle)
	stream := r.waitStream(t, 0)
	settle(t, d)

	sendEvent(stream, apiproto.EventBudgetExhausted, `{"limit":"usd"}`)

	r.waitIcon(t, IconWarning)
	r.waitTooltip(t, "budget limit reached")
}

// US1 scenario 4: the user pause shows "(paused)".
func TestControllerPaused(t *testing.T) {
	d := idleDaemon(t)
	st := idleStatus(t)
	st.Paused = true
	d.SetStatus(st, nil)
	r := startController(t, d)

	r.waitTooltip(t, "(paused)")
}

// US1 scenarios 5 and 6: daemon stops -> not available; daemon is back ->
// the real state again, without a user action.
func TestControllerDaemonStopsAndReturns(t *testing.T) {
	d := idleDaemon(t)
	r := startController(t, d)
	r.waitIcon(t, IconIdle)
	stream := r.waitStream(t, 0)
	settle(t, d)

	// The daemon dies: the stream ends and Status fails.
	d.SetStatus(apiproto.Status{}, apiclient.ErrNotRunning)
	stream.End(nil)
	r.waitIcon(t, IconNotAvailable)
	r.waitTooltip(t, "daemon is not running")

	// The daemon starts again: the next retry connects.
	st := idleStatus(t)
	st.CardsTotal = 130
	d.SetStatus(st, nil)
	r.advanceWhenWaiting(t, 15*time.Second)
	r.waitIcon(t, IconIdle)
	r.waitTooltip(t, "cards 130")
	if d.Rediscovers() == 0 {
		t.Error("the connection loop must rediscover the daemon before the retry")
	}
}

// R5: ReadStatus runs at most once per second, however many events arrive.
func TestControllerThrottlesReadStatus(t *testing.T) {
	d := idleDaemon(t)
	r := startController(t, d)
	r.waitIcon(t, IconIdle)
	stream := r.waitStream(t, 0)
	settle(t, d)
	base := d.Count("Status")

	for range 5 {
		sendEvent(stream, apiproto.EventSyncFinished, `{"source":"claude-code"}`)
	}
	eventually(t, "a throttle timer", func() bool { return r.clk.Waiters() > 0 })
	time.Sleep(20 * time.Millisecond) // time for a wrong extra read to show up
	if got := d.Count("Status"); got != base {
		t.Fatalf("Status reads inside the first second = %d, want %d", got, base)
	}

	r.clk.Advance(time.Second)
	eventually(t, "one merged read", func() bool { return d.Count("Status") == base+1 })
	time.Sleep(20 * time.Millisecond)
	if got := d.Count("Status"); got != base+1 {
		t.Errorf("Status reads after the timer = %d, want %d (merged)", got, base+1)
	}
}

// The shell is touched only when a value changed.
func TestControllerSetsShellOnlyOnChange(t *testing.T) {
	d := idleDaemon(t)
	r := startController(t, d)
	r.waitIcon(t, IconIdle)
	stream := r.waitStream(t, 0)
	settle(t, d)
	time.Sleep(20 * time.Millisecond)
	i0, t0, m0 := r.sh.Sets()

	// segment.queued reads /status at once, but nothing changes in the answer.
	before := d.Count("Status")
	sendEvent(stream, apiproto.EventSegmentQueued, "")
	eventually(t, "the status read", func() bool { return d.Count("Status") > before })
	time.Sleep(20 * time.Millisecond)
	if i, tt, m := r.sh.Sets(); i != i0 || tt != t0 || m != m0 {
		t.Errorf("sets after an unchanged read = %d/%d/%d, want %d/%d/%d", i, tt, m, i0, t0, m0)
	}

	// A change of the tooltip only: the icon stays untouched.
	sendEvent(stream, apiproto.EventCardCreated, "")
	r.waitTooltip(t, "cards 121")
	if i, _, _ := r.sh.Sets(); i != i0 {
		t.Errorf("icon was set again (%d sets) though it did not change", i)
	}
}

// Stop works when the controller never connected, and twice.
func TestControllerStopIsSafe(t *testing.T) {
	d := newFakeDaemon()
	d.SetStatus(apiproto.Status{}, apiclient.ErrNotRunning)
	r := startController(t, d)
	r.waitIcon(t, IconNotAvailable)
	r.c.Stop()
	r.c.Stop()
}
