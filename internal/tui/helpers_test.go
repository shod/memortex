package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// Test helpers for the TUI model (research R2): a fake Backend, a fake event
// stream and small drivers that run Update and its commands without a terminal.

// call is one recorded Backend call.
//
// @created-by T008
type call struct {
	Method string
	Params any // SearchParams, CardParams or the card id; nil otherwise
	Ctx    context.Context
}

// fakeBackend implements Backend. It records every call with its parameters and
// answers through scripted functions; an unset function returns a zero value
// and a nil error. It is safe for concurrent use, as tea.Cmd goroutines may
// call it in parallel.
//
// @created-by T008
type fakeBackend struct {
	mu    sync.Mutex
	calls []call

	OnRediscover func() error
	OnStatus     func(ctx context.Context) (apiproto.Status, error)
	OnSearch     func(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error)
	OnCards      func(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error)
	OnCard       func(ctx context.Context, id int64) (apiproto.FullCard, error)
	// ProjectsList and ProjectsErr are the answer of Projects; the error wins
	// when it is set.
	//
	// @created-by T012
	ProjectsList apiproto.ProjectList
	ProjectsErr  error
	// OnEvents overrides the default, which hands out Stream or returns EventsErr.
	OnEvents func(ctx context.Context) (EventStream, error)

	// Stream is what Events returns by default; EventsErr is returned instead
	// when it is set.
	Stream    *fakeStream
	EventsErr error

	// token is a secret the fake knows but never returns or records.
	token string

	rediscovers   int
	projectsCalls int // @created-by T012
}

// newFakeBackend returns a fake with an open stream and a test token. The
// token comes from testToken (backend_test.go), which builds it at run time.
//
// @created-by T008
func newFakeBackend() *fakeBackend {
	return &fakeBackend{Stream: newFakeStream(), token: testToken(900)}
}

func (f *fakeBackend) record(ctx context.Context, method string, params any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{Method: method, Params: params, Ctx: ctx})
}

// Calls returns a copy of the recorded calls.
//
// @created-by T008
func (f *fakeBackend) Calls() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

// CallsOf returns the recorded calls of one method.
//
// @created-by T008
func (f *fakeBackend) CallsOf(method string) []call {
	var out []call
	for _, c := range f.Calls() {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// Rediscovers returns how many times Rediscover was called.
//
// @created-by T008
func (f *fakeBackend) Rediscovers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rediscovers
}

// Token returns the secret of the fake, so a test can check that it never
// shows up in a view or an error text.
//
// @created-by T008
func (f *fakeBackend) Token() string { return f.token }

// Rediscover counts the call and runs OnRediscover.
//
// @created-by T008
func (f *fakeBackend) Rediscover() error {
	f.mu.Lock()
	f.rediscovers++
	f.calls = append(f.calls, call{Method: "Rediscover"})
	fn := f.OnRediscover
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

// Status records the call and runs OnStatus.
//
// @created-by T008
func (f *fakeBackend) Status(ctx context.Context) (apiproto.Status, error) {
	f.record(ctx, "Status", nil)
	if f.OnStatus == nil {
		return apiproto.Status{}, nil
	}
	return f.OnStatus(ctx)
}

// Search records the call and runs OnSearch.
//
// @created-by T008
func (f *fakeBackend) Search(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
	f.record(ctx, "Search", p)
	if f.OnSearch == nil {
		return apiproto.SearchAnswer{}, nil
	}
	return f.OnSearch(ctx, p)
}

// Cards records the call and runs OnCards.
//
// @created-by T008
func (f *fakeBackend) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	f.record(ctx, "Cards", p)
	if f.OnCards == nil {
		return apiproto.CardPage{}, nil
	}
	return f.OnCards(ctx, p)
}

// Projects records and counts the call, then returns ProjectsErr or ProjectsList.
//
// @created-by T012
// @spec FR-004, FR-010
func (f *fakeBackend) Projects(ctx context.Context) (apiproto.ProjectList, error) {
	f.record(ctx, "Projects", nil)
	f.mu.Lock()
	f.projectsCalls++
	list, err := f.ProjectsList, f.ProjectsErr
	f.mu.Unlock()
	if err != nil {
		return apiproto.ProjectList{}, err
	}
	return list, nil
}

// ProjectsCalls returns how many times Projects was called.
//
// @created-by T012
// @spec FR-004, FR-010
func (f *fakeBackend) ProjectsCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.projectsCalls
}

// Card records the call and runs OnCard.
//
// @created-by T008
func (f *fakeBackend) Card(ctx context.Context, id int64) (apiproto.FullCard, error) {
	f.record(ctx, "Card", id)
	if f.OnCard == nil {
		return apiproto.FullCard{}, nil
	}
	return f.OnCard(ctx, id)
}

// Events records the call and returns the scripted stream or error.
//
// @created-by T008
func (f *fakeBackend) Events(ctx context.Context) (EventStream, error) {
	f.record(ctx, "Events", nil)
	if f.OnEvents != nil {
		return f.OnEvents(ctx)
	}
	if f.EventsErr != nil {
		return nil, f.EventsErr
	}
	return f.Stream, nil
}

// Paths returns fixed paths. It never returns the token.
//
// @created-by T008
func (f *fakeBackend) Paths() (runInfo, token string) {
	return "/data/run.json", "/config/api.token"
}

// fakeStream is a controllable EventStream.
//
// @created-by T008
type fakeStream struct {
	ch chan apiproto.Event

	mu     sync.Mutex
	err    error
	closed bool
	ended  bool
}

// newFakeStream returns an open stream with room for 64 events.
//
// @created-by T008
func newFakeStream() *fakeStream {
	return &fakeStream{ch: make(chan apiproto.Event, 64)}
}

// Send puts an event on the stream. It panics when the stream has ended, which
// is a bug in the test.
//
// @created-by T008
func (s *fakeStream) Send(ev apiproto.Event) {
	s.mu.Lock()
	ended := s.ended
	s.mu.Unlock()
	if ended {
		panic("fakeStream.Send after End or Close")
	}
	s.ch <- ev
}

// End ends the stream with a reason: the channel closes and Err returns err.
// A second End or Close does nothing.
//
// @created-by T008
func (s *fakeStream) End(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	s.ended, s.err = true, err
	close(s.ch)
}

// C returns the event channel.
//
// @created-by T008
func (s *fakeStream) C() <-chan apiproto.Event { return s.ch }

// Err returns why the stream ended.
//
// @created-by T008
func (s *fakeStream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close closes the stream without an error, as the model does on quit.
//
// @created-by T008
func (s *fakeStream) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.End(nil)
}

// Closed reports whether Close was called.
//
// @created-by T008
func (s *fakeStream) Closed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// blockedAfter is the longest runCmd waits for one command. Every timer of the
// model goes through the tick seam and every wait on the event stream through
// the wait seam (newTestModel), so no command blocks on purpose. The limit only
// ends a command that hangs by mistake; it is large enough for a slow runner,
// with -race or GOMAXPROCS=1, so a late goroutine never drops a message.
const blockedAfter = 2 * time.Second

var cmdSliceType = reflect.TypeOf([]tea.Cmd(nil))

// pendingWait is what the test wait returns when the stream has nothing queued:
// the real wait would block. runCmd drops it, so a pending wait costs no time.
//
// @created-by review-phase-4
type pendingWait struct{}

// testWait is the wait seam of the test model. It reads the stream like
// waitEvent, but returns pendingWait at once when no event is queued and the
// stream is open.
//
// @created-by review-phase-4
func testWait(stream EventStream) tea.Cmd {
	return func() tea.Msg {
		select {
		case ev, ok := <-stream.C():
			if !ok {
				return streamClosedMsg{stream: stream, err: stream.Err()}
			}
			return eventMsg{stream: stream, event: ev}
		default:
			return pendingWait{}
		}
	}
}

// runCmd runs a command and returns the messages it produced. It flattens
// tea.BatchMsg and sequence messages (in order) and drops pendingWait. A nil
// command, such as a tick from the test seam, produces nothing.
//
// @created-by T008
// @modified-by review-phase-4
func runCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(blockedAfter):
		panic("runCmd: a command did not return in " + blockedAfter.String() +
			"; a timer or wait bypasses the tick and wait seams")
	}
	if msg == nil {
		return nil
	}
	if _, ok := msg.(pendingWait); ok {
		return nil
	}
	if cmds, ok := asCmds(msg); ok {
		var out []tea.Msg
		for _, c := range cmds {
			out = append(out, runCmd(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// asCmds returns the commands inside a tea.BatchMsg or a sequence message. The
// sequence type is unexported in Bubble Tea, so it is found by its shape.
func asCmds(msg tea.Msg) ([]tea.Cmd, bool) {
	if b, ok := msg.(tea.BatchMsg); ok {
		return b, true
	}
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.Slice && v.Type().ConvertibleTo(cmdSliceType) {
		return v.Convert(cmdSliceType).Interface().([]tea.Cmd), true
	}
	return nil, false
}

// testNow is the fixed clock of the tests (research R9).
var testNow = time.Date(2026, 11, 8, 12, 0, 0, 0, time.FixedZone("", 3600))

// maxSendSteps stops a message loop that never ends.
const maxSendSteps = 1000

// testLocation loads Europe/Warsaw, with a fixed CET zone when the tz database
// is missing (for example on a Windows runner).
//
// @created-by T008
func testLocation() *time.Location {
	if loc, err := time.LoadLocation("Europe/Warsaw"); err == nil {
		return loc
	}
	return time.FixedZone("CET", 3600)
}

// newTestModel builds the root model with the fake backend, a fixed clock
// (2026-11-08T12:00:00+01:00), the Warsaw location and a 100x30 window. The tick
// and wait seams are replaced, so no timer runs and no wait blocks.
//
// @created-by T008
// @modified-by review-phase-4
func newTestModel(t testing.TB, fb *fakeBackend) Model {
	t.Helper()
	m := newModel(fb, func() time.Time { return testNow }, testLocation())
	m.tick = (&tickRecorder{}).tick // no real timer in any test
	m.wait = testWait
	// The text field blinks its cursor with a timer of its own, outside the
	// tick seam. The tests turn the blink off, so no command waits for it.
	st := m.search.input.Styles()
	st.Cursor.Blink = false
	m.search.input.SetStyles(st)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return next.(Model)
}

// key builds a key press from its name: a printable text such as "a" or "+",
// or one of "enter", "esc", "tab", "shift+tab", "backspace", "space", "up",
// "down", "left", "right", "pgup", "pgdown", "home", "end", or "ctrl+x" and
// "alt+x" for a letter x.
//
// @created-by T008
func key(s string) tea.KeyPressMsg {
	named := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
		"backspace": tea.KeyBackspace, "up": tea.KeyUp, "down": tea.KeyDown,
		"left": tea.KeyLeft, "right": tea.KeyRight, "pgup": tea.KeyPgUp,
		"pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
	}
	switch {
	case s == "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case s == "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case strings.HasPrefix(s, "ctrl+") && len([]rune(s)) == len("ctrl+")+1:
		return tea.KeyPressMsg{Code: []rune(s)[len("ctrl+")], Mod: tea.ModCtrl}
	case strings.HasPrefix(s, "alt+") && len([]rune(s)) == len("alt+")+1:
		return tea.KeyPressMsg{Code: []rune(s)[len("alt+")], Mod: tea.ModAlt}
	}
	if code, ok := named[s]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	r := []rune(s)
	if len(r) == 0 {
		panic("key: empty key name")
	}
	return tea.KeyPressMsg{Code: r[0], Text: s}
}

// send feeds msgs to Update one by one. It runs the returned commands with
// runCmd and feeds their messages back, until no message is left. It returns
// the final model and every message that commands produced, in order.
//
// @created-by T008
func send(m Model, msgs ...tea.Msg) (Model, []tea.Msg) {
	var produced []tea.Msg
	queue := append([]tea.Msg(nil), msgs...)
	for steps := 0; len(queue) > 0; steps++ {
		if steps >= maxSendSteps {
			panic("send: too many messages; the model loops")
		}
		msg := queue[0]
		queue = queue[1:]
		next, cmd := m.Update(msg)
		m = next.(Model)
		out := runCmd(cmd)
		produced = append(produced, out...)
		queue = append(queue, out...)
	}
	return m, produced
}

type pingMsg struct{ n int }

func TestRunCmdFlattensBatchAndSequence(t *testing.T) {
	ping := func(n int) tea.Cmd { return func() tea.Msg { return pingMsg{n} } }
	cmd := tea.Batch(
		ping(1),
		nil,
		tea.Sequence(ping(2), ping(3)),
		tea.Batch(ping(4), ping(5)),
	)
	got := runCmd(cmd)
	want := []tea.Msg{pingMsg{1}, pingMsg{2}, pingMsg{3}, pingMsg{4}, pingMsg{5}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("runCmd = %v, want %v", got, want)
	}
	if got := runCmd(nil); got != nil {
		t.Fatalf("runCmd(nil) = %v, want nil", got)
	}
}

func TestFakeStreamSendEnd(t *testing.T) {
	s := newFakeStream()
	s.Send(apiproto.Event{ID: 1, Name: apiproto.EventDropped})
	s.End(errors.New("gone"))
	s.End(errors.New("ignored"))
	ev, ok := <-s.C()
	if !ok || ev.ID != 1 {
		t.Fatalf("first read = %v, %v", ev, ok)
	}
	if _, ok := <-s.C(); ok {
		t.Fatal("channel still open after End")
	}
	if s.Err() == nil || s.Err().Error() != "gone" {
		t.Fatalf("Err = %v, want gone", s.Err())
	}
	c := newFakeStream()
	c.Close()
	if !c.Closed() || c.Err() != nil {
		t.Fatalf("Close: closed=%v err=%v", c.Closed(), c.Err())
	}
}

func TestFakeBackendRecordsCallsAndKeepsToken(t *testing.T) {
	fb := newFakeBackend()
	wantErr := errors.New("boom")
	fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, wantErr }
	ctx := context.Background()

	if _, err := fb.Status(ctx); !errors.Is(err, wantErr) {
		t.Fatalf("Status err = %v", err)
	}
	_, _ = fb.Search(ctx, apiproto.SearchParams{Query: "x"})
	_, _ = fb.Card(ctx, 7)
	_ = fb.Rediscover()
	st, err := fb.Events(ctx)
	if err != nil || st != EventStream(fb.Stream) {
		t.Fatalf("Events = %v, %v", st, err)
	}

	if n := len(fb.CallsOf("Status")); n != 1 {
		t.Fatalf("Status calls = %d", n)
	}
	if got := fb.CallsOf("Card")[0].Params; got != int64(7) {
		t.Fatalf("Card params = %v", got)
	}
	if fb.Rediscovers() != 1 {
		t.Fatalf("Rediscovers = %d", fb.Rediscovers())
	}
	run, tok := fb.Paths()
	for _, s := range []string{run, tok} {
		if strings.Contains(s, fb.Token()) {
			t.Fatal("Paths holds the token")
		}
	}
	if len(fb.Token()) != 43 {
		t.Fatalf("token length = %d", len(fb.Token()))
	}
}

func TestNewTestModelAndSend(t *testing.T) {
	m := newTestModel(t, newFakeBackend())
	if m.width != 100 || m.height != 30 {
		t.Fatalf("window = %dx%d, want 100x30", m.width, m.height)
	}
	if got := m.now().Format(time.RFC3339); got != "2026-11-08T12:00:00+01:00" {
		t.Fatalf("clock = %s", got)
	}
	if name, off := testNow.In(m.loc).Zone(); off != 3600 {
		t.Fatalf("zone %s offset %d, want +1h", name, off)
	}
	m, produced := send(m, tea.WindowSizeMsg{Width: 90, Height: 40}, key("a"))
	if m.width != 90 || m.height != 40 || len(produced) != 0 {
		t.Fatalf("after send: %dx%d, produced %v", m.width, m.height, produced)
	}
}

func TestKeyBuildsKeyPresses(t *testing.T) {
	cases := map[string]string{
		"a": "a", "+": "+", "enter": "enter", "esc": "esc", "tab": "tab",
		"shift+tab": "shift+tab", "ctrl+c": "ctrl+c", "alt+x": "alt+x",
		"space": "space", "up": "up", "pgdown": "pgdown",
	}
	for in, want := range cases {
		if got := key(in).String(); got != want {
			t.Errorf("key(%q).String() = %q, want %q", in, got, want)
		}
	}
}
