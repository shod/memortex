package exthost

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
)

// jobLog is a log buffer that many goroutines can write.
type jobLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *jobLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *jobLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// manualClock is a JobClock whose ticks the test fires.
type manualClock struct {
	mu   sync.Mutex
	arms []chan time.Time
}

func (c *manualClock) After(time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.arms = append(c.arms, ch)
	return ch
}

// startRunner runs a runner and stops it at cleanup.
func startRunner(t *testing.T, r *JobRunner) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	go func() { _ = r.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if !r.Wait(5 * time.Second) {
			t.Errorf("runner did not stop")
		}
	})
}

func waitDone(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("pass did not end")
	}
}

// TestJobRunnerLogsFixedLines checks the log lines of a failed pass, a safe error and a panic.
//
// @created-by T023
func TestJobRunnerLogsFixedLines(t *testing.T) {
	logs := &jobLog{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	run := func(fn func(context.Context, ext.Daemon) error) {
		r := newJobRunner("m", ext.Job{Name: "j", Run: fn}, nil, &manualClock{}, nil, log)
		startRunner(t, r)
		waitDone(t, r.Trigger())
	}

	run(func(context.Context, ext.Daemon) error { return errors.New("secret-1") })
	run(func(context.Context, ext.Daemon) error { panic("secret-2") })
	run(func(context.Context, ext.Daemon) error {
		return &ext.SafeError{Text: "safe-3", Err: errors.New("secret-4")}
	})

	out := logs.String()
	if n := strings.Count(out, "module=m job=j"); n != 3 {
		t.Fatalf("log lines = %d, want 3:\n%s", n, out)
	}
	for _, secret := range []string{"secret-1", "secret-2", "secret-4"} {
		if strings.Contains(out, secret) {
			t.Fatalf("log holds %q:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "safe-3") {
		t.Fatalf("log misses the safe text:\n%s", out)
	}
}

// TestJobRunnerPausePolicy checks that PauseSkip skips a pass while paused and that PauseRun
// does not, and that a skipped pass still releases the waiter.
//
// @created-by T023
func TestJobRunnerPausePolicy(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy ext.PausePolicy
		want   int
	}{{"skip", ext.PauseSkip, 0}, {"run", ext.PauseRun, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			calls := 0
			job := ext.Job{Name: "j", Pause: tc.policy, Run: func(context.Context, ext.Daemon) error {
				mu.Lock()
				calls++
				mu.Unlock()
				return nil
			}}
			r := newJobRunner("m", job, nil, &manualClock{}, func() bool { return true }, slog.New(slog.DiscardHandler))
			startRunner(t, r)
			waitDone(t, r.Trigger())
			mu.Lock()
			defer mu.Unlock()
			if calls != tc.want {
				t.Fatalf("calls = %d, want %d", calls, tc.want)
			}
		})
	}
}

// TestJobRunnerTickRunsPass checks that a tick of the clock starts a pass and arms the next tick.
//
// @created-by T023
func TestJobRunnerTickRunsPass(t *testing.T) {
	ran := make(chan struct{}, 4)
	clock := &manualClock{}
	job := ext.Job{Name: "j", Interval: time.Minute, Run: func(context.Context, ext.Daemon) error {
		ran <- struct{}{}
		return nil
	}}
	r := newJobRunner("m", job, nil, clock, nil, slog.New(slog.DiscardHandler))
	startRunner(t, r)

	clock.arms[0] <- time.Time{}
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatalf("no pass after the tick")
	}
	waitDone(t, r.Trigger()) // the loop is idle again, so the second tick is armed
	clock.mu.Lock()
	n := len(clock.arms)
	clock.mu.Unlock()
	if n != 2 {
		t.Fatalf("armed ticks = %d, want 2", n)
	}
}
