package app

import (
	"bytes"
	"context"
	"log/slog"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// idleTicks is the number of scheduler ticks the idle test waits for.
const idleTicks = 5

// idleHeapLimit is the heap budget of an idle daemon (NFR-03).
const idleHeapLimit = 32 << 20

// warmupTicks is the number of scheduler ticks before the idle test takes its
// goroutine baseline.
const warmupTicks = 2

// settledGoroutines polls runtime.NumGoroutine for up to limit. It returns as
// soon as the count is at most want; with want 0 it returns the lowest count
// seen in the whole limit.
func settledGoroutines(want int, limit time.Duration) int {
	lowest := runtime.NumGoroutine()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if want > 0 && lowest <= want {
			return lowest
		}
		time.Sleep(10 * time.Millisecond)
		lowest = min(lowest, runtime.NumGoroutine())
	}
	return lowest
}

// TestIdleDaemonResources runs the real daemon path with no sources and a fast
// tick, waits for five ticks and checks that the goroutine count is stable and
// the heap stays small (research R14).
//
// @created-by T051
// @spec NFR-03
// @spec SC-007
func TestIdleDaemonResources(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir(), LogLevel: "info"}
	var ticks atomic.Int64
	ticked := make(chan struct{}, 64)
	ready := make(chan int, 1)
	hooks := &runHooks{
		tick: 20 * time.Millisecond,
		afterTick: func() {
			ticks.Add(1)
			select {
			case ticked <- struct{}{}:
			default:
			}
		},
		afterReady: func(*slog.Logger) { ready <- runtime.NumGoroutine() },
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, cfg, &stderr, hooks) }()

	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("daemon was not ready within 10s")
	}

	timeout := time.After(10 * time.Second)
	waitTicks := func(n int64) {
		for ticks.Load() < n {
			select {
			case <-ticked:
			case <-timeout:
				t.Fatalf("saw %d ticks within 10s, want %d", ticks.Load(), n)
			}
		}
	}
	// Take the baseline after warm-up ticks: by then the carder waits in its
	// idle loop and the first scheduler pass is done. A baseline taken at ready
	// time misses these goroutines and made the test flaky.
	waitTicks(warmupTicks)
	baseline := settledGoroutines(0, 200*time.Millisecond)
	waitTicks(warmupTicks + idleTicks)

	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	// A short goroutine of the current tick may still run, so wait up to 2s for
	// the count to settle. A real leak grows with every tick and stays.
	if got := settledGoroutines(baseline+2, 2*time.Second); got > baseline+2 {
		t.Errorf("goroutines = %d after %d ticks, want <= %d (baseline %d + 2)", got, idleTicks, baseline+2, baseline)
	}
	if ms.HeapAlloc >= idleHeapLimit {
		t.Errorf("HeapAlloc = %d bytes, want < %d", ms.HeapAlloc, idleHeapLimit)
	}

	cancel()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Errorf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}
}

// TestRunCommandSetsMemoryLimit checks that the run command applies the soft
// memory limit (research R14) and runDaemonWith does not.
//
// @created-by T051
// @spec NFR-03
func TestRunCommandSetsMemoryLimit(t *testing.T) {
	old := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(old)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the run command returns at once
	var stderr bytes.Buffer
	cfg := config.Config{DataDir: t.TempDir(), LogLevel: "info"}

	debug.SetMemoryLimit(1 << 40)
	runDaemonWith(ctx, cfg, &stderr, &runHooks{})
	if got := debug.SetMemoryLimit(-1); got != 1<<40 {
		t.Errorf("runDaemonWith changed the memory limit to %d", got)
	}
	runCommand(ctx, cmdEnv{Config: cfg, Stderr: &stderr}, nil)
	if got := debug.SetMemoryLimit(-1); got != idleMemoryLimit {
		t.Errorf("memory limit after runCommand = %d, want %d", got, idleMemoryLimit)
	}
}
