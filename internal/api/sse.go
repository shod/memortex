package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

const (
	// keepAliveInterval is the time between ": ping" comments (FR-032).
	keepAliveInterval = 15 * time.Second
	// frameWriteDeadline bounds one frame write, so a stalled client cannot
	// hold a stream forever.
	frameWriteDeadline = 10 * time.Second
)

// handleEvents serves GET /events: a Server-Sent Events stream (contracts/events.md).
// It ends when the client closes the request or the server base context ends.
//
// @created-by T031
// @spec FR-030
// @spec FR-032
// @spec FR-033
// @spec FR-034
// @spec FR-035
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	hub := s.deps.Events
	if hub == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	sub, err := hub.Subscribe()
	if err != nil {
		if errors.Is(err, ErrTooManyStreams) {
			writeError(w, apiproto.CodeTooManyStreams)
			return
		}
		writeError(w, apiproto.CodeInternal)
		return
	}
	defer hub.Unsubscribe(sub)

	rc := http.NewResponseController(w)
	// The server read timeout would cancel the request context of a long
	// stream. ErrNotSupported (for example in tests) is fine: nothing to clear.
	_ = rc.SetReadDeadline(time.Time{})

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)

	// Last-Event-ID is ignored on purpose: there is no replay (FR-035).
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	hello, _ := json.Marshal(struct {
		Time    apiproto.Time `json:"time"`
		Version string        `json:"version"`
	}{Time: apiproto.Time{Time: now().UTC()}, Version: s.deps.Version})

	// Start the keep-alive ticker before hello: a client that has the hello
	// frame can rely on the stream already having its ticker.
	ticks, stop := s.newTicker(keepAliveInterval)
	defer stop()

	if !writeFrame(rc, w, "", apiproto.EventHello, hello) {
		return
	}

	// Events come from a goroutine so that one select can wait on both the
	// next event and the keep-alive tick.
	type next struct {
		ev  apiproto.Event
		err error
	}
	events := make(chan next)
	ctx := r.Context()
	go func() {
		for {
			ev, err := sub.Next(ctx)
			select {
			case events <- next{ev, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.baseCtx.Done():
			return
		case <-ticks:
			if !writeComment(rc, w, "ping") {
				return
			}
		case n := <-events:
			if n.err != nil {
				return
			}
			id := ""
			if n.ev.ID != 0 {
				id = strconv.FormatUint(n.ev.ID, 10)
			}
			if !writeFrame(rc, w, id, n.ev.Name, eventData(n.ev)) {
				return
			}
		}
	}
}

// eventData returns the JSON object of a frame: the event data plus "time".
func eventData(ev apiproto.Event) []byte {
	obj := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(ev.Data)) > 0 {
		// Data that is not an object is sent with only the time.
		_ = json.Unmarshal(ev.Data, &obj)
		if obj == nil {
			obj = map[string]json.RawMessage{}
		}
	}
	if t, err := json.Marshal(ev.Time); err == nil {
		obj["time"] = t
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return []byte("{}")
	}
	return out
}

// writeFrame writes one SSE frame and flushes it. It reports false when the
// write failed and the stream must end.
func writeFrame(rc *http.ResponseController, w http.ResponseWriter, id, name string, data []byte) bool {
	var b bytes.Buffer
	if id != "" {
		b.WriteString("id: " + id + "\n")
	}
	b.WriteString("event: " + name + "\n")
	b.WriteString("data: ")
	b.Write(data)
	b.WriteString("\n\n")
	return flushWrite(rc, w, b.Bytes())
}

// writeComment writes one SSE comment line (the keep-alive).
func writeComment(rc *http.ResponseController, w http.ResponseWriter, text string) bool {
	return flushWrite(rc, w, []byte(": "+text+"\n\n"))
}

// flushWrite writes p with a per-write deadline and flushes it.
func flushWrite(rc *http.ResponseController, w http.ResponseWriter, p []byte) bool {
	// ErrNotSupported is fine: no deadline then.
	_ = rc.SetWriteDeadline(time.Now().Add(frameWriteDeadline))
	if _, err := w.Write(p); err != nil {
		return false
	}
	return rc.Flush() == nil
}
