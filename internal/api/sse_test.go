package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

const (
	// sseWait bounds every network step of an SSE test so that nothing hangs.
	sseWait    = 5 * time.Second
	sseVersion = "v-test"
)

// sseNow is the fixed clock of the SSE tests.
var sseNow = time.Date(2026, 11, 7, 9, 30, 12, 0, time.UTC)

// fakeTicker is a keep-alive ticker the test drives by hand.
type fakeTicker struct {
	mu        sync.Mutex
	intervals []time.Duration
	c         chan time.Time
}

func newFakeTicker() *fakeTicker { return &fakeTicker{c: make(chan time.Time)} }

// option returns the server option that installs the fake.
func (f *fakeTicker) option() Option {
	return withTicker(func(d time.Duration) (<-chan time.Time, func()) {
		f.mu.Lock()
		f.intervals = append(f.intervals, d)
		f.mu.Unlock()
		return f.c, func() {}
	})
}

// requested returns the intervals the server asked for.
func (f *fakeTicker) requested() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.intervals...)
}

// tick delivers one tick or fails the test when nobody listens.
func (f *fakeTicker) tick(t *testing.T) {
	t.Helper()
	select {
	case f.c <- sseNow:
	case <-time.After(sseWait):
		t.Fatal("the stream did not read the keep-alive ticker")
	}
}

// sseServer is a server on a real loopback listener.
type sseServer struct {
	srv  *Server
	hub  *Hub
	base string
	port int
	done chan error
}

// startSSE serves a new server with a hub on 127.0.0.1:0. The server stops when
// the test ends.
func startSSE(t *testing.T, opts ...Option) *sseServer {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	hub := NewHub()
	all := append([]Option{
		WithToken(mwToken(1)), WithPort(port), WithClock(func() time.Time { return sseNow }),
	}, opts...)
	s := New(Deps{Events: hub, Version: sseVersion}, all...)
	h := &sseServer{srv: s, hub: hub, base: "http://" + ln.Addr().String(), port: port, done: make(chan error, 1)}
	go func() { h.done <- s.Serve(context.WithoutCancel(t.Context()), ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), sseWait)
		defer cancel()
		_ = s.Shutdown(ctx)
	})
	return h
}

// sseStream is one open GET /events request.
type sseStream struct {
	resp   *http.Response
	br     *bufio.Reader
	cancel context.CancelFunc
}

// openEvents sends GET /events. It fails the test when the request fails; the
// caller checks the status. Extra headers are key, value pairs.
func (h *sseServer) openEvents(t *testing.T, headers ...string) *sseStream {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*sseWait)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.base+"/events", http.NoBody)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+mwToken(1))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req) //nolint:bodyclose // closed by sseStream.close in t.Cleanup
	if err != nil {
		cancel()
		t.Fatalf("GET /events: %v", err)
	}
	s := &sseStream{resp: resp, br: bufio.NewReader(resp.Body), cancel: cancel}
	t.Cleanup(s.close)
	return s
}

func (s *sseStream) close() {
	s.cancel()
	_ = s.resp.Body.Close()
}

// openOK opens a stream and requires 200.
func (h *sseServer) openOK(t *testing.T, headers ...string) *sseStream {
	t.Helper()
	s := h.openEvents(t, headers...)
	if s.resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(s.resp.Body, 512))
		t.Fatalf("GET /events status = %d, want 200 (body %q)", s.resp.StatusCode, body)
	}
	return s
}

// sseFrame is one parsed frame. A comment frame has only Comment set.
type sseFrame struct {
	ID      string
	Event   string
	Data    []string
	Comment string
}

// frame reads lines up to the blank line that ends a frame.
func (s *sseStream) frame(t *testing.T) sseFrame {
	t.Helper()
	var f sseFrame
	seen := false
	for {
		line, err := s.br.ReadString('\n')
		if err != nil {
			t.Fatalf("reading a frame: %v (partial %+v)", err, f)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if !seen {
				continue
			}
			return f
		}
		seen = true
		switch {
		case strings.HasPrefix(line, ":"):
			f.Comment = line
		case strings.HasPrefix(line, "id: "):
			f.ID = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			f.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			f.Data = append(f.Data, strings.TrimPrefix(line, "data: "))
		default:
			t.Fatalf("unexpected line in a frame: %q", line)
		}
	}
}

// dataMap decodes the single data line of a frame.
func (f sseFrame) dataMap(t *testing.T) map[string]any {
	t.Helper()
	if len(f.Data) != 1 {
		t.Fatalf("frame has %d data lines, want exactly 1: %+v", len(f.Data), f)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(f.Data[0]), &m); err != nil {
		t.Fatalf("data is not one JSON object: %v (%q)", err, f.Data[0])
	}
	return m
}

// hello reads the first frame and requires it to be "hello".
func (s *sseStream) hello(t *testing.T) sseFrame {
	t.Helper()
	f := s.frame(t)
	if f.Event != apiproto.EventHello {
		t.Fatalf("first frame event = %q, want hello (%+v)", f.Event, f)
	}
	return f
}

// ssePublish publishes an event with the fixed clock time.
func ssePublish(h *Hub, name, data string) {
	h.Publish(apiproto.Event{Name: name, Time: apiproto.Time{Time: sseNow}, Data: json.RawMessage(data)})
}

// @created-by T024
// @spec FR-030
func TestSSEHeadersAndHello(t *testing.T) {
	h := startSSE(t)
	s := h.openOK(t)

	if got := s.resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", got)
	}
	if got := s.resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}

	f := s.hello(t)
	m := f.dataMap(t)
	if m["version"] != sseVersion {
		t.Fatalf("hello version = %v, want %q", m["version"], sseVersion)
	}
	if m["time"] != "2026-11-07T09:30:12Z" {
		t.Fatalf("hello time = %v, want 2026-11-07T09:30:12Z", m["time"])
	}
}

// @created-by T024
// @spec FR-030
func TestSSEFrameFormat(t *testing.T) {
	h := startSSE(t)
	s := h.openOK(t)
	s.hello(t)

	ssePublish(h.hub, apiproto.EventCardCreated, `{"card_id":512,"title":"Fix WAL busy error"}`)
	f := s.frame(t)
	if f.Event != apiproto.EventCardCreated {
		t.Fatalf("event = %q, want card.created (%+v)", f.Event, f)
	}
	if f.ID != "1" {
		t.Fatalf("id = %q, want 1", f.ID)
	}
	m := f.dataMap(t)
	if m["time"] != "2026-11-07T09:30:12Z" {
		t.Fatalf("data time = %v, want 2026-11-07T09:30:12Z", m["time"])
	}
	if m["card_id"] != float64(512) || m["title"] != "Fix WAL busy error" {
		t.Fatalf("data fields lost: %v", m)
	}

	ssePublish(h.hub, apiproto.EventSyncStarted, `{"source":"claude-code"}`)
	if next := s.frame(t); next.ID != "2" || next.Event != apiproto.EventSyncStarted {
		t.Fatalf("second frame = %+v, want id 2 sync.started", next)
	}
}

// @created-by T024
// @spec FR-032
func TestSSEPingEvery15Seconds(t *testing.T) {
	tk := newFakeTicker()
	h := startSSE(t, tk.option())
	s := h.openOK(t)
	s.hello(t)

	if got := tk.requested(); len(got) != 1 || got[0] != 15*time.Second {
		t.Fatalf("keep-alive intervals = %v, want [15s]", got)
	}
	tk.tick(t)
	if f := s.frame(t); f.Comment != ": ping" {
		t.Fatalf("frame after a tick = %+v, want the comment \": ping\"", f)
	}
	tk.tick(t)
	if f := s.frame(t); f.Comment != ": ping" {
		t.Fatalf("frame after a second tick = %+v, want the comment \": ping\"", f)
	}
}

// @created-by T024
// @spec FR-034
func TestSSE17thStreamIs503(t *testing.T) {
	h := startSSE(t)
	for i := range MaxStreams {
		s := h.openOK(t)
		if f := s.frame(t); f.Event != apiproto.EventHello {
			t.Fatalf("stream %d: first frame = %+v, want hello", i+1, f)
		}
	}

	over := h.openEvents(t)
	if over.resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("17th stream status = %d, want 503", over.resp.StatusCode)
	}
	var body apiproto.ErrorBody
	if err := json.NewDecoder(over.resp.Body).Decode(&body); err != nil {
		t.Fatalf("17th stream body: %v", err)
	}
	if body.Error.Code != apiproto.CodeTooManyStreams {
		t.Fatalf("17th stream code = %q, want too_many_streams", body.Error.Code)
	}
}

// @created-by T024
// @spec FR-035
func TestSSELastEventIDIsIgnored(t *testing.T) {
	h := startSSE(t)
	ssePublish(h.hub, apiproto.EventCardCreated, `{"card_id":1}`)
	ssePublish(h.hub, apiproto.EventCardCreated, `{"card_id":2}`)
	ssePublish(h.hub, apiproto.EventCardCreated, `{"card_id":3}`)

	s := h.openOK(t, "Last-Event-ID", "1")
	s.hello(t)

	// No replay: the next frame is the new event, not event 2 or 3.
	ssePublish(h.hub, apiproto.EventSyncStarted, `{"source":"claude-code"}`)
	f := s.frame(t)
	if f.Event != apiproto.EventSyncStarted {
		t.Fatalf("frame after hello = %+v, want the new sync.started (no replay)", f)
	}
	if f.ID != "4" {
		t.Fatalf("id = %q, want 4 (ids continue in one run)", f.ID)
	}
}

// @created-by T024
// @spec FR-044
func TestSSEShutdownEndsOpenStreams(t *testing.T) {
	h := startSSE(t)
	streams := []*sseStream{h.openOK(t), h.openOK(t)}
	for _, s := range streams {
		s.hello(t)
	}

	ctx, cancel := context.WithTimeout(t.Context(), sseWait)
	defer cancel()
	start := time.Now()
	if err := h.srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v (after %v)", err, time.Since(start))
	}
	if ctx.Err() != nil {
		t.Fatal("Shutdown returned only after its context deadline")
	}

	for i, s := range streams {
		// The server closed the connection: reading ends with EOF, not a timeout.
		if _, err := s.br.ReadString('\n'); err == nil {
			t.Fatalf("stream %d still delivers data after Shutdown", i+1)
		}
	}
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(sseWait):
		t.Fatal("Serve did not return after Shutdown")
	}
}

// @created-by T024
// @spec FR-030
func TestSSEOutlivesReadTimeout(t *testing.T) {
	// The server read timeout stays on while a handler runs. Go then cancels
	// the request context after the timeout, which would end a long stream.
	// A short timeout shows that /events clears the read deadline (T031).
	const readTimeout = 200 * time.Millisecond
	h := startSSE(t, withTimeouts(readTimeout, readTimeout))
	s := h.openOK(t)
	s.hello(t)

	time.Sleep(4 * readTimeout)

	ssePublish(h.hub, apiproto.EventSyncStarted, `{"source":"claude-code"}`)
	f := s.frame(t)
	if f.Event != apiproto.EventSyncStarted {
		t.Fatalf("frame after %v = %+v, want sync.started: the stream must outlive the read timeout", 4*readTimeout, f)
	}
}
