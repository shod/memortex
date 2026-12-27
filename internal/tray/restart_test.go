package tray

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T028
// @spec FR-025, FR-026, FR-027, FR-028

// daemonPath is the path the fake launcher finds for memortex.
const daemonPath = "fake-dir/memortex"

// setDown makes the fake daemon unreachable and ends its open event stream.
func setDown(d *fakeDaemon) {
	d.mu.Lock()
	d.statusErr = apiclient.ErrNotRunning
	d.eventsErr = apiclient.ErrNotRunning
	d.mu.Unlock()
	if s := d.Stream(0); s != nil {
		s.End(nil)
	}
}

// setUp makes the fake daemon answer with the status again.
func setUp(d *fakeDaemon, st apiproto.Status) {
	d.mu.Lock()
	d.status, d.statusErr, d.eventsErr = st, nil, nil
	d.mu.Unlock()
}

// advanceUntil moves the fake clock by step until cond is true. It fails after
// max steps, so a missing feature never hangs the test.
func (r *ctlRig) advanceUntil(t *testing.T, what string, step time.Duration, max int, cond func() bool) {
	t.Helper()
	for range max {
		if cond() {
			return
		}
		r.clk.Advance(step)
		time.Sleep(2 * time.Millisecond)
	}
	if !cond() {
		t.Fatalf("not reached after %d steps of %v: %s", max, step, what)
	}
}

// daemonItem returns the daemon menu item of the last menu.
func (r *actRig) daemonItem(t *testing.T) MenuItem { return menuItem(t, r.sh.Menu(), MenuDaemon) }

// US2 scenario 5 / R8 / SC-004: Shutdown, wait for "no answer and lock free",
// start once, reconnect, idle again within 20 s.
func TestRestartSequence(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startActions(t, d, "", true)
	r.l.paths[daemonProgram] = daemonPath
	r.l.SetLockHeld(true)
	st := idleStatus(t)
	t0 := r.clk.Now()

	r.sh.Click(MenuDaemon)

	waitCall(t, d, "Shutdown")
	eventually(t, "daemon item disabled while restarting", func() bool { return !r.daemonItem(t).Enabled })

	// The daemon still answers and holds the lock: no start.
	r.advanceWhenWaiting(t, restartPoll)
	settleClicks()
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Fatalf("StartDaemon called %d times while the daemon still answers", n)
	}

	// The daemon stops answering but still holds the lock: no start.
	setDown(d)
	r.waitIcon(t, IconNotAvailable)
	r.advanceWhenWaiting(t, restartPoll)
	settleClicks()
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Fatalf("StartDaemon called %d times while the lock is held", n)
	}

	// The lock is free: start once, then the connection loop reconnects.
	r.l.mu.Lock()
	r.l.onStart = func() { setUp(d, st) }
	r.l.mu.Unlock()
	r.l.SetLockHeld(false)
	r.advanceUntil(t, "StartDaemon", restartPoll, 40, func() bool {
		return countLaunch(r.l.Calls(), "StartDaemon:") >= 1
	})
	r.advanceUntil(t, "idle icon", restartPoll, 80, func() bool { return r.sh.Icon() == IconIdle })

	if elapsed := r.clk.Now().Sub(t0); elapsed > 20*time.Second {
		t.Errorf("restart took %v of fake time, want at most 20s (SC-004)", elapsed)
	}
	if got := r.l.Calls(); countLaunch(got, "StartDaemon:"+daemonPath) != 1 {
		t.Errorf("launcher calls = %v, want exactly one StartDaemon with %q", got, daemonPath)
	}
	if n := d.Count("Shutdown"); n != 1 {
		t.Errorf("Shutdown called %d times, want 1", n)
	}
	eventually(t, "daemon item enabled again", func() bool { return r.daemonItem(t).Enabled })
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("a good restart shows no message, got %q", m)
	}
}

// FR-028: a second "Restart daemon" during a restart does nothing.
func TestRestartSecondClickIgnored(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startActions(t, d, "", true)
	r.l.paths[daemonProgram] = daemonPath
	r.l.SetLockHeld(true)

	r.sh.Click(MenuDaemon)
	waitCall(t, d, "Shutdown")
	eventually(t, "daemon item disabled", func() bool { return !r.daemonItem(t).Enabled })

	r.sh.Click(MenuDaemon)
	r.sh.Click(MenuDaemon)
	settleClicks()

	if n := d.Count("Shutdown"); n != 1 {
		t.Errorf("Shutdown called %d times, want 1", n)
	}
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Errorf("StartDaemon called %d times, want 0", n)
	}
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("an ignored click shows no message, got %q", m)
	}
}

// A daemon that needs 40 s to stop is inside its stop limit: the tray waits,
// starts it once and shows no message.
//
// @created-by T001
func TestRestartSlowStopStartsDaemon(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startActions(t, d, "", true)
	r.l.paths[daemonProgram] = daemonPath
	r.l.SetLockHeld(true)
	st := idleStatus(t)
	t0 := r.clk.Now()

	r.sh.Click(MenuDaemon)
	waitCall(t, d, "Shutdown")
	setDown(d)
	r.waitIcon(t, IconNotAvailable)

	// The daemon holds the lock for 40 s of fake time.
	r.advanceUntil(t, "40 s after Shutdown", restartPoll, int(40*time.Second/restartPoll)+1, func() bool {
		return r.clk.Now().Sub(t0) >= 40*time.Second
	})
	settleClicks()
	if m := r.sh.Messages(); len(m) != 0 {
		t.Fatalf("message while the daemon is inside its stop limit: %q", m)
	}
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Fatalf("StartDaemon called %d times while the lock is held", n)
	}

	r.l.mu.Lock()
	r.l.onStart = func() { setUp(d, st) }
	r.l.mu.Unlock()
	r.l.SetLockHeld(false)
	r.advanceUntil(t, "StartDaemon", restartPoll, 20, func() bool {
		return countLaunch(r.l.Calls(), "StartDaemon:") >= 1
	})
	settleClicks()

	if got := r.l.Calls(); countLaunch(got, "StartDaemon:"+daemonPath) != 1 {
		t.Errorf("launcher calls = %v, want exactly one StartDaemon with %q", got, daemonPath)
	}
	if m := r.sh.Messages(); len(m) != 0 {
		t.Errorf("a good restart shows no message, got %q", m)
	}
}

// The restart waits for 3 x shutdown_timeout + 15 s + 10 s. A zero or negative
// timeout counts as the default.
//
// @created-by T001
func TestRestartWaitFor(t *testing.T) {
	tests := map[string]struct {
		timeout, want time.Duration
	}{
		"configured": {20 * time.Second, 85 * time.Second},
		"default":    {config.DefaultShutdownTimeout, 55 * time.Second},
		"zero":       {0, 55 * time.Second},
		"negative":   {-time.Second, 55 * time.Second},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := restartWaitFor(config.Config{ShutdownTimeout: tc.timeout}); got != tc.want {
				t.Errorf("restartWaitFor(%v) = %v, want %v", tc.timeout, got, tc.want)
			}
		})
	}
}

// FR-028 / R8: the daemon never stops -> after the wait of the controller a
// message that names it, no StartDaemon, and the menu works again.
//
// @modified-by T001
func TestRestartTimeoutNoStart(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startActions(t, d, "", true)
	r.l.paths[daemonProgram] = daemonPath
	r.l.SetLockHeld(true)
	const wait = 85 * time.Second
	r.c.restartWait = wait // before the click, so the action sees it

	r.sh.Click(MenuDaemon)
	waitCall(t, d, "Shutdown")

	steps := int(wait/restartPoll) + 20
	r.advanceUntil(t, "a timeout message", restartPoll, steps, func() bool { return len(r.sh.Messages()) >= 1 })
	settleClicks()

	msgs := r.sh.Messages()
	if len(msgs) != 1 || strings.TrimSpace(msgs[0]) == "" {
		t.Errorf("messages = %q, want one message", msgs)
	}
	if len(msgs) > 0 && !strings.Contains(msgs[0], "85 seconds") {
		t.Errorf("message = %q, want it to name the wait of 85 seconds", msgs[0])
	}
	noToken(t, d, msgs)
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Errorf("StartDaemon called %d times after the timeout, want 0", n)
	}
	eventually(t, "daemon item enabled again", func() bool { return r.daemonItem(t).Enabled })
}

// FR-030: a failed Shutdown shows one message and starts nothing.
func TestRestartShutdownError(t *testing.T) {
	d := connectedDaemon(t, "")
	d.shutErr = errors.New("shutdown refused")
	r := startActions(t, d, "", true)
	r.l.paths[daemonProgram] = daemonPath

	r.sh.Click(MenuDaemon)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0], "shutdown refused") {
		t.Errorf("messages = %q, want one with the cause", msgs)
	}
	noToken(t, d, msgs)
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Errorf("StartDaemon called %d times, want 0", n)
	}
	eventually(t, "daemon item enabled again", func() bool { return r.daemonItem(t).Enabled })
}

// US2 scenario 6 / FR-026: "Start daemon" checks the lock, starts once, and the
// connection loop shows idle within 20 s.
func TestStartDaemonWhenDown(t *testing.T) {
	d := downDaemon()
	r := startActions(t, d, "", false)
	r.l.paths[daemonProgram] = daemonPath
	st := idleStatus(t)
	r.l.mu.Lock()
	r.l.onStart = func() { setUp(d, st) }
	r.l.mu.Unlock()
	if got := r.daemonItem(t); got.Text != "Start daemon" || !got.Enabled {
		t.Fatalf("daemon item = %+v, want enabled Start daemon", got)
	}
	t0 := r.clk.Now()

	r.sh.Click(MenuDaemon)

	eventually(t, "StartDaemon", func() bool { return countLaunch(r.l.Calls(), "StartDaemon:") >= 1 })
	r.advanceUntil(t, "idle icon", time.Second, 20, func() bool { return r.sh.Icon() == IconIdle })
	if elapsed := r.clk.Now().Sub(t0); elapsed > 20*time.Second {
		t.Errorf("start took %v of fake time, want at most 20s", elapsed)
	}

	calls := r.l.Calls()
	lock, start := -1, -1
	for i, c := range calls {
		switch {
		case c == "DaemonLockHeld" && lock < 0:
			lock = i
		case c == "StartDaemon:"+daemonPath && start < 0:
			start = i
		}
	}
	if lock < 0 || start < 0 || lock > start {
		t.Errorf("calls = %v, want DaemonLockHeld before StartDaemon:%s", calls, daemonPath)
	}
	if countLaunch(calls, "FindProgram:"+daemonProgram) < 1 {
		t.Errorf("calls = %v, want FindProgram:%s", calls, daemonProgram)
	}
	if n := d.Count("Shutdown"); n != 0 {
		t.Errorf("Shutdown called %d times for a start, want 0", n)
	}
}

// FR-028: "Start daemon" with the lock held -> no start and a message.
func TestStartDaemonLockHeld(t *testing.T) {
	d := downDaemon()
	r := startActions(t, d, "", false)
	r.l.paths[daemonProgram] = daemonPath
	r.l.SetLockHeld(true)

	r.sh.Click(MenuDaemon)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || strings.TrimSpace(msgs[0]) == "" {
		t.Errorf("messages = %q, want one message", msgs)
	}
	noToken(t, d, msgs)
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Errorf("StartDaemon called %d times with the lock held, want 0", n)
	}
	eventually(t, "daemon item enabled again", func() bool { return r.daemonItem(t).Enabled })
}

// FR-027: memortex not found -> one message with the searched folders.
func TestStartDaemonNotFound(t *testing.T) {
	d := downDaemon()
	r := startActions(t, d, "", false)
	r.l.mu.Lock()
	r.l.searched = []string{"dir-tray", "dir-path"}
	r.l.mu.Unlock()

	r.sh.Click(MenuDaemon)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 {
		t.Fatalf("messages = %q, want one", msgs)
	}
	for _, want := range []string{daemonProgram, "dir-tray", "dir-path"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("message %q does not contain %q", msgs[0], want)
		}
	}
	noToken(t, d, msgs)
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 0 {
		t.Errorf("StartDaemon called %d times, want 0", n)
	}
}

// FR-030: a start error shows one message with the cause; the tray runs on.
func TestStartDaemonError(t *testing.T) {
	d := downDaemon()
	r := startActions(t, d, "", false)
	r.l.mu.Lock()
	r.l.paths[daemonProgram] = daemonPath
	r.l.startErr = errors.New("access denied")
	r.l.mu.Unlock()

	r.sh.Click(MenuDaemon)

	r.waitMessages(t, 1)
	settleClicks()
	msgs := r.sh.Messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0], "access denied") {
		t.Errorf("messages = %q, want one with the cause", msgs)
	}
	noToken(t, d, msgs)
	eventually(t, "daemon item enabled again", func() bool { return r.daemonItem(t).Enabled })
}

// exeName adds the program suffix of the host system.
func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// FR-027: the tray folder wins over PATH.
func TestFindProgramInTrayFolderFirst(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, exeName(daemonProgram))
	if err := os.WriteFile(want, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	lookPath := func(string) (string, error) { return filepath.Join("elsewhere", "memortex"), nil }

	got, searched := findProgramIn(daemonProgram, dir, lookPath)

	if got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	if len(searched) == 0 || searched[0] != dir {
		t.Errorf("searched = %v, want the tray folder first", searched)
	}
}

// FR-027: not in the tray folder -> the PATH answer.
func TestFindProgramFallsBackToPath(t *testing.T) {
	dir := t.TempDir()
	onPath := filepath.Join("elsewhere", exeName(daemonProgram))
	lookPath := func(name string) (string, error) {
		if name != daemonProgram {
			t.Errorf("lookPath name = %q, want %q", name, daemonProgram)
		}
		return onPath, nil
	}

	got, _ := findProgramIn(daemonProgram, dir, lookPath)

	if got != onPath {
		t.Errorf("path = %q, want %q", got, onPath)
	}
}

// FR-027: nowhere -> empty path and the searched folders, tray folder first.
func TestFindProgramNotFound(t *testing.T) {
	dir := t.TempDir()
	lookPath := func(string) (string, error) { return "", errors.New("not found") }

	got, searched := findProgramIn(daemonProgram, dir, lookPath)

	if got != "" {
		t.Errorf("path = %q, want empty", got)
	}
	if len(searched) == 0 || searched[0] != dir {
		t.Errorf("searched = %v, want the tray folder first", searched)
	}
}

// Fake time of the check after a start (requirements 1-7 of the tiny spec
// 261226-tray-daemon-start-failure).
//
// @created-by T001
const (
	// startCheckLimit is how long the tray checks a started daemon.
	startCheckLimit = 10 * time.Second
	// startCheckPast is a fake time well after the limit.
	startCheckPast = startCheckLimit + 5*time.Second
)

// stepClock moves the fake clock by restartPoll until cond is true or d of fake
// time passed since from. It does not fail: the caller asserts the result.
//
// @created-by T001
func (r *ctlRig) stepClock(from time.Time, d time.Duration, cond func() bool) {
	for !cond() && r.clk.Now().Sub(from) < d {
		r.clk.Advance(restartPoll)
		time.Sleep(5 * time.Millisecond)
	}
}

// never makes stepClock run for the whole fake time.
//
// @created-by T001
func never() bool { return false }

// startDown clicks "Start daemon" on a daemon that does not answer and waits
// for the start command. onStart is the fake effect of the start. It returns
// the rig, the daemon and the fake time of the click.
//
// @created-by T001
func startDown(t *testing.T, onStart func(*actRig, *fakeDaemon)) (*actRig, *fakeDaemon, time.Time) {
	t.Helper()
	d := downDaemon()
	r := startActions(t, d, "", false)
	return r, d, clickStart(t, r, d, onStart)
}

// clickStart clicks "Start daemon" on the rig and waits for the start command.
// It returns the fake time of the click.
func clickStart(t *testing.T, r *actRig, d *fakeDaemon, onStart func(*actRig, *fakeDaemon)) time.Time {
	t.Helper()
	r.l.mu.Lock()
	r.l.paths[daemonProgram] = daemonPath
	if onStart != nil {
		r.l.onStart = func() { onStart(r, d) }
	}
	r.l.mu.Unlock()
	t0 := r.clk.Now()

	r.sh.Click(MenuDaemon)

	eventually(t, "StartDaemon", func() bool { return countLaunch(r.l.Calls(), "StartDaemon:") >= 1 })
	return t0
}

// lockProbesAfterStart counts the lock checks after the start command.
//
// @created-by T001
func lockProbesAfterStart(calls []string) int {
	n, started := 0, false
	for _, c := range calls {
		switch {
		case strings.HasPrefix(c, "StartDaemon:"):
			started = true
		case c == "DaemonLockHeld" && started:
			n++
		}
	}
	return n
}

// wantStoppedMessage fails unless there is exactly one message and it is the
// "daemon stopped after the start" message (requirement 6).
//
// @created-by T001
func wantStoppedMessage(t *testing.T, d *fakeDaemon, msgs []string) {
	t.Helper()
	noToken(t, d, msgs)
	if len(msgs) != 1 {
		t.Fatalf("messages = %q, want exactly one", msgs)
	}
	for _, want := range []string{"memortex.log", "Open logs", "memortex run"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("message %q does not contain %q", msgs[0], want)
		}
	}
}

// Requirement 4: the lock stays free and Status does not answer for 10 s: one
// message.
//
// @created-by T001
func TestStartCheckNoAnswerShowsMessage(t *testing.T) {
	r, d, t0 := startDown(t, nil)

	r.stepClock(t0, startCheckLimit-2*restartPoll, never)
	settleClicks()
	if m := r.sh.Messages(); len(m) != 0 {
		t.Fatalf("message before the %v end: %q", startCheckLimit, m)
	}
	r.stepClock(t0, startCheckPast, func() bool { return len(r.sh.Messages()) >= 1 })
	settleClicks()

	wantStoppedMessage(t, d, r.sh.Messages())
	r.advanceUntil(t, "daemon item enabled again", restartPoll, 40, func() bool { return r.daemonItem(t).Enabled })
}

// Requirement 3: the lock was held after the start and is free again: one
// message before the 10 s end.
//
// @created-by T001
func TestStartCheckLockFreedShowsMessageAtOnce(t *testing.T) {
	r, d, t0 := startDown(t, func(r *actRig, _ *fakeDaemon) { r.l.SetLockHeld(true) })

	r.stepClock(t0, 3*time.Second, func() bool { return lockProbesAfterStart(r.l.Calls()) >= 2 })
	settleClicks()
	if m := r.sh.Messages(); len(m) != 0 {
		t.Fatalf("message while the lock is held: %q", m)
	}
	r.l.SetLockHeld(false)
	r.stepClock(t0, startCheckLimit-2*restartPoll, func() bool { return len(r.sh.Messages()) >= 1 })
	settleClicks()

	wantStoppedMessage(t, d, r.sh.Messages())
	if elapsed := r.clk.Now().Sub(t0); elapsed >= startCheckLimit {
		t.Errorf("message after %v of fake time, want less than %v", elapsed, startCheckLimit)
	}
	r.stepClock(t0, startCheckPast, never)
	settleClicks()
	wantStoppedMessage(t, d, r.sh.Messages())
}

// Requirement 5: the lock stays held and Status does not answer for more than
// 10 s: no message and the daemon item works again.
//
// @created-by T001
func TestStartCheckLockHeldNoMessage(t *testing.T) {
	r, logs := startOpenUI(t, false) // a down daemon and a log buffer
	d := r.d
	t0 := clickStart(t, r, d, func(r *actRig, _ *fakeDaemon) { r.l.SetLockHeld(true) })

	r.stepClock(t0, startCheckPast, never)
	r.advanceUntil(t, "daemon item enabled again", restartPoll, 40, func() bool { return r.daemonItem(t).Enabled })
	settleClicks()

	msgs := r.sh.Messages()
	noToken(t, d, msgs)
	if len(msgs) != 0 {
		t.Errorf("messages = %q, want none", msgs)
	}
	const line = "daemon does not answer yet, the lock is held"
	if n := strings.Count(logs.String(), line); n != 1 {
		t.Errorf("log line %q written %d times, want 1; log:\n%s", line, n, logs.String())
	}
}

// Requirement 2: Status answers: no message. The lock probe reports a free
// lock here, so only the Status answer prevents the message.
//
// @created-by T001
func TestStartCheckStatusAnswersNoMessage(t *testing.T) {
	st := idleStatus(t)
	r, d, t0 := startDown(t, func(_ *actRig, d *fakeDaemon) { setUp(d, st) })

	r.stepClock(t0, startCheckPast, never)
	r.advanceUntil(t, "daemon item enabled again", restartPoll, 40, func() bool { return r.daemonItem(t).Enabled })
	settleClicks()

	msgs := r.sh.Messages()
	noToken(t, d, msgs)
	if len(msgs) != 0 {
		t.Errorf("messages = %q, want none", msgs)
	}
}

// Requirement 2: the real adapter answers Status only after Rediscover. The
// check must run it, because the connection loop can wait 15 s before its next
// try. The check then ends long before its limit.
func TestStartCheckRediscoversNewDaemon(t *testing.T) {
	st := idleStatus(t)
	d := downDaemon()
	r := startActions(t, d, "", false)
	// Bring the connection loop to its longest retry delay.
	for i := range 4 {
		r.advanceWhenWaiting(t, connDelay(i))
		eventually(t, "connection retry", func() bool { return d.Count("Status") >= i+2 })
	}
	eventually(t, "the last retry timer", func() bool { return r.clk.Waiters() > 0 })

	t0 := clickStart(t, r, d, func(r *actRig, d *fakeDaemon) {
		r.l.SetLockHeld(true)
		d.mu.Lock()
		d.onRediscover = func() { setUp(d, st) }
		d.mu.Unlock()
	})
	eventually(t, "daemon item disabled during the check", func() bool { return !r.daemonItem(t).Enabled })

	const early = startCheckLimit / 4
	r.stepClock(t0, early, func() bool { return r.daemonItem(t).Enabled })
	settleClicks()

	if !r.daemonItem(t).Enabled {
		t.Errorf("daemon item still disabled after %v of fake time", early)
	}
	msgs := r.sh.Messages()
	noToken(t, d, msgs)
	if len(msgs) != 0 {
		t.Errorf("messages = %q, want none", msgs)
	}
}

// Requirement 7: "Restart daemon" where the new daemon stops at once: one
// message.
//
// @created-by T001
func TestRestartCheckNewDaemonStopsShowsMessage(t *testing.T) {
	d := connectedDaemon(t, "")
	r := startActions(t, d, "", true)
	r.l.paths[daemonProgram] = daemonPath
	r.l.SetLockHeld(true)
	d.mu.Lock()
	d.onShutdown = func() {
		setDown(d)
		r.l.SetLockHeld(false)
	}
	d.mu.Unlock()

	r.sh.Click(MenuDaemon)

	r.advanceUntil(t, "StartDaemon", restartPoll, 40, func() bool {
		return countLaunch(r.l.Calls(), "StartDaemon:") >= 1
	})
	t0 := r.clk.Now()
	r.stepClock(t0, startCheckPast, func() bool { return len(r.sh.Messages()) >= 1 })
	settleClicks()

	wantStoppedMessage(t, d, r.sh.Messages())
	if n := countLaunch(r.l.Calls(), "StartDaemon:"); n != 1 {
		t.Errorf("StartDaemon called %d times, want 1", n)
	}
	r.advanceUntil(t, "daemon item enabled again", restartPoll, 40, func() bool { return r.daemonItem(t).Enabled })
}

// Requirement 7: a tray exit during the check ends it at once with no message.
//
// @created-by T001
func TestStartCheckStopNoMessage(t *testing.T) {
	r, d, t0 := startDown(t, nil)
	r.stepClock(t0, 2*time.Second, never)

	done := make(chan struct{})
	go func() { r.c.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Stop did not return within 1s during the check")
	}
	r.stepClock(t0, startCheckPast, never)
	settleClicks()

	msgs := r.sh.Messages()
	noToken(t, d, msgs)
	if len(msgs) != 0 {
		t.Errorf("messages = %q, want none after Stop", msgs)
	}
}
