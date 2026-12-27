package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite" // SQLite driver, for the job transaction test

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// lifecycleShutdownTimeout is the shutdown timeout used by the lifecycle tests.
//
// @created-by T027
const lifecycleShutdownTimeout = 100 * time.Millisecond

// stubRunner is a Runner stub. It records the calls it gets and lets a test
// react at Run and at Wait.
//
// @created-by T027
type stubRunner struct {
	mu          sync.Mutex
	calls       []string
	runCtx      context.Context
	waitTimeout time.Duration

	started chan struct{} // closed when Run starts
	release chan struct{} // closed to let an ignoring Run return
	done    chan struct{} // closed when a honoring Run returned

	ignoreCancel bool               // Run does not return on cancel; Wait times out
	onRun        func()             // called first in Run, in the Run goroutine
	onCancelled  func()             // called in Run when ctx is done (honoring job)
	onWait       func(ctxDone bool) // called first in Wait
}

// newStubRunner builds a stubRunner with its channels.
//
// @created-by T027
func newStubRunner() *stubRunner {
	return &stubRunner{
		started: make(chan struct{}),
		release: make(chan struct{}),
		done:    make(chan struct{}),
	}
}

// record appends a call name.
//
// @created-by T027
func (r *stubRunner) record(call string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

// snapshot returns a copy of the recorded calls.
//
// @created-by T027
func (r *stubRunner) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// gotWaitTimeout returns the timeout of the last Wait call.
//
// @created-by T027
func (r *stubRunner) gotWaitTimeout() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.waitTimeout
}

// Run implements Runner.
//
// @created-by T027
func (r *stubRunner) Run(ctx context.Context) error {
	r.mu.Lock()
	r.runCtx = ctx
	r.mu.Unlock()
	r.record("run")
	if r.onRun != nil {
		r.onRun()
	}
	close(r.started)
	if r.ignoreCancel {
		<-r.release
		return nil
	}
	<-ctx.Done()
	if r.onCancelled != nil {
		r.onCancelled()
	}
	close(r.done)
	return nil
}

// Wait implements Runner. A runner that ignores cancel sleeps the whole timeout
// and reports false, like a scheduler with a stuck job.
//
// @created-by T027
func (r *stubRunner) Wait(timeout time.Duration) bool {
	r.mu.Lock()
	ctx := r.runCtx
	r.waitTimeout = timeout
	r.mu.Unlock()
	r.record("wait")
	if r.onWait != nil {
		r.onWait(ctx != nil && ctx.Err() != nil)
	}
	if r.ignoreCancel {
		time.Sleep(timeout)
		return false
	}
	select {
	case <-r.done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// lockedWriter serializes writes, so the logger can be used from many goroutines.
//
// @created-by T027
type lockedWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

// Write implements io.Writer.
//
// @created-by T027
func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// lifecycleEnv is a store with seeded segments and a Lifecycle around it.
//
// @created-by T027
type lifecycleEnv struct {
	cfg        config.Config
	path       string
	st         *store.Store
	runner     *stubRunner
	logs       *bytes.Buffer
	lc         *Lifecycle
	processing []int64 // IDs of the segments seeded as processing (attempts=2)
	pending    int64   // ID of the segment seeded as pending
}

// newLifecycleEnv opens a store, seeds 2 processing (attempts=2) and 1 pending
// segment, and builds a Lifecycle with a JSON logger writing into a buffer.
//
// @created-by T027
func newLifecycleEnv(t *testing.T) *lifecycleEnv {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	st, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	src, err := st.UpsertSource(ctx, store.Source{Kind: "manual", Name: "lifecycle", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	at := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	seed := func(external, status string, attempts int) int64 {
		t.Helper()
		itemID, err := st.CreateItem(ctx, store.Item{
			SourceID: src, ExternalID: external, Kind: "session", OccurredAt: at,
		})
		if err != nil {
			t.Fatalf("create item: %v", err)
		}
		id, err := st.CreateSegment(ctx, store.Segment{
			ItemID: itemID, Text: "text", ContentHash: "hash-" + external,
			Status: status, Attempts: attempts, StartedAt: at, EndedAt: at.Add(5 * time.Minute),
		})
		if err != nil {
			t.Fatalf("create segment: %v", err)
		}
		return id
	}
	env := &lifecycleEnv{
		cfg:    config.Config{DataDir: dir, ShutdownTimeout: lifecycleShutdownTimeout},
		path:   path,
		st:     st,
		runner: newStubRunner(),
		logs:   &bytes.Buffer{},
	}
	env.processing = []int64{seed("a", "processing", 2), seed("b", "processing", 2)}
	env.pending = seed("c", "pending", 0)
	logger := slog.New(slog.NewJSONHandler(&lockedWriter{w: env.logs}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	env.lc = NewLifecycle(env.cfg, st, env.runner, logger, WithRequeueTimeout(2*time.Second))
	return env
}

// reopenSegment opens the store file again (the Lifecycle closed its own handle)
// and returns the given segment.
//
// @created-by T027
func reopenSegment(t *testing.T, path string, id int64) store.Segment {
	t.Helper()
	st, err := store.Open(t.Context(), path, store.ReadOnly)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = st.Close() }()
	g, err := st.GetSegment(t.Context(), id)
	if err != nil {
		t.Fatalf("get segment %d: %v", id, err)
	}
	return g
}

// TestLifecycleStopOrder checks the stop order: the jobs context is cancelled,
// then Wait gets ShutdownTimeout, then processing segments are requeued, then
// the store is closed (research R7, spec FR-016).
//
// @created-by T027
// @spec FR-016
func TestLifecycleStopOrder(t *testing.T) {
	env := newLifecycleEnv(t)
	var ctxDoneAtWait bool
	var statusAtWait string
	env.runner.onWait = func(ctxDone bool) {
		ctxDoneAtWait = ctxDone
		g, err := env.st.GetSegment(context.Background(), env.processing[0])
		if err != nil {
			t.Errorf("get segment at wait: %v", err)
			return
		}
		statusAtWait = g.Status
	}

	// Start recovers first; put one segment back to processing, as a job would.
	if err := env.lc.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-env.runner.started
	markProcessing(t, env)
	if err := env.lc.Stop("signal"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if want := []string{"run", "wait"}; !slices.Equal(env.runner.snapshot(), want) {
		t.Errorf("runner calls = %v, want %v", env.runner.snapshot(), want)
	}
	if !ctxDoneAtWait {
		t.Error("jobs context was not cancelled when Wait was called")
	}
	if got := env.runner.gotWaitTimeout(); got != lifecycleShutdownTimeout {
		t.Errorf("Wait timeout = %v, want %v", got, lifecycleShutdownTimeout)
	}
	if statusAtWait != "processing" {
		t.Errorf("segment status at Wait = %q, want processing (requeue must come after Wait)", statusAtWait)
	}
	for _, id := range env.processing {
		g := reopenSegment(t, env.path, id)
		if g.Status != "pending" || g.Attempts != 2 {
			t.Errorf("segment %d after stop = %q attempts=%d, want pending attempts=2", id, g.Status, g.Attempts)
		}
	}
	if _, err := env.st.Version(context.Background()); err == nil {
		t.Error("store is still open after Stop")
	}
}

// markProcessing sets the seeded processing segments back to processing with
// attempts=2, as running jobs would, using a second connection to the file.
//
// @created-by T027
func markProcessing(t *testing.T, env *lifecycleEnv) {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(env.path))
	if err != nil {
		t.Fatalf("open helper connection: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, id := range env.processing {
		if _, err := db.ExecContext(t.Context(),
			`UPDATE segments SET status = 'processing', attempts = 2 WHERE id = ?`, id); err != nil {
			t.Fatalf("mark processing: %v", err)
		}
	}
}

// TestLifecycleStopAbandonsStuckJob checks that a job that ignores cancel is
// abandoned after ShutdownTimeout, and the requeue and the close still run.
//
// @created-by T027
// @spec FR-016
func TestLifecycleStopAbandonsStuckJob(t *testing.T) {
	env := newLifecycleEnv(t)
	env.runner.ignoreCancel = true
	t.Cleanup(func() { close(env.runner.release) })

	if err := env.lc.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-env.runner.started
	markProcessing(t, env)

	begin := time.Now()
	if err := env.lc.Stop("signal"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if took := time.Since(begin); took < lifecycleShutdownTimeout || took > 5*time.Second {
		t.Errorf("Stop took %v, want about the shutdown timeout %v", took, lifecycleShutdownTimeout)
	}
	if got := env.runner.gotWaitTimeout(); got != lifecycleShutdownTimeout {
		t.Errorf("Wait timeout = %v, want %v", got, lifecycleShutdownTimeout)
	}
	for _, id := range env.processing {
		if g := reopenSegment(t, env.path, id); g.Status != "pending" {
			t.Errorf("segment %d status = %q, want pending (requeue must run after the timeout)", id, g.Status)
		}
	}
	if _, err := env.st.Version(context.Background()); err == nil {
		t.Error("store is still open after Stop")
	}
}

// TestLifecycleStartRecovery checks that Start requeues processing segments
// before the runner starts, keeps attempts, and logs the count.
//
// @created-by T027
// @spec FR-016
func TestLifecycleStartRecovery(t *testing.T) {
	env := newLifecycleEnv(t)
	// The seed already has two processing segments, as after a crash.
	statusAtRun := map[int64]string{}
	attemptsAtRun := map[int64]int{}
	env.runner.onRun = func() {
		for _, id := range append(slices.Clone(env.processing), env.pending) {
			g, err := env.st.GetSegment(context.Background(), id)
			if err != nil {
				t.Errorf("get segment %d at run: %v", id, err)
				continue
			}
			statusAtRun[id] = g.Status
			attemptsAtRun[id] = g.Attempts
		}
	}

	if err := env.lc.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-env.runner.started
	if err := env.lc.Stop("test"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if len(statusAtRun) != 3 {
		t.Fatalf("runner saw %d segments, want 3", len(statusAtRun))
	}
	for id, status := range statusAtRun {
		if status != "pending" {
			t.Errorf("segment %d status = %q when Run started, want pending", id, status)
		}
	}
	for _, id := range env.processing {
		if attemptsAtRun[id] != 2 {
			t.Errorf("segment %d attempts = %d when Run started, want 2 (unchanged)", id, attemptsAtRun[id])
		}
	}

	var found bool
	for _, line := range bytes.Split(bytes.TrimSpace(env.logs.Bytes()), []byte("\n")) {
		var rec map[string]any
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		if rec["msg"] == "recovered segments" {
			found = true
			if rec["count"] != float64(2) {
				t.Errorf("recovered count = %v, want 2", rec["count"])
			}
		}
	}
	if !found {
		t.Errorf("no \"recovered segments\" log record in %s", env.logs.String())
	}
}

// TestLifecycleUncommittedTxLeavesNoRows checks research R7 and FR-017: a job
// that is cancelled in the middle of a transaction leaves no rows.
//
// The store has no public transaction API (and this task must not add one), so
// the job uses its own database/sql connection to the store file: BEGIN, INSERT,
// and on cancel it closes the connection without COMMIT. SQLite rolls the
// transaction back; the test then reads the file with a fresh connection.
//
// @created-by T027
// @modified-by T029
// @spec FR-017
func TestLifecycleUncommittedTxLeavesNoRows(t *testing.T) {
	env := newLifecycleEnv(t)
	var jobDB *sql.DB
	var jobConn *sql.Conn
	env.runner.onRun = func() {
		db, err := sql.Open("sqlite", rawStoreDSN(env.path))
		if err != nil {
			t.Errorf("job open: %v", err)
			return
		}
		jobDB = db
		conn, err := db.Conn(context.Background())
		if err != nil {
			t.Errorf("job conn: %v", err)
			return
		}
		jobConn = conn
		if _, err := conn.ExecContext(context.Background(), `BEGIN IMMEDIATE`); err != nil {
			t.Errorf("job begin: %v", err)
			return
		}
		if _, err := conn.ExecContext(context.Background(),
			`INSERT INTO projects(slug, name) VALUES ('job-tx', 'job-tx')`); err != nil {
			t.Errorf("job insert: %v", err)
		}
	}
	// A honoring job: on cancel it closes the driver connection without COMMIT.
	// database/sql would keep a busy connection open on DB.Close, so the driver
	// connection is closed directly.
	env.runner.onCancelled = func() {
		if jobConn != nil {
			_ = jobConn.Raw(func(dc any) error {
				if c, ok := dc.(io.Closer); ok {
					return c.Close()
				}
				return nil
			})
			_ = jobConn.Close()
		}
		if jobDB != nil {
			_ = jobDB.Close()
		}
	}

	if err := env.lc.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	<-env.runner.started
	if err := env.lc.Stop("signal"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	check, err := sql.Open("sqlite", rawStoreDSN(env.path))
	if err != nil {
		t.Fatalf("open check connection: %v", err)
	}
	defer func() { _ = check.Close() }()
	var n int
	if err := check.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM projects WHERE slug = 'job-tx'`).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if n != 0 {
		t.Errorf("%d rows of the uncommitted transaction survived the stop, want 0", n)
	}
}

// failingRunner is a Runner whose Run returns err at once.
//
// @created-by T036
type failingRunner struct{ err error }

// Run implements Runner.
//
// @created-by T036
func (r failingRunner) Run(context.Context) error { return r.err }

// Wait implements Runner.
//
// @created-by T036
func (failingRunner) Wait(time.Duration) bool { return true }

// TestLifecycleRunnerFailureCallsCallback checks that a Run error other than a
// cancel, while the run is live, is logged and passed to the failure callback
// (spec FR-028).
//
// @created-by T036
// @spec FR-028
func TestLifecycleRunnerFailureCallsCallback(t *testing.T) {
	env := newLifecycleEnv(t)
	boom := errors.New("boom")
	got := make(chan error, 1)
	logger := slog.New(slog.NewJSONHandler(&lockedWriter{w: env.logs}, nil))
	lc := NewLifecycle(env.cfg, env.st, failingRunner{err: boom}, logger,
		WithRunnerFailure(func(err error) { got <- err }))
	if err := lc.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case err := <-got:
		if !errors.Is(err, boom) {
			t.Fatalf("callback error = %v, want boom", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("failure callback was not called")
	}
	if !strings.Contains(env.logs.String(), "runner failed") {
		t.Errorf("log does not contain %q: %s", "runner failed", env.logs.String())
	}
	if err := lc.Stop("test"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

// TestLifecycleRunnerCancelIsNotFailure checks that a Run that returns
// context.Canceled does not call the failure callback.
//
// @created-by T036
// @spec FR-028
func TestLifecycleRunnerCancelIsNotFailure(t *testing.T) {
	env := newLifecycleEnv(t)
	called := make(chan struct{}, 1)
	logger := slog.New(slog.NewJSONHandler(&lockedWriter{w: env.logs}, nil))
	r := failingRunner{err: context.Canceled}
	lc := NewLifecycle(env.cfg, env.st, r, logger,
		WithRunnerFailure(func(error) { called <- struct{}{} }))
	if err := lc.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-called:
		t.Fatal("failure callback was called for context.Canceled")
	case <-time.After(100 * time.Millisecond):
	}
	if err := lc.Stop("test"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

// TestLifecycleScheduler checks that Scheduler returns the scheduler given by
// WithScheduler and nil without it (spec FR-034).
//
// @created-by T036
// @spec FR-034
func TestLifecycleScheduler(t *testing.T) {
	env := newLifecycleEnv(t)
	if env.lc.Scheduler() != nil {
		t.Error("Scheduler() is not nil without WithScheduler")
	}
	sch := scheduler.New(env.st, scheduler.NewRegistry())
	lc := NewLifecycle(env.cfg, env.st, sch, slog.New(slog.NewJSONHandler(io.Discard, nil)), WithScheduler(sch))
	if lc.Scheduler() != sch {
		t.Error("Scheduler() does not return the scheduler from WithScheduler")
	}
}

// TestStopReasonRunnerFailed checks the stop reason of a runner failure.
//
// @created-by T036
// @spec FR-028
func TestStopReasonRunnerFailed(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(fmt.Errorf("%w: %w", errRunnerFailed, errors.New("boom")))
	if got := stopReason(ctx); got != "runner failed" {
		t.Errorf("stopReason = %q, want %q", got, "runner failed")
	}
}
