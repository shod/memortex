package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeQualityStore is an in-memory qualityStore. block (when set) holds
// SaveQuality until it is closed.
//
// @created-by T018
type fakeQualityStore struct {
	mu      sync.Mutex
	cards   []store.QualityCardInput
	readErr error
	saveErr error

	saved    [][]store.QualityRow
	failures []string
	pages    []int64 // afterID of each QualityInput call

	started chan struct{} // receives one value when a build reads its first page
	block   chan struct{}
}

func newFakeQualityStore() *fakeQualityStore {
	return &fakeQualityStore{started: make(chan struct{}, 16)}
}

func (f *fakeQualityStore) GetSetting(context.Context, string) (string, bool, error) {
	return "", false, nil
}

func (f *fakeQualityStore) QualityInput(_ context.Context, afterID int64, limit int) ([]store.QualityCardInput, error) {
	f.mu.Lock()
	f.pages = append(f.pages, afterID)
	err := f.readErr
	var out []store.QualityCardInput
	for _, c := range f.cards {
		if c.ID > afterID && len(out) < limit {
			out = append(out, c)
		}
	}
	f.mu.Unlock()
	if afterID == 0 {
		f.started <- struct{}{}
	}
	return out, err
}

func (f *fakeQualityStore) SaveQuality(_ context.Context, rows []store.QualityRow, _ store.QualityBuildInfo) error {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, rows)
	return nil
}

func (f *fakeQualityStore) SaveQualityFailure(_ context.Context, errClass string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, errClass)
	return nil
}

func (f *fakeQualityStore) savedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.saved)
}

type qualityEvent struct {
	name  string
	attrs map[string]any
}

type qualityHarness struct {
	clock  *fakeExportClock
	runner *qualityRunner
	events chan qualityEvent
	cancel context.CancelFunc
	done   chan struct{}
}

func startQualityHarness(t *testing.T, st *fakeQualityStore) *qualityHarness {
	t.Helper()
	h := &qualityHarness{
		clock:  newFakeExportClock(),
		events: make(chan qualityEvent, 16),
		done:   make(chan struct{}),
	}
	publish := func(name string, attrs map[string]any) { h.events <- qualityEvent{name, attrs} }
	h.runner = newQualityRunner(h.clock, st, publish, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() {
		defer close(h.done)
		_ = h.runner.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h
}

func (h *qualityHarness) expectEvent(t *testing.T) qualityEvent {
	t.Helper()
	select {
	case e := <-h.events:
		return e
	case <-time.After(exportWait):
		t.Fatal("expected a quality.built event, none arrived")
		return qualityEvent{}
	}
}

func (h *qualityHarness) expectNoEvent(t *testing.T) {
	t.Helper()
	select {
	case <-h.events:
		t.Fatal("unexpected quality.built event")
	case <-time.After(exportSettle):
	}
}

func (h *qualityHarness) waitPending(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(exportWait)
	for h.clock.pending() != n {
		if time.Now().After(deadline) {
			t.Fatalf("pending timers = %d, want %d", h.clock.pending(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestQualityRunnerBuildsOneMinuteAfterStart(t *testing.T) {
	st := newFakeQualityStore()
	st.cards = []store.QualityCardInput{{ID: 1, Title: "a", Summary: "short"}}
	h := startQualityHarness(t, st)
	h.waitPending(t, 1)

	h.clock.advance(qualityFirstDelay - time.Second)
	h.expectNoEvent(t)
	h.clock.advance(time.Second)
	e := h.expectEvent(t)
	if e.name != apiproto.EventQualityBuilt || e.attrs["status"] != "ok" {
		t.Fatalf("event = %+v, want quality.built with status ok", e)
	}
	if _, ok := e.attrs["built_at"]; !ok {
		t.Fatalf("event has no built_at: %+v", e.attrs)
	}
	if got := st.savedCount(); got != 1 {
		t.Fatalf("saved builds = %d, want 1", got)
	}
}

func TestQualityRunnerBuildsEveryHour(t *testing.T) {
	h := startQualityHarness(t, newFakeQualityStore())
	h.waitPending(t, 1)
	h.clock.advance(qualityFirstDelay)
	h.expectEvent(t)

	h.waitPending(t, 1)
	h.clock.advance(qualityInterval - time.Second)
	h.expectNoEvent(t)
	h.clock.advance(time.Second)
	h.expectEvent(t)

	// The runner publishes the event before it arms the next timer. Wait for
	// the timer, or the advance below hits no timer and the test times out.
	h.waitPending(t, 1)
	h.clock.advance(qualityInterval)
	h.expectEvent(t)
}

func TestQualityRunnerWakeBuildsAtOnce(t *testing.T) {
	h := startQualityHarness(t, newFakeQualityStore())
	h.waitPending(t, 1)
	h.runner.RequestRebuild()
	h.expectEvent(t)
	h.expectNoEvent(t)
}

func TestQualityRunnerWakeDuringBuildQueuesOneMore(t *testing.T) {
	st := newFakeQualityStore()
	st.block = make(chan struct{})
	h := startQualityHarness(t, st)
	h.waitPending(t, 1)

	h.runner.Wake()
	<-st.started // the first build is running and is held in SaveQuality
	// Many wakes during the build give exactly one more build.
	h.runner.Wake()
	h.runner.Wake()
	h.runner.Wake()
	h.expectNoEvent(t)
	close(st.block)

	h.expectEvent(t)
	h.expectEvent(t)
	h.expectNoEvent(t)
	if got := st.savedCount(); got != 2 {
		t.Fatalf("saved builds = %d, want 2", got)
	}
}

func TestQualityRunnerFailedBuildKeepsRowsAndRecordsClass(t *testing.T) {
	st := newFakeQualityStore()
	st.cards = []store.QualityCardInput{{ID: 1, Title: "SECRET-TITLE", Summary: "SECRET-SUMMARY"}}
	st.saveErr = errors.New("disk full: SECRET-TITLE")
	h := startQualityHarness(t, st)
	h.waitPending(t, 1)
	h.runner.Wake()
	e := h.expectEvent(t)
	if e.attrs["status"] != "failed" {
		t.Fatalf("status = %v, want failed", e.attrs["status"])
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.failures) != 1 || st.failures[0] != "store_write" {
		t.Fatalf("failures = %v, want [store_write]", st.failures)
	}
	if len(st.saved) != 0 {
		t.Fatalf("a failed build saved rows: %v", st.saved)
	}
}

func TestQualityRunnerReadFailureClass(t *testing.T) {
	st := newFakeQualityStore()
	st.readErr = errors.New("boom")
	h := startQualityHarness(t, st)
	h.waitPending(t, 1)
	h.runner.Wake()
	h.expectEvent(t)
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.failures) != 1 || st.failures[0] != "store_read" {
		t.Fatalf("failures = %v, want [store_read]", st.failures)
	}
}

func TestQualityRunnerSurvivesFailedBuild(t *testing.T) {
	st := newFakeQualityStore()
	st.readErr = errors.New("boom")
	h := startQualityHarness(t, st)
	h.waitPending(t, 1)
	h.runner.Wake()
	h.expectEvent(t)

	st.mu.Lock()
	st.readErr = nil
	st.mu.Unlock()
	h.runner.Wake()
	if e := h.expectEvent(t); e.attrs["status"] != "ok" {
		t.Fatalf("status = %v, want ok", e.attrs["status"])
	}
}

func TestQualityRunnerPagesCards(t *testing.T) {
	st := newFakeQualityStore()
	for i := int64(1); i <= int64(qualityPageSize)+5; i++ {
		st.cards = append(st.cards, store.QualityCardInput{ID: i, Title: "t", Summary: "s"})
	}
	h := startQualityHarness(t, st)
	h.waitPending(t, 1)
	h.runner.Wake()
	h.expectEvent(t)
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.pages) < 2 || st.pages[0] != 0 || st.pages[1] != int64(qualityPageSize) {
		t.Fatalf("pages = %v, want keyset paging 0 then %d", st.pages, qualityPageSize)
	}
	if len(st.saved) != 1 || len(st.saved[0]) != qualityPageSize+5 {
		t.Fatalf("saved rows wrong: %d builds", len(st.saved))
	}
}

func TestQualityRunnerStopsOnCancel(t *testing.T) {
	h := startQualityHarness(t, newFakeQualityStore())
	h.waitPending(t, 1)
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(exportWait):
		t.Fatal("Run did not return after cancel")
	}
	if !h.runner.Wait(exportWait) {
		t.Fatal("Wait reports Run still active")
	}
	h.expectNoEvent(t)
}

func TestReadQualityConfig(t *testing.T) {
	ctx := context.Background()
	st := storetest.New(t)
	cfg := readQualityConfig(ctx, st)
	if cfg.ThinChars != 40 || cfg.DupThresholdPct != 80 {
		t.Fatalf("default config = %+v, want 40 and 80", cfg)
	}
	if err := st.SetSetting(ctx, "quality.thin_chars", "25"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, "quality.dup_threshold_pct", "90"); err != nil {
		t.Fatal(err)
	}
	cfg = readQualityConfig(ctx, st)
	if cfg.ThinChars != 25 || cfg.DupThresholdPct != 90 {
		t.Fatalf("config = %+v, want 25 and 90", cfg)
	}
	if err := st.SetSetting(ctx, "quality.thin_chars", "9999"); err != nil {
		t.Fatal(err)
	}
	if got := readQualityConfig(ctx, st).ThinChars; got != 40 {
		t.Fatalf("out of range thin_chars = %d, want default 40", got)
	}
}
