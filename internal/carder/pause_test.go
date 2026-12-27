package carder

import (
	"sync/atomic"
	"testing"
	"time"
)

// @created-by T045
// @modified-by T053
// @spec FR-021

// pauseWait caps every wait in these tests.
const pauseWait = 5 * time.Second

// pausedCarder returns a Carder whose user pause follows flag.
func (r *retryFix) pausedCarder(flag *atomic.Bool) *Carder {
	return New(r.st, r.prov, WithClock(r.clock), WithPaused(flag.Load))
}

// TestPausedTakesNoBatchAndStoresPausedUser checks FR-021: while the user pause
// is on, RunOnce takes no batch, makes no provider call and stores paused_user.
func TestPausedTakesNoBatchAndStoresPausedUser(t *testing.T) {
	r := newRetryFix(t)
	item, seg := r.seed()
	r.pushCards(1, 0.001)
	var paused atomic.Bool
	paused.Store(true)
	c := r.pausedCarder(&paused)

	for range 3 {
		if r.run(c) {
			t.Fatal("RunOnce took a batch while the user pause was on")
		}
	}

	if n := r.prov.callCount(); n != 0 {
		t.Errorf("provider calls = %d while paused, want 0", n)
	}
	r.wantState("paused_user", "", nil)
	if g := r.status(seg); g.Status != "pending" {
		t.Errorf("segment status = %q while paused, want pending (untouched)", g.Status)
	}
	if got := len(r.cards(item)); got != 0 {
		t.Errorf("cards = %d while paused, want 0", got)
	}
}

// TestPausedBatchInProgressEndsNormally checks FR-021: a pause that starts while
// a batch is being made does not cancel it. The card is stored. The next pass
// takes no batch.
func TestPausedBatchInProgressEndsNormally(t *testing.T) {
	r := newRetryFix(t)
	r.seed()
	r.seedItems(1) // a second item that must wait for the end of the pause
	r.pushCards(2, 0.001)
	r.prov.block = make(chan struct{})
	var paused atomic.Bool
	c := r.pausedCarder(&paused)

	type result struct {
		took bool
		err  error
	}
	done := make(chan result, 1)
	go func() {
		took, err := c.RunOnce(t.Context())
		done <- result{took, err}
	}()

	// Wait until the batch is inside the provider call, then turn the pause on.
	deadline := time.Now().Add(pauseWait)
	for r.prov.callCount() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the batch did not reach the provider call")
		}
		time.Sleep(5 * time.Millisecond)
	}
	paused.Store(true)
	close(r.prov.block)

	select {
	case res := <-done:
		if res.err != nil || !res.took {
			t.Fatalf("RunOnce = %v, %v; want true, nil (the batch ends normally)", res.took, res.err)
		}
	case <-time.After(pauseWait):
		t.Fatal("RunOnce did not return after the provider answered")
	}
	r.wantCards(1) // the batch in progress is stored

	if r.run(c) {
		t.Error("RunOnce took a new batch after the pause started")
	}
	if n := r.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1", n)
	}
	r.wantState("paused_user", "", nil)
}

// TestWakeEndsIdleWaitOnPauseAndResume checks FR-021: Wake makes an idle Run
// look at the user pause at once, without waiting for idleWait. The fake clock
// never advances in this test, so only Wake can end the wait.
func TestWakeEndsIdleWaitOnPauseAndResume(t *testing.T) {
	r := newRetryFix(t)
	var paused atomic.Bool
	c := r.pausedCarder(&paused)
	startRun(t, c)
	waitFor(t, "the carder waits on the fake clock", func() bool { return r.clock.waiting() >= 1 })

	storedState := func() string {
		status, err := r.st.CarderStatus(t.Context(), "")
		if err != nil {
			t.Fatalf("CarderStatus: %v", err)
		}

		return status.State.State
	}

	paused.Store(true)
	c.Wake()
	waitFor(t, "the state becomes paused_user after Wake", func() bool { return storedState() == "paused_user" })

	item, _ := r.seed()
	r.pushCards(1, 0.001)
	paused.Store(false)
	c.Wake()
	waitFor(t, "the waiting segment is carded after the resume", func() bool { return len(r.cards(item)) == 1 })
}

// TestWakeWithoutRunDoesNotBlock checks that Wake is safe to call at any time.
func TestWakeWithoutRunDoesNotBlock(t *testing.T) {
	r := newRetryFix(t)
	c := r.carder()
	for range 3 {
		c.Wake()
	}
}

// TestResumeWorksAgainAndLeavesPausedUser checks FR-021: when the pause is off
// again the carder takes the waiting batches and the state leaves paused_user.
func TestResumeWorksAgainAndLeavesPausedUser(t *testing.T) {
	r := newRetryFix(t)
	item, _ := r.seed()
	r.pushCards(1, 0.001)
	var paused atomic.Bool
	paused.Store(true)
	c := r.pausedCarder(&paused)

	if r.run(c) {
		t.Fatal("RunOnce took a batch while the user pause was on")
	}
	r.wantState("paused_user", "", nil)

	paused.Store(false)
	if !r.run(c) {
		t.Fatal("RunOnce took no batch after the resume")
	}
	if got := len(r.cards(item)); got != 1 {
		t.Errorf("cards = %d after the resume, want 1", got)
	}
	if r.run(c) {
		t.Error("RunOnce took a batch from an empty queue")
	}
	// The queue is empty: the state is idle, no longer paused_user.
	r.wantState("idle", "", nil)
}
