package tray

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T027
// @spec FR-023, FR-030

// actRig is a Controller with a fake launcher.
type actRig struct {
	*ctlRig
	l *fakeLauncher
}

// startActions starts a Controller on the fakes with a launcher and a log
// folder fallback. With connected=false the daemon is not reachable.
func startActions(t *testing.T, d *fakeDaemon, fallback string, connected bool) *actRig {
	t.Helper()
	r := &ctlRig{d: d, sh: newFakeShell(), clk: newFakeClock()}
	r.c = newController(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.c.clock = r.clk
	l := newFakeLauncher()
	r.c.launcher = l
	r.c.logDirFallback = func() string { return fallback }
	r.c.Start(context.Background(), r.sh)
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { r.c.Stop(); close(done) }()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("Stop did not return within 1s")
		}
	})
	if connected {
		want := IconIdle
		if st, _ := d.Status(context.Background()); st.Paused {
			want = IconPaused
		}
		r.waitIcon(t, want)
		r.waitStream(t, 0)
		settle(t, d)
	} else {
		r.waitIcon(t, IconNotAvailable)
	}
	return &actRig{ctlRig: r, l: l}
}

// connectedDaemon is an idle daemon with a log folder.
func connectedDaemon(t *testing.T, logDir string) *fakeDaemon {
	t.Helper()
	d := newFakeDaemon()
	st := idleStatus(t)
	st.LogDir = logDir
	d.SetStatus(st, nil)
	return d
}

// downDaemon is a daemon that is not running.
func downDaemon() *fakeDaemon {
	d := newFakeDaemon()
	d.statusErr = apiclient.ErrNotRunning
	d.eventsErr = apiclient.ErrNotRunning
	return d
}

// waitMessages waits until the shell shows n messages.
func (r *actRig) waitMessages(t *testing.T, n int) {
	t.Helper()
	eventually(t, "messages", func() bool { return len(r.sh.Messages()) >= n })
}

// waitCall waits until the fake daemon logged the call.
func waitCall(t *testing.T, d *fakeDaemon, call string) {
	t.Helper()
	eventually(t, "daemon call "+call, func() bool { return d.Count(call) >= 1 })
}

// waitMenuText waits until the menu item has the text.
func (r *actRig) waitMenuText(t *testing.T, id MenuItemID, text string) {
	t.Helper()
	eventually(t, "menu "+string(id)+" text "+text, func() bool {
		for _, it := range r.sh.Menu().Items {
			if it.ID == id {
				return it.Text == text
			}
		}
		return false
	})
}

// settleClicks gives the controller time to handle a click that must do nothing.
func settleClicks() { time.Sleep(150 * time.Millisecond) }

// noToken fails when any message holds the test token.
func noToken(t *testing.T, d *fakeDaemon, msgs []string) {
	t.Helper()
	for _, m := range msgs {
		if strings.Contains(m, d.token) {
			t.Errorf("message holds the token: %q", m)
		}
	}
}

// countLaunch counts the launcher calls that start with prefix.
func countLaunch(calls []string, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// US2 scenario 1: "Sync now" calls Sync for all sources.
func TestActionSyncNow(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startActions(t, d, "", true)

	r.sh.Click(MenuSync)

	waitCall(t, d, "Sync:")
	settleClicks()
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("a good sync shows no message, got %v", m)
	}
}

// US2 scenario 2: 409 paused -> the fixed message, one only.
func TestActionSyncPausedMessage(t *testing.T) {
	d := connectedDaemon(t, "")
	d.syncErr = &apiproto.APIError{Code: apiproto.CodePaused, Message: "sync is paused"}
	r := startActions(t, d, "", true)

	r.sh.Click(MenuSync)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0], "The daemon is paused. Choose Resume first.") {
		t.Errorf("messages = %q", msgs)
	}
	noToken(t, d, msgs)
}

// FR-030: a failed sync shows one message with the cause; the tray keeps
// running and the next click works.
func TestActionSyncErrorKeepsRunning(t *testing.T) {
	d := connectedDaemon(t, "")
	d.syncErr = errors.New("disk is full")
	r := startActions(t, d, "", true)

	r.sh.Click(MenuSync)
	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0], "disk is full") {
		t.Fatalf("messages = %q, want one with the cause", msgs)
	}
	noToken(t, d, msgs)

	d.mu.Lock()
	d.syncErr = nil
	d.mu.Unlock()
	r.sh.Click(MenuSync)
	eventually(t, "second Sync call", func() bool { return d.Count("Sync:") >= 2 })
	if len(r.sh.Messages()) != 1 {
		t.Errorf("messages = %q, want still one", r.sh.Messages())
	}
}

// US2 scenario 3: "Pause" calls Pause; the menu text becomes "Resume" at once.
func TestActionPauseSwitchesToResume(t *testing.T) {
	d := connectedDaemon(t, "")
	d.pauseAns = apiproto.SyncAnswer{Paused: true}
	r := startActions(t, d, "", true)
	if got := menuItem(t, r.sh.Menu(), MenuPause).Text; got != "Pause" {
		t.Fatalf("start text = %q", got)
	}

	r.sh.Click(MenuPause)

	waitCall(t, d, "Pause")
	r.waitMenuText(t, MenuPause, "Resume")
	if menuItem(t, r.sh.Menu(), MenuSync).Enabled {
		t.Error("Sync now must be disabled while paused")
	}
}

// US2 scenario 4: "Resume" calls Resume; the text goes back to "Pause".
func TestActionResume(t *testing.T) {
	d := connectedDaemon(t, "")
	st := idleStatus(t)
	st.Paused = true
	d.SetStatus(st, nil)
	d.resumeAns = apiproto.SyncAnswer{Paused: false}
	r := startActions(t, d, "", true)
	r.waitMenuText(t, MenuPause, "Resume")

	r.sh.Click(MenuPause)

	waitCall(t, d, "Resume")
	r.waitMenuText(t, MenuPause, "Pause")
}

// FR-030: a failed pause shows one message and keeps the menu text.
func TestActionPauseError(t *testing.T) {
	d := connectedDaemon(t, "")
	d.pauseErr = errors.New("daemon is busy")
	r := startActions(t, d, "", true)

	r.sh.Click(MenuPause)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0], "daemon is busy") {
		t.Errorf("messages = %q", msgs)
	}
	noToken(t, d, msgs)
	if got := menuItem(t, r.sh.Menu(), MenuPause).Text; got != "Pause" {
		t.Errorf("text after a failed pause = %q", got)
	}
}

// FR-023: not connected -> Sync now and Pause are disabled, clicks do nothing.
func TestActionDisabledWhenNotConnected(t *testing.T) {
	d := downDaemon()
	r := startActions(t, d, "", false)

	m := r.sh.Menu()
	if menuItem(t, m, MenuSync).Enabled || menuItem(t, m, MenuPause).Enabled {
		t.Fatalf("Sync now and Pause must be disabled: %+v", m)
	}
	r.sh.Click(MenuSync)
	r.sh.Click(MenuPause)
	settleClicks()

	if d.Count("Sync:") != 0 || d.Count("Pause") != 0 || d.Count("Resume") != 0 {
		t.Errorf("calls = %v, want no action calls", d.Calls())
	}
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("messages = %q, want none", m)
	}
}

// US2 scenario 6 / R6: connected -> the nearest existing parent of State.LogDir.
func TestActionOpenLogsConnected(t *testing.T) {
	root := t.TempDir()
	logDir := filepath.Join(root, "missing", "logs")
	d := connectedDaemon(t, logDir)
	r := startActions(t, d, filepath.Join(t.TempDir(), "other"), true)

	r.sh.Click(MenuLogs)

	want := "OpenFolder:" + root
	eventually(t, want, func() bool { return countLaunch(r.l.Calls(), want) > 0 })
}

// US2 scenario 7 / R6: not connected -> the folder from config.Resolve + config.LogPath.
func TestActionOpenLogsNotConnected(t *testing.T) {
	root := t.TempDir()
	r := startActions(t, downDaemon(), filepath.Join(root, "missing", "logs"), false)

	r.sh.Click(MenuLogs)

	want := "OpenFolder:" + root
	eventually(t, want, func() bool { return countLaunch(r.l.Calls(), want) > 0 })
}

// FR-030: a folder that cannot open -> one message with the path; tray runs on.
func TestActionOpenLogsError(t *testing.T) {
	root := t.TempDir()
	d := connectedDaemon(t, root)
	r := startActions(t, d, "", true)
	r.l.mu.Lock()
	r.l.openErr = errors.New("explorer failed")
	r.l.mu.Unlock()

	r.sh.Click(MenuLogs)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0], root) {
		t.Errorf("messages = %q, want one with the path %q", msgs, root)
	}
	noToken(t, d, msgs)

	r.sh.Click(MenuLogs)
	eventually(t, "second OpenFolder", func() bool { return countLaunch(r.l.Calls(), "OpenFolder:") >= 2 })
}
