package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeRunner is a Runner whose Run ends at ctx.Done (or at once with err).
//
// @created-by T026
type fakeRunner struct {
	err     error
	failNow bool
	ended   chan struct{}
}

func newFakeRunner(err error, failNow bool) *fakeRunner {
	return &fakeRunner{err: err, failNow: failNow, ended: make(chan struct{})}
}

func (f *fakeRunner) Run(ctx context.Context) error {
	defer close(f.ended)
	if !f.failNow {
		<-ctx.Done()
	}

	return f.err
}

func (f *fakeRunner) Wait(timeout time.Duration) bool {
	select {
	case <-f.ended:
		return true
	case <-time.After(timeout):
		return false
	}
}

// TestRunnerGroupRunReturnsWhenAllEnd checks that Run waits for every Runner.
//
// @created-by T026
func TestRunnerGroupRunReturnsWhenAllEnd(t *testing.T) {
	a, b := newFakeRunner(nil, false), newFakeRunner(nil, false)
	g := runnerGroup{a, b}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()

	select {
	case err := <-done:
		t.Fatalf("Run returned before ctx was done: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if !g.Wait(time.Second) {
		t.Fatal("Wait() = false after Run returned")
	}
}

// TestRunnerGroupFailureDoesNotStopOthers checks that one failed Runner leaves
// the others running and that its error is returned at the end.
//
// @created-by T026
func TestRunnerGroupFailureDoesNotStopOthers(t *testing.T) {
	boom := errors.New("boom")
	failing, steady := newFakeRunner(boom, true), newFakeRunner(nil, false)
	g := runnerGroup{failing, steady}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()

	<-failing.ended
	select {
	case err := <-done:
		t.Fatalf("Run returned while a Runner was still running: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, boom) {
			t.Fatalf("Run() = %v, want boom", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

// TestRunnerGroupWaitTimeout checks that Wait reports false while a Runner runs.
//
// @created-by T026
func TestRunnerGroupWaitTimeout(t *testing.T) {
	g := runnerGroup{newFakeRunner(nil, false)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = g.Run(ctx) }()

	if g.Wait(20 * time.Millisecond) {
		t.Fatal("Wait() = true while a Runner is running")
	}
}
