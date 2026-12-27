package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/shod/memortex/internal/config"
)

const (
	// stopDumpMaxSize is the largest goroutine dump; longer stacks are cut.
	stopDumpMaxSize = 1 << 20
	// stopDumpFirstSize is the first buffer size of the goroutine dump.
	stopDumpFirstSize = 64 << 10
	// stopExitGrace is the longest time the watchdog waits for its log lines,
	// the dump file and the run.json removal before it calls exit.
	stopExitGrace = 5 * time.Second
)

// stopState is the outcome of the stop watchdog. It leaves stopRunning one time
// only, so a run has one outcome.
type stopState int

const (
	// stopRunning means that the stop sequence runs and the limit did not end.
	stopRunning stopState = iota
	// stopEnded means that done came first; the watchdog does not act.
	stopEnded
	// stopExpired means that the limit ended first; the process ends.
	stopExpired
)

// stopGuard is the stop watchdog: it puts a hard time limit on the whole stop
// sequence of the daemon, so the process never hangs with the run lock held.
//
// When the limit ends before done is called, it logs the error line "stop did
// not end in time, exiting" with the current step and the limit, writes the
// stacks of all goroutines to dumpPath (the file is replaced, at most 1 MiB),
// logs the file name, removes run.json (best effort) and calls exit with
// ExitFailure. A dump write error is logged and does not stop the exit. The
// stacks go only to the dump file, never to the log.
//
// The log lines, the dump and the run.json removal can block without a limit
// (a stuck console or disk). The watchdog waits for them for the grace time at
// most and then calls exit in any case.
//
// @created-by T001
// @modified-by T002
type stopGuard struct {
	logger *slog.Logger
	limit  time.Duration
	// grace is stopExitGrace in production and shorter in tests.
	grace         time.Duration
	dumpPath      string
	removeRunInfo func() error
	// exit is os.Exit in production and a fake in tests.
	exit func(code int)

	// finished is closed by done; it ends the timer goroutine.
	finished chan struct{}

	mu sync.Mutex
	// current is the name of the running stop step.
	current string
	// state is set one time, by done or by expire.
	state stopState
}

// newStopGuard builds a watchdog. It does not start the timer.
//
// @created-by T001
// @modified-by T002
func newStopGuard(logger *slog.Logger, limit time.Duration, dumpPath string,
	removeRunInfo func() error, exit func(code int),
) *stopGuard {
	return &stopGuard{
		logger:        logger,
		limit:         limit,
		grace:         stopExitGrace,
		dumpPath:      dumpPath,
		removeRunInfo: removeRunInfo,
		exit:          exit,
		finished:      make(chan struct{}),
	}
}

// start starts the timer of the watchdog in its own goroutine.
//
// @created-by T001
// @modified-by T002
func (g *stopGuard) start() {
	go func() {
		timer := time.NewTimer(g.limit)
		defer timer.Stop()
		select {
		case <-g.finished:
		case <-timer.C:
			g.expire()
		}
	}()
}

// step sets the current stop step; it is safe for concurrent use. The caller
// logs the "stop step" line.
//
// @created-by T001
// @modified-by T002
func (g *stopGuard) step(name string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.current = name
}

// done tells the watchdog that the stop sequence ended. It never blocks on the
// work of the watchdog and it may be called more than once. It returns true
// when the limit ended first: the process then ends, and the caller must use
// ExitFailure too, so that the exit code is the same whichever goroutine ends
// the process.
//
// @created-by T001
// @modified-by T002
func (g *stopGuard) done() (expired bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == stopRunning {
		g.state = stopEnded
		close(g.finished)
	}
	return g.state == stopExpired
}

// expire ends the process after the limit. It does nothing when done came
// first, because both the timer and done can be ready at the same time. It
// calls exit when report ends or when the grace time ends, whichever comes
// first. The mutex is not held during this work.
//
// @created-by T002
func (g *stopGuard) expire() {
	g.mu.Lock()
	if g.state != stopRunning {
		g.mu.Unlock()
		return
	}
	g.state = stopExpired
	current := g.current
	g.mu.Unlock()

	reported := make(chan struct{})
	go func() {
		defer close(reported)
		g.report(current)
	}()
	grace := time.NewTimer(g.grace)
	defer grace.Stop()
	select {
	case <-reported:
	case <-grace.C:
	}
	g.exit(ExitFailure)
}

// report logs the stop timeout with the step, writes the dump file and removes
// run.json. Each part can block; expire does not wait for it without a limit.
//
// @created-by T002
func (g *stopGuard) report(current string) {
	g.logger.Error("stop did not end in time, exiting",
		slog.String("step", current), slog.Duration("limit", g.limit))
	if err := g.writeDump(); err != nil {
		g.logger.Error("write of the stop dump failed", slog.Any("error", err))
	} else {
		g.logger.Info("stop dump written", slog.String("file", filepath.Base(g.dumpPath)))
	}
	if err := g.removeRunInfo(); err != nil {
		g.logger.Warn("remove of run.json failed", slog.Any("error", err))
	}
}

// writeDump writes the stacks of all goroutines to dumpPath and replaces the
// old file. It creates the logs folder when it is missing.
//
// @created-by T002
func (g *stopGuard) writeDump() error {
	if err := os.MkdirAll(filepath.Dir(g.dumpPath), 0o750); err != nil {
		return err
	}
	return os.WriteFile(g.dumpPath, goroutineStacks(), 0o600)
}

// goroutineStacks returns the stacks of all goroutines, cut at stopDumpMaxSize.
//
// @created-by T002
func goroutineStacks() []byte {
	for size := stopDumpFirstSize; ; size *= 2 {
		buf := make([]byte, min(size, stopDumpMaxSize))
		n := runtime.Stack(buf, true)
		if n < len(buf) || len(buf) == stopDumpMaxSize {
			return buf[:n]
		}
	}
}

// stopLimit is the time limit of the whole stop sequence; see
// config.StopLimit.
//
// @created-by T001
// @modified-by T002
func stopLimit(shutdownTimeout time.Duration) time.Duration {
	return config.StopLimit(shutdownTimeout)
}
