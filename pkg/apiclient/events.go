package apiclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// streamIdleTimeout is how long a stream may stay silent before the client
// treats it as broken: 45 s, which is 3 missed pings (contracts/client.md).
// It is a variable only so tests can shorten it.
//
// @created-by T027
// @spec FR-030
// @spec FR-043
var streamIdleTimeout = 45 * time.Second

// errStreamIdle is the reason of a stream that got no bytes for too long.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
var errStreamIdle = errors.New("event stream is idle: no data and no ping")

// errStreamClosed is the reason of a stream that the server ended.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
var errStreamClosed = errors.New("event stream closed by the server")

// maxFrameBytes limits one SSE line (1 MiB).
const maxFrameBytes = 1 << 20

// streamBuffer is the size of the event channel.
const streamBuffer = 16

// Stream is an open /events stream.
//
// @created-by T027
// @modified-by T034
// @spec FR-030
// @spec FR-043
type Stream struct {
	ch  chan apiproto.Event
	mu  sync.Mutex
	err error
}

// Events opens /events. The channel closes when ctx ends or the stream breaks;
// then Err() tells why. The client does not reconnect by itself.
//
// The stream is a long request: it does not use the 5 s timeout of normal calls,
// but it shares the transport of the client. Silence for streamIdleTimeout
// closes the stream.
//
// @created-by T027
// @modified-by T034
// @spec FR-030
// @spec FR-043
func (c *Client) Events(ctx context.Context) (*Stream, error) {
	sctx, cancel := context.WithCancel(ctx)

	u := url.URL{Scheme: "http", Host: c.ep.Addr, Path: "/events"}
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, u.String(), nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.ep.Token)
	req.Header.Set("Accept", "text/event-stream")

	// Same transport, no overall timeout.
	hc := *c.hc
	hc.Timeout = 0
	resp, err := hc.Do(req)
	if err != nil {
		cancel()
		return nil, transportError(err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		cancel()
		return nil, ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		_ = resp.Body.Close()
		cancel()
		return nil, decodeAPIError(resp.StatusCode, data)
	}

	s := &Stream{ch: make(chan apiproto.Event, streamBuffer)}
	go s.run(ctx, sctx, cancel, resp.Body)
	return s, nil
}

// C returns the channel of decoded events.
//
// @created-by T027
// @modified-by T034
// @spec FR-030
// @spec FR-043
func (s *Stream) C() <-chan apiproto.Event { return s.ch }

// Err tells why the channel closed. It is nil while the stream is open.
//
// @created-by T027
// @modified-by T034
// @spec FR-030
// @spec FR-043
func (s *Stream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// idleReader resets the idle timer whenever bytes arrive.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
type idleReader struct {
	r     io.Reader
	timer *time.Timer
	d     time.Duration
}

// Read reads from the body and resets the idle timer on any data.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
func (ir *idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.timer.Reset(ir.d)
	}
	return n, err
}

// pause stops the idle timer while the stream waits for the caller, not for
// the server. When the timer already fired, the stream context is cancelled and
// the send that follows ends on it.
//
// @created-by T034
// @spec FR-043
func (ir *idleReader) pause() { ir.timer.Stop() }

// resume starts the idle timer again after the caller took the event.
//
// @created-by T034
// @spec FR-043
func (ir *idleReader) resume() { ir.timer.Reset(ir.d) }

// run reads the body until it ends, sets the reason, and closes the channel.
// It is the only goroutine of the stream and ends on every exit path.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
func (s *Stream) run(parent, sctx context.Context, cancel context.CancelFunc, body io.ReadCloser) {
	var idle atomic.Bool
	d := streamIdleTimeout
	timer := time.AfterFunc(d, func() {
		idle.Store(true)
		cancel()
	})

	defer func() {
		timer.Stop()
		cancel()
		_ = body.Close()
		close(s.ch)
	}()

	scanErr := s.readFrames(sctx, &idleReader{r: body, timer: timer, d: d})

	var reason error
	switch {
	case parent.Err() != nil:
		reason = parent.Err()
	case idle.Load():
		reason = errStreamIdle
	case scanErr != nil && !errors.Is(scanErr, io.EOF):
		reason = fmt.Errorf("event stream broke: %w", scanErr)
	default:
		reason = errStreamClosed
	}
	s.mu.Lock()
	s.err = reason
	s.mu.Unlock()
}

// readFrames parses SSE frames from r and sends the events. It returns when r
// ends, fails, or ctx ends. The idle timer of r counts server silence only:
// when the channel is full, it stops while the send waits for the caller.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
func (s *Stream) readFrames(ctx context.Context, r *idleReader) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), maxFrameBytes)

	var id, name string
	var data []string
	reset := func() {
		id, name, data = "", "", nil
	}

	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if line == "" {
			ev, ok := buildEvent(id, name, data)
			reset()
			if !ok {
				continue
			}
			if err := s.send(ctx, r, ev); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue // comment, for example ": ping"
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			id = value
		case "event":
			name = value
		case "data":
			data = append(data, value)
		}
	}
	return sc.Err()
}

// send puts ev on the channel. With free space it does not wait. With a full
// channel it pauses the idle timer of r for the wait, so a slow caller is not
// taken for a silent server, and resumes it after the send. It returns the
// context error when ctx ends first.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
func (s *Stream) send(ctx context.Context, r *idleReader, ev apiproto.Event) error {
	select {
	case s.ch <- ev:
		return nil
	default:
	}
	r.pause()
	select {
	case s.ch <- ev:
		r.resume()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// buildEvent makes an Event from one frame. A frame without a name or without
// valid JSON data is skipped. The time comes from the "time" field of data.
//
// @created-by T034
// @spec FR-030
// @spec FR-043
func buildEvent(id, name string, data []string) (apiproto.Event, bool) {
	if name == "" || len(data) == 0 {
		return apiproto.Event{}, false
	}
	raw := json.RawMessage(strings.Join(data, "\n"))
	if !json.Valid(raw) {
		return apiproto.Event{}, false
	}
	ev := apiproto.Event{Name: name, Data: raw}
	if n, err := strconv.ParseUint(id, 10, 64); err == nil {
		ev.ID = n
	}
	var head struct {
		Time apiproto.Time `json:"time"`
	}
	if err := json.Unmarshal(raw, &head); err == nil {
		ev.Time = head.Time
	}
	return ev, true
}
