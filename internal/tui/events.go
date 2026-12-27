package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Event stream handling (research R6, FR-040, FR-041).

// statusTickEvery is the period of the status tick: /status is read at most
// this often, and only while statusDirty is set.
//
// @created-by T012
// @spec FR-040
const statusTickEvery = 500 * time.Millisecond

// eventMsg carries one event read from the stream. stream is the stream that
// delivered it; Update drops the message when that stream is not the current
// one. A nil stream (tests, other sources) is always accepted.
//
// @created-by T011
// @modified-by review-phase-2
// @spec FR-040
type eventMsg struct {
	stream EventStream
	event  apiproto.Event
}

// streamOpenedMsg is the result of opening the event stream. err is set when
// the open (or the status read before a reopen) failed; stream is then nil.
// status is the Status that a reopen read first; it is nil when the stream was
// opened without a new Status.
//
// @created-by T011
// @modified-by T012
// @modified-by review-phase-2
// @modified-by review-phase-6
// @spec FR-040
type streamOpenedMsg struct {
	stream EventStream
	status *apiproto.Status
	err    error
}

// streamClosedMsg reports that the event channel closed; err is Stream.Err().
// stream is the stream that closed. Update ignores the message when it is not
// the current stream: the close of a replaced stream (closed by the model) is
// not a failure of the current one.
//
// @created-by T011
// @modified-by review-phase-2
// @spec FR-040
type streamClosedMsg struct {
	stream EventStream
	err    error
}

// statusTickMsg fires every 500 ms; the model calls Status when statusDirty.
//
// @created-by T011
// @spec FR-040
type statusTickMsg struct{}

// statusRefreshMsg is the answer of a status reload that a dirty tick started.
//
// @created-by T012
// @spec FR-040
type statusRefreshMsg struct {
	status apiproto.Status
	err    error
}

// reopenTickMsg fires when the wait before a stream reopen ends. n is the
// number of quick closes it answers; a tick with another n is ignored.
//
// @created-by review-phase-4
// @spec FR-040
type reopenTickMsg struct {
	n int
}

// streamHealthyAfter is how long a stream must live to count as healthy: a
// close after that time reopens at once and resets the reopen backoff.
//
// @created-by review-phase-4
const streamHealthyAfter = 5 * time.Second

// waitEvent returns a command that waits for the next event of the stream and
// returns it as eventMsg, or streamClosedMsg when the channel closes.
//
// @created-by T011
// @modified-by T012
// @modified-by review-phase-2
// @spec FR-040
func waitEvent(stream EventStream) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-stream.C()
		if !ok {
			return streamClosedMsg{stream: stream, err: stream.Err()}
		}
		return eventMsg{stream: stream, event: ev}
	}
}

// statusTick starts the next 500 ms status tick through the tick seam.
//
// @created-by T012
// @modified-by review-phase-4
// @spec FR-040
func (m Model) statusTick() tea.Cmd {
	return m.tick(statusTickEvery, statusTickMsg{})
}

// refreshStatusCmd reads /status once.
//
// @created-by T012
// @spec FR-040
func refreshStatusCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		st, err := b.Status(ctx)
		return statusRefreshMsg{status: st, err: err}
	}
}

// reopenCmd reads /status and then opens a new event stream. It runs after a
// stream ended with an error other than "daemon gone" (FR-040).
//
// @created-by T012
// @modified-by review-phase-2
// @modified-by review-phase-6
// @spec FR-040
func reopenCmd(b Backend) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		status, err := b.Status(ctx)
		if err != nil {
			return streamOpenedMsg{err: err}
		}
		st, err := b.Events(context.Background())
		return streamOpenedMsg{stream: st, status: &status, err: err}
	}
}

// sanitizeEvent returns the event with sanitize applied to the name and to
// every text value and key of its JSON data, so no handler sees a terminal
// control sequence. Data that is not valid JSON is dropped.
//
// @created-by T012
// @spec FR-040
func sanitizeEvent(ev apiproto.Event) apiproto.Event {
	ev.Name = sanitize(ev.Name)
	if len(ev.Data) == 0 {
		return ev
	}
	dec := json.NewDecoder(bytes.NewReader(ev.Data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		ev.Data = nil
		return ev
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(sanitizeJSON(v)); err != nil {
		ev.Data = nil
		return ev
	}
	ev.Data = json.RawMessage(bytes.TrimSpace(buf.Bytes()))
	return ev
}

// sanitizeJSON applies sanitize to every string and object key of a decoded
// JSON value.
//
// @created-by T012
func sanitizeJSON(v any) any {
	switch x := v.(type) {
	case string:
		return sanitize(x)
	case []any:
		for i := range x {
			x[i] = sanitizeJSON(x[i])
		}
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[sanitize(k)] = sanitizeJSON(val)
		}
		return out
	}
	return v
}

// dirtyEvent reports whether an event with this name changes the status.
//
// @created-by T012
// @spec FR-040
func dirtyEvent(name string) bool {
	switch name {
	case apiproto.EventDropped, apiproto.EventSegmentQueued,
		apiproto.EventCardCreated, apiproto.EventBudgetExhausted:
		return true
	}
	return strings.HasPrefix(name, "sync.") || strings.HasSuffix(name, ".warning")
}

// onEvent sanitizes an event, marks the status dirty when needed, dispatches
// it by name and re-arms the wait. Unknown names are ignored (FR-041).
//
// An event of a replaced stream is dropped, so only one wait runs on the
// current stream.
//
// @created-by T012
// @modified-by review-phase-2
// @spec FR-040 FR-041
// @modified-by review-phase-4
// @modified-by T028
// @modified-by review-phase-5
// @modified-by T031
func (m Model) onEvent(msg eventMsg) (tea.Model, tea.Cmd) {
	if msg.stream != nil && msg.stream != m.stream {
		return m, nil
	}
	m.reopens = 0 // a stream that delivers events is healthy
	ev := sanitizeEvent(msg.event)
	if dirtyEvent(ev.Name) {
		m.statusDirty = true
	}
	var reload tea.Cmd
	switch ev.Name {
	case apiproto.EventCardCreated:
		m.addEventProject(ev) // @modified-by T019: every screen, not only the feed
		m.onFeedCardCreated(ev)
	case apiproto.EventSyncStarted, apiproto.EventSyncFinished:
		m.onSyncEvent(ev) // @modified-by T031
	case apiproto.EventDropped:
		m.clearSyncing() // a lost sync.finished must not leave a source "syncing" (T031)
		// Lost events may include card.created: read the open feed again. Any
		// other screen reloads the feed when the user opens it (FR-040, R6).
		if m.screen == screenFeed && m.feed.seq > 0 {
			reload = m.reloadFeed()
		}
		// A lost card.created may hold a new project: read the list again (T019).
		reload = tea.Batch(reload, projectsCmd(m.backend))
	}
	if m.stream == nil {
		return m, reload
	}
	return m, tea.Batch(reload, m.wait(m.stream))
}

// addEventProject adds the project of a card.created event to the project list.
// The event is already sanitized. Data that cannot be read adds nothing.
//
// @created-by T019
// @spec FR-006 FR-007
func (m *Model) addEventProject(ev apiproto.Event) {
	var d cardCreatedData
	if err := json.Unmarshal(ev.Data, &d); err != nil {
		return
	}
	m.addProjects([]apiproto.ShortCard{{Project: d.Project}})
}

// onStreamOpened keeps the new stream, closes the old one and starts to wait
// for events. A failed open changes the connection state.
//
// @created-by T012
// @modified-by review-phase-2
// @spec FR-040
// @modified-by T023
// @modified-by T024
// @modified-by review-phase-4
// @modified-by review-phase-6
func (m Model) onStreamOpened(msg streamOpenedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	if msg.stream == nil {
		return m, nil
	}
	m.closeStream()
	m.stream, m.streamAt = msg.stream, m.now()
	if msg.status != nil {
		// @modified-by review-phase-6: apply the status the reopen read, and skip
		// the second read at the next tick.
		m.conn.addr = msg.status.API.Addr
		m.applyStatus(*msg.status)
		m.statusDirty = false
	}
	if m.conn.phase != phaseConnected {
		m.conn.phase, m.conn.errCode = phaseConnected, ""
		return m, tea.Batch(m.wait(m.stream), m.reconnected())
	}
	return m, m.wait(m.stream)
}

// onStreamClosed handles the end of the stream: a gone daemon means "not
// running"; any other reason reads the status and opens a new stream. A stream
// that lived less than streamHealthyAfter and delivered no event is reopened
// after retryInterval(n) for the n-th quick close in a row, so a daemon that
// closes every new stream at once is not hit in a tight loop (research R5). The
// close of a stream that is not the current one (the model replaced or closed
// it) is ignored.
//
// @created-by T012
// @modified-by review-phase-2
// @spec FR-040
// @modified-by T023
// @modified-by review-phase-4
// @modified-by T031
func (m Model) onStreamClosed(msg streamClosedMsg) (tea.Model, tea.Cmd) {
	if msg.stream != m.stream {
		return m, nil
	}
	m.closeStream()
	if errors.Is(msg.err, apiclient.ErrNotRunning) {
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	m.statusDirty = true // @modified-by T031: events may be lost; read the status at the next tick
	if m.now().Sub(m.streamAt) >= streamHealthyAfter {
		m.reopens = 0
		return m, reopenCmd(m.backend)
	}
	m.reopens++
	return m, m.tick(retryInterval(m.reopens), reopenTickMsg{n: m.reopens})
}

// onReopenTick reopens the stream when the tick answers the latest quick close
// and the model is still connected without a stream. Any other tick (an older
// close, a lost connection that reset the count, a stream that is already open)
// is ignored.
//
// @created-by review-phase-4
// @spec FR-040
func (m Model) onReopenTick(msg reopenTickMsg) (tea.Model, tea.Cmd) {
	if msg.n == 0 || msg.n != m.reopens || m.conn.phase != phaseConnected || m.stream != nil {
		return m, nil
	}
	return m, reopenCmd(m.backend)
}

// onStatusTick re-arms the tick and starts a status reload when dirty.
//
// @created-by T012
// @spec FR-040
// @modified-by review-phase-4
func (m Model) onStatusTick() (tea.Model, tea.Cmd) {
	if !m.statusDirty {
		return m, m.statusTick()
	}
	m.statusDirty = false
	return m, tea.Batch(refreshStatusCmd(m.backend), m.statusTick())
}

// onStatusRefresh applies a status reload. A failed reload changes the
// connection state like any other failed call.
//
// @created-by T012
// @spec FR-040
// @modified-by T023
// @modified-by T031
func (m Model) onStatusRefresh(msg statusRefreshMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	m.conn.addr = msg.status.API.Addr
	m.applyStatus(msg.status) // @modified-by T031
	return m, nil
}
