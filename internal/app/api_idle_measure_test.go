//go:build apiidle

package app

import (
	"context"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
)

// @created-by T062
// @spec SC-004

// idleStreams is the number of open /events streams in the idle check.
const idleStreams = 3

// idleDefaultMinutes is the length of the idle window (SC-004).
const idleDefaultMinutes = 10

// idleMaxMemoryBytes is the memory limit of SC-004: 100 MB.
const idleMaxMemoryBytes = 100 << 20

// idleMaxCPUPercent is the CPU limit of SC-004, as a share of one core.
const idleMaxCPUPercent = 1.0

// idleCPUSeconds returns the CPU time the Go runtime of this process has used:
// total CPU time minus idle time (runtime/metrics). The daemon runs in this
// process, so the number covers the daemon, the three clients and the test.
//
// @created-by T062
// @spec SC-004
func idleCPUSeconds(t *testing.T) float64 {
	t.Helper()
	samples := []metrics.Sample{
		{Name: "/cpu/classes/total:cpu-seconds"},
		{Name: "/cpu/classes/idle:cpu-seconds"},
	}
	metrics.Read(samples)
	for _, s := range samples {
		if s.Value.Kind() != metrics.KindFloat64 {
			t.Fatalf("metric %s is not available (kind %v)", s.Name, s.Value.Kind())
		}
	}
	return samples[0].Value.Float64() - samples[1].Value.Float64()
}

// idleMemoryBytes returns the memory the Go runtime got from the OS
// (MemStats.Sys). It is an upper bound of the live heap, not the process RSS.
//
// @created-by T062
// @spec SC-004
func idleMemoryBytes() uint64 {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.Sys
}

// idleWindow returns the length of the idle window. MEMORTEX_IDLE_MINUTES
// overrides the default of 10 minutes (for a short smoke run).
//
// @created-by T062
func idleWindow(t *testing.T) time.Duration {
	t.Helper()
	minutes := idleDefaultMinutes
	if v := os.Getenv("MEMORTEX_IDLE_MINUTES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			t.Fatalf("MEMORTEX_IDLE_MINUTES = %q, want a whole number of minutes >= 1", v)
		}
		minutes = n
	}
	return time.Duration(minutes) * time.Minute
}

// TestAPIIdleResources starts the daemon with the API, opens three /events
// streams, makes no other request, and waits for the idle window. Then it checks
// that memory is at most 100 MB and the average CPU use is below 1 % of one
// core (SC-004). It runs only with -tags apiidle, because it takes 10 minutes.
//
// @created-by T062
// @spec SC-004
func TestAPIIdleResources(t *testing.T) {
	window := idleWindow(t)

	cfg := apiTestConfig(t, loopbackPort(t))
	// An empty registry: no collector reads the real machine, so the daemon has
	// no work and the check measures the idle API only.
	d := startEventsDaemon(t, cfg, &runHooks{registry: scheduler.NewRegistry()})

	// The daemon opened the first stream. Open the other streams.
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	sctx, scancel := context.WithCancel(context.Background())
	t.Cleanup(scancel)
	streams := []*apiclient.Stream{d.stream}
	for len(streams) < idleStreams {
		s, err := apiclient.New(ep).Events(sctx)
		if err != nil {
			t.Fatalf("Events: %v", err)
		}
		streams = append(streams, s)
	}
	// Read the events, so a full channel never blocks the hub.
	for _, s := range streams {
		go func() {
			for range s.C() {
			}
		}()
	}

	// Let the start-up work (first pass, GC) end before the first sample.
	time.Sleep(3 * time.Second)
	runtime.GC()

	startCPU := idleCPUSeconds(t)
	startMem := idleMemoryBytes()
	startAt := time.Now()
	t.Logf("idle window %s, %d streams, no requests", window, len(streams))

	time.Sleep(window)

	elapsed := time.Since(startAt)
	// The CPU classes are updated at the end of a GC cycle, so force one.
	runtime.GC()
	cpu := idleCPUSeconds(t) - startCPU
	endMem := idleMemoryBytes()
	cpuPercent := 100 * cpu / elapsed.Seconds()

	t.Logf("memory (runtime Sys, not RSS): start=%.1f MB end=%.1f MB limit=%d MB",
		float64(startMem)/(1<<20), float64(endMem)/(1<<20), idleMaxMemoryBytes>>20)
	t.Logf("cpu: used=%.3f s over %s, average=%.3f %% of one core, limit=%.1f %%",
		cpu, elapsed.Round(time.Second), cpuPercent, idleMaxCPUPercent)

	for i, s := range streams {
		if err := s.Err(); err != nil {
			t.Errorf("stream %d ended during the idle window: %v", i, err)
		}
	}
	if endMem > idleMaxMemoryBytes {
		t.Errorf("memory = %.1f MB, want <= %d MB", float64(endMem)/(1<<20), idleMaxMemoryBytes>>20)
	}
	if cpuPercent >= idleMaxCPUPercent {
		t.Errorf("average CPU = %.3f %%, want < %.1f %%", cpuPercent, idleMaxCPUPercent)
	}
}
