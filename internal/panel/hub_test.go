package panel

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the live hub and the /live route (contracts/live.md, data-model.md
// Hub, research R2). All waits run on a fake clock: no test sleeps for 15 s.
// The tests call Close on the hub, which must stop every goroutine of the hub.
//
// @created-by T016
// @spec FR-070, FR-071

// waitReal is the longest real wait of any test step.
const waitReal = 2 * time.Second

// eventually polls cond until it is true or waitReal passes.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitReal)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// fakeHubTimer is a timer of fakeHubClock.
type fakeHubTimer struct {
	clock  *fakeHubClock
	when   time.Time
	ch     chan time.Time
	active bool
}

// C implements hubTimer.
func (f *fakeHubTimer) C() <-chan time.Time { return f.ch }

// Stop implements hubTimer.
func (f *fakeHubTimer) Stop() bool {
	f.clock.mu.Lock()
	defer f.clock.mu.Unlock()
	was := f.active
	f.active = false
	return was
}

// fakeHubClock is a hubClock that only moves with Advance.
type fakeHubClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*fakeHubTimer
	created []time.Duration
}

func newFakeHubClock() *fakeHubClock { return &fakeHubClock{now: fixedNow} }

// NewTimer implements hubClock.
func (c *fakeHubClock) NewTimer(d time.Duration) hubTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeHubTimer{clock: c, when: c.now.Add(d), ch: make(chan time.Time, 1), active: true}
	c.timers = append(c.timers, t)
	c.created = append(c.created, d)
	return t
}

// Advance moves the time forward and fires the timers that are due.
func (c *fakeHubClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	for _, t := range c.timers {
		if t.active && !t.when.After(c.now) {
			t.active = false
			t.ch <- c.now
		}
	}
}

// Created returns the duration of every timer made so far, in order.
func (c *fakeHubClock) Created() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.created...)
}

// active counts the timers that can still fire.
func (c *fakeHubClock) active() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if t.active {
			n++
		}
	}
	return n
}

// WaitTimers waits until exactly n timers are active, so Advance acts on them.
func (c *fakeHubClock) WaitTimers(t *testing.T, n int) {
	t.Helper()
	eventually(t, "active timers", func() bool { return c.active() == n })
}

// hubStream is a controllable upstream that counts Close calls.
type hubStream struct {
	*fakeStream
	mu     sync.Mutex
	closed bool
}

func newHubStream() *hubStream { return &hubStream{fakeStream: newFakeStream()} }

// Close implements EventStream.
func (s *hubStream) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.fakeStream.Close()
}

// isClosed reports whether the hub closed the stream.
func (s *hubStream) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// emit sends a daemon event with the data fields to the stream.
func (s *hubStream) emit(t *testing.T, name string, data map[string]any) {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case s.ch <- apiproto.Event{ID: 1, Name: name, Data: raw}:
	case <-time.After(waitReal):
		t.Fatalf("timeout: the hub does not read the upstream (event %s)", name)
	}
}

// hubScript is one answer of scriptedBackend.Events.
type hubScript struct {
	stream *hubStream
	err    error
}

// scriptedBackend answers Events from a list: one entry per call. When the list
// is empty it fails. Other methods come from the embedded fakeBackend.
type scriptedBackend struct {
	*fakeBackend
	smu    sync.Mutex
	script []hubScript
}

func newScriptedBackend(script ...hubScript) *scriptedBackend {
	return &scriptedBackend{fakeBackend: newFakeBackend(), script: script}
}

// Events implements Backend.
func (b *scriptedBackend) Events(context.Context) (EventStream, error) {
	b.log("Events")
	b.smu.Lock()
	defer b.smu.Unlock()
	if len(b.script) == 0 {
		return nil, errors.New("script is empty")
	}
	next := b.script[0]
	b.script = b.script[1:]
	if next.err != nil {
		return nil, next.err
	}
	return next.stream, nil
}

// waitEvents waits until Events was called n times.
func (b *scriptedBackend) waitEvents(t *testing.T, n int) {
	t.Helper()
	eventually(t, "Events calls", func() bool { return b.Count("Events") >= n })
}

// newTestHub makes a hub over the backend and a fake clock. Close runs with the
// test.
func newTestHub(t *testing.T, b Backend, act *activity) (*hub, *fakeHubClock) {
	t.Helper()
	clock := newFakeHubClock()
	h := newHub(hubOptions{Backend: b, Clock: clock, Activity: act})
	t.Cleanup(h.Close)
	return h, clock
}

// recv reads one event or fails after waitReal.
func recv(t *testing.T, ch <-chan browserEvent) browserEvent {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("subscriber channel is closed")
		}
		return ev
	case <-time.After(waitReal):
		t.Fatal("timeout waiting for a browser event")
	}
	return browserEvent{}
}

// openOne builds a backend with one stream, a hub with one subscriber, and
// waits until the upstream is open.
func openOne(t *testing.T) (*hubStream, *scriptedBackend, <-chan browserEvent, func(), *hub, *fakeHubClock) {
	t.Helper()
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, clock := newTestHub(t, b, nil)
	ch, unsub := h.Subscribe()
	b.waitEvents(t, 1)
	return st, b, ch, unsub, h, clock
}

func TestHub_FirstSubscriberOpensOneUpstream(t *testing.T) {
	b := newScriptedBackend(hubScript{stream: newHubStream()})
	h, _ := newTestHub(t, b, nil)
	if n := b.Count("Events"); n != 0 {
		t.Fatalf("Events before the first subscriber: %d, want 0", n)
	}
	_, unsub := h.Subscribe()
	defer unsub()
	b.waitEvents(t, 1)
	if n := b.Count("Events"); n != 1 {
		t.Errorf("Events calls: %d, want 1", n)
	}
}

func TestHub_ThreeSubscribersShareOneUpstream(t *testing.T) {
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, _ := newTestHub(t, b, nil)
	var chans []<-chan browserEvent
	for range 3 {
		ch, unsub := h.Subscribe()
		defer unsub()
		chans = append(chans, ch)
	}
	b.waitEvents(t, 1)
	st.emit(t, apiproto.EventSegmentQueued, map[string]any{"source": "claude-code", "count": 4})
	want := browserEvent{Name: "segment.queued", Source: "claude-code"}
	for i, ch := range chans {
		if got := recv(t, ch); got != want {
			t.Errorf("subscriber %d: got %+v, want %+v", i, got, want)
		}
	}
	if n := b.Count("Events"); n != 1 {
		t.Errorf("Events calls: %d, want 1 for three subscribers", n)
	}
}

func TestHub_EventMapping(t *testing.T) {
	cases := []struct {
		name string
		in   string
		data map[string]any
		want browserEvent
	}{
		{
			"sync.started", apiproto.EventSyncStarted,
			map[string]any{"source": "claude-code", "trigger": "timer"},
			browserEvent{Name: "sync.started", Source: "claude-code"},
		},
		{
			"sync.finished", apiproto.EventSyncFinished,
			map[string]any{"source": "notes", "status": "ok", "items_new": 3, "duration_ms": 90},
			browserEvent{Name: "sync.finished", Source: "notes"},
		},
		{
			"segment.queued", apiproto.EventSegmentQueued,
			map[string]any{"source": "claude-code", "count": 2},
			browserEvent{Name: "segment.queued", Source: "claude-code"},
		},
		{
			"card.created", apiproto.EventCardCreated,
			map[string]any{"card_id": 123, "title": "A title", "project": "acme-store", "type": "note"},
			browserEvent{Name: "card.created", ID: 123, Project: "acme-store"},
		},
		{
			"budget.exhausted", apiproto.EventBudgetExhausted,
			map[string]any{"limit": "usd", "resume_at": "2026-03-11T00:00:00Z"},
			browserEvent{Name: "budget.exhausted"},
		},
		{
			"format.warning", apiproto.EventFormatWarning,
			map[string]any{"source": "claude-code", "message": "bad lines"},
			browserEvent{Name: "warning", Source: "claude-code"},
		},
		{
			"retention.warning", apiproto.EventRetentionWarning,
			map[string]any{"source": "claude-code", "message": "old files"},
			browserEvent{Name: "warning", Source: "claude-code"},
		},
		{
			"dropped", apiproto.EventDropped,
			map[string]any{"count": 5},
			browserEvent{Name: "reload"},
		},
		{
			// @created-by T049
			"feedback.recorded", apiproto.EventFeedbackRecorded,
			map[string]any{"card_id": 9, "verdict": "wrong"},
			browserEvent{Name: "feedback.recorded", ID: 9},
		},
		{
			// @created-by T049
			"quality.built", apiproto.EventQualityBuilt,
			map[string]any{"status": "ok", "cards": 12},
			browserEvent{Name: "quality.built"},
		},
	}
	st, _, ch, unsub, _, _ := openOne(t)
	defer unsub()
	for _, tc := range cases {
		st.emit(t, tc.in, tc.data)
		if got := recv(t, ch); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestHub_UnknownEventsAreNotPassedOn(t *testing.T) {
	st, _, ch, unsub, _, _ := openOne(t)
	defer unsub()
	st.emit(t, apiproto.EventHello, map[string]any{"version": "1"})
	st.emit(t, "future.thing", map[string]any{"source": "x"})
	st.emit(t, apiproto.EventSegmentQueued, map[string]any{"source": "s"}) // the marker
	if got := recv(t, ch); got.Name != "segment.queued" {
		t.Errorf("first message after unknown events: %+v, want segment.queued", got)
	}
}

func TestHub_NoCardTextInMessages(t *testing.T) {
	st, _, ch, unsub, _, _ := openOne(t)
	defer unsub()
	st.emit(t, apiproto.EventCardCreated, map[string]any{
		"card_id": 7, "title": "SECRET-TITLE", "project": "acme-store", "type": "note", "summary": "SECRET-BODY", "extra": 1,
	})
	got := recv(t, ch)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"SECRET", "title", "summary", "extra", "type"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("message data %s contains %q", raw, bad)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"id": float64(7), "project": "acme-store"}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("card.created data: %v, want %v", fields, want)
	}
}

func TestHub_FullBufferDropsEventAndQueuesOneReload(t *testing.T) {
	st, _, ch, unsub, h, _ := openOne(t)
	defer unsub()
	// A probe subscriber reads at once. The hub handles events in order, so when
	// the probe has the last one, ch has seen all of them.
	probe, probeUnsub := h.Subscribe()
	defer probeUnsub()
	// Nobody reads ch. 16 events fill the buffer; the next 4 are dropped.
	const total = hubBufferSize + 4
	for i := range total {
		st.emit(t, apiproto.EventCardCreated, map[string]any{"card_id": i + 1, "project": "p"})
		if got := recv(t, probe); got.ID != int64(i+1) {
			t.Fatalf("probe event %d: %+v", i, got)
		}
	}
	// The buffer and the spare slot are full.
	if n := len(ch); n != hubBufferSize+1 {
		t.Fatalf("buffer holds %d events, want %d", n, hubBufferSize+1)
	}
	for i := range hubBufferSize {
		got := recv(t, ch)
		if got.Name != "card.created" || got.ID != int64(i+1) {
			t.Fatalf("buffered event %d: %+v, want card.created id %d", i, got, i+1)
		}
	}
	if got := recv(t, ch); got.Name != liveReload {
		t.Fatalf("after the buffer: %+v, want one reload", got)
	}
	// One reload only, however many events were dropped: the marker comes next.
	st.emit(t, apiproto.EventSegmentQueued, map[string]any{"source": "s"})
	if got := recv(t, ch); got.Name != "segment.queued" {
		t.Errorf("after the reload: %+v, want segment.queued (no second reload)", got)
	}
}

func TestHub_SlowSubscriberDoesNotBlockOthers(t *testing.T) {
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, _ := newTestHub(t, b, nil)
	_, slowUnsub := h.Subscribe() // never read
	defer slowUnsub()
	fast, fastUnsub := h.Subscribe()
	defer fastUnsub()
	b.waitEvents(t, 1)
	for i := range 3 * hubBufferSize {
		st.emit(t, apiproto.EventCardCreated, map[string]any{"card_id": i + 1})
		if got := recv(t, fast); got.ID != int64(i+1) {
			t.Fatalf("fast subscriber event %d: %+v", i, got)
		}
	}
}

func TestHub_UpstreamLossRetriesWithBackoffAndReloads(t *testing.T) {
	down := errors.New("daemon is down")
	first := newHubStream()
	second := newHubStream()
	b := newScriptedBackend(
		hubScript{stream: first},
		hubScript{err: down}, hubScript{err: down}, hubScript{err: down}, hubScript{err: down},
		hubScript{err: down}, hubScript{err: down},
		hubScript{stream: second},
	)
	h, clock := newTestHub(t, b, nil)
	ch, unsub := h.Subscribe()
	defer unsub()
	b.waitEvents(t, 1)

	first.end(errors.New("connection lost"))
	if got := recv(t, ch); got.Name != liveDaemon || got.State != daemonDown {
		t.Fatalf("after the loss: %+v, want daemon down", got)
	}
	// Six failed attempts: waits of 1, 2, 4, 8, 15 and 15 s; the seventh works.
	for i := 1; i <= 6; i++ {
		clock.WaitTimers(t, 1)
		clock.Advance(time.Duration(0)) // no time passes: the retry must not run early
		if n := b.Count("Events"); n != i {
			t.Fatalf("Events calls before wait %d ends: %d, want %d", i, n, i)
		}
		clock.Advance(15 * time.Second) // more than every wait; one timer fires
		b.waitEvents(t, i+1)
	}
	clock.WaitTimers(t, 1)
	clock.Advance(15 * time.Second)
	b.waitEvents(t, 8)

	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 15 * time.Second, 15 * time.Second}
	if got := clock.Created(); !reflect.DeepEqual(got, want) {
		t.Errorf("retry waits: %v, want %v", got, want)
	}
	// Down once for the whole outage, then up, then reload.
	if got := recv(t, ch); got.Name != liveDaemon || got.State != daemonUp {
		t.Errorf("after the reconnect: %+v, want daemon up", got)
	}
	if got := recv(t, ch); got.Name != liveReload {
		t.Errorf("after daemon up: %+v, want reload", got)
	}
	// The new stream works.
	second.emit(t, apiproto.EventSegmentQueued, map[string]any{"source": "s"})
	if got := recv(t, ch); got.Name != "segment.queued" {
		t.Errorf("event after the reconnect: %+v, want segment.queued (no second daemon down)", got)
	}
}

func TestHub_BackoffStartsOverAfterReconnect(t *testing.T) {
	first, second := newHubStream(), newHubStream()
	b := newScriptedBackend(hubScript{stream: first}, hubScript{stream: second})
	h, clock := newTestHub(t, b, nil)
	ch, unsub := h.Subscribe()
	defer unsub()
	b.waitEvents(t, 1)

	first.end(nil)
	recv(t, ch) // daemon down
	clock.WaitTimers(t, 1)
	clock.Advance(time.Second)
	b.waitEvents(t, 2)
	recv(t, ch) // daemon up
	recv(t, ch) // reload

	second.end(errors.New("lost again"))
	if got := recv(t, ch); got.Name != liveDaemon || got.State != daemonDown {
		t.Fatalf("second loss: %+v, want daemon down", got)
	}
	clock.WaitTimers(t, 1)
	want := []time.Duration{time.Second, time.Second}
	if got := clock.Created(); !reflect.DeepEqual(got, want) {
		t.Errorf("waits: %v, want %v (backoff restarts at 1 s)", got, want)
	}
}

func TestHub_FirstOpenFailureSendsDaemonDownAndRetries(t *testing.T) {
	st := newHubStream()
	b := newScriptedBackend(hubScript{err: errors.New("not running")}, hubScript{stream: st})
	h, clock := newTestHub(t, b, nil)
	ch, unsub := h.Subscribe()
	defer unsub()
	if got := recv(t, ch); got.Name != liveDaemon || got.State != daemonDown {
		t.Fatalf("first message: %+v, want daemon down", got)
	}
	clock.WaitTimers(t, 1)
	clock.Advance(time.Second)
	b.waitEvents(t, 2)
	if got := recv(t, ch); got.Name != liveDaemon || got.State != daemonUp {
		t.Errorf("after the retry: %+v, want daemon up", got)
	}
	if got := recv(t, ch); got.Name != liveReload {
		t.Errorf("after daemon up: %+v, want reload", got)
	}
}

func TestHub_UpstreamClosesThirtySecondsAfterLastSubscriber(t *testing.T) {
	st, b, _, unsub, _, clock := openOne(t)
	unsub()
	clock.WaitTimers(t, 1)
	clock.Advance(29 * time.Second)
	if st.isClosed() {
		t.Fatal("upstream closed after 29 s, want 30 s")
	}
	clock.Advance(time.Second)
	eventually(t, "upstream close", st.isClosed)
	if got := clock.Created(); !reflect.DeepEqual(got, []time.Duration{hubLinger}) {
		t.Errorf("timers: %v, want one of %v", got, hubLinger)
	}
	if n := b.Count("Events"); n != 1 {
		t.Errorf("Events calls: %d, want 1 (no reconnect after the close)", n)
	}
}

func TestHub_NewSubscriberCancelsTheClose(t *testing.T) {
	st, b, _, unsub, h, clock := openOne(t)
	unsub()
	clock.WaitTimers(t, 1)
	clock.Advance(20 * time.Second)
	ch, unsub2 := h.Subscribe()
	defer unsub2()
	clock.WaitTimers(t, 0) // the linger timer is stopped
	clock.Advance(20 * time.Second)
	if st.isClosed() {
		t.Fatal("upstream closed although a subscriber came back")
	}
	if n := b.Count("Events"); n != 1 {
		t.Errorf("Events calls: %d, want 1 (the open upstream is reused)", n)
	}
	st.emit(t, apiproto.EventSegmentQueued, map[string]any{"source": "s"})
	if got := recv(t, ch); got.Name != "segment.queued" {
		t.Errorf("event: %+v, want segment.queued", got)
	}
}

func TestHub_SubscribeAfterCloseOpensAgain(t *testing.T) {
	st := newHubStream()
	second := newHubStream()
	b := newScriptedBackend(hubScript{stream: st}, hubScript{stream: second})
	h, clock := newTestHub(t, b, nil)
	_, unsub := h.Subscribe()
	b.waitEvents(t, 1)
	unsub()
	clock.WaitTimers(t, 1)
	clock.Advance(hubLinger)
	eventually(t, "upstream close", st.isClosed)
	_, unsub2 := h.Subscribe()
	defer unsub2()
	b.waitEvents(t, 2)
}

func TestHub_UnsubscribeTwiceIsSafe(t *testing.T) {
	_, _, _, unsub, _, clock := openOne(t)
	unsub()
	unsub()
	clock.WaitTimers(t, 1) // one linger timer, not two
}

func TestHub_ReportsActivity(t *testing.T) {
	clock := &testClock{t: fixedNow}
	act := newActivity(clock.Now)
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, _ := newTestHub(t, b, act)
	_, unsub := h.Subscribe()
	clock.Advance(time.Hour)
	if act.Idle(time.Minute) {
		t.Error("panel is idle while a /live subscriber is connected")
	}
	unsub()
	if act.Idle(time.Minute) {
		t.Error("idle time must count from the moment the subscriber left")
	}
	clock.Advance(time.Hour)
	if !act.Idle(time.Minute) {
		t.Error("panel is not idle after the subscriber left")
	}
}

// liveClient is a reader of a /live response body.
type liveClient struct {
	lines chan string
}

// openLive connects to the handler and returns the line reader. The connection
// closes with the test.
func openLive(t *testing.T, h *hub) *liveClient {
	t.Helper()
	srv := httptest.NewServer(liveHandler(h))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel) // runs before srv.Close
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live: status %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("live: Content-Type %q, want text/event-stream", ct)
	}
	lc := &liveClient{lines: make(chan string, 64)}
	go func() {
		defer close(lc.lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lc.lines <- sc.Text()
		}
	}()
	return lc
}

// next returns the next line or fails after waitReal.
func (c *liveClient) next(t *testing.T) string {
	t.Helper()
	select {
	case l, ok := <-c.lines:
		if !ok {
			t.Fatal("live stream ended")
		}
		return l
	case <-time.After(waitReal):
		t.Fatal("timeout waiting for a /live line")
	}
	return ""
}

func TestLive_WritesEventAsSSEMessage(t *testing.T) {
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, _ := newTestHub(t, b, nil)
	lc := openLive(t, h)
	b.waitEvents(t, 1)
	st.emit(t, apiproto.EventCardCreated, map[string]any{"card_id": 123, "title": "SECRET", "project": "acme-store"})
	if got, want := lc.next(t), "event: card.created"; got != want {
		t.Fatalf("line 1: %q, want %q", got, want)
	}
	data := lc.next(t)
	if !strings.HasPrefix(data, "data: ") {
		t.Fatalf("line 2: %q, want a data line", data)
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(data, "data: ")), &fields); err != nil {
		t.Fatalf("data is not JSON: %v", err)
	}
	if want := (map[string]any{"id": float64(123), "project": "acme-store"}); !reflect.DeepEqual(fields, want) {
		t.Errorf("data: %v, want %v", fields, want)
	}
	if got := lc.next(t); got != "" {
		t.Errorf("line 3: %q, want the empty line that ends the message", got)
	}
}

func TestLive_KeepAliveCommentEvery25Seconds(t *testing.T) {
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, clock := newTestHub(t, b, nil)
	lc := openLive(t, h)
	b.waitEvents(t, 1)
	for i := range 2 {
		clock.WaitTimers(t, 1)
		clock.Advance(25 * time.Second)
		if got := lc.next(t); !strings.HasPrefix(got, ":") {
			t.Fatalf("keep-alive %d: %q, want a comment line", i+1, got)
		}
		if got := lc.next(t); got != "" {
			t.Fatalf("keep-alive %d: %q after the comment, want an empty line", i+1, got)
		}
	}
	if got := clock.Created(); len(got) < 2 || got[0] != hubKeepAlive || got[1] != hubKeepAlive || hubKeepAlive != 25*time.Second {
		t.Errorf("keep-alive timers: %v, want at least two of 25s", got)
	}
}

func TestLive_StopsWhenBrowserLeaves(t *testing.T) {
	st := newHubStream()
	b := newScriptedBackend(hubScript{stream: st})
	h, clock := newTestHub(t, b, nil)
	srv := httptest.NewServer(liveHandler(h))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b.waitEvents(t, 1)
	cancel()
	// The handler unsubscribes: the keep-alive timer is gone and the 30 s close starts.
	eventually(t, "linger timer", func() bool {
		for _, d := range clock.Created() {
			if d == hubLinger {
				return true
			}
		}
		return false
	})
	clock.Advance(hubLinger)
	eventually(t, "upstream close", st.isClosed)
}
