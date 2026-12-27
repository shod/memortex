package tray

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// clock is the time source of the connection loop. fakeClock in tests and a
// real clock in production both satisfy it.
//
// @created-by T013
// @spec FR-004
type clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// connLoop keeps the daemon connection alive (research R16, data-model Conn).
// It sends ConnChanged, StatusRead and EventIn values to out.
//
// Contract (tests in conn_test.go):
//   - start: ConnChanged{connecting}; Status ok -> ConnChanged{connected}, one Events call.
//   - ErrNotRunning -> not_running; wait min(1s*2^attempt, 15s); Rediscover before each retry.
//   - ErrUnauthorized -> Rediscover and one more try at once; still refused -> refused.
//   - stream end or a dropped event -> read Status again; at most one open stream.
//   - Stop cancels everything and returns within 1 s.
//
// @created-by T013
// @modified-by T017
// @spec FR-004, FR-005, FR-006
type connLoop struct {
	api   DaemonAPI
	clock clock
	out   chan<- Input

	mu      sync.Mutex
	stopped bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// Retry delays: 1 s, doubled for every failed attempt, at most 15 s (R16).
const (
	connBaseDelay = time.Second
	connMaxDelay  = 15 * time.Second
)

// newConnLoop builds a loop. It does nothing until Run.
//
// @created-by T013
func newConnLoop(api DaemonAPI, clk clock, out chan<- Input) *connLoop {
	return &connLoop{api: api, clock: clk, out: out}
}

// connDelay returns the wait that follows the failed attempt (0-based).
//
// @created-by T017
// @spec FR-005
func connDelay(attempt int) time.Duration {
	if attempt >= 4 {
		return connMaxDelay
	}
	return min(connBaseDelay<<attempt, connMaxDelay)
}

// Run drives the connection until ctx is canceled or Stop is called.
//
// @created-by T013
// @modified-by T017
func (l *connLoop) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	defer close(done)

	l.mu.Lock()
	if l.stopped {
		l.mu.Unlock()
		return
	}
	l.cancel, l.done = cancel, done
	l.mu.Unlock()

	l.run(ctx)
}

// Stop cancels the loop and waits until Run returns. It is safe to call when
// Run has not started, and more than once.
//
// @created-by T013
// @modified-by T017
func (l *connLoop) Stop() {
	l.mu.Lock()
	l.stopped = true
	cancel, done := l.cancel, l.done
	l.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// run is the loop body: connect, follow the stream, retry after a failure.
func (l *connLoop) run(ctx context.Context) {
	if !l.send(ctx, ConnChanged{Conn: Conn{Phase: ConnConnecting}}) {
		return
	}
	attempt := 0
	for ctx.Err() == nil {
		err := l.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			// The stream ended: read the status again at once.
			attempt = 0
			continue
		}
		delay := connDelay(attempt)
		phase := ConnNotRunning
		if errors.Is(err, apiclient.ErrUnauthorized) {
			phase = ConnRefused
		}
		c := Conn{Phase: phase, NextRetry: l.clock.Now().Add(delay), Attempt: attempt, LastError: err.Error()}
		if !l.send(ctx, ConnChanged{Conn: c}) {
			return
		}
		select {
		case <-l.clock.After(delay):
		case <-ctx.Done():
			return
		}
		// The real adapter has no client until Rediscover finds the daemon.
		_ = l.api.Rediscover()
		attempt++
	}
}

// session reads the status, opens one stream and forwards its events. It
// returns nil when the stream ended, or the error that broke the connection.
func (l *connLoop) session(ctx context.Context) error {
	if err := l.readStatus(ctx, true); err != nil {
		return err
	}
	if !l.send(ctx, ConnChanged{Conn: Conn{Phase: ConnConnected}}) {
		return ctx.Err()
	}
	sctx, cancel := context.WithCancel(ctx)
	defer cancel() // closes the stream on every way out
	stream, err := l.api.Events(sctx)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-stream.C():
			if !ok {
				return nil
			}
			if !l.send(ctx, EventIn{Event: ev}) {
				return ctx.Err()
			}
			if ev.Name == apiproto.EventDropped {
				// Events were lost: the stream stays, the status is read again.
				if err := l.readStatus(ctx, true); err != nil {
					return err
				}
			}
		}
	}
}

// readStatus reads GET /status and sends StatusRead. After a 401 it runs
// Rediscover and tries once more at once when retryAuth is set.
func (l *connLoop) readStatus(ctx context.Context, retryAuth bool) error {
	st, err := l.api.Status(ctx)
	if err != nil && retryAuth && errors.Is(err, apiclient.ErrUnauthorized) {
		_ = l.api.Rediscover()
		return l.readStatus(ctx, false)
	}
	if err != nil {
		return err
	}
	if !l.send(ctx, StatusRead{Status: st, Now: l.clock.Now()}) {
		return ctx.Err()
	}
	return nil
}

// send delivers one input. It returns false when ctx ended first.
func (l *connLoop) send(ctx context.Context, in Input) bool {
	select {
	case l.out <- in:
		return true
	case <-ctx.Done():
		return false
	}
}
