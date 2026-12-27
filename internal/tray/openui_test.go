package tray

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/platform"
)

// @created-by T039
// @spec FR-040
// @spec FR-041
// @spec FR-043

const (
	panelPath = "/fake/bin/memortex-panel"
	tuiPath   = "/fake/bin/memortex-tui"
)

// panelCall is one run of the fake panel command.
type panelCall struct {
	path     string
	args     []string
	deadline time.Time
	hasDl    bool
}

// fakePanelRunner is a panelRunFunc with a scripted result and a call log.
type fakePanelRunner struct {
	mu     sync.Mutex
	stderr string
	err    error
	calls  []panelCall
}

func (f *fakePanelRunner) run(ctx context.Context, path string, args []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dl, ok := ctx.Deadline()
	f.calls = append(f.calls, panelCall{path: path, args: append([]string(nil), args...), deadline: dl, hasDl: ok})
	return f.stderr, f.err
}

func (f *fakePanelRunner) Calls() []panelCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]panelCall(nil), f.calls...)
}

// testOverrides are the tray --config and --data-dir overrides of the tests.
var testOverrides = platform.Overrides{ConfigPath: "/cfg/brain.toml", DataDir: "/data/brain"}

func panelLauncher(f *fakePanelRunner) platformLauncher {
	return platformLauncher{dataDir: testOverrides.DataDir, overrides: testOverrides, runPanel: f.run}
}

// US3 scenario 1: OpenPanel runs `memortex-panel open` with the tray overrides.
func TestOpenPanelRunsWithOverrides(t *testing.T) {
	f := &fakePanelRunner{}
	if err := panelLauncher(f).OpenPanel(panelPath); err != nil {
		t.Fatalf("OpenPanel: %v", err)
	}
	calls := f.Calls()
	if len(calls) != 1 {
		t.Fatalf("panel runs = %d, want 1", len(calls))
	}
	want := []string{"open", "--config", testOverrides.ConfigPath, "--data-dir", testOverrides.DataDir}
	if calls[0].path != panelPath || !reflect.DeepEqual(calls[0].args, want) {
		t.Errorf("run = %q %v, want %q %v", calls[0].path, calls[0].args, panelPath, want)
	}
}

// Empty overrides are not passed as empty flags.
func TestPanelOpenArgsSkipEmptyOverrides(t *testing.T) {
	got := panelOpenArgs(platform.Overrides{})
	want := []string{"open"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
}

// The panel open waits at most 10 s (R9).
func TestOpenPanelWaitsAtMostTenSeconds(t *testing.T) {
	if panelOpenTimeout != 10*time.Second {
		t.Fatalf("panelOpenTimeout = %v, want 10s", panelOpenTimeout)
	}
	f := &fakePanelRunner{}
	before := time.Now()
	if err := panelLauncher(f).OpenPanel(panelPath); err != nil {
		t.Fatalf("OpenPanel: %v", err)
	}
	c := f.Calls()
	if len(c) != 1 || !c[0].hasDl {
		t.Fatalf("the panel run has no deadline: %+v", c)
	}
	left := c[0].deadline.Sub(before)
	if left > panelOpenTimeout+time.Second || left < panelOpenTimeout-time.Second {
		t.Errorf("deadline in %v, want about %v", left, panelOpenTimeout)
	}
}

// A timeout of the panel command is an error, not a hang.
func TestOpenPanelTimeoutIsError(t *testing.T) {
	f := &fakePanelRunner{err: context.DeadlineExceeded}
	if err := panelLauncher(f).OpenPanel(panelPath); err == nil {
		t.Fatal("OpenPanel returned nil after a timeout")
	}
}

// US3 scenario 2: exit code != 0 -> the error carries the first stderr line only.
func TestOpenPanelErrorIsFirstStderrLine(t *testing.T) {
	token := secretToken(32, secAlnum)
	f := &fakePanelRunner{
		stderr: "cannot start the panel server\nhttp://127.0.0.1:1/login?t=" + token + "\n",
		err:    errors.New("exit status 1"),
	}
	err := panelLauncher(f).OpenPanel(panelPath)
	if err == nil {
		t.Fatal("OpenPanel returned nil for exit code 1")
	}
	if err.Error() != "cannot start the panel server" {
		t.Errorf("error = %q, want the first stderr line", err.Error())
	}
	if strings.Contains(err.Error(), token) {
		t.Error("the error holds a token")
	}
}

// An empty stderr falls back to the exit error text.
func TestOpenPanelErrorWithoutStderr(t *testing.T) {
	f := &fakePanelRunner{err: errors.New("exit status 3")}
	err := panelLauncher(f).OpenPanel(panelPath)
	if err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("error = %v, want the exit error text", err)
	}
}

// The tray never creates or passes a panel token: the panel command line holds
// only the open verb and the two overrides.
func TestOpenPanelPassesNoToken(t *testing.T) {
	f := &fakePanelRunner{}
	if err := panelLauncher(f).OpenPanel(panelPath); err != nil {
		t.Fatalf("OpenPanel: %v", err)
	}
	calls := f.Calls()
	if len(calls) != 1 {
		t.Fatalf("panel runs = %d, want 1", len(calls))
	}
	for _, a := range calls[0].args {
		if strings.Contains(a, "token") || strings.HasPrefix(a, "t=") || strings.Contains(a, "login") {
			t.Errorf("argument looks like a token: %q", a)
		}
	}
}

// startOpenUI starts a Controller on the fakes with a log buffer. With
// connected=false the daemon is not reachable.
func startOpenUI(t *testing.T, connected bool) (*actRig, *syncBuffer) {
	t.Helper()
	d := downDaemon()
	if connected {
		d = connectedDaemon(t, "")
	}
	logs := &syncBuffer{}
	r := &ctlRig{d: d, sh: newFakeShell(), clk: newFakeClock()}
	r.c = newController(d, slog.New(slog.NewTextHandler(logs, nil)))
	r.c.clock = r.clk
	l := newFakeLauncher()
	r.c.launcher = l
	r.c.logDirFallback = func() string { return "" }
	r.c.Start(context.Background(), r.sh)
	t.Cleanup(r.c.Stop)
	if connected {
		r.waitIcon(t, IconIdle)
		r.waitStream(t, 0)
		settle(t, d)
	} else {
		r.waitIcon(t, IconNotAvailable)
	}
	return &actRig{ctlRig: r, l: l}, logs
}

// syncBuffer is a log sink that is safe for the controller goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// US3 scenario 1: a panel is found -> OpenPanel, and the TUI is not started.
func TestOpenUIPrefersPanel(t *testing.T) {
	r, _ := startOpenUI(t, true)
	r.l.paths["memortex-panel"] = panelPath
	r.l.paths["memortex-tui"] = tuiPath

	r.sh.Click(MenuOpenUI)

	eventually(t, "OpenPanel call", func() bool { return countLaunch(r.l.Calls(), "OpenPanel:") == 1 })
	settleClicks()
	calls := r.l.Calls()
	if countLaunch(calls, "OpenTUI:") != 0 {
		t.Errorf("the TUI was started with a panel present: %v", calls)
	}
	if !containsCall(calls, "OpenPanel:"+panelPath) {
		t.Errorf("OpenPanel did not get the panel path: %v", calls)
	}
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("a good open shows no message, got %v", m)
	}
}

// US3 scenario 2: the panel fails -> the fixed message; no fallback to the TUI.
func TestOpenUIPanelFailureMessage(t *testing.T) {
	r, _ := startOpenUI(t, true)
	r.l.paths["memortex-panel"] = panelPath
	r.l.paths["memortex-tui"] = tuiPath
	r.l.openErr = errors.New("cannot start the panel server")

	r.sh.Click(MenuOpenUI)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || msgs[0] != "The panel did not open: cannot start the panel server" {
		t.Errorf("messages = %q", msgs)
	}
	if countLaunch(r.l.Calls(), "OpenTUI:") != 0 {
		t.Error("the TUI was started after a panel failure")
	}
}

// US3 scenario 3: no panel, a TUI is found -> OpenTUI.
func TestOpenUIFallsBackToTUI(t *testing.T) {
	r, _ := startOpenUI(t, true)
	r.l.paths["memortex-tui"] = tuiPath

	r.sh.Click(MenuOpenUI)

	eventually(t, "OpenTUI call", func() bool { return countLaunch(r.l.Calls(), "OpenTUI:") == 1 })
	settleClicks()
	calls := r.l.Calls()
	if countLaunch(calls, "OpenPanel:") != 0 {
		t.Errorf("OpenPanel ran without a panel: %v", calls)
	}
	if !containsCall(calls, "OpenTUI:"+tuiPath) {
		t.Errorf("OpenTUI did not get the TUI path: %v", calls)
	}
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("a good open shows no message, got %v", m)
	}
}

// A failing TUI start shows a message with the error.
func TestOpenUITUIFailureMessage(t *testing.T) {
	r, _ := startOpenUI(t, true)
	r.l.paths["memortex-tui"] = tuiPath
	r.l.openErr = errors.New("no console")

	r.sh.Click(MenuOpenUI)

	r.waitMessages(t, 1)
	if m := r.sh.Messages()[0]; !strings.Contains(m, "no console") {
		t.Errorf("message = %q, want the TUI error", m)
	}
}

// FR-043: nothing found -> one message with both names and the searched folders.
func TestOpenUINothingFoundMessage(t *testing.T) {
	r, _ := startOpenUI(t, true)
	r.l.searched = []string{"/tray/dir", "PATH"}

	r.sh.Click(MenuOpenUI)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 {
		t.Fatalf("messages = %q, want exactly one", msgs)
	}
	for _, want := range []string{"memortex-panel", "memortex-tui", "/tray/dir", "PATH"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("message %q does not name %q", msgs[0], want)
		}
	}
	calls := r.l.Calls()
	if countLaunch(calls, "OpenPanel:")+countLaunch(calls, "OpenTUI:") != 0 {
		t.Errorf("a program was started with none found: %v", calls)
	}
}

// US3 scenario 4: the daemon is not connected -> the open still works.
func TestOpenUIWorksWithoutDaemon(t *testing.T) {
	r, _ := startOpenUI(t, false)
	r.l.paths["memortex-panel"] = panelPath

	r.sh.Click(MenuOpenUI)

	eventually(t, "OpenPanel call", func() bool { return countLaunch(r.l.Calls(), "OpenPanel:") == 1 })
}

// The tray never logs or shows a panel token, also when the panel fails.
func TestOpenUINeverLogsToken(t *testing.T) {
	r, logs := startOpenUI(t, true)
	token := secretToken(32, secAlnum)
	r.l.paths["memortex-panel"] = panelPath
	r.l.openErr = errors.New("cannot start the panel server")

	r.sh.Click(MenuOpenUI)

	r.waitMessages(t, 1)
	settleClicks()
	if strings.Contains(logs.String(), token) || strings.Contains(logs.String(), "login?t=") {
		t.Errorf("the log holds a token: %s", logs.String())
	}
	for _, m := range r.sh.Messages() {
		if strings.Contains(m, token) || strings.Contains(m, "login?t=") {
			t.Errorf("message holds a token: %q", m)
		}
	}
}

// containsCall reports whether calls holds the exact call.
func containsCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}
