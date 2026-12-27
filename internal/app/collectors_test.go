package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/collector/codex"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

func openCollectorsStore(t *testing.T) (*store.Store, config.Config) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), config.StorePath(dir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, config.Config{DataDir: dir}
}

func TestEnsureClaudeCodeSourceCreatesDefaultRow(t *testing.T) {
	st, _ := openCollectorsStore(t)
	ctx := t.Context()
	if err := ensureClaudeCodeSource(ctx, st); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	srcs, err := st.ListSources(ctx)
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	if len(srcs) != 1 {
		t.Fatalf("sources = %d, want 1", len(srcs))
	}
	got := srcs[0]
	if got.Name != "claude-code" || got.Kind != "claude_code" || !got.Enabled {
		t.Fatalf("source = %+v", got)
	}
	if want := claudecode.DefaultConfigJSON(runtime.GOOS); got.ConfigJSON != want {
		t.Fatalf("config_json = %q, want %q", got.ConfigJSON, want)
	}
}

func TestEnsureClaudeCodeSourceKeepsExistingRow(t *testing.T) {
	st, _ := openCollectorsStore(t)
	ctx := t.Context()
	custom := store.Source{Kind: "claude_code", Name: "mine", Enabled: false, ConfigJSON: `{"roots":["x"]}`}
	if _, err := st.UpsertSource(ctx, custom); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := ensureClaudeCodeSource(ctx, st); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	srcs, err := st.ListSources(ctx)
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	if len(srcs) != 1 || srcs[0].Name != "mine" || srcs[0].Enabled || srcs[0].ConfigJSON != custom.ConfigJSON {
		t.Fatalf("existing row changed: %+v", srcs)
	}
}

type fakeSyncer struct {
	mode claudecode.SyncMode
	res  claudecode.SyncResult
	err  error
}

func (f *fakeSyncer) Sync(_ context.Context, mode claudecode.SyncMode) (claudecode.SyncResult, error) {
	f.mode = mode
	return f.res, f.err
}

func TestClaudeCodeJobMapsTriggersAndCounters(t *testing.T) {
	cases := []struct {
		trig scheduler.Trigger
		want claudecode.SyncMode
	}{
		{scheduler.TriggerTimer, claudecode.SyncFull},
		{scheduler.TriggerManual, claudecode.SyncFull},
		{scheduler.TriggerWatcher, claudecode.SyncDirty},
	}
	for _, tc := range cases {
		f := &fakeSyncer{res: claudecode.SyncResult{
			ItemsSeen: 1, ItemsNew: 2, ItemsUpdated: 3, SegmentsNew: 4,
			SegmentsSkipped: 5, LinesTotal: 6, ParseErrors: 7, Partial: true,
		}}
		got, err := claudeCodeJob{c: f}.Run(t.Context(), tc.trig)
		if err != nil {
			t.Fatalf("%s: %v", tc.trig, err)
		}
		if f.mode != tc.want {
			t.Errorf("%s: mode = %v, want %v", tc.trig, f.mode, tc.want)
		}
		want := scheduler.Result{
			ItemsSeen: 1, ItemsNew: 2, ItemsUpdated: 3, SegmentsNew: 4,
			SegmentsSkipped: 5, LinesTotal: 6, ParseErrors: 7, Partial: true,
		}
		if got != want {
			t.Errorf("%s: result = %+v, want %+v", tc.trig, got, want)
		}
	}
}

func TestClaudeCodeJobReturnsSyncError(t *testing.T) {
	boom := errors.New("boom")
	_, err := claudeCodeJob{c: &fakeSyncer{err: boom}}.Run(t.Context(), scheduler.TriggerTimer)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestClaudeCodeFactoryConfigError(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	f := claudeCodeFactory(st, cfg, nil)
	_, err := f(store.Source{ID: 1, Kind: "claude_code", ConfigJSON: `{"roots": 5}`})
	var je *scheduler.JobError
	if !errors.As(err, &je) || je.Kind != "config" {
		t.Fatalf("err = %v, want JobError{Kind:config}", err)
	}
}

func TestClaudeCodeFactoryRunsEmptyRoot(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "projects")
	id, err := st.UpsertSource(ctx, store.Source{
		Kind: "claude_code", Name: "claude-code", Enabled: true,
		ConfigJSON: `{"roots":[` + jsonString(root) + `]}`,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, nil)(store.Source{
		ID: id, Kind: "claude_code",
		ConfigJSON: `{"roots":[` + jsonString(root) + `]}`,
	})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestClaudeCodeSetSharesCollectorPerSource(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	set := newClaudeCodeSet(st, cfg, nil)
	src := store.Source{ID: 1, Kind: "claude_code", ConfigJSON: `{"roots":[]}`}
	a, err := set.collector(src)
	if err != nil {
		t.Fatalf("collector: %v", err)
	}
	b, err := set.collector(src)
	if err != nil || a != b {
		t.Fatalf("second call = %p, %v; want the same instance %p", b, err, a)
	}
	other, err := set.collector(store.Source{ID: 2, Kind: "claude_code", ConfigJSON: `{"roots":[]}`})
	if err != nil || other == a {
		t.Fatalf("source 2 = %p, %v; want its own instance", other, err)
	}
}

// fakeClock is a manual clock for the watcher.
type fakeClock struct {
	mu  sync.Mutex
	cur time.Time
}

func (f *fakeClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cur
}

func (f *fakeClock) add(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cur = f.cur.Add(d)
}

func TestWatcherWriteLeadsToWatcherSyncRun(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "projects")
	project := filepath.Join(root, "proj")
	if err := os.MkdirAll(project, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	id, err := st.UpsertSource(ctx, store.Source{
		Kind: "claude_code", Name: "claude-code", Enabled: true,
		ConfigJSON: `{"roots":[` + jsonString(root) + `]}`,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	reg := scheduler.NewRegistry()
	set := registerCollectors(reg, st, cfg, nil)
	sched := scheduler.New(st, reg, scheduler.WithTick(time.Hour))
	runCtx, cancel := context.WithCancel(ctx)
	schedDone := make(chan struct{})
	go func() {
		defer close(schedDone)
		_ = sched.Run(runCtx)
	}()
	t.Cleanup(func() { cancel(); <-schedDone })

	// Triggers sent before sched.Run is active are dropped: ask for a manual
	// run until one is recorded, so the scheduler is known to accept triggers.
	warm := time.Now().Add(10 * time.Second)
	for {
		sched.Trigger(id)
		if _, err := st.GetSyncRun(ctx, 1); err == nil {
			break
		}
		if time.Now().After(warm) {
			t.Fatal("the scheduler does not start a manual run")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// A trigger for a busy source is merged into its active run: wait until
	// the manual runs ended and no new one starts.
	quiet := 0
	for quiet < 10 {
		busy := false
		for rid := int64(1); ; rid++ {
			run, err := st.GetSyncRun(ctx, rid)
			if err != nil {
				break
			}
			busy = busy || run.Status == "running"
		}
		if busy {
			quiet = 0
		} else {
			quiet++
		}
		if time.Now().After(warm.Add(10 * time.Second)) {
			t.Fatal("the manual runs do not end")
		}
		time.Sleep(10 * time.Millisecond)
	}

	clock := &fakeClock{cur: time.Now()}
	ticks := make(chan time.Time)
	watched := make(chan string, 8)
	events := make(chan string, 8)
	stop := startClaudeCodeWatchers(runCtx, st, sched, set, nil,
		claudecode.WithWatcherClock(clock.now, ticks),
		claudecode.WithWatchHook(func(dir string) { watched <- dir }),
		claudecode.WithEventHook(func(p string) { events <- p }))
	defer stop()

	waitFor := func(ch <-chan string, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s", what)
		}
	}
	for i := 0; i < 2; i++ { // the root and the project folder
		waitFor(watched, "watch of a folder")
	}
	file := filepath.Join(project, "s1.jsonl")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	waitFor(events, "file event")

	// A second event (Write after Create) can arrive later and restart the
	// quiet time, so move the clock and tick again until the run appears.
	tick := func() {
		clock.add(6 * time.Second) // more than the quiet time
		select {
		case ticks <- clock.now():
		case <-time.After(10 * time.Second):
			t.Fatal("the watcher does not read the check ticks")
		}
	}
	tick()

	deadline := time.Now().Add(10 * time.Second)
	for {
		for rid := int64(1); ; rid++ {
			run, err := st.GetSyncRun(ctx, rid)
			if errors.Is(err, store.ErrNotFound) {
				break
			}
			if err != nil {
				t.Fatalf("get sync run: %v", err)
			}
			if run.SourceID == id && run.Trigger == "watcher" && run.Status != "running" {
				return
			}
		}
		if time.Now().After(deadline) {
			for rid := int64(1); rid < 10; rid++ {
				if r, err := st.GetSyncRun(ctx, rid); err == nil {
					t.Logf("run %d: %s %s %q", r.ID, r.Trigger, r.Status, r.Error)
				}
			}
			t.Fatal("no finished sync run with trigger watcher within 10 s")
		}
		time.Sleep(20 * time.Millisecond)
		tick()
	}
}

// TestEnsureDefaultSourcesFreshDatabase: a fresh database gets both default
// sources, claude_code and codex.
//
// @created-by T020
// @spec FR-001
func TestEnsureDefaultSourcesFreshDatabase(t *testing.T) {
	st, _ := openCollectorsStore(t)
	ctx := t.Context()
	if err := ensureClaudeCodeSource(ctx, st); err != nil {
		t.Fatalf("ensure claude_code: %v", err)
	}
	if err := ensureCodexSource(ctx, st); err != nil {
		t.Fatalf("ensure codex: %v", err)
	}
	srcs, err := st.ListSources(ctx)
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	byKind := map[string]store.Source{}
	for _, src := range srcs {
		byKind[src.Kind] = src
	}
	if len(srcs) != 2 {
		t.Fatalf("sources = %d, want 2: %+v", len(srcs), srcs)
	}
	cx, ok := byKind["codex"]
	if !ok || cx.Name != "codex" || !cx.Enabled || cx.ConfigJSON != codex.DefaultConfigJSON {
		t.Fatalf("codex source = %+v", cx)
	}
	if _, ok := byKind["claude_code"]; !ok {
		t.Fatalf("no claude_code source: %+v", srcs)
	}
}

// TestEnsureCodexSourceKeepsExistingRow: a second start does not change the codex row.
//
// @created-by T020
// @spec FR-002
func TestEnsureCodexSourceKeepsExistingRow(t *testing.T) {
	st, _ := openCollectorsStore(t)
	ctx := t.Context()
	if err := ensureCodexSource(ctx, st); err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	srcs, err := st.ListSources(ctx)
	if err != nil || len(srcs) != 1 {
		t.Fatalf("list sources = %+v, %v", srcs, err)
	}
	// The user disables the source and sets roots.
	custom := srcs[0]
	custom.Enabled = false
	custom.ConfigJSON = `{"roots":["x"]}`
	if _, err := st.UpsertSource(ctx, custom); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := ensureCodexSource(ctx, st); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	got, err := st.ListSources(ctx)
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	if len(got) != 1 || got[0].ID != custom.ID || got[0].Enabled || got[0].ConfigJSON != custom.ConfigJSON {
		t.Fatalf("codex row changed: %+v, want %+v", got, custom)
	}
}

// TestCodexFactoryConfigError: a bad codex config gives a JobError of kind config.
//
// @created-by T020
// @spec FR-001
func TestCodexFactoryConfigError(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	_, err := newCodexSet(newClaudeCodeSet(st, cfg, nil)).factory()(store.Source{ID: 1, Kind: "codex", ConfigJSON: `{"roots": 5}`})
	var je *scheduler.JobError
	if !errors.As(err, &je) || je.Kind != "config" {
		t.Fatalf("err = %v, want JobError{Kind:config}", err)
	}
}

// lockedBuffer is a log sink that the scheduler goroutine and the test share.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestRegisterCollectorsRunsCodexSource: a codex source over a temp root goes
// through registerCollectors and the scheduler, the collector reads the session
// file, and the scheduler logs no "no job factory" for the kind.
//
// @created-by T020
// @spec FR-001
// @spec FR-002
func TestRegisterCollectorsRunsCodexSource(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	ctx := t.Context()

	// A short temp dir: a long t.TempDir() name looks like a secret in redact.
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	const sessionID = "00000000-0000-4000-8000-000000000001"
	data, err := os.ReadFile(filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	dayDir := filepath.Join(root, "2026", "11", "27")
	if err := os.MkdirAll(dayDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dayDir, "rollout-2026-11-27T09-00-00-"+sessionID+".jsonl"), data, 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}

	id, err := st.UpsertSource(ctx, store.Source{
		Kind: "codex", Name: "codex", Enabled: true,
		ConfigJSON: `{"roots":[` + jsonString(root) + `]}`,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	logs := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	reg := scheduler.NewRegistry()
	registerCollectors(reg, st, cfg, logger)

	sched := scheduler.New(st, reg, scheduler.WithTick(time.Hour), scheduler.WithLogger(logger))
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = sched.Run(runCtx)
	}()
	t.Cleanup(func() { cancel(); <-done })

	deadline := time.Now().Add(10 * time.Second)
	for {
		sched.Trigger(id)
		if run, err := st.GetSyncRun(ctx, 1); err == nil && run.Status != "running" {
			if run.SourceID != id || run.Status != "ok" {
				t.Fatalf("run = %+v, want status ok for source %d", run, id)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no finished run for the codex source: the kind is not registered; log:\n%s", logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, err := st.GetItemByExternalID(ctx, id, sessionID); err != nil {
		t.Fatalf("the collector did not store the session item: %v", err)
	}
	if out := logs.String(); strings.Contains(out, "no job factory") {
		t.Fatalf("the scheduler has no job factory for codex:\n%s", out)
	}
}

// TestStartWatchersCoversCodexSources: through registerCollectors, an enabled
// codex source gets a watcher on its own roots, a disabled one gets none, and the
// claude_code source still gets its watcher.
//
// @created-by T023
// @spec FR-003
// @spec FR-026
func TestStartWatchersCoversCodexSources(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	ctx := t.Context()

	// Short temp dir; the home variables point to it so no real home is read.
	base, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex-home"))
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", filepath.Join(base, "missing-command"))

	roots := map[string]string{}
	for _, name := range []string{"cc", "cx-on", "cx-off"} {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		roots[name] = dir
	}
	add := func(kind, name, root string, enabled bool) {
		t.Helper()
		if _, err := st.UpsertSource(ctx, store.Source{
			Kind: kind, Name: name, Enabled: enabled,
			ConfigJSON: `{"roots":[` + jsonString(root) + `]}`,
		}); err != nil {
			t.Fatalf("upsert %s: %v", name, err)
		}
	}
	add("claude_code", "claude-code", roots["cc"], true)
	add("codex", "codex", roots["cx-on"], true)
	add("codex", "codex-off", roots["cx-off"], false)

	reg := scheduler.NewRegistry()
	set := registerCollectors(reg, st, cfg, nil)
	sched := scheduler.New(st, reg, scheduler.WithTick(time.Hour))

	var mu sync.Mutex
	watched := map[string]bool{}
	stop := startClaudeCodeWatchers(ctx, st, sched, set, slog.New(slog.NewTextHandler(io.Discard, nil)),
		claudecode.WithWatchHook(func(dir string) {
			mu.Lock()
			watched[filepath.Clean(dir)] = true
			mu.Unlock()
		}))
	defer stop()

	has := func(dir string) bool {
		mu.Lock()
		defer mu.Unlock()
		return watched[filepath.Clean(dir)]
	}
	deadline := time.Now().Add(10 * time.Second)
	for !has(roots["cc"]) || !has(roots["cx-on"]) {
		if time.Now().After(deadline) {
			t.Fatalf("watched = %v, want the claude_code root and the enabled codex root", watched)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Give a wrongly started watcher time to add its root.
	time.Sleep(300 * time.Millisecond)
	if has(roots["cx-off"]) {
		t.Fatalf("the disabled codex source has a watcher: %v", watched)
	}
}
