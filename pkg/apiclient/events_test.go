package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for Client.Events and Stream (contracts/client.md, contracts/events.md).
//
// The arch rules let apiclient depend on apiproto only, so these tests do not
// import internal/api. They use a hand-written SSE server that writes frames in
// the format of contracts/events.md and flushes after each frame. Every wait
// has a timeout, so a broken implementation fails and never hangs the suite.
//
// @created-by T027
// @spec FR-030
// @spec FR-043

// eventsWait is the longest wait for one event or one channel close.
const eventsWait = 3 * time.Second

// sseHandler writes the stream. It must return when done is closed or when the
// request context ends.
type sseHandler func(w http.ResponseWriter, r *http.Request, done <-chan struct{})

// newSSEClient starts a server whose /events calls h after the auth check, and
// returns a Client for it. The server closes at the end of the test.
func newSSEClient(t *testing.T, token string, h sseHandler) *Client {
	t.Helper()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = fmt.Fprint(w, `{"error":{"code":"unauthorized","message":"missing or wrong token"}}`)
			return
		}
		if _, hasOrigin := r.Header["Origin"]; hasOrigin || r.URL.Path != "/events" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		h(w, r, done)
	}))
	// Cleanups run last-in-first-out: release the handlers, then close the server.
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(done) })
	return New(Endpoint{Addr: srv.Listener.Addr().String(), Token: token})
}

// writeRaw writes s and flushes it.
func writeRaw(w http.ResponseWriter, s string) {
	_, _ = fmt.Fprint(w, s)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// writeFrame writes one SSE frame in the format of contracts/events.md.
func writeFrame(w http.ResponseWriter, id int, name, data string) {
	writeRaw(w, fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", id, name, data))
}

// waitDone blocks until done is closed or the request context ends.
func waitDone(r *http.Request, done <-chan struct{}) {
	select {
	case <-done:
	case <-r.Context().Done():
	}
}

// openEvents calls Events and fails the test on an error.
func openEvents(t *testing.T, c *Client, ctx context.Context) *Stream {
	t.Helper()
	s, err := c.Events(ctx)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if s == nil {
		t.Fatal("Events returned a nil stream")
	}
	return s
}

// recvEvent waits for the next event, or fails when the channel closes or the
// wait times out.
func recvEvent(t *testing.T, s *Stream) apiproto.Event {
	t.Helper()
	select {
	case ev, ok := <-s.C():
		if !ok {
			t.Fatalf("channel closed while waiting for an event; Err() = %v", s.Err())
		}
		return ev
	case <-time.After(eventsWait):
		t.Fatal("timed out waiting for an event")
	}
	return apiproto.Event{}
}

// waitClosed waits until the channel closes. It fails when an event arrives or
// the wait times out.
func waitClosed(t *testing.T, s *Stream) {
	t.Helper()
	select {
	case ev, ok := <-s.C():
		if ok {
			t.Fatalf("unexpected event %q while waiting for close", ev.Name)
		}
	case <-time.After(eventsWait):
		t.Fatal("timed out waiting for the channel to close")
	}
}

// setIdleTimeout shortens streamIdleTimeout for one test.
func setIdleTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := streamIdleTimeout
	streamIdleTimeout = d
	t.Cleanup(func() { streamIdleTimeout = old })
}

func TestEventsDecodesFrames(t *testing.T) {
	token := testToken(31)
	c := newSSEClient(t, token, func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		writeFrame(w, 1, "hello", `{"time":"2026-11-07T09:30:00Z","version":"v0.1.0"}`)
		writeFrame(w, 2, "card.created",
			`{"time":"2026-11-07T09:30:12Z","card_id":512,"title":"Fix WAL busy error","project":"acme-store"}`)
		waitDone(r, done)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)

	hello := recvEvent(t, s)
	if hello.ID != 1 || hello.Name != apiproto.EventHello {
		t.Fatalf("first event = id %d name %q, want id 1 name %q", hello.ID, hello.Name, apiproto.EventHello)
	}

	ev := recvEvent(t, s)
	if ev.ID != 2 || ev.Name != apiproto.EventCardCreated {
		t.Fatalf("second event = id %d name %q, want id 2 name %q", ev.ID, ev.Name, apiproto.EventCardCreated)
	}
	wantTime := time.Date(2026, 11, 7, 9, 30, 12, 0, time.UTC)
	if !ev.Time.Equal(wantTime) {
		t.Errorf("event time = %v, want %v", ev.Time.Time, wantTime)
	}
	var data struct {
		CardID  int64  `json:"card_id"`
		Title   string `json:"title"`
		Project string `json:"project"`
	}
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatalf("decode event data %s: %v", ev.Data, err)
	}
	if data.CardID != 512 || data.Title != "Fix WAL busy error" || data.Project != "acme-store" {
		t.Errorf("event data = %+v", data)
	}
}

func TestEventsSkipsPingLines(t *testing.T) {
	c := newSSEClient(t, testToken(32), func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		writeRaw(w, ": ping\n\n")
		writeFrame(w, 1, "hello", `{"time":"2026-11-07T09:30:00Z","version":"v0.1.0"}`)
		writeRaw(w, ": ping\n\n")
		writeRaw(w, ": ping\n\n")
		writeFrame(w, 2, "dropped", `{"time":"2026-11-07T09:30:15Z","count":3}`)
		writeRaw(w, ": ping\n\n")
		waitDone(r, done)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)

	if ev := recvEvent(t, s); ev.Name != apiproto.EventHello {
		t.Errorf("first event = %q, want hello (pings must not become events)", ev.Name)
	}
	if ev := recvEvent(t, s); ev.Name != apiproto.EventDropped || ev.ID != 2 {
		t.Errorf("second event = id %d name %q, want id 2 dropped", ev.ID, ev.Name)
	}
	select {
	case ev, ok := <-s.C():
		if ok {
			t.Errorf("a ping became an event: %+v", ev)
		}
	case <-time.After(150 * time.Millisecond):
	}
}

func TestEventsPassesUnknownEventNames(t *testing.T) {
	c := newSSEClient(t, testToken(33), func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		writeFrame(w, 1, "future.thing", `{"time":"2026-11-07T09:30:00Z","x":1}`)
		writeFrame(w, 2, "card.created", `{"time":"2026-11-07T09:30:01Z","card_id":7,"new_field":true}`)
		waitDone(r, done)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)

	ev := recvEvent(t, s)
	if ev.Name != "future.thing" || ev.ID != 1 {
		t.Errorf("unknown event = id %d name %q, want id 1 name future.thing", ev.ID, ev.Name)
	}
	if !strings.Contains(string(ev.Data), `"x"`) {
		t.Errorf("unknown event data = %s, want the raw object", ev.Data)
	}
	// The stream must stay usable after an unknown event or unknown fields.
	if next := recvEvent(t, s); next.Name != apiproto.EventCardCreated {
		t.Errorf("next event = %q, want card.created", next.Name)
	}
}

func TestEventsClosesWhenContextEnds(t *testing.T) {
	c := newSSEClient(t, testToken(34), func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		writeFrame(w, 1, "hello", `{"time":"2026-11-07T09:30:00Z","version":"v0.1.0"}`)
		waitDone(r, done)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)
	recvEvent(t, s) // the stream is live

	cancel()
	waitClosed(t, s)
	if err := s.Err(); !errors.Is(err, context.Canceled) {
		t.Errorf("Err() = %v, want context.Canceled", err)
	}
}

func TestEventsClosesWhenServerCloses(t *testing.T) {
	c := newSSEClient(t, testToken(35), func(w http.ResponseWriter, _ *http.Request, _ <-chan struct{}) {
		writeFrame(w, 1, "hello", `{"time":"2026-11-07T09:30:00Z","version":"v0.1.0"}`)
		// Returning ends the response: the server closes the stream.
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)
	recvEvent(t, s)

	waitClosed(t, s)
	err := s.Err()
	if err == nil {
		t.Fatal("Err() = nil after the server closed the stream, want a reason")
	}
	if errors.Is(err, context.Canceled) {
		t.Errorf("Err() = %v; the context was not canceled", err)
	}
}

func TestEventsIdleTimeoutBreaksStream(t *testing.T) {
	setIdleTimeout(t, 150*time.Millisecond)
	c := newSSEClient(t, testToken(36), func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		writeFrame(w, 1, "hello", `{"time":"2026-11-07T09:30:00Z","version":"v0.1.0"}`)
		waitDone(r, done) // silence: no frame, no ping
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)
	recvEvent(t, s)

	waitClosed(t, s)
	err := s.Err()
	if err == nil {
		t.Fatal("Err() = nil after an idle stream, want a reason")
	}
	if errors.Is(err, context.Canceled) {
		t.Errorf("Err() = %v; the context was not canceled", err)
	}
}

func TestEventsPingsKeepStreamAlive(t *testing.T) {
	setIdleTimeout(t, 200*time.Millisecond)
	c := newSSEClient(t, testToken(37), func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		writeFrame(w, 1, "hello", `{"time":"2026-11-07T09:30:00Z","version":"v0.1.0"}`)
		// Pings every 50 ms for about 600 ms: longer than the idle timeout in total.
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for range 12 {
			select {
			case <-tick.C:
				writeRaw(w, ": ping\n\n")
			case <-done:
				return
			case <-r.Context().Done():
				return
			}
		}
		writeFrame(w, 2, "dropped", `{"time":"2026-11-07T09:30:15Z","count":1}`)
		waitDone(r, done)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)
	recvEvent(t, s)

	if ev := recvEvent(t, s); ev.Name != apiproto.EventDropped {
		t.Errorf("event after pings = %q, want dropped (pings must reset the idle timer)", ev.Name)
	}
}

// TestEventsSlowReaderKeepsStreamOpen checks that a caller that does not read
// C() for longer than the idle timeout does not break the stream while the
// server keeps sending pings: the idle timer counts server silence only.
//
// @created-by T034
// @spec FR-043
func TestEventsSlowReaderKeepsStreamOpen(t *testing.T) {
	const idle = 150 * time.Millisecond
	setIdleTimeout(t, idle)
	const burst = streamBuffer + 1 // one more than the channel holds: the send blocks
	c := newSSEClient(t, testToken(38), func(w http.ResponseWriter, r *http.Request, done <-chan struct{}) {
		for i := 1; i <= burst; i++ {
			writeFrame(w, i, "segment.queued", `{"time":"2026-11-07T09:30:00Z","count":1}`)
		}
		// Pings every 50 ms for about 600 ms: four idle timeouts in total.
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for range 12 {
			select {
			case <-tick.C:
				writeRaw(w, ": ping\n\n")
			case <-done:
				return
			case <-r.Context().Done():
				return
			}
		}
		writeFrame(w, burst+1, "sync.started", `{"time":"2026-11-07T09:30:15Z","source":"cc"}`)
		waitDone(r, done)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := openEvents(t, c, ctx)

	// The caller does not read for four idle timeouts.
	time.Sleep(4 * idle)
	if err := s.Err(); err != nil {
		t.Fatalf("Err() = %v after a slow read, want nil (the server sent pings)", err)
	}
	for i := 1; i <= burst; i++ {
		if ev := recvEvent(t, s); ev.ID != uint64(i) {
			t.Fatalf("event #%d has id %d, want %d", i, ev.ID, i)
		}
	}
	if ev := recvEvent(t, s); ev.Name != "sync.started" {
		t.Errorf("event after the pings = %q, want sync.started", ev.Name)
	}
}

func TestStreamIdleTimeoutDefault(t *testing.T) {
	if streamIdleTimeout != 45*time.Second {
		t.Errorf("default idle timeout = %v, want 45s (3 missed pings)", streamIdleTimeout)
	}
}

func TestEventsRejectedToken(t *testing.T) {
	good := testToken(38)
	c := newSSEClient(t, good, func(http.ResponseWriter, *http.Request, <-chan struct{}) {})
	c.ep.Token = testToken(39)

	ctx, cancel := context.WithTimeout(context.Background(), eventsWait)
	defer cancel()
	s, err := c.Events(ctx)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Events error = %v, want ErrUnauthorized", err)
	}
	if s != nil {
		t.Error("Events returned a stream together with an error")
	}
}
