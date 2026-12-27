package tui

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the event stream plumbing (research R6, FR-040, FR-041).

// testEvent builds an event with a JSON data object.
//
// @created-by T011
func testEvent(id uint64, name, data string) apiproto.Event {
	return apiproto.Event{ID: id, Name: name, Data: json.RawMessage(data)}
}

// connectStream feeds a Status answer to the model, runs the commands that
// follow and feeds their messages back one by one. It returns the model and
// the wait command that the stream-opened step produced. The wait command is
// not run, so no goroutine is left on the stream.
//
// @created-by T011
func connectStream(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(statusMsg{status: apiproto.Status{}})
	m = next.(Model)
	var wait tea.Cmd
	for _, msg := range runCmd(cmd) {
		next, c := m.Update(msg)
		m = next.(Model)
		if c != nil {
			wait = c
		}
	}
	return m, wait
}

// runWait runs a wait command and returns the single message it produced.
//
// @created-by T011
func runWait(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no wait command")
	}
	msgs := runCmd(cmd)
	if len(msgs) != 1 {
		t.Fatalf("wait command produced %d messages, want 1: %v", len(msgs), msgs)
	}
	return msgs[0]
}

func TestStreamConnectHoldsOneStreamAndWait(t *testing.T) {
	fb := newFakeBackend()
	m, wait := connectStream(t, newTestModel(t, fb))
	if m.stream != EventStream(fb.Stream) {
		t.Fatalf("model stream = %v, want the fake stream", m.stream)
	}
	if n := len(fb.CallsOf("Events")); n != 1 {
		t.Fatalf("Events calls = %d, want 1", n)
	}
	if wait == nil {
		t.Fatal("opening the stream returned no wait command")
	}
}

func TestStreamEventsArriveAndWaitIsRearmed(t *testing.T) {
	fb := newFakeBackend()
	m, wait := connectStream(t, newTestModel(t, fb))
	fb.Stream.Send(testEvent(1, apiproto.EventHello, `{}`))
	fb.Stream.Send(testEvent(2, apiproto.EventSyncStarted, `{"source":"claude"}`))

	for _, id := range []uint64{1, 2} {
		msg := runWait(t, wait)
		em, ok := msg.(eventMsg)
		if !ok || em.event.ID != id {
			t.Fatalf("message = %#v, want eventMsg with id %d", msg, id)
		}
		next, cmd := m.Update(msg)
		m, wait = next.(Model), cmd
		if wait == nil {
			t.Fatalf("wait was not re-armed after event %d", id)
		}
	}
}

func TestStreamWaitEventReturnsEventThenClosed(t *testing.T) {
	s := newFakeStream()
	s.Send(testEvent(7, apiproto.EventCardCreated, `{}`))
	em, ok := runWait(t, waitEvent(s)).(eventMsg)
	if !ok || em.event.ID != 7 || em.event.Name != apiproto.EventCardCreated {
		t.Fatalf("event message = %#v", em)
	}
	boom := errors.New("boom")
	s.End(boom)
	cm, ok := runWait(t, waitEvent(s)).(streamClosedMsg)
	if !ok || !errors.Is(cm.err, boom) {
		t.Fatalf("closed message = %#v, want streamClosedMsg with err boom", cm)
	}
}

func TestStreamUnknownEventNameAndFieldsAreIgnored(t *testing.T) {
	fb := newFakeBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	before := m.conn
	events := []apiproto.Event{
		testEvent(1, "future.thing", `{"x":1}`),
		testEvent(2, "", `null`),
		testEvent(3, apiproto.EventSyncStarted, `{"source":"claude","unknown_field":[1,2,3]}`),
	}
	for _, ev := range events {
		next, cmd := m.Update(eventMsg{event: ev})
		m = next.(Model)
		if cmd == nil {
			t.Fatalf("event %q: wait was not re-armed", ev.Name)
		}
		if m.conn != before {
			t.Fatalf("event %q changed the connection: %+v", ev.Name, m.conn)
		}
	}
	// Only the last event, a known name with an extra field, marks the status.
	m2, _ := connectStream(t, newTestModel(t, newFakeBackend()))
	for _, ev := range events[:2] {
		next, _ := m2.Update(eventMsg{event: ev})
		m2 = next.(Model)
	}
	if m2.statusDirty {
		t.Fatal("an unknown event name set statusDirty")
	}
	next, _ := m2.Update(eventMsg{event: events[2]})
	if !next.(Model).statusDirty {
		t.Fatal("a known event with an unknown field did not set statusDirty")
	}
}

func TestStreamEventsThatChangeStatusSetDirty(t *testing.T) {
	names := []string{
		apiproto.EventDropped,
		apiproto.EventSyncStarted,
		apiproto.EventSyncFinished,
		apiproto.EventSegmentQueued,
		apiproto.EventBudgetExhausted,
		apiproto.EventFormatWarning,
		apiproto.EventRetentionWarning,
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			m, _ := connectStream(t, newTestModel(t, newFakeBackend()))
			next, _ := m.Update(eventMsg{event: testEvent(1, name, `{}`)})
			if !next.(Model).statusDirty {
				t.Fatalf("%s did not set statusDirty", name)
			}
		})
	}
}

func TestStreamStatusTickCallsStatusOnlyWhenDirty(t *testing.T) {
	fb := newFakeBackend()
	m, _ := connectStream(t, newTestModel(t, fb))

	_, cmd := m.Update(statusTickMsg{})
	runCmd(cmd)
	if n := len(fb.CallsOf("Status")); n != 0 {
		t.Fatalf("clean tick called Status %d times, want 0", n)
	}

	m.statusDirty = true
	next, cmd := m.Update(statusTickMsg{})
	runCmd(cmd)
	if n := len(fb.CallsOf("Status")); n != 1 {
		t.Fatalf("dirty tick called Status %d times, want 1", n)
	}
	if next.(Model).statusDirty {
		t.Fatal("statusDirty was not cleared when the Status call started")
	}
}

func TestStreamEndNotRunningSetsPhase(t *testing.T) {
	fb := newFakeBackend()
	m, wait := connectStream(t, newTestModel(t, fb))
	fb.Stream.End(apiclient.ErrNotRunning)

	msg := runWait(t, wait)
	if _, ok := msg.(streamClosedMsg); !ok {
		t.Fatalf("message = %#v, want streamClosedMsg", msg)
	}
	next, _ := m.Update(msg)
	m = next.(Model)
	if m.conn.phase != phaseNotRunning {
		t.Fatalf("phase = %v, want phaseNotRunning", m.conn.phase)
	}
	if m.stream != nil {
		t.Fatal("the model still holds the ended stream")
	}
}

// @modified-by review-phase-4
func TestStreamEndWithOtherErrorReadsStatusAndReopens(t *testing.T) {
	fb := newFakeBackend()
	m, wait := connectStream(t, newTestModel(t, fb))
	first, second := fb.Stream, newFakeStream()
	fb.Stream = second // the next Events call returns this stream
	first.End(errors.New("connection reset"))
	// The stream lived long enough, so it is reopened at once (a quick close is
	// reopened after a delay; see review_phase4_test.go).
	m.now = func() time.Time { return testNow.Add(streamHealthyAfter) }

	msg := runWait(t, wait)
	m, _ = send(m, msg)

	if n := len(fb.CallsOf("Status")); n != 1 {
		t.Fatalf("Status calls = %d, want 1", n)
	}
	if n := len(fb.CallsOf("Events")); n != 2 {
		t.Fatalf("Events calls = %d, want 2 (connect and reopen)", n)
	}
	if m.conn.phase != phaseConnected {
		t.Fatalf("phase = %v, want phaseConnected", m.conn.phase)
	}
	if m.stream != EventStream(second) {
		t.Fatalf("model stream = %v, want the new stream", m.stream)
	}
	second.Close() // release the wait that send skipped
}

func TestStreamAtMostOneOpenStream(t *testing.T) {
	fb := newFakeBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	first := fb.Stream
	second := newFakeStream()

	next, cmd := m.Update(streamOpenedMsg{stream: second})
	m = next.(Model)
	if !first.Closed() {
		t.Fatal("the old stream was not closed when a new one opened")
	}
	if m.stream != EventStream(second) {
		t.Fatalf("model stream = %v, want the second stream", m.stream)
	}
	if cmd == nil {
		t.Fatal("the new stream has no wait command")
	}
	if second.Closed() {
		t.Fatal("the new stream was closed")
	}
}

// TestStreamLateCloseOfReplacedStreamIsIgnored feeds the close message of a
// replaced stream back into Update. It must not close the current stream or
// start a reopen (review phase 2, FR-040).
//
// @created-by review-phase-2
// @spec FR-040
func TestStreamLateCloseOfReplacedStreamIsIgnored(t *testing.T) {
	fb := newFakeBackend()
	m, oldWait := connectStream(t, newTestModel(t, fb))
	first := fb.Stream
	second := newFakeStream()

	next, newWait := m.Update(streamOpenedMsg{stream: second})
	m = next.(Model)
	if newWait == nil {
		t.Fatal("the new stream has no wait command")
	}
	statusBefore, eventsBefore := len(fb.CallsOf("Status")), len(fb.CallsOf("Events"))

	// The old stream was closed by the swap, so its pending wait returns at once.
	late := runWait(t, oldWait)
	if _, ok := late.(streamClosedMsg); !ok {
		t.Fatalf("message = %#v, want streamClosedMsg of the old stream", late)
	}
	next, cmd := m.Update(late)
	m = next.(Model)
	if cmd != nil {
		runCmd(cmd)
	}

	if second.Closed() {
		t.Fatal("the late close message of the old stream closed the current stream")
	}
	if m.stream != EventStream(second) {
		t.Fatalf("model stream = %v, want the second stream", m.stream)
	}
	if !first.Closed() {
		t.Fatal("the old stream is not closed")
	}
	if n := len(fb.CallsOf("Status")); n != statusBefore {
		t.Fatalf("Status calls = %d, want %d (no reopen)", n, statusBefore)
	}
	if n := len(fb.CallsOf("Events")); n != eventsBefore {
		t.Fatalf("Events calls = %d, want %d (no reopen)", n, eventsBefore)
	}
	if m.conn.phase != phaseConnected {
		t.Fatalf("phase = %v, want phaseConnected", m.conn.phase)
	}
	second.Close()
}

// TestStreamLateEventOfReplacedStreamIsIgnored checks that an event that comes
// from a replaced stream does not add a second wait on the current stream.
//
// @created-by review-phase-2
// @spec FR-040
func TestStreamLateEventOfReplacedStreamIsIgnored(t *testing.T) {
	fb := newFakeBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	first := fb.Stream
	next, _ := m.Update(streamOpenedMsg{stream: newFakeStream()})
	m = next.(Model)

	next, cmd := m.Update(eventMsg{stream: first, event: testEvent(1, apiproto.EventCardCreated, `{}`)})
	if cmd != nil {
		t.Fatal("an event of a replaced stream re-armed a wait")
	}
	if next.(Model).statusDirty {
		t.Fatal("an event of a replaced stream marked the status dirty")
	}
}

// TestStreamFailedCallClosesStreamAndKeepsAddress checks that a failed call
// that leaves the connected phase closes the stream, and that a later stream
// open shows the address of the last good Status.
//
// @created-by review-phase-2
// @spec FR-040
func TestStreamFailedCallClosesStreamAndKeepsAddress(t *testing.T) {
	cases := map[string]tea.Msg{
		"status refresh": statusRefreshMsg{err: apiclient.ErrNotRunning},
		"projects":       projectsMsg{err: apiclient.ErrNotRunning},
	}
	for name, failure := range cases {
		t.Run(name, func(t *testing.T) {
			fb := newFakeBackend()
			m, _ := connectStream(t, newTestModel(t, fb))
			first := fb.Stream
			good := apiproto.Status{API: apiproto.APIStatus{Addr: testAddr}}
			next, _ := m.Update(statusRefreshMsg{status: good})
			m = next.(Model)
			if m.conn.addr != testAddr {
				t.Fatalf("addr = %q, want %q", m.conn.addr, testAddr)
			}

			next, _ = m.Update(failure)
			m = next.(Model)
			if m.conn.phase != phaseNotRunning {
				t.Fatalf("phase = %v, want phaseNotRunning", m.conn.phase)
			}
			if !first.Closed() || m.stream != nil {
				t.Fatal("the stream stayed open after the phase left connected")
			}

			second := newFakeStream()
			next, _ = m.Update(streamOpenedMsg{stream: second})
			m = next.(Model)
			if m.conn.phase != phaseConnected || m.conn.addr != testAddr {
				t.Fatalf("conn = %+v, want connected with address %q", m.conn, testAddr)
			}
			second.Close()
		})
	}
}

// TestStreamReopenTakesAddressFromLatestStatus checks that the Status call
// before a reopen supplies the address that the header shows.
//
// @created-by review-phase-2
// @spec FR-040
func TestStreamReopenTakesAddressFromLatestStatus(t *testing.T) {
	fb := newFakeBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	next, _ := m.Update(statusRefreshMsg{err: apiclient.ErrNotRunning})
	m = next.(Model)

	second := newFakeStream()
	next, _ = m.Update(streamOpenedMsg{stream: second, status: &apiproto.Status{API: apiproto.APIStatus{Addr: "127.0.0.1:9"}}})
	m = next.(Model)
	if m.conn.phase != phaseConnected || m.conn.addr != "127.0.0.1:9" {
		t.Fatalf("conn = %+v, want connected with address 127.0.0.1:9", m.conn)
	}
	second.Close()
}

func TestStreamQuitClosesStream(t *testing.T) {
	fb := newFakeBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	if m.stream == nil {
		t.Fatal("no stream to close")
	}
	next, _ := m.Update(key("ctrl+c"))
	if !fb.Stream.Closed() {
		t.Fatal("quit did not close the stream")
	}
	if next.(Model).stream != nil {
		t.Fatal("the model still holds the stream after quit")
	}
}

func TestStreamEventTextIsSanitized(t *testing.T) {
	data := `{"title":"a\u001b[31mred\u001b[0m b\u0007","tags":["x\u001b]0;bad\u0007y"],"n":42,"<k>":"<v>"}`
	ev := sanitizeEvent(testEvent(1, "card.created\u001b[2J", data))
	if ev.Name != "card.created" {
		t.Fatalf("name = %q, want card.created", ev.Name)
	}
	var got struct {
		Title string          `json:"title"`
		Tags  []string        `json:"tags"`
		N     json.RawMessage `json:"n"`
		K     string          `json:"<k>"`
	}
	if err := json.Unmarshal(ev.Data, &got); err != nil {
		t.Fatalf("sanitized data is not JSON: %v: %s", err, ev.Data)
	}
	if got.Title != "ared b" || len(got.Tags) != 1 || got.Tags[0] != "xy" {
		t.Fatalf("sanitized data = %+v", got)
	}
	if string(got.N) != "42" || got.K != "<v>" {
		t.Fatalf("numbers or keys changed: %s", ev.Data)
	}
	if bad := sanitizeEvent(testEvent(2, "x", `{not json`)); bad.Data != nil {
		t.Fatalf("invalid data kept: %s", bad.Data)
	}
}

func TestStreamTickLoopStartsOnce(t *testing.T) {
	m := newTestModel(t, newFakeBackend())
	next, cmd := m.Update(statusMsg{status: apiproto.Status{}})
	if !next.(Model).tickOn || cmd == nil {
		t.Fatal("first connect did not start the tick loop")
	}
	m = next.(Model)
	m.conn = connState{phase: phaseNotRunning}
	next, _ = m.Update(statusMsg{status: apiproto.Status{}})
	if !next.(Model).tickOn {
		t.Fatal("tickOn was cleared by a reconnect")
	}
}

// TestStreamCardCreatedAddsProjectOnSearchScreen checks that a card.created
// event of a new project adds it to the project list while the feed was never
// opened (US3 scenario 2, FR-007).
//
// @created-by T018
// @spec FR-007
func TestStreamCardCreatedAddsProjectOnSearchScreen(t *testing.T) {
	fb := runningBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	if m.screen != screenSearch || m.feed.seq != 0 {
		t.Fatalf("setup: screen = %v, feed seq = %d; want the search screen and a feed never opened", m.screen, m.feed.seq)
	}

	next, _ := m.Update(eventMsg{stream: fb.Stream, event: testEvent(1, apiproto.EventCardCreated,
		`{"card_id":9,"title":"New","project":"newproj","type":"note"}`)})
	m = next.(Model)

	want := []string{"alpha", "newproj", "zeta"}
	if !reflect.DeepEqual(m.projects, want) {
		t.Fatalf("projects = %v, want %v", m.projects, want)
	}
	m, _ = send(focusList(m), key("p"))
	if m.search.picker == nil || !reflect.DeepEqual(m.search.picker.options, append([]string{"all projects"}, want...)) {
		t.Fatalf("picker = %+v, want all projects and %v", m.search.picker, want)
	}
}

// TestStreamDroppedStartsProjectsCall checks that a dropped event starts the
// Projects call again, on every screen (research R6).
//
// @created-by T018
// @spec FR-007
func TestStreamDroppedStartsProjectsCall(t *testing.T) {
	fb := runningBackend()
	m, _ := connectStream(t, newTestModel(t, fb))
	before := fb.ProjectsCalls()

	_, cmd := m.Update(eventMsg{stream: fb.Stream, event: testEvent(2, apiproto.EventDropped, `{}`)})
	var got []tea.Msg
	got = append(got, runCmd(cmd)...)

	if n := fb.ProjectsCalls() - before; n != 1 {
		t.Fatalf("Projects calls after dropped = %d, want 1", n)
	}
	found := false
	for _, msg := range got {
		if _, ok := msg.(projectsMsg); ok {
			found = true
		}
	}
	if !found {
		t.Fatalf("messages = %#v, want a projectsMsg", got)
	}
}
