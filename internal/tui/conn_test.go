package tui

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the connection state machine (data-model.md, "ConnState"; research
// R5; FR-004…FR-007). They drive Update by hand: a retry tick is recorded
// through the model's tick seam and fed back by the test, so no test waits.

// testClock is a clock that a test moves by hand.
//
// @created-by T021
type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }

// tickRecorder replaces Model.tick. It records every scheduled tick and returns
// no command, so a test decides when a tick fires and no timer ever runs.
// delays and msgs hold only the ticks that start a try or a reopen (retryTickMsg
// and reopenTickMsg); all holds every message, also the redraw and status ticks.
//
// @created-by T021
// @modified-by review-phase-4
type tickRecorder struct {
	delays []time.Duration
	msgs   []tea.Msg
	all    []tea.Msg
}

func (r *tickRecorder) tick(d time.Duration, msg tea.Msg) tea.Cmd {
	r.all = append(r.all, msg)
	switch msg.(type) {
	case retryTickMsg, reopenTickMsg:
		r.delays = append(r.delays, d)
		r.msgs = append(r.msgs, msg)
	}
	return nil
}

// last returns the retry tick that was scheduled last.
func (r *tickRecorder) last(t *testing.T) retryTickMsg {
	t.Helper()
	if len(r.msgs) == 0 {
		t.Fatal("no tick was scheduled")
	}
	tk, ok := r.msgs[len(r.msgs)-1].(retryTickMsg)
	if !ok {
		t.Fatalf("last tick message = %T, want retryTickMsg", r.msgs[len(r.msgs)-1])
	}
	return tk
}

// reopens returns the delays of the reopen ticks, in order.
func (r *tickRecorder) reopens() []time.Duration {
	var out []time.Duration
	for i, msg := range r.msgs {
		if _, ok := msg.(reopenTickMsg); ok {
			out = append(out, r.delays[i])
		}
	}
	return out
}

// lastReopen returns the reopen tick that was scheduled last.
func (r *tickRecorder) lastReopen(t *testing.T) reopenTickMsg {
	t.Helper()
	for i := len(r.msgs) - 1; i >= 0; i-- {
		if tk, ok := r.msgs[i].(reopenTickMsg); ok {
			return tk
		}
	}
	t.Fatal("no reopen tick was scheduled")
	return reopenTickMsg{}
}

// connTestModel builds a model with a movable clock and a tick recorder.
//
// @created-by T021
func connTestModel(t *testing.T, fb *fakeBackend) (Model, *tickRecorder, *testClock) {
	t.Helper()
	m := newTestModel(t, fb)
	clock := &testClock{t: testNow}
	rec := &tickRecorder{}
	m.now = clock.now
	m.tick = rec.tick
	return m, rec, clock
}

// downBackend is a backend whose Status always fails with err.
func downBackend(err error) *fakeBackend {
	fb := newFakeBackend()
	fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, err }
	return fb
}

// startDown runs Init, so the first try has failed and one tick is scheduled.
func startDown(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = send(m, runCmd(m.Init())...)
	return m
}

func TestRetryInterval(t *testing.T) {
	want := []time.Duration{1, 2, 4, 8, 15, 15, 15, 15}
	for i, w := range want {
		attempt := i + 1
		if got := retryInterval(attempt); got != w*time.Second {
			t.Errorf("retryInterval(%d) = %v, want %v", attempt, got, w*time.Second)
		}
	}
}

func TestConnFailuresScheduleOneTickEach(t *testing.T) {
	fb := downBackend(apiclient.ErrNotRunning)
	m, rec, clock := connTestModel(t, fb)
	m = startDown(t, m)

	wantDelays := []time.Duration{1, 2, 4, 8, 15, 15, 15}
	for i, w := range wantDelays {
		attempt := i + 1
		if i > 0 {
			m, _ = send(m, rec.last(t)) // the tick of the previous failure fires
		}
		if len(rec.delays) != attempt {
			t.Fatalf("after failure %d: %d ticks scheduled, want %d", attempt, len(rec.delays), attempt)
		}
		if rec.delays[i] != w*time.Second {
			t.Errorf("failure %d: tick delay = %v, want %v", attempt, rec.delays[i], w*time.Second)
		}
		if got := rec.last(t); got != (retryTickMsg{attempt: attempt}) {
			t.Errorf("failure %d: tick = %+v, want attempt %d", attempt, got, attempt)
		}
		if m.conn.attempt != attempt {
			t.Errorf("failure %d: conn.attempt = %d", attempt, m.conn.attempt)
		}
		if want := clock.now().Add(w * time.Second); !m.conn.nextRetry.Equal(want) {
			t.Errorf("failure %d: nextRetry = %v, want %v", attempt, m.conn.nextRetry, want)
		}
		if m.conn.phase != phaseNotRunning {
			t.Errorf("failure %d: phase = %v, want not_running", attempt, m.conn.phase)
		}
	}

	// Every try calls Rediscover and then Status (R5).
	var want []string
	for range wantDelays {
		want = append(want, "Rediscover", "Status")
	}
	if got := methods(fb); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

func TestConnOldTickIsIgnored(t *testing.T) {
	fb := downBackend(apiclient.ErrNotRunning)
	m, rec, _ := connTestModel(t, fb)
	m = startDown(t, m)
	m, _ = send(m, rec.last(t)) // attempt 1 fires, attempt 2 is waiting
	before := len(fb.Calls())

	m, _ = send(m, retryTickMsg{attempt: 1})
	if got := len(fb.Calls()); got != before {
		t.Errorf("a tick of an old attempt made %d backend calls", got-before)
	}
	if m.conn.attempt != 2 {
		t.Errorf("conn.attempt = %d, want 2", m.conn.attempt)
	}
	if len(rec.delays) != 2 {
		t.Errorf("ticks scheduled = %d, want 2", len(rec.delays))
	}

	_, _ = send(m, rec.last(t)) // the current tick still works
	if got := len(fb.CallsOf("Status")); got != 3 {
		t.Errorf("Status calls = %d, want 3", got)
	}
}

func TestConnTickWhenConnectedIsIgnored(t *testing.T) {
	fb := runningBackend()
	m, _, _ := connTestModel(t, fb)
	m, _ = send(m, runCmd(m.Init())...)
	if m.conn.phase != phaseConnected {
		t.Fatalf("setup: phase = %v", m.conn.phase)
	}
	before := len(fb.Calls())
	_, _ = send(m, retryTickMsg{attempt: 0}, retryTickMsg{attempt: 1})
	if got := len(fb.Calls()); got != before {
		t.Errorf("a retry tick on a connected model made %d backend calls", got-before)
	}
}

func TestConnKeyRRetriesAtOnceAndResetsCountdown(t *testing.T) {
	fb := downBackend(apiclient.ErrNotRunning)
	m, rec, clock := connTestModel(t, fb)
	m = startDown(t, m)
	m, _ = send(m, rec.last(t))
	m, _ = send(m, rec.last(t)) // three failures, the next wait is 4 s
	old := rec.last(t)
	clock.t = clock.t.Add(3 * time.Second)
	before := len(fb.CallsOf("Status"))
	nextBefore := m.conn.nextRetry

	m, _ = send(m, key("r"))
	if got := len(fb.CallsOf("Status")) - before; got != 1 {
		t.Fatalf("r made %d Status calls, want 1", got)
	}
	calls := methods(fb)
	if n := len(calls); calls[n-2] != "Rediscover" || calls[n-1] != "Status" {
		t.Errorf("r calls end with %v, want Rediscover then Status", calls[n-2:])
	}
	if !m.conn.nextRetry.After(nextBefore) {
		t.Errorf("nextRetry = %v, want later than %v: the countdown restarts", m.conn.nextRetry, nextBefore)
	}
	if !strings.Contains(viewText(m), "retry in") {
		t.Errorf("header lacks the new countdown:\n%s", viewText(m))
	}

	// The tick that was waiting before r must not start a second retry.
	statusCalls := len(fb.CallsOf("Status"))
	m, _ = send(m, old)
	if got := len(fb.CallsOf("Status")); got != statusCalls {
		t.Errorf("the tick of the try before r made %d more Status calls", got-statusCalls)
	}
	// The tick of the failure after r works.
	_, _ = send(m, rec.last(t))
	if got := len(fb.CallsOf("Status")); got != statusCalls+1 {
		t.Errorf("Status calls = %d, want %d", got, statusCalls+1)
	}
}

func TestConnSuccessResetsAttemptAndOpensStream(t *testing.T) {
	up := false
	fb := runningBackend()
	okStatus := fb.OnStatus
	fb.OnStatus = func(ctx context.Context) (apiproto.Status, error) {
		if !up {
			return apiproto.Status{}, apiclient.ErrNotRunning
		}
		return okStatus(ctx)
	}
	m, rec, _ := connTestModel(t, fb)
	m = startDown(t, m)
	m, _ = send(m, rec.last(t))
	if m.conn.attempt != 2 || len(fb.CallsOf("Events")) != 0 {
		t.Fatalf("setup: attempt = %d, Events calls = %d", m.conn.attempt, len(fb.CallsOf("Events")))
	}

	up = true
	m, _ = send(m, rec.last(t))
	if m.conn.phase != phaseConnected {
		t.Fatalf("phase = %v, want connected", m.conn.phase)
	}
	if m.conn.attempt != 0 {
		t.Errorf("conn.attempt = %d after success, want 0", m.conn.attempt)
	}
	if got := len(fb.CallsOf("Events")); got != 1 {
		t.Errorf("Events calls = %d, want 1", got)
	}
	if m.stream == nil {
		t.Error("no event stream after the connection came back")
	}
	if n := len(rec.delays); n != 2 {
		t.Errorf("ticks scheduled = %d, want 2: success schedules no retry", n)
	}
}

func TestConnHeaderShowsRetryCountdown(t *testing.T) {
	fb := downBackend(apiclient.ErrNotRunning)
	m, rec, clock := connTestModel(t, fb)
	m = startDown(t, m)

	if v := viewText(m); !strings.Contains(v, "✕ daemon is not running — retry in 1 s (r)") {
		t.Errorf("after the first failure the header lacks the countdown:\n%s", v)
	}

	m, _ = send(m, rec.last(t))
	m, _ = send(m, rec.last(t)) // third failure: the wait is 4 s
	if v := viewText(m); !strings.Contains(v, "✕ daemon is not running — retry in 4 s (r)") {
		t.Errorf("header lacks %q:\n%s", "retry in 4 s", v)
	}

	clock.t = clock.t.Add(1 * time.Second)
	if v := viewText(m); !strings.Contains(v, "✕ daemon is not running — retry in 3 s (r)") {
		t.Errorf("one second later the header lacks %q:\n%s", "retry in 3 s", v)
	}
	clock.t = clock.t.Add(2500 * time.Millisecond) // 0.5 s left: round up
	if v := viewText(m); !strings.Contains(v, "retry in 1 s (r)") {
		t.Errorf("with 0.5 s left the header lacks %q:\n%s", "retry in 1 s", v)
	}
}

func TestConnBodyMessages(t *testing.T) {
	fb := downBackend(apiclient.ErrNotRunning)
	m, _, _ := connTestModel(t, fb)
	m = startDown(t, m)
	v := viewText(m)
	if !strings.Contains(v, "The daemon is not running. Start it with: memortex run") {
		t.Errorf("body lacks the not-running message:\n%s", v)
	}
	if strings.Contains(v, "not set up") {
		t.Error("ErrNotRunning must not show the 'not set up' message")
	}
}

func TestConnMissingFilesBody(t *testing.T) {
	// A missing token file is not ErrNotRunning: Rediscover wraps the file error.
	fb := newFakeBackend()
	fb.OnRediscover = func() error {
		return fmt.Errorf("read API token /config/api.token: %w", os.ErrNotExist)
	}
	m, rec, _ := connTestModel(t, fb)
	m = startDown(t, m)

	want := "The daemon is not running or not set up. Expected files: /data/run.json, /config/api.token"
	v := viewText(m)
	if !strings.Contains(v, want) {
		t.Errorf("body lacks %q:\n%s", want, v)
	}
	if got := len(fb.CallsOf("Status")); got != 0 {
		t.Errorf("Status calls = %d after a failed Rediscover, want 0", got)
	}
	if len(rec.delays) != 1 || rec.delays[0] != time.Second {
		t.Errorf("tick delays = %v, want one tick of 1s: setup problems are retried too", rec.delays)
	}
	if strings.Contains(v, fb.Token()) {
		t.Error("the view holds the token")
	}
}

func TestConnUnauthorizedRediscoversThenReconnects(t *testing.T) {
	// The daemon restarted with a new token: the first Status is rejected, and
	// after Rediscover the second one works, with no key and no wait.
	n := 0
	fb := runningBackend()
	okStatus := fb.OnStatus
	fb.OnStatus = func(ctx context.Context) (apiproto.Status, error) {
		n++
		if n == 1 {
			return apiproto.Status{}, apiclient.ErrUnauthorized
		}
		return okStatus(ctx)
	}
	m, rec, _ := connTestModel(t, fb)
	m, _ = send(m, runCmd(m.Init())...)

	if m.conn.phase != phaseConnected {
		t.Fatalf("phase = %v, want connected", m.conn.phase)
	}
	got := methods(fb)
	want := []string{"Rediscover", "Status", "Rediscover", "Status"}
	if len(got) < len(want) || !reflect.DeepEqual(got[:len(want)], want) {
		t.Errorf("calls start with %v, want %v", got, want)
	}
	if len(rec.delays) != 0 {
		t.Errorf("ticks scheduled = %v, want none: the second try is immediate", rec.delays)
	}
}

func TestConnUnauthorizedAfterRediscoverIsRefused(t *testing.T) {
	fb := downBackend(apiclient.ErrUnauthorized)
	m, _, _ := connTestModel(t, fb)
	m = startDown(t, m)

	if m.conn.phase != phaseRefused {
		t.Fatalf("phase = %v, want refused", m.conn.phase)
	}
	// One Rediscover per try, and exactly one extra try after the 401: no loop.
	got := methods(fb)
	want := []string{"Rediscover", "Status", "Rediscover", "Status"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
	// The body wraps at the window width, so compare the text with the frame
	// and the line breaks removed.
	v := strings.Join(strings.Fields(strings.ReplaceAll(viewText(m), "│", " ")), " ")
	for _, s := range []string{
		"✕ access refused — check /config/api.token",
		"Access refused. The token in /config/api.token does not match the daemon. Restart the daemon or check the file.",
	} {
		if !strings.Contains(v, s) {
			t.Errorf("view lacks %q:\n%s", s, v)
		}
	}
	if strings.Contains(v, fb.Token()) {
		t.Error("the view holds the token")
	}
}

func TestConnRefusedKeepsRetrying(t *testing.T) {
	fb := downBackend(apiclient.ErrUnauthorized)
	m, rec, _ := connTestModel(t, fb)
	m = startDown(t, m)
	if len(rec.delays) == 0 {
		t.Fatal("no retry tick after a refused connection (FR-005)")
	}
	before := len(fb.CallsOf("Rediscover"))
	_, _ = send(m, rec.last(t))
	if got := len(fb.CallsOf("Rediscover")); got <= before {
		t.Error("the retry tick of a refused connection did not call Rediscover")
	}
}
