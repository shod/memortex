package example_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
	"github.com/shod/memortex/pkg/apiproto"
)

// jobWait is the longest wait for a job pass or an event. The tests never sleep for a fixed
// time; they wait for a signal and fail after this limit.
const jobWait = 10 * time.Second

// jobProbe is a test module with jobs that count their passes.
type jobProbe struct {
	jobs []ext.Job
	// daemon is the daemon view that OnStart stores.
	daemon atomic.Pointer[daemonBox]
}

type daemonBox struct{ d ext.Daemon }

func (*jobProbe) Name() string { return "probe" }

func (m *jobProbe) Register(r *ext.Registry) error {
	r.OnStart(func(_ context.Context, d ext.Daemon) error {
		m.daemon.Store(&daemonBox{d: d})
		return nil
	})
	for _, j := range m.jobs {
		r.Job(j)
	}
	return nil
}

// counter counts the passes of a job and tells the test about each one.
type counter struct {
	n      atomic.Int64
	passes chan struct{}
}

func newCounter() *counter { return &counter{passes: make(chan struct{}, 64)} }

func (c *counter) hit() {
	c.n.Add(1)
	select {
	case c.passes <- struct{}{}:
	default:
	}
}

// waitPass waits for one more pass signal.
func (c *counter) waitPass(t *testing.T) {
	t.Helper()
	select {
	case <-c.passes:
	case <-time.After(jobWait):
		t.Fatalf("no job pass in %s (passes so far: %d)", jobWait, c.n.Load())
	}
}

// waitFor waits until the counter reaches want.
func (c *counter) waitFor(t *testing.T, want int64) {
	t.Helper()
	for c.n.Load() < want {
		c.waitPass(t)
	}
}

// okJob returns a job that only counts its passes.
func okJob(name string, c *counter, interval time.Duration, runAtStart bool, pause ext.PausePolicy) ext.Job {
	return ext.Job{
		Name: name, Interval: interval, RunAtStart: runAtStart, Pause: pause,
		Run: func(context.Context, ext.Daemon) error { c.hit(); return nil },
	}
}

// waitEvent reads the event stream until an event with the name arrives.
func waitEvent(t *testing.T, kit *exttest.Kit, name string) apiproto.Event {
	t.Helper()
	timeout := time.After(jobWait)
	for {
		select {
		case ev := <-kit.Events():
			if ev.Name == name {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %q event in %s", name, jobWait)
		}
	}
}

// TestSweepJobRunsAfterInterval checks that the sweep job of the example module runs when the
// fake clock moves by its interval, and that the job reads the notes of the module.
//
// @created-by T023
// @spec FR-026b
func TestSweepJobRunsAfterInterval(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	if ans := kit.CallTool("example_add", map[string]any{"card_id": ids[0], "text": "hello"}); ans.IsError {
		t.Fatalf("example_add: %s", ans.Text)
	}

	kit.Clock().Advance(time.Minute)

	ev := waitEvent(t, kit, "example.sweep")
	var data struct {
		Notes int `json:"notes"`
	}
	if err := json.Unmarshal(ev.Data, &data); err != nil {
		t.Fatalf("event data: %v", err)
	}
	if data.Notes != 1 {
		t.Fatalf("sweep event notes = %d, want 1", data.Notes)
	}
}

// TestSweepJobStartsOnRunJob checks that Kit.RunJob starts one pass of the example job and
// waits for it, with no clock move.
//
// @created-by T023
func TestSweepJobStartsOnRunJob(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})

	kit.RunJob("example", "sweep")

	waitEvent(t, kit, "example.sweep")
}

// TestJobRunsAfterIntervalOnly checks that a job with an interval runs only when the clock
// reaches the interval.
//
// @created-by T023
func TestJobRunsAfterIntervalOnly(t *testing.T) {
	c := newCounter()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{
		&jobProbe{jobs: []ext.Job{okJob("tick", c, time.Minute, false, ext.PauseSkip)}},
	}})

	kit.Clock().Advance(30 * time.Second)
	if n := c.n.Load(); n != 0 {
		t.Fatalf("passes before the interval = %d, want 0", n)
	}
	kit.Clock().Advance(30 * time.Second)
	c.waitFor(t, 1)

	kit.Clock().Advance(time.Minute)
	c.waitFor(t, 2)
}

// TestJobRunAtStartRunsOnce checks that RunAtStart gives one pass at the start and that a job
// with no interval does not run again by itself.
//
// @created-by T023
func TestJobRunAtStartRunsOnce(t *testing.T) {
	c := newCounter()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{
		&jobProbe{jobs: []ext.Job{okJob("boot", c, 0, true, ext.PauseSkip)}},
	}})

	c.waitFor(t, 1)
	kit.Clock().Advance(time.Hour)
	kit.RunJob("probe", "boot")

	if n := c.n.Load(); n != 2 {
		t.Fatalf("passes = %d, want 2 (one at start, one from RunJob)", n)
	}
}

// TestWakeAndRunJobStartPass checks that Daemon.Wake and Kit.RunJob each start one pass of a
// job with no interval.
//
// @created-by T023
func TestWakeAndRunJobStartPass(t *testing.T) {
	c := newCounter()
	m := &jobProbe{jobs: []ext.Job{okJob("sweep", c, 0, false, ext.PauseSkip)}}
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{m}})
	if n := c.n.Load(); n != 0 {
		t.Fatalf("passes at start = %d, want 0", n)
	}

	m.daemon.Load().d.Wake("sweep")
	c.waitFor(t, 1)

	kit.RunJob("probe", "sweep")
	if n := c.n.Load(); n != 2 {
		t.Fatalf("passes after RunJob = %d, want 2", n)
	}

	// A name that the module did not declare is ignored.
	m.daemon.Load().d.Wake("missing")
	kit.RunJob("probe", "sweep")
	if n := c.n.Load(); n != 3 {
		t.Fatalf("passes after Wake of an unknown job = %d, want 3", n)
	}
}

// TestPauseSkipJobWaitsForResume checks that a PauseSkip job does not run while the daemon is
// paused and runs again after the resume.
//
// @created-by T023
// @spec FR-026b
func TestPauseSkipJobWaitsForResume(t *testing.T) {
	c := newCounter()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{
		&jobProbe{jobs: []ext.Job{okJob("skip", c, time.Minute, false, ext.PauseSkip)}},
	}})
	if _, err := kit.API().Pause(t.Context()); err != nil {
		t.Fatalf("pause: %v", err)
	}

	kit.Clock().Advance(time.Minute)
	kit.RunJob("probe", "skip") // returns when the pass is done, even a skipped one
	if n := c.n.Load(); n != 0 {
		t.Fatalf("passes while paused = %d, want 0", n)
	}

	if _, err := kit.API().Resume(t.Context()); err != nil {
		t.Fatalf("resume: %v", err)
	}
	kit.Clock().Advance(time.Minute)
	c.waitFor(t, 1)
}

// TestPauseRunJobRunsWhilePaused checks that a PauseRun job runs while the daemon is paused.
//
// @created-by T023
// @spec FR-026b
func TestPauseRunJobRunsWhilePaused(t *testing.T) {
	c := newCounter()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{
		&jobProbe{jobs: []ext.Job{okJob("always", c, time.Minute, false, ext.PauseRun)}},
	}})
	if _, err := kit.API().Pause(t.Context()); err != nil {
		t.Fatalf("pause: %v", err)
	}

	kit.Clock().Advance(time.Minute)
	c.waitFor(t, 1)

	kit.RunJob("probe", "always")
	if n := c.n.Load(); n != 2 {
		t.Fatalf("passes while paused = %d, want 2", n)
	}
}

// logLines returns the lines of the daemon log that hold all of the parts.
func logLines(log string, parts ...string) []string {
	var out []string
	for _, line := range strings.Split(log, "\n") {
		ok := true
		for _, p := range parts {
			ok = ok && strings.Contains(line, p)
		}
		if ok {
			out = append(out, line)
		}
	}
	return out
}

// TestFailingAndPanickingJobsKeepDaemonAlive checks that a job that returns an error and a job
// that panics do not stop the daemon, that the next pass runs, and that the log has one fixed
// line for each failure with the module and job names and no error or panic text.
//
// @created-by T023
// @spec FR-026b
func TestFailingAndPanickingJobsKeepDaemonAlive(t *testing.T) {
	const secretErr, secretPanic = "secret-error-text-7731", "secret-panic-text-5512"
	failed, panicked, safe := newCounter(), newCounter(), newCounter()
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{&jobProbe{jobs: []ext.Job{
		{Name: "fail", Run: func(context.Context, ext.Daemon) error {
			failed.hit()
			return errors.New(secretErr)
		}},
		{Name: "boom", Run: func(context.Context, ext.Daemon) error {
			panicked.hit()
			panic(secretPanic)
		}},
		{Name: "safe", Run: func(context.Context, ext.Daemon) error {
			safe.hit()
			return &ext.SafeError{Text: "the disk is full", Err: errors.New(secretErr)}
		}},
	}}}})

	kit.RunJob("probe", "fail")
	kit.RunJob("probe", "boom")
	kit.RunJob("probe", "safe")

	log := kit.Log()
	if lines := logLines(log, `"module":"probe"`, `"job":"fail"`); len(lines) != 1 {
		t.Fatalf("log lines of the failed job = %d, want 1:\n%s", len(lines), log)
	}
	if lines := logLines(log, `"module":"probe"`, `"job":"boom"`); len(lines) != 1 {
		t.Fatalf("log lines of the panicked job = %d, want 1:\n%s", len(lines), log)
	}
	if lines := logLines(log, `"module":"probe"`, `"job":"safe"`, "the disk is full"); len(lines) != 1 {
		t.Fatalf("log lines of the safe job = %d, want 1 with the safe text:\n%s", len(lines), log)
	}
	for _, secret := range []string{secretErr, secretPanic} {
		if strings.Contains(log, secret) {
			t.Fatalf("log holds %q:\n%s", secret, log)
		}
	}

	// The daemon is alive and the next pass runs.
	kit.RunJob("probe", "fail")
	kit.RunJob("probe", "boom")
	if failed.n.Load() != 2 || panicked.n.Load() != 2 {
		t.Fatalf("passes: fail=%d boom=%d, want 2 and 2", failed.n.Load(), panicked.n.Load())
	}
	if _, err := kit.API().Status(t.Context()); err != nil {
		t.Fatalf("status after failed jobs: %v", err)
	}
}

// TestJobRunsOnePassAtATime checks that passes of one job never overlap and that Wake calls
// during a pass give exactly one more pass.
//
// @created-by T023
func TestJobRunsOnePassAtATime(t *testing.T) {
	var (
		running, maxRunning atomic.Int64
		entered             = make(chan struct{}, 16)
		gate                = make(chan struct{})
		once                sync.Once
	)
	c := newCounter()
	m := &jobProbe{jobs: []ext.Job{{Name: "slow", Run: func(ctx context.Context, _ ext.Daemon) error {
		cur := running.Add(1)
		defer running.Add(-1)
		for {
			prev := maxRunning.Load()
			if cur <= prev || maxRunning.CompareAndSwap(prev, cur) {
				break
			}
		}
		entered <- struct{}{}
		first := false
		once.Do(func() { first = true })
		if first {
			select {
			case <-gate:
			case <-ctx.Done():
			}
		}
		c.hit()
		return nil
	}}}}
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{m}})
	d := m.daemon.Load().d

	d.Wake("slow")
	<-entered // the first pass is inside
	d.Wake("slow")
	d.Wake("slow")
	d.Wake("slow")
	close(gate)
	c.waitFor(t, 2) // the first pass and one more pass
	kit.RunJob("probe", "slow")

	if n := c.n.Load(); n != 3 {
		t.Fatalf("passes = %d, want 3 (first, one from the wakes, one from RunJob)", n)
	}
	if m := maxRunning.Load(); m != 1 {
		t.Fatalf("most passes at the same time = %d, want 1", m)
	}
}
