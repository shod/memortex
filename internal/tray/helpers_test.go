package tray

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T007
// @spec FR-051

// Alphabet for secretToken. The test token is built at run time, never written
// as one literal, so the secret scanner stays quiet.
const secAlnum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// secretSeed hands out a new seed for every token, so all values differ but stay stable.
var secretSeed uint64 = 8000

// secretToken returns a new deterministic token of n characters.
func secretToken(n int, alphabet string) string {
	secretSeed++
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], secretSeed)
	rng := rand.New(rand.NewChaCha8(key))
	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// ---------------------------------------------------------------- fakeShell

// fakeShell is a Shell that records what the controller does.
type fakeShell struct {
	mu       sync.Mutex
	icon     IconState
	tooltip  string
	tips     []string // every tooltip set so far (T048)
	menu     Menu
	messages []string
	quit     bool
	clicks   chan MenuItemID

	// quits counts Quit calls; onQuit runs after each one, outside the lock (T044).
	quits  int
	onQuit func()

	// Number of SetIcon, SetTooltip and SetMenu calls (T018).
	iconSets, tooltipSets, menuSets int
}

func newFakeShell() *fakeShell {
	return &fakeShell{clicks: make(chan MenuItemID, 16)}
}

func (s *fakeShell) SetIcon(i IconState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.icon = i
	s.iconSets++
}

func (s *fakeShell) SetTooltip(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tooltip = t
	s.tips = append(s.tips, t)
	s.tooltipSets++
}

func (s *fakeShell) SetMenu(m Menu) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.menu = m
	s.menuSets++
}

func (s *fakeShell) Clicks() <-chan MenuItemID { return s.clicks }

func (s *fakeShell) ShowMessage(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, text)
}

func (s *fakeShell) Quit() {
	s.mu.Lock()
	s.quit = true
	s.quits++
	hook := s.onQuit
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
}

// Quits returns how many times Quit was called (T044).
func (s *fakeShell) Quits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quits
}

// Click simulates a click on a menu item.
func (s *fakeShell) Click(id MenuItemID) { s.clicks <- id }

// Sets returns how many times SetIcon, SetTooltip and SetMenu were called.
func (s *fakeShell) Sets() (icon, tooltip, menu int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.iconSets, s.tooltipSets, s.menuSets
}

// Icon returns the last icon.
func (s *fakeShell) Icon() IconState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.icon
}

// Tooltip returns the last tooltip.
func (s *fakeShell) Tooltip() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tooltip
}

// Tooltips returns a copy of every tooltip set so far (T048).
func (s *fakeShell) Tooltips() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.tips...)
}

// Menu returns the last menu.
func (s *fakeShell) Menu() Menu {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.menu
}

// Messages returns a copy of every message shown so far.
func (s *fakeShell) Messages() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.messages...)
}

// WasQuit reports whether Quit was called.
func (s *fakeShell) WasQuit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quit
}

// ---------------------------------------------------------------- fakeStream

// fakeStream is an EventStream the test controls.
type fakeStream struct {
	ch   chan apiproto.Event
	ctx  context.Context // the context given to Events; its end closes the stream (T044)
	mu   sync.Mutex
	err  error
	done bool
}

func newFakeStream() *fakeStream {
	return &fakeStream{ch: make(chan apiproto.Event, 16)}
}

func (s *fakeStream) C() <-chan apiproto.Event { return s.ch }

// Closed reports whether the caller ended the stream by canceling the context
// it gave to Events (T044).
func (s *fakeStream) Closed() bool { return s.ctx != nil && s.ctx.Err() != nil }

func (s *fakeStream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Send delivers one event.
func (s *fakeStream) Send(ev apiproto.Event) { s.ch <- ev }

// End closes the stream with a reason. A second call does nothing.
func (s *fakeStream) End(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.done = true
	s.err = err
	close(s.ch)
}

// ---------------------------------------------------------------- fakeDaemon

// fakeDaemon is a DaemonAPI with scripted answers and errors.
type fakeDaemon struct {
	mu sync.Mutex

	// Scripted answers and errors, one pair per method.
	status    apiproto.Status
	statusErr error
	sources   apiproto.SourceList
	sourceErr error
	syncAns   apiproto.SyncAnswer
	syncErr   error
	pauseAns  apiproto.SyncAnswer
	pauseErr  error
	resumeAns apiproto.SyncAnswer
	resumeErr error
	shutErr   error
	eventsErr error
	discErr   error

	// token is the test token. No answer or error text may contain it.
	token string

	calls      []string
	rediscover int
	streams    []*fakeStream

	// onShutdown runs after a Shutdown call, outside the lock (T028).
	onShutdown func()
	// onRediscover runs after a Rediscover call, outside the lock.
	onRediscover func()
}

func newFakeDaemon() *fakeDaemon {
	return &fakeDaemon{token: secretToken(43, secAlnum+"_-")}
}

func (d *fakeDaemon) record(call string) {
	d.calls = append(d.calls, call)
}

func (d *fakeDaemon) Status(context.Context) (apiproto.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("Status")
	return d.status, d.statusErr
}

func (d *fakeDaemon) Sources(context.Context) (apiproto.SourceList, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("Sources")
	return d.sources, d.sourceErr
}

// Events opens a new controllable stream. Use Stream to reach it.
func (d *fakeDaemon) Events(ctx context.Context) (EventStream, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("Events")
	if d.eventsErr != nil {
		return nil, d.eventsErr
	}
	s := newFakeStream()
	s.ctx = ctx
	d.streams = append(d.streams, s)
	return s, nil
}

func (d *fakeDaemon) Sync(_ context.Context, source string) (apiproto.SyncAnswer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("Sync:" + source)
	return d.syncAns, d.syncErr
}

func (d *fakeDaemon) Pause(context.Context) (apiproto.SyncAnswer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("Pause")
	return d.pauseAns, d.pauseErr
}

func (d *fakeDaemon) Resume(context.Context) (apiproto.SyncAnswer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("Resume")
	return d.resumeAns, d.resumeErr
}

func (d *fakeDaemon) Shutdown(context.Context) error {
	d.mu.Lock()
	d.record("Shutdown")
	err, hook := d.shutErr, d.onShutdown
	d.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

func (d *fakeDaemon) Rediscover() error {
	d.mu.Lock()
	d.record("Rediscover")
	d.rediscover++
	err, hook := d.discErr, d.onRediscover
	d.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

// SetStatus changes the scripted Status answer and error while a test runs.
func (d *fakeDaemon) SetStatus(st apiproto.Status, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status, d.statusErr = st, err
}

// Count returns how many times the call (for example "Status") was made.
func (d *fakeDaemon) Count(call string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.calls {
		if c == call {
			n++
		}
	}
	return n
}

// Calls returns a copy of the call log.
func (d *fakeDaemon) Calls() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.calls...)
}

// Rediscovers returns how many times Rediscover ran.
func (d *fakeDaemon) Rediscovers() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rediscover
}

// Stream returns the n-th opened stream (0 is the first), or nil.
func (d *fakeDaemon) Stream(n int) *fakeStream {
	d.mu.Lock()
	defer d.mu.Unlock()
	if n < 0 || n >= len(d.streams) {
		return nil
	}
	return d.streams[n]
}

// ------------------------------------------------------------- fakeLauncher

// fakeLauncher is a Launcher with scripted program paths and a call log.
type fakeLauncher struct {
	mu sync.Mutex

	// paths maps a program name to the path FindProgram returns.
	paths    map[string]string
	searched []string
	lockHeld bool
	startErr error
	openErr  error
	calls    []string

	// onStart runs after a StartDaemon call, outside the lock (T028).
	onStart func()
}

func newFakeLauncher() *fakeLauncher {
	return &fakeLauncher{paths: map[string]string{}, searched: []string{"fake-dir"}}
}

func (l *fakeLauncher) FindProgram(name string) (string, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, "FindProgram:"+name)
	return l.paths[name], l.searched
}

func (l *fakeLauncher) StartDaemon(path string) error {
	l.mu.Lock()
	l.calls = append(l.calls, "StartDaemon:"+path)
	err, hook := l.startErr, l.onStart
	l.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

// SetLockHeld changes the answer of DaemonLockHeld while a test runs (T028).
func (l *fakeLauncher) SetLockHeld(held bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lockHeld = held
}

func (l *fakeLauncher) DaemonLockHeld() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, "DaemonLockHeld")
	return l.lockHeld
}

func (l *fakeLauncher) OpenFolder(dir string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, "OpenFolder:"+dir)
	return l.openErr
}

func (l *fakeLauncher) OpenPanel(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, "OpenPanel:"+path)
	return l.openErr
}

func (l *fakeLauncher) OpenTUI(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, "OpenTUI:"+path)
	return l.openErr
}

// Calls returns a copy of the call log.
func (l *fakeLauncher) Calls() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

// ---------------------------------------------------------------- fakeClock

// fakeClock is a clock that only moves when the test calls Advance.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []*clockWaiter
}

type clockWaiter struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)}
}

// Now returns the fake time.
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// After returns a channel that fires when the fake time reaches now+d.
func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := &clockWaiter{at: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		w.ch <- c.now
		return w.ch
	}
	c.waiters = append(c.waiters, w)
	return w.ch
}

// Advance moves the fake time and fires every waiter that is due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	rest := c.waiters[:0]
	for _, w := range c.waiters {
		if !w.at.After(c.now) {
			w.ch <- c.now
			continue
		}
		rest = append(rest, w)
	}
	c.waiters = rest
}

// Waiters returns how many After calls are still waiting.
func (c *fakeClock) Waiters() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters)
}

// ------------------------------------------------------------ canned answers

// loadJSON decodes testdata/api/<name> into v.
func loadJSON(t testing.TB, name string, v any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "api", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
}

// ------------------------------------------------------------ sanity checks

// Compile-time checks that the fakes satisfy the seams.
var (
	_ Shell       = (*fakeShell)(nil)
	_ DaemonAPI   = (*fakeDaemon)(nil)
	_ EventStream = (*fakeStream)(nil)
	_ Launcher    = (*fakeLauncher)(nil)
)

func TestFakesSatisfyInterfaces(t *testing.T) {
	var (
		idle, warn apiproto.Status
		src        apiproto.SourceList
	)
	loadJSON(t, "status_idle.json", &idle)
	loadJSON(t, "status_warning.json", &warn)
	loadJSON(t, "sources_running.json", &src)

	if idle.State != "running" || idle.Carder.State != apiproto.CarderIdle || len(idle.Warnings) != 0 {
		t.Errorf("status_idle.json decoded wrong: %+v", idle)
	}
	if len(warn.Warnings) != 1 || warn.Carder.State != apiproto.CarderPausedBudget {
		t.Errorf("status_warning.json decoded wrong: %+v", warn)
	}
	if len(src.Sources) != 2 || src.Sources[0].LastSync == nil || src.Sources[0].LastSync.FinishedAt != nil {
		t.Errorf("sources_running.json decoded wrong: %+v", src)
	}
}

func TestFakeDaemonStreamAndLog(t *testing.T) {
	d := newFakeDaemon()
	d.statusErr = errors.New("daemon is not running")
	if _, err := d.Status(context.Background()); err == nil {
		t.Fatal("want the scripted error")
	}
	if strings.Contains(d.statusErr.Error(), d.token) {
		t.Error("an error text must not hold the token")
	}

	st, err := d.Events(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d.Stream(0).Send(apiproto.Event{Name: apiproto.EventSyncStarted})
	if ev := <-st.C(); ev.Name != apiproto.EventSyncStarted {
		t.Errorf("got event %q", ev.Name)
	}
	boom := errors.New("boom")
	d.Stream(0).End(boom)
	if _, ok := <-st.C(); ok {
		t.Error("channel must be closed after End")
	}
	if !errors.Is(st.Err(), boom) {
		t.Errorf("Err() = %v", st.Err())
	}
	if err := d.Rediscover(); err != nil || d.Rediscovers() != 1 {
		t.Errorf("Rediscover count = %d, err = %v", d.Rediscovers(), err)
	}
	if got := strings.Join(d.Calls(), ","); got != "Status,Events,Rediscover" {
		t.Errorf("call log = %s", got)
	}
}

func TestFakeShellLauncherClock(t *testing.T) {
	sh := newFakeShell()
	sh.SetIcon(IconWarning)
	sh.SetTooltip("tip")
	sh.SetMenu(Menu{Items: []MenuItem{{ID: MenuExit, Text: "Exit", Enabled: true}}})
	sh.ShowMessage("hello")
	sh.Click(MenuSync)
	if sh.Icon() != IconWarning || sh.Tooltip() != "tip" || len(sh.Menu().Items) != 1 {
		t.Error("shell did not record the last values")
	}
	if got := <-sh.Clicks(); got != MenuSync {
		t.Errorf("click = %q", got)
	}
	sh.Quit()
	if m := sh.Messages(); len(m) != 1 || m[0] != "hello" || !sh.WasQuit() {
		t.Errorf("messages = %v, quit = %v", m, sh.WasQuit())
	}

	l := newFakeLauncher()
	l.paths["memortex"] = "C:/x/memortex.exe"
	if p, _ := l.FindProgram("memortex"); p == "" {
		t.Error("scripted path not returned")
	}
	_ = l.StartDaemon("p")
	_ = l.OpenFolder("d")
	_ = l.OpenPanel("p")
	_ = l.OpenTUI("p")
	if l.DaemonLockHeld() {
		t.Error("lock must be free by default")
	}
	if n := len(l.Calls()); n != 6 {
		t.Errorf("launcher calls = %d", n)
	}

	c := newFakeClock()
	start := c.Now()
	ch := c.After(5 * time.Second)
	select {
	case <-ch:
		t.Fatal("fired too early")
	default:
	}
	c.Advance(5 * time.Second)
	select {
	case at := <-ch:
		if !at.Equal(start.Add(5 * time.Second)) {
			t.Errorf("fired at %v", at)
		}
	default:
		t.Fatal("did not fire after Advance")
	}
	if c.Waiters() != 0 {
		t.Error("waiter not removed")
	}
}
