package tray

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
)

// @created-by T048
// @spec FR-014
// @spec FR-053

// cardText is a sample card text. It must never reach a tooltip, a message or
// the tray log (SC-005).
const cardText = "Fixed the billing retry bug after the deploy on Friday"

// secretRig is a connected or disconnected Controller whose log goes to a file.
type secretRig struct {
	*actRig
	token   string
	logFile string
}

// startSecretRig starts a Controller with a debug logger that writes to a file
// in a temp folder, so the test reads back exactly what the tray would store.
// The launcher is the fake launcher, or the real OpenPanel code over runner.
func startSecretRig(t *testing.T, d *fakeDaemon, connected bool, panel *fakePanelRunner) *secretRig {
	t.Helper()
	logFile := filepath.Join(t.TempDir(), "tray.log")
	f, err := os.Create(filepath.Clean(logFile))
	if err != nil {
		t.Fatalf("create log: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	log := slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelDebug}))

	r := &ctlRig{d: d, sh: newFakeShell(), clk: newFakeClock()}
	r.c = newController(d, log)
	r.c.clock = r.clk
	l := newFakeLauncher()
	l.paths[daemonProgram] = daemonPath
	l.paths["memortex-panel"] = panelPath
	if panel != nil {
		r.c.launcher = panelOverFake{fakeLauncher: l, real: panelLauncher(panel)}
	} else {
		r.c.launcher = l
	}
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
	return &secretRig{actRig: &actRig{ctlRig: r, l: l}, token: d.token, logFile: logFile}
}

// panelOverFake runs the real OpenPanel code and fakes the rest.
type panelOverFake struct {
	*fakeLauncher
	real platformLauncher
}

func (p panelOverFake) OpenPanel(path string) error { return p.real.OpenPanel(path) }

// assertClean fails when a tooltip, a message or the log file holds the token
// or the sample card text.
func (r *secretRig) assertClean(t *testing.T) {
	t.Helper()
	time.Sleep(50 * time.Millisecond) // let a late log line reach the file
	data, err := os.ReadFile(filepath.Clean(r.logFile))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	texts := map[string][]string{
		"tooltip": r.sh.Tooltips(),
		"message": r.sh.Messages(),
		"log":     strings.Split(string(data), "\n"),
	}
	for kind, list := range texts {
		for _, s := range list {
			if strings.Contains(s, r.token) {
				t.Errorf("%s holds the token: %q", kind, s)
			}
			if strings.Contains(s, cardText) {
				t.Errorf("%s holds a card text: %q", kind, s)
			}
		}
	}
}

// US1: read and stream errors never put the token or a card text in the
// tooltip or in the log.
func TestSecretsUS1ReadErrors(t *testing.T) {
	d := downDaemon()
	d.statusErr = errors.New("read status: connection refused")
	d.sourceErr = errors.New("read sources: " + "timeout")
	r := startSecretRig(t, d, false, nil)
	r.assertClean(t)

	// The daemon comes back, then the API refuses the token.
	setUp(d, idleStatus(t))
	r.advanceUntil(t, "connected", time.Second, 40, func() bool { return r.sh.Icon() == IconIdle })
	setDown(d)
	d.SetStatus(idleStatus(t), apiclient.ErrUnauthorized)
	if s := d.Stream(0); s != nil {
		s.End(apiclient.ErrUnauthorized)
	}
	r.advanceUntil(t, "refused", time.Second, 40, func() bool { return r.sh.Icon() == IconNotAvailable })
	r.assertClean(t)
}

// US2: sync, pause, resume, restart, start and open-logs failures.
func TestSecretsUS2ActionFailures(t *testing.T) {
	d := connectedDaemon(t, t.TempDir())
	d.syncErr = errors.New("sync failed for source claude-code")
	d.pauseErr = errors.New("daemon is busy")
	d.shutErr = errors.New("shutdown refused")
	r := startSecretRig(t, d, true, nil)
	r.l.mu.Lock()
	r.l.openErr = errors.New("explorer failed")
	r.l.mu.Unlock()

	r.sh.Click(MenuSync)
	r.waitMessages(t, 1)
	r.sh.Click(MenuPause)
	r.waitMessages(t, 2)
	r.sh.Click(MenuLogs)
	r.waitMessages(t, 3)
	r.sh.Click(MenuDaemon)
	r.waitMessages(t, 4)
	settleClicks()
	r.assertClean(t)

	// Start daemon when the daemon is down and the start fails.
	d2 := downDaemon()
	r2 := startSecretRig(t, d2, false, nil)
	r2.l.mu.Lock()
	r2.l.startErr = errors.New("access denied")
	r2.l.mu.Unlock()
	r2.sh.Click(MenuDaemon)
	r2.waitMessages(t, 1)
	settleClicks()
	r2.assertClean(t)
}

// US3: the panel prints its login address on the first stderr line. The tray
// must show and log neither the token nor a card text from it (FR-043).
func TestSecretsUS3PanelStderr(t *testing.T) {
	lines := []func(token string) string{
		func(token string) string {
			return "listening on http://127.0.0.1:7788/login?t=" + token + "\n" + cardText
		},
		func(token string) string { return "token " + token },
		func(token string) string { return "Authorization: Bearer " + token },
	}
	for i, mk := range lines {
		d := connectedDaemon(t, "")
		panel := &fakePanelRunner{err: errors.New("exit status 1")}
		panel.stderr = mk(d.token)
		r := startSecretRig(t, d, true, panel)

		r.sh.Click(MenuOpenUI)
		r.waitMessages(t, 1)
		settleClicks()
		r.assertClean(t)
		if t.Failed() {
			t.Fatalf("case %d leaked", i)
		}
	}
}

// US3: the TUI and the missing-program messages carry no secret either.
func TestSecretsUS3TUIFailure(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startSecretRig(t, d, true, nil)
	delete(r.l.paths, "memortex-panel")
	r.l.mu.Lock()
	r.l.paths["memortex-tui"] = tuiPath
	r.l.openErr = errors.New("cannot open a console")
	r.l.mu.Unlock()

	r.sh.Click(MenuOpenUI)
	r.waitMessages(t, 1)
	settleClicks()
	r.assertClean(t)
}

// US4: the exit click and the stop that follows write no secret.
func TestSecretsUS4Exit(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startSecretRig(t, d, true, nil)

	r.sh.Click(MenuExit)
	eventually(t, "Quit", func() bool { return r.sh.WasQuit() })
	r.c.Stop()
	r.assertClean(t)
}
