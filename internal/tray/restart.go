package tray

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shod/memortex/internal/config"
)

// Restart and start timing (R8).
//
// @created-by T028
// @modified-by T003
// @modified-by T002
// @spec FR-025
// @spec FR-028
const (
	// daemonProgram is the name of the daemon program (R7).
	daemonProgram = "memortex"
	// restartPoll is the time between two checks while the daemon stops.
	restartPoll = 250 * time.Millisecond
	// restartMargin is added to the daemon stop limit. It covers the exit grace
	// of the daemon watchdog.
	//
	// @created-by T003
	restartMargin = 10 * time.Second
	// startCheckWait is how long the tray checks a daemon after the start
	// command.
	//
	// @created-by T002
	startCheckWait = 10 * time.Second
	// stoppedAfterStartMessage is shown when a started daemon stops. It is a
	// fixed text: it must not hold a token or text from the log.
	//
	// @created-by T002
	stoppedAfterStartMessage = "The daemon stopped after the start. " +
		"Choose \"Open logs\" and read memortex.log. " +
		"If the log shows no error, run \"memortex run\" in a terminal."
)

// restartWaitFor returns the wait of a restart for the configuration: the
// daemon stop limit plus restartMargin. A zero or negative shutdown_timeout
// counts as the default.
//
// @created-by T001
// @modified-by T003
func restartWaitFor(cfg config.Config) time.Duration {
	timeout := cfg.ShutdownTimeout
	if timeout <= 0 {
		timeout = config.DefaultShutdownTimeout
	}
	return config.StopLimit(timeout) + restartMargin
}

// daemonAction runs the "Restart daemon" or "Start daemon" click. connected
// tells which one: restart when the daemon answers, start otherwise. It runs
// off the render loop and ends when ctx is cancelled.
//
// @created-by T035
// @modified-by T036
// @spec FR-025
// @spec FR-028
func (c *Controller) daemonAction(ctx context.Context, connected bool) {
	if connected {
		c.restartDaemon(ctx)
		return
	}
	c.startDaemon(ctx)
}

// setBusy reports a new busy value to the reducer.
//
// @created-by T036
func (c *Controller) setBusy(ctx context.Context, b Busy) {
	select {
	case c.in <- BusyChanged{Busy: b}:
	case <-ctx.Done():
	}
}

// restartDaemon stops the daemon, waits until it does not answer and the lock
// is free, and starts it once (R8). It waits for c.restartWait; zero means the
// wait for the default shutdown_timeout. A timeout or an error shows one
// message and starts nothing.
//
// @created-by T036
// @modified-by T003
// @spec FR-025
// @spec FR-028
// @spec FR-030
func (c *Controller) restartDaemon(ctx context.Context) {
	c.setBusy(ctx, BusyRestarting)
	defer func() {
		if ctx.Err() == nil {
			c.setBusy(ctx, BusyNone)
		}
	}()

	path, ok := c.findDaemon(ctx)
	if !ok {
		return
	}

	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	err := c.api.Shutdown(rctx)
	cancel()
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		c.log.Warn("shutdown failed", "err", err)
		c.message(ctx, "Cannot stop the daemon: "+err.Error()+".")
		return
	}

	wait := c.restartWait
	if wait <= 0 {
		wait = restartWaitFor(config.Config{})
	}
	deadline := c.clock.Now().Add(wait)
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.clock.After(restartPoll):
		}
		if c.daemonStopped(ctx) {
			break
		}
		if !c.clock.Now().Before(deadline) {
			c.log.Warn("daemon did not stop in time")
			c.message(ctx, fmt.Sprintf("The daemon did not stop within %d seconds. It was not started again. "+
				"Choose \"Start daemon\" later.", int(wait/time.Second)))
			return
		}
	}
	c.launchDaemon(ctx, path)
}

// startDaemon starts the daemon when no other one holds the lock.
//
// @created-by T036
// @spec FR-026
// @spec FR-027
// @spec FR-028
// @spec FR-030
func (c *Controller) startDaemon(ctx context.Context) {
	c.setBusy(ctx, BusyStarting)
	defer func() {
		if ctx.Err() == nil {
			c.setBusy(ctx, BusyNone)
		}
	}()

	c.log.Info("start daemon clicked")
	path, ok := c.findDaemon(ctx)
	if !ok {
		return
	}
	c.launchDaemon(ctx, path)
}

// findDaemon looks for the daemon program. When it is missing, it shows one
// message with the searched folders and returns false.
func (c *Controller) findDaemon(ctx context.Context) (string, bool) {
	path, searched := c.launcher.FindProgram(daemonProgram)
	if path != "" {
		c.log.Info("daemon program found", "path", path)
		return path, true
	}
	c.log.Warn("daemon program not found", "searched", strings.Join(searched, ", "))
	c.message(ctx, daemonProgram+" was not found in: "+strings.Join(searched, ", ")+".")
	return "", false
}

// daemonStopped reports whether the daemon gives no answer and the lock is free.
//
// @modified-by T002
func (c *Controller) daemonStopped(ctx context.Context) bool {
	return !c.daemonAnswers(ctx) && !c.launcher.DaemonLockHeld()
}

// daemonAnswers reports whether one Status read succeeds.
//
// @created-by T002
func (c *Controller) daemonAnswers(ctx context.Context) bool {
	rctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	_, err := c.api.Status(rctx)
	return err == nil
}

// launchDaemon probes the lock, starts the program once and checks that the
// daemon does not stop right after the start.
//
// @modified-by T003
// @modified-by T002
func (c *Controller) launchDaemon(ctx context.Context, path string) {
	if ctx.Err() != nil {
		return
	}
	if c.launcher.DaemonLockHeld() {
		c.log.Warn("daemon lock is held, start skipped", "path", path)
		c.message(ctx, "A daemon process still runs, so a new one was not started. "+
			"A daemon that is stopping ends on its own. Try again later.")
		return
	}
	if err := c.launcher.StartDaemon(path); err != nil {
		c.log.Warn("daemon start failed", "path", path, "err", err)
		c.message(ctx, "Cannot start the daemon: "+err.Error()+".")
		return
	}
	c.log.Info("daemon start command sent", "path", path)
	c.checkStarted(ctx)
}

// checkStarted checks a started daemon every restartPoll for at most
// startCheckWait. It ends with no message when the daemon answers or ctx is
// cancelled. It shows one message when the daemon stopped: the lock was held
// and is free again, or the limit ends with a free lock and no answer. A lock
// that is still held at the limit means a slow start or an API that is off.
//
// @created-by T002
func (c *Controller) checkStarted(ctx context.Context) {
	deadline := c.clock.Now().Add(startCheckWait)
	wasHeld := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.clock.After(restartPoll):
		}
		// The real adapter has no client for the new daemon until Rediscover
		// finds it, and the connection loop can wait 15 s before it tries.
		_ = c.api.Rediscover()
		if c.daemonAnswers(ctx) {
			return
		}
		held := c.launcher.DaemonLockHeld()
		if ctx.Err() != nil {
			return
		}
		wasHeld = wasHeld || held
		expired := !c.clock.Now().Before(deadline)
		if !held && (wasHeld || expired) {
			c.log.Warn("daemon stopped after the start")
			c.message(ctx, stoppedAfterStartMessage)
			return
		}
		if expired {
			c.log.Warn("daemon does not answer yet, the lock is held")
			return
		}
	}
}

// message shows one message in the shell, unless the tray is stopping.
func (c *Controller) message(ctx context.Context, text string) {
	if ctx.Err() != nil {
		return
	}
	c.shell.ShowMessage(text)
}
