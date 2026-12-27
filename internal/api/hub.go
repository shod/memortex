package api

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

const (
	// StreamBuffer is the number of events buffered for one stream (research R7).
	StreamBuffer = 256
	// MaxStreams is the number of streams open at the same time (research R7).
	MaxStreams = 16
)

// ErrTooManyStreams means MaxStreams streams are already open.
//
// @created-by T023
var ErrTooManyStreams = errors.New("api: too many streams")

// ErrStreamClosed means the stream was closed with Unsubscribe.
//
// @created-by T030
var ErrStreamClosed = errors.New("api: stream closed")

// Hub fans events out to the open streams. Publish never blocks: a stream
// with a full buffer loses the event and counts it. It is safe for
// concurrent use.
//
// @created-by T023
// @modified-by T030
// @spec FR-030
type Hub struct {
	mu     sync.Mutex
	nextID uint64
	subs   map[*Sub]struct{}
}

// Sub is one open stream.
//
// @created-by T023
// @modified-by T030
type Sub struct {
	ch     chan apiproto.Event
	signal chan struct{} // wakes Next when events were dropped

	mu      sync.Mutex // guards the fields below
	sent    uint64     // events put into ch
	recv    uint64     // events taken from ch
	dropped int64      // events lost since the last dropped frame
	gapAt   uint64     // the dropped frame is due once recv reaches this
	hasGap  bool
	done    chan struct{} // closed by Unsubscribe
	created time.Time
	once    sync.Once
}

// NewHub returns an empty hub.
//
// @created-by T023
// @modified-by T030
func NewHub() *Hub { return &Hub{subs: make(map[*Sub]struct{})} }

// Publish gives the event the next id and offers it to every stream.
// It never blocks.
//
// @created-by T023
// @modified-by T030
func (h *Hub) Publish(ev apiproto.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	ev.ID = h.nextID
	if ev.Time.IsZero() {
		ev.Time = apiproto.Time{Time: time.Now().UTC()}
	}
	for s := range h.subs {
		s.offer(ev)
	}
}

// offer puts the event into the buffer, or counts it as lost when the buffer
// is full. The dropped frame is due after the events already buffered.
//
// @created-by T030
func (s *Sub) offer(ev apiproto.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case s.ch <- ev:
		s.sent++
	default:
		s.dropped++
		if !s.hasGap {
			s.hasGap = true
			s.gapAt = s.sent
		}
		select {
		case s.signal <- struct{}{}:
		default:
		}
	}
}

// takeGap returns the lost count when the dropped frame is due, else 0.
//
// @created-by T030
func (s *Sub) takeGap() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasGap || s.recv < s.gapAt {
		return 0
	}
	n := s.dropped
	s.dropped, s.hasGap = 0, false
	return n
}

// received counts one event taken from the buffer.
//
// @created-by T030
func (s *Sub) received() {
	s.mu.Lock()
	s.recv++
	s.mu.Unlock()
}

// Subscribe opens a stream. It returns ErrTooManyStreams at the cap.
//
// @created-by T023
// @modified-by T030
func (h *Hub) Subscribe() (*Sub, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) >= MaxStreams {
		return nil, ErrTooManyStreams
	}
	s := &Sub{
		ch:      make(chan apiproto.Event, StreamBuffer),
		signal:  make(chan struct{}, 1),
		done:    make(chan struct{}),
		created: time.Now(),
	}
	h.subs[s] = struct{}{}
	return s, nil
}

// Unsubscribe closes the stream and frees its slot. It is safe to call twice.
//
// @created-by T023
// @modified-by T030
func (h *Hub) Unsubscribe(s *Sub) {
	if s == nil {
		return
	}
	h.mu.Lock()
	delete(h.subs, s)
	h.mu.Unlock()
	s.once.Do(func() { close(s.done) })
}

// Next returns the next frame of the stream. When events were dropped, the
// first frame after the buffered events is a "dropped" event with
// {"count":N}; then the count resets. It returns the context error when ctx
// ends first, and ErrStreamClosed after Unsubscribe.
//
// @created-by T023
// @modified-by T030
func (s *Sub) Next(ctx context.Context) (apiproto.Event, error) {
	for {
		if n := s.takeGap(); n > 0 {
			return droppedEvent(n), nil
		}
		select {
		case ev := <-s.ch:
			s.received()
			return ev, nil
		default:
		}
		select {
		case ev := <-s.ch:
			s.received()
			return ev, nil
		case <-s.signal:
		case <-s.done:
			return apiproto.Event{}, ErrStreamClosed
		case <-ctx.Done():
			return apiproto.Event{}, ctx.Err()
		}
	}
}

// droppedEvent builds the frame that reports n lost events (FR-033).
//
// @created-by T030
func droppedEvent(n int64) apiproto.Event {
	data, _ := json.Marshal(struct {
		Count int64 `json:"count"`
	}{Count: n})
	return apiproto.Event{
		Name: apiproto.EventDropped,
		Time: apiproto.Time{Time: time.Now().UTC()},
		Data: data,
	}
}
