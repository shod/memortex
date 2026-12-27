package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by review-phase-4
//
// Tests of the Phase 4 review fixes: the retry time on every "not connected"
// screen (FR-005), the backoff of stream reopens (research R5, R6) and the tick
// seam that keeps every timer out of the tests.

// at80 resizes the model to the smallest window, 80×24.
func at80(m Model) Model {
	m, _ = send(m, tea.WindowSizeMsg{Width: minWidth, Height: minHeight})
	return m
}

// header returns the first line of the view.
func header(m Model) string {
	return strings.SplitN(viewText(m), "\n", 2)[0]
}

// fitsWindow fails the test when a line of the view is wider than the window.
func fitsWindow(t *testing.T, m Model) {
	t.Helper()
	for i, line := range strings.Split(viewText(m), "\n") {
		if w := lipgloss.Width(line); w > m.width {
			t.Errorf("line %d is %d cells wide, window is %d: %q", i, w, m.width, line)
		}
	}
}

// startUp runs Init against a running daemon.
func startUp(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = send(m, runCmd(m.Init())...)
	if m.conn.phase != phaseConnected {
		t.Fatalf("setup: phase = %v, want connected", m.conn.phase)
	}
	return m
}

// endAtOnce makes every opened stream end at once with a non-fatal reason.
func endAtOnce(fb *fakeBackend) {
	fb.OnEvents = func(context.Context) (EventStream, error) {
		s := newFakeStream()
		s.End(errors.New("stream closed"))
		return s, nil
	}
}

func TestReviewP4HeaderShowsRetryWhileStale(t *testing.T) {
	d := newFakeDaemon()
	m, _ := searchScreenOf(t, d)
	m = at80(lose(m, d))

	if !m.stale {
		t.Fatal("setup: the model is not stale")
	}
	if h := header(m); !strings.Contains(h, "connection lost, reconnecting — retry in 1 s (r)") {
		t.Errorf("stale header lacks the retry time:\n%s", h)
	}
	fitsWindow(t, m)
	noToken(t, m, d.fb)
}

func TestReviewP4HeaderShowsRetryWhenNotRunningAt80Columns(t *testing.T) {
	m, _, _ := connTestModel(t, downBackend(apiclient.ErrNotRunning))
	m = at80(startDown(t, m))

	if h := header(m); !strings.Contains(h, "daemon is not running — retry in 1 s (r)") {
		t.Errorf("header lacks the retry time at 80 columns:\n%s", h)
	}
	fitsWindow(t, m)
}

func TestReviewP4HeaderShowsRetryWhenRefused(t *testing.T) {
	fb := downBackend(apiclient.ErrUnauthorized)
	m, _, _ := connTestModel(t, fb)
	m = at80(startDown(t, m))

	if m.conn.phase != phaseRefused {
		t.Fatalf("setup: phase = %v, want refused", m.conn.phase)
	}
	h := header(m)
	for _, s := range []string{"access refused", "retry in 1 s (r)"} {
		if !strings.Contains(h, s) {
			t.Errorf("refused header lacks %q:\n%s", s, h)
		}
	}
	fitsWindow(t, m)
	noToken(t, m, fb)
}

func TestReviewP4HeaderShowsRetryOnAPIError(t *testing.T) {
	fb := downBackend(&apiproto.APIError{Code: "internal", Message: "boom"})
	m, _, _ := connTestModel(t, fb)
	m = at80(startDown(t, m))

	if m.conn.phase != phaseError {
		t.Fatalf("setup: phase = %v, want error", m.conn.phase)
	}
	if h := header(m); !strings.Contains(h, "API error (internal)") || !strings.Contains(h, "retry in 1 s (r)") {
		t.Errorf("error header lacks the code or the retry time:\n%s", h)
	}
	fitsWindow(t, m)
}

func TestReviewP4HeaderKeepsFullTitleWhenItFits(t *testing.T) {
	m, _, _ := connTestModel(t, runningBackend())
	m = at80(startUp(t, m))
	want := "╭─ memortex-tui  1 Search  2 Recent  3 Status "
	if h := header(m); !strings.HasPrefix(h, want) || !strings.Contains(h, "● connected") {
		t.Errorf("connected header changed:\n%s", h)
	}
}

func TestReviewP4NotRunningBodyShowsNextRetry(t *testing.T) {
	m, rec, clock := connTestModel(t, downBackend(apiclient.ErrNotRunning))
	m = startDown(t, m)
	m, _ = send(m, rec.last(t))
	m, _ = send(m, rec.last(t)) // third failure: the wait is 4 s
	clock.t = clock.t.Add(time.Second)

	v := viewText(m)
	for _, s := range []string{
		"The daemon is not running. Start it with: memortex run",
		"Next retry in 3 s.",
	} {
		if !strings.Contains(v, s) {
			t.Errorf("body lacks %q:\n%s", s, v)
		}
	}
}

func TestReviewP4SetupBodyShowsNextRetry(t *testing.T) {
	fb := newFakeBackend()
	fb.OnRediscover = func() error { return fmt.Errorf("read token: %w", os.ErrNotExist) }
	m, _, _ := connTestModel(t, fb)
	m = startDown(t, m)
	if !m.conn.setup {
		t.Fatal("setup: not a setup problem")
	}
	if v := viewText(m); !strings.Contains(v, "Next retry in 1 s.") {
		t.Errorf("setup body lacks the next retry time:\n%s", v)
	}
}

func TestReviewP4QuickStreamClosesBackOff(t *testing.T) {
	fb := runningBackend()
	endAtOnce(fb)
	m, rec, _ := connTestModel(t, fb)
	m = startUp(t, m) // Init opens a stream that ends at once; the reopen waits

	want := []time.Duration{1, 2, 4, 8, 15, 15}
	for i, w := range want {
		if got := len(rec.reopens()); got != i+1 {
			t.Fatalf("after close %d: %d reopen ticks, want %d", i+1, got, i+1)
		}
		if got := rec.reopens()[i]; got != w*time.Second {
			t.Errorf("close %d: reopen delay = %v, want %v", i+1, got, w*time.Second)
		}
		// No reopen happens before the tick fires: no busy loop.
		events := len(fb.CallsOf("Events"))
		m, _ = send(m, rec.lastReopen(t))
		if got := len(fb.CallsOf("Events")) - events; got != 1 {
			t.Fatalf("tick %d made %d Events calls, want 1", i+1, got)
		}
	}
	if m.conn.phase != phaseConnected {
		t.Errorf("phase = %v, want connected: the daemon answers", m.conn.phase)
	}
}

func TestReviewP4OldReopenTickIsIgnored(t *testing.T) {
	fb := runningBackend()
	endAtOnce(fb)
	m, rec, _ := connTestModel(t, fb)
	m = startUp(t, m)
	old := rec.lastReopen(t)
	m, _ = send(m, old)
	before := len(fb.Calls())

	_, _ = send(m, old) // the same tick again
	if got := len(fb.Calls()) - before; got != 0 {
		t.Errorf("an old reopen tick made %d backend calls", got)
	}
}

func TestReviewP4EventResetsReopenBackoff(t *testing.T) {
	fb := runningBackend()
	m, rec, _ := connTestModel(t, fb)
	m = startUp(t, m)

	fb.OnEvents = func(context.Context) (EventStream, error) {
		s := newFakeStream()
		s.Send(testEvent(1, "unknown.thing", `{}`)) // the new stream delivers an event first
		return s, nil
	}
	m, _ = send(m, streamClosedMsg{stream: m.stream, err: errors.New("eof")})
	if got := rec.reopens(); len(got) != 1 || got[0] != time.Second {
		t.Fatalf("reopen delays = %v, want [1s]", got)
	}
	m, _ = send(m, rec.lastReopen(t)) // opens a stream that delivers an event
	_, _ = send(m, streamClosedMsg{stream: m.stream, err: errors.New("eof")})
	if got := rec.reopens(); len(got) != 2 || got[1] != time.Second {
		t.Errorf("reopen delays = %v, want the delay to start again at 1s after an event", got)
	}
}

func TestReviewP4LongLivedStreamReopensAtOnce(t *testing.T) {
	fb := runningBackend()
	m, rec, clock := connTestModel(t, fb)
	m = startUp(t, m)
	fb.OnEvents = func(context.Context) (EventStream, error) { return newFakeStream(), nil }

	clock.t = clock.t.Add(streamHealthyAfter)
	events := len(fb.CallsOf("Events"))
	_, _ = send(m, streamClosedMsg{stream: m.stream, err: errors.New("eof")})
	if len(rec.reopens()) != 0 {
		t.Errorf("a stream that lived long was reopened with a delay: %v", rec.reopens())
	}
	if got := len(fb.CallsOf("Events")) - events; got != 1 {
		t.Errorf("Events calls = %d, want 1 at once", got)
	}
}

func TestReviewP4ConnLostDropsPendingReopen(t *testing.T) {
	fb := runningBackend()
	endAtOnce(fb)
	m, rec, _ := connTestModel(t, fb)
	m = startUp(t, m)
	tick := rec.lastReopen(t)

	m, _ = send(m, statusRefreshMsg{err: apiclient.ErrNotRunning})
	before := len(fb.Calls())
	_, _ = send(m, tick)
	if got := len(fb.Calls()) - before; got != 0 {
		t.Errorf("a reopen tick after a lost connection made %d backend calls", got)
	}
}

// Every timer of the model goes through the tick seam, so no test starts a real
// timer.
func TestReviewP4EveryTimerGoesThroughTheSeam(t *testing.T) {
	m, rec, _ := connTestModel(t, downBackend(apiclient.ErrNotRunning))
	_ = startDown(t, m)
	var kinds []string
	for _, msg := range rec.all {
		switch msg.(type) {
		case retryTickMsg:
			kinds = append(kinds, "retry")
		case redrawMsg:
			kinds = append(kinds, "redraw")
		}
	}
	if strings.Join(kinds, ",") != "retry,redraw" {
		t.Errorf("seam ticks after a failed start = %v, want retry and redraw", kinds)
	}

	m2, rec2, _ := connTestModel(t, runningBackend())
	_ = startUp(t, m2)
	status := 0
	for _, msg := range rec2.all {
		if _, ok := msg.(statusTickMsg); ok {
			status++
		}
	}
	if status != 1 {
		t.Errorf("status ticks through the seam = %d, want 1", status)
	}
}

func TestRunCmdDropsPendingWaitsAndKeepsReadyOnes(t *testing.T) {
	m := newTestModel(t, newFakeBackend())
	s := newFakeStream()

	if got := runCmd(m.wait(s)); len(got) != 0 {
		t.Fatalf("an idle wait produced %v", got)
	}
	s.Send(testEvent(1, "x", `{}`))
	got := runCmd(m.wait(s))
	if _, ok := got[0].(eventMsg); !ok || len(got) != 1 {
		t.Fatalf("a ready wait produced %v, want one eventMsg", got)
	}
	s.End(errors.New("gone"))
	got = runCmd(m.wait(s))
	if _, ok := got[0].(streamClosedMsg); !ok || len(got) != 1 {
		t.Fatalf("a wait on an ended stream produced %v", got)
	}
}

func TestRunCmdKeepsRealCommandsOnASlowRunner(t *testing.T) {
	slow := func() tea.Msg {
		time.Sleep(300 * time.Millisecond) // longer than the old 100 ms limit
		return pingMsg{7}
	}
	if got := runCmd(slow); len(got) != 1 || got[0] != (pingMsg{7}) {
		t.Fatalf("runCmd dropped a slow command: %v", got)
	}
}
