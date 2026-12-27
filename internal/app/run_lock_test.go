package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// TestRunDaemonLocked checks that runDaemon refuses to start when the lock is
// held: exit 4, the contract message, and no log file and no run.json.
//
// @created-by T026
// @spec FR-013
// @spec FR-014
func TestRunDaemonLocked(t *testing.T) {
	dir := t.TempDir()
	lock, err := platform.AcquireLock(config.LockPath(dir))
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer func() { _ = lock.Release() }()

	var stderr bytes.Buffer
	begin := time.Now()
	code := runDaemon(context.Background(), config.Config{DataDir: dir, LogLevel: "info"}, &stderr)
	if code != ExitAlreadyRunning {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitAlreadyRunning, stderr.String())
	}
	if d := time.Since(begin); d < lockRetryWindow/2 {
		t.Errorf("runDaemon gave up after %s, want a retry of about %s", d, lockRetryWindow)
	}
	// No run.json: the pid is unknown, the prefix stays.
	want := "memortex is already running (pid unknown, since unknown, data " + dir + ")"
	if got := strings.TrimSpace(stderr.String()); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
	for _, p := range []string{config.LogPath(dir), config.RunInfoPath(dir), config.StorePath(dir)} {
		if matches, _ := filepath.Glob(p); len(matches) != 0 {
			t.Errorf("%s exists, want none", p)
		}
	}
}

// TestAlreadyRunningMessageFromRunInfo checks that the message uses the pid and
// the start time from run.json.
//
// @created-by T026
// @spec FR-014
func TestAlreadyRunningMessageFromRunInfo(t *testing.T) {
	dir := t.TempDir()
	started := time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)
	if err := WriteRunInfo(config.RunInfoPath(dir), RunInfo{PID: 1234, StartedAt: started, DataDir: dir}); err != nil {
		t.Fatal(err)
	}
	want := "memortex is already running (pid 1234, since 2026-11-04T09:00:00Z, data " + dir + ")"
	if got := alreadyRunningMessage(dir); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

// TestRunDaemonCancelDuringLockRetry checks that a stop signal during the lock
// retry ends run cleanly: exit 0, no "already running" message, and no wait
// for the full retry window.
//
// @created-by T026
// @spec FR-003
// @spec FR-015
func TestRunDaemonCancelDuringLockRetry(t *testing.T) {
	dir := t.TempDir()
	lock, err := platform.AcquireLock(config.LockPath(dir))
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer func() { _ = lock.Release() }()

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(lockRetryStep, cancel)
	defer cancel()

	var stderr bytes.Buffer
	begin := time.Now()
	code := runDaemon(ctx, config.Config{DataDir: dir, LogLevel: "info"}, &stderr)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr.String())
	}
	if d := time.Since(begin); d >= lockRetryWindow {
		t.Errorf("runDaemon returned after %s, want before the retry window %s ends", d, lockRetryWindow)
	}
	if got := stderr.String(); got != "" {
		t.Errorf("stderr = %q, want empty", got)
	}
	for _, p := range []string{config.LogPath(dir), config.RunInfoPath(dir), config.StorePath(dir)} {
		if matches, _ := filepath.Glob(p); len(matches) != 0 {
			t.Errorf("%s exists, want none", p)
		}
	}
}

// TestAcquireLockWithRetryCancelled checks that a cancelled ctx ends the retry
// with ctx.Err(), not platform.ErrLocked.
//
// @created-by T026
// @spec FR-015
func TestAcquireLockWithRetryCancelled(t *testing.T) {
	path := config.LockPath(t.TempDir())
	lock, err := platform.AcquireLock(path)
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer func() { _ = lock.Release() }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := acquireLockWithRetry(ctx, path)
	if got != nil {
		_ = got.Release()
		t.Fatal("acquireLockWithRetry returned a lock, want none")
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if errors.Is(err, platform.ErrLocked) {
		t.Errorf("error = %v, want not ErrLocked", err)
	}
}

// TestRunDaemonFailureRemovesRunInfo checks that a start-up failure after the
// lock (here a bad log level) removes run.json and releases the lock.
//
// @created-by T026
// @spec FR-004
// @spec FR-014
func TestRunDaemonFailureRemovesRunInfo(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	code := runDaemon(context.Background(), config.Config{DataDir: dir, LogLevel: "bogus"}, &stderr)
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitFailure, stderr.String())
	}
	if _, err := os.Stat(config.RunInfoPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("run.json after a failed start: stat error = %v, want not exist", err)
	}
	held, err := platform.ProbeLock(config.LockPath(dir))
	if err != nil || held {
		t.Errorf("ProbeLock after a failed start = (%v, %v), want (false, nil)", held, err)
	}
}

// TestWriteOwnRunInfoWhileReaderHoldsFile checks that run.json is still written
// when a reader (a concurrent status) keeps the old file open for a moment. On
// Windows the replace fails with "Access is denied" until the reader closes it.
//
// @created-by T026
// @spec FR-004
// @spec FR-014
func TestWriteOwnRunInfoWhileReaderHoldsFile(t *testing.T) {
	dir := t.TempDir()
	path := config.RunInfoPath(dir)
	if err := WriteRunInfo(path, RunInfo{PID: 1, StartedAt: time.Now(), DataDir: dir}); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = reader.Close()
		close(closed)
	}()
	defer func() { <-closed }()

	if err := writeOwnRunInfo(path, dir); err != nil {
		t.Fatalf("writeOwnRunInfo while a reader holds the file: %v", err)
	}
	ri, err := ReadRunInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	if ri.PID != os.Getpid() {
		t.Errorf("run.json pid = %d, want %d", ri.PID, os.Getpid())
	}
}

// TestWatchSignals checks the signal rule: the first signal cancels the run
// with errStopSignal, the second one calls forced, and a closed stop channel
// ends the watcher without either.
//
// @created-by T030
// @spec FR-018
func TestWatchSignals(t *testing.T) {
	t.Run("first then second", func(t *testing.T) {
		sigs := make(chan os.Signal, 2)
		stop := make(chan struct{})
		defer close(stop)
		cancelled := make(chan error, 1)
		forced := make(chan struct{}, 1)
		go watchSignals(sigs, stop, func(err error) { cancelled <- err }, func() { forced <- struct{}{} })

		sigs <- os.Interrupt
		select {
		case err := <-cancelled:
			if !errors.Is(err, errStopSignal) {
				t.Errorf("cancel cause = %v, want errStopSignal", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("first signal did not cancel the run")
		}
		select {
		case <-forced:
			t.Fatal("forced stop after the first signal")
		case <-time.After(50 * time.Millisecond):
		}
		sigs <- os.Interrupt
		select {
		case <-forced:
		case <-time.After(5 * time.Second):
			t.Fatal("second signal did not force the stop")
		}
	})
	t.Run("stop closed", func(t *testing.T) {
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			watchSignals(make(chan os.Signal), stop, func(error) { t.Error("cancel called") }, func() { t.Error("forced called") })
			close(done)
		}()
		close(stop)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("watcher did not end")
		}
	})
}

// TestRunDaemonSignalBeforeStore checks that a stop signal that arrives before
// the store is open gives ExitOK and leaves no store file, run.json or log
// record of a started daemon.
//
// @created-by T030
// @spec FR-018
func TestRunDaemonSignalBeforeStore(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errStopSignal)

	var stderr bytes.Buffer
	code := runDaemon(ctx, config.Config{DataDir: dir, LogLevel: "info"}, &stderr)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr.String())
	}
	for _, p := range []string{config.StorePath(dir), config.RunInfoPath(dir)} {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s exists after an early stop (err = %v)", p, err)
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}
