package app

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
)

// slowStopProvider is a carder provider whose call ends some time after the
// daemon cancels it.
type slowStopProvider struct {
	answerProvider
	once     *sync.Once
	started  chan struct{}
	finished *atomic.Bool
}

// Call waits for the cancel, then needs some more time to end.
func (p slowStopProvider) Call(ctx context.Context, _ carder.Request) (carder.Response, error) {
	p.once.Do(func() { close(p.started) })
	<-ctx.Done()
	time.Sleep(300 * time.Millisecond)
	p.finished.Store(true)
	return carder.Response{}, ctx.Err()
}

// TestDaemonWithZeroShutdownTimeoutWaitsForJobs checks that a hand-built
// Config with no ShutdownTimeout gets the default: the stop waits for the
// running jobs, so nothing writes files after the daemon returned.
func TestDaemonWithZeroShutdownTimeoutWaitsForJobs(t *testing.T) {
	cfg, _ := seedExportDaemon(t, t.TempDir())
	provider := slowStopProvider{once: &sync.Once{}, started: make(chan struct{}), finished: &atomic.Bool{}}
	hooks := &runHooks{tick: 20 * time.Millisecond, provider: provider, exportClock: newFakeExportClock()}
	stop, _ := startExportDaemon(t, cfg, hooks)

	select {
	case <-provider.started:
	case <-time.After(exportDaemonDeadline):
		stop()
		t.Fatalf("no provider call within %v", exportDaemonDeadline)
	}
	stop()

	if !provider.finished.Load() {
		t.Error("the daemon returned while a job still ran")
	}
}
