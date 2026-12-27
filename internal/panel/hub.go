package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Live updates (research R2, contracts/live.md, data-model.md Hub).
//
// @created-by T016
// @modified-by T020
// @spec FR-070, FR-071

// Hub timing rules (data-model.md Hub).
const (
	// hubBufferSize is the event buffer of one subscriber.
	hubBufferSize = 16
	// hubLinger is how long the upstream stays open after the last subscriber left.
	hubLinger = 30 * time.Second
	// hubKeepAlive is the period of the SSE keep-alive comment.
	hubKeepAlive = 25 * time.Second
)

// Browser event names (contracts/live.md).
const (
	liveReload = "reload"
	liveDaemon = "daemon"
	liveWarn   = "warning"
)

// Values of the State field of the daemon event.
const (
	daemonDown = "down"
	daemonUp   = "up"
)

// browserEvent is one message to a browser. Name is the SSE event name; the
// other fields are the JSON data. It never holds card text (FR-071).
//
// @created-by T016
// @spec FR-071
type browserEvent struct {
	Name    string `json:"-"`
	ID      int64  `json:"id,omitempty"`
	Project string `json:"project,omitempty"`
	Source  string `json:"source,omitempty"`
	State   string `json:"state,omitempty"`
}

// hubTimer is a stoppable one-shot timer.
//
// @created-by T016
type hubTimer interface {
	// C delivers the time once, when the timer fires.
	C() <-chan time.Time
	// Stop cancels the timer. It reports whether the timer was still active.
	Stop() bool
}

// hubClock makes the waits of the hub (retry, linger, keep-alive) testable.
//
// @created-by T016
type hubClock interface {
	NewTimer(d time.Duration) hubTimer
}

// hubOptions is the input of newHub.
//
// @created-by T016
type hubOptions struct {
	// Backend opens the upstream event stream.
	Backend Backend
	// Clock makes the waits (retry, linger, keep-alive). Nil means real time.
	Clock hubClock
	// Activity gets Begin when a subscriber joins and End when it leaves. Nil
	// means no reporting.
	Activity *activity
}

// realHubTimer wraps time.Timer.
//
// @created-by T020
type realHubTimer struct{ t *time.Timer }

// C implements hubTimer.
func (r realHubTimer) C() <-chan time.Time { return r.t.C }

// Stop implements hubTimer.
func (r realHubTimer) Stop() bool { return r.t.Stop() }

// realHubClock is the hubClock of production.
//
// @created-by T020
type realHubClock struct{}

// NewTimer implements hubClock.
func (realHubClock) NewTimer(d time.Duration) hubTimer { return realHubTimer{time.NewTimer(d)} }

// hubRetryDelays are the waits before a new try to open the upstream. The last
// value repeats.
var hubRetryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}

// subscriber is one browser. Its channel has room for hubBufferSize events and
// one more slot that only a reload uses.
//
// @created-by T020
type subscriber struct {
	ch chan browserEvent
	// overflow is true while a reload waits in the spare slot. Guarded by hub.mu.
	overflow bool
}

// hub fans the daemon events out to the browser tabs. It opens one upstream
// stream while it has subscribers.
//
// @created-by T016
// @modified-by T020
// @spec FR-070
type hub struct {
	opts hubOptions

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}

	mu      sync.Mutex
	subs    map[*subscriber]struct{}
	running bool
	closed  bool
}

// newHub returns a hub. It opens nothing until the first Subscribe.
//
// @created-by T016
// @modified-by T020
func newHub(o hubOptions) *hub {
	if o.Clock == nil {
		o.Clock = realHubClock{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &hub{
		opts: o, ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1),
		subs: map[*subscriber]struct{}{},
	}
}

// Subscribe adds a browser. The channel has a buffer of hubBufferSize. Call
// the returned function when the browser leaves; it is safe to call twice.
//
// @created-by T016
// @modified-by T020
func (h *hub) Subscribe() (<-chan browserEvent, func()) {
	s := &subscriber{ch: make(chan browserEvent, hubBufferSize+1)}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return s.ch, func() {}
	}
	h.subs[s] = struct{}{}
	if h.opts.Activity != nil {
		h.opts.Activity.Begin()
	}
	if !h.running {
		h.running = true
		h.wg.Add(1)
		go h.run()
	}
	h.mu.Unlock()
	h.nudge()

	var once sync.Once
	return s.ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, s)
			if h.opts.Activity != nil {
				h.opts.Activity.End()
			}
			h.mu.Unlock()
			h.nudge()
		})
	}
}

// nudge tells the run loop that the subscriber count changed.
//
// @created-by T020
func (h *hub) nudge() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Close stops the upstream and every goroutine of the hub. It returns when they
// are gone.
//
// @created-by T016
// @modified-by T020
func (h *hub) Close() {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	h.cancel()
	h.wg.Wait()
}

// broadcast sends ev to every subscriber without blocking. When a buffer is
// full the event is dropped and one reload takes the spare slot.
//
// @created-by T020
func (h *hub) broadcast(ev browserEvent) { h.deliver([]browserEvent{ev}) }

// deliver sends a batch to every subscriber without blocking. The room of a
// subscriber is counted once, before the batch: a browser that reads while the
// batch goes out gains nothing. Events beyond the room are dropped and one
// reload takes the spare slot; more events are dropped until the browser has
// read it.
//
// @created-by T020
func (h *hub) deliver(batch []browserEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if s.overflow && len(s.ch) == 0 {
			s.overflow = false // the browser read the reload
		}
		room := hubBufferSize - len(s.ch)
		for _, ev := range batch {
			switch {
			case s.overflow:
				// A reload is queued; the browser reads fresh state then.
			case room > 0:
				s.ch <- ev
				room--
			default:
				s.overflow = true
				s.ch <- browserEvent{Name: liveReload}
			}
		}
	}
}

// retryDelay returns the wait before try number n (from zero).
//
// @created-by T020
func retryDelay(n int) time.Duration {
	if n >= len(hubRetryDelays) {
		return hubRetryDelays[len(hubRetryDelays)-1]
	}
	return hubRetryDelays[n]
}

// timerChan returns the channel of t, or nil (blocks forever) when t is nil.
//
// @created-by T020
func timerChan(t hubTimer) <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.C()
}

// run owns the upstream: it opens it, reads it, retries after a loss and
// closes it hubLinger after the last subscriber left.
//
// @created-by T020
func (h *hub) run() {
	defer h.wg.Done()
	var (
		stream  EventStream
		streamC <-chan apiproto.Event
		retry   hubTimer
		linger  hubTimer
		tries   int
		down    bool
	)
	defer func() {
		if retry != nil {
			retry.Stop()
		}
		if linger != nil {
			linger.Stop()
		}
		if stream != nil {
			stream.Close()
		}
	}()
	lose := func() {
		if stream != nil {
			stream.Close()
			stream, streamC = nil, nil
		}
		if !down {
			down = true
			h.broadcast(browserEvent{Name: liveDaemon, State: daemonDown})
		}
		retry = h.opts.Clock.NewTimer(retryDelay(tries))
		tries++
	}
	for {
		if stream == nil && retry == nil {
			s, err := h.opts.Backend.Events(h.ctx)
			switch {
			case h.ctx.Err() != nil:
				if err == nil {
					s.Close()
				}
				return
			case err != nil:
				lose()
			default:
				stream, streamC, tries = s, s.C(), 0
				if down {
					down = false
					h.broadcast(browserEvent{Name: liveDaemon, State: daemonUp})
					h.broadcast(browserEvent{Name: liveReload})
				}
			}
		}
		select {
		case <-h.ctx.Done():
			return
		case ev, ok := <-streamC:
			if !ok {
				lose()
				continue
			}
			if be, pass := mapEvent(ev); pass {
				h.broadcast(be)
			}
		case <-timerChan(retry):
			retry = nil
		case <-h.wake:
			h.mu.Lock()
			empty := len(h.subs) == 0
			h.mu.Unlock()
			switch {
			case empty && linger == nil:
				linger = h.opts.Clock.NewTimer(hubLinger)
			case !empty && linger != nil:
				linger.Stop()
				linger = nil
			}
		case <-timerChan(linger):
			h.mu.Lock()
			if len(h.subs) == 0 {
				h.running = false
				h.mu.Unlock()
				return
			}
			h.mu.Unlock()
			linger = nil
		}
	}
}

// mapEvent turns a daemon event into a browser event. Unknown events and
// fields are not passed on (FR-071).
//
// @created-by T020
// @spec FR-071
// @modified-by T049
func mapEvent(ev apiproto.Event) (browserEvent, bool) {
	var d struct {
		CardID  int64  `json:"card_id"`
		Project string `json:"project"`
		Source  string `json:"source"`
	}
	_ = json.Unmarshal(ev.Data, &d) // bad data gives empty fields; the part still reloads
	switch ev.Name {
	case apiproto.EventSyncStarted, apiproto.EventSyncFinished, apiproto.EventSegmentQueued:
		return browserEvent{Name: ev.Name, Source: d.Source}, true
	case apiproto.EventCardCreated:
		return browserEvent{Name: ev.Name, ID: d.CardID, Project: d.Project}, true
	case apiproto.EventBudgetExhausted:
		return browserEvent{Name: ev.Name}, true
	case apiproto.EventFeedbackRecorded:
		// Only the card id goes to the browser; the verdict stays in the daemon.
		return browserEvent{Name: ev.Name, ID: d.CardID}, true
	case apiproto.EventQualityBuilt:
		return browserEvent{Name: ev.Name}, true
	case apiproto.EventFormatWarning, apiproto.EventRetentionWarning:
		return browserEvent{Name: liveWarn, Source: d.Source}, true
	case apiproto.EventDropped:
		return browserEvent{Name: liveReload}, true
	}
	return browserEvent{}, false
}

// liveHandler serves GET /live as text/event-stream for one subscriber.
//
// @created-by T016
// @modified-by T020
func liveHandler(h *hub) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		ch, unsub := h.Subscribe()
		defer unsub()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if err := rc.Flush(); err != nil {
			return
		}
		ka := h.opts.Clock.NewTimer(hubKeepAlive)
		defer func() { ka.Stop() }()
		for {
			var msg string
			rearm := false
			select {
			case <-r.Context().Done():
				return
			case <-h.ctx.Done():
				return
			case ev := <-ch:
				data, err := json.Marshal(ev)
				if err != nil {
					continue
				}
				msg = fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Name, data)
			case <-ka.C():
				msg, rearm = ": keep-alive\n\n", true
			}
			if _, err := fmt.Fprint(w, msg); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
			if rearm {
				ka = h.opts.Clock.NewTimer(hubKeepAlive)
			}
		}
	})
}
