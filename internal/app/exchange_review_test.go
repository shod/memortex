package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// openExchangeTestStore opens a writer store with an instance in a temp dir.
func openExchangeTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), config.StorePath(t.TempDir()), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// newTestExchangeRunner returns a runner with a fixed run function and the state store.
func newTestExchangeRunner(st *store.Store, run exchangeFunc) *exchangeRunner {
	r := newExchangeRunner(newFakeExportClock(), run, slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil)))
	r.state = st
	return r
}

// TestExchangeRunnerReplacesWarningsAfterCleanRun checks that every kind of old
// warning goes away after a run that no longer reports it: a conflict copy that
// ended, a folder header that was fixed, a deleted file and a bad tombstone.
//
// @created-by T058
// @spec FR-021
func TestExchangeRunnerReplacesWarningsAfterCleanRun(t *testing.T) {
	ctx := context.Background()
	st := openExchangeTestStore(t)

	const folder = "cloudpc--01JZ8K3M5N7P9Q2R4S6T8V0W1X"
	var rep atomic.Pointer[brainsync.Report]
	rep.Store(&brainsync.Report{Warnings: []brainsync.Warning{
		{Folder: folder, RelPath: "cards/a (conflicted copy).md", Kind: brainsync.WarnConflictCopy, Message: "conflict copy"},
		{Folder: folder, Kind: brainsync.WarnBadHeader, Message: "bad header"},
		{Folder: folder, RelPath: "cards/gone.md", Kind: brainsync.WarnPartial, Message: "partial file, will retry"},
		{Folder: folder, RelPath: "tombstones/x.json", Kind: brainsync.WarnBadTombstone, Message: "bad tombstone"},
	}})
	r := newTestExchangeRunner(st, func(context.Context) (brainsync.Report, error) { return *rep.Load(), nil })

	r.runOnce(ctx, "timer")
	got, err := st.ExchangeStatus(ctx)
	if err != nil || len(got.Warnings) != 4 {
		t.Fatalf("after the first run: warnings = %+v, err = %v; want 4", got.Warnings, err)
	}

	// One problem stays; the other three are gone.
	rep.Store(&brainsync.Report{Warnings: []brainsync.Warning{
		{Folder: folder, RelPath: "cards/gone.md", Kind: brainsync.WarnPartial, Message: "partial file, will retry"},
	}})
	r.runOnce(ctx, "timer")
	got, err = st.ExchangeStatus(ctx)
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0].RelPath != "cards/gone.md" {
		t.Fatalf("after the second run: warnings = %+v, err = %v; want only cards/gone.md", got.Warnings, err)
	}

	rep.Store(&brainsync.Report{})
	r.runOnce(ctx, "timer")
	got, err = st.ExchangeStatus(ctx)
	if err != nil || len(got.Warnings) != 0 {
		t.Fatalf("after the clean run: warnings = %+v, err = %v; want none", got.Warnings, err)
	}
}

// TestExchangeRunnerSkippedAndFailedRunsKeepFileWarnings checks that a skipped run
// adds the folder_unavailable warning and keeps the file warnings, and that a
// failed run keeps all old warnings.
//
// @created-by T058
// @spec FR-021, FR-022
func TestExchangeRunnerSkippedAndFailedRunsKeepFileWarnings(t *testing.T) {
	ctx := context.Background()
	st := openExchangeTestStore(t)

	const folder = "cloudpc--01JZ8K3M5N7P9Q2R4S6T8V0W1X"
	var rep atomic.Pointer[brainsync.Report]
	var runErr atomic.Pointer[error]
	rep.Store(&brainsync.Report{Warnings: []brainsync.Warning{
		{Folder: folder, RelPath: "cards/a.md", Kind: brainsync.WarnPartial, Message: "partial file, will retry"},
	}})
	r := newTestExchangeRunner(st, func(context.Context) (brainsync.Report, error) {
		if e := runErr.Load(); e != nil {
			return brainsync.Report{}, *e
		}
		return *rep.Load(), nil
	})
	r.runOnce(ctx, "timer")

	rep.Store(&brainsync.Report{Skipped: true, Warnings: []brainsync.Warning{
		{Kind: brainsync.WarnFolderUnavailable, Message: "sync folder is not available, run skipped"},
	}})
	r.runOnce(ctx, "timer")
	got, err := st.ExchangeStatus(ctx)
	if err != nil || len(got.Warnings) != 2 {
		t.Fatalf("after a skipped run: warnings = %+v, err = %v; want the file warning and folder_unavailable", got.Warnings, err)
	}

	failure := errors.New("boom")
	runErr.Store(&failure)
	r.runOnce(ctx, "timer")
	got, err = st.ExchangeStatus(ctx)
	if err != nil || got.State.Status != "failed" || len(got.Warnings) != 2 {
		t.Fatalf("after a failed run: %+v, err = %v; want status failed and 2 old warnings", got, err)
	}
}

// TestExchangeAPIBusyWritesNoState checks that a locked exchange gives
// api.ErrExchangeBusy and records no state row.
//
// @created-by T058
// @spec FR-020
func TestExchangeAPIBusyWritesNoState(t *testing.T) {
	ctx := context.Background()
	st := openExchangeTestStore(t)
	r := newTestExchangeRunner(st, func(context.Context) (brainsync.Report, error) {
		return brainsync.Report{}, fmt.Errorf("exchange: take lock: %w", platform.ErrLocked)
	})

	_, err := exchangeAPI{r: r}.Exchange(ctx)
	if !errors.Is(err, api.ErrExchangeBusy) {
		t.Fatalf("err = %v, want api.ErrExchangeBusy", err)
	}
	got, err := st.ExchangeStatus(ctx)
	if err != nil || got.Found {
		t.Fatalf("state = %+v, err = %v; want no state row", got, err)
	}
	if _, err := (exchangeAPI{}).Exchange(ctx); !errors.Is(err, api.ErrExchangeOff) {
		t.Fatalf("no runner: err = %v, want api.ErrExchangeOff", err)
	}
}

// TestExchangeAPIRecordsManualRun checks that a manual run writes the state with
// the trigger manual and maps a skipped report to the Skipped flag.
//
// @created-by T058
// @spec FR-020, FR-022
func TestExchangeAPIRecordsManualRun(t *testing.T) {
	ctx := context.Background()
	st := openExchangeTestStore(t)
	var rep atomic.Pointer[brainsync.Report]
	rep.Store(&brainsync.Report{Import: store.ImportReport{Created: 2}})
	r := newTestExchangeRunner(st, func(context.Context) (brainsync.Report, error) { return *rep.Load(), nil })

	res, err := exchangeAPI{r: r}.Exchange(ctx)
	if err != nil || res.Import.Imported != 2 || res.Skipped {
		t.Fatalf("result = %+v, err = %v; want 2 imported, not skipped", res, err)
	}
	got, err := st.ExchangeStatus(ctx)
	if err != nil || !got.Found || got.State.Trigger != "manual" || got.State.Imported != 2 {
		t.Fatalf("state = %+v, err = %v; want trigger manual, imported 2", got.State, err)
	}

	rep.Store(&brainsync.Report{Skipped: true, Warnings: []brainsync.Warning{
		{Kind: brainsync.WarnFolderUnavailable, Message: "sync folder is not available, run skipped"},
	}})
	res, err = exchangeAPI{r: r}.Exchange(ctx)
	if err != nil || !res.Skipped || len(res.Warnings) != 1 {
		t.Fatalf("skipped result = %+v, err = %v; want Skipped with one warning", res, err)
	}
}

// skippedExchangeResult is the answer of a run that was skipped because the sync
// folder is not available.
func skippedExchangeResult() apiproto.ExchangeResult {
	return apiproto.ExchangeResult{
		Skipped: true,
		Warnings: []apiproto.ExchangeWarning{{
			Kind: "folder_unavailable", Message: "sync folder is not available, run skipped",
		}},
	}
}

// TestExchangeCommandSkippedViaDaemonExits1 checks that a skipped run (the sync
// folder is not available) gives exit code 1 with the daemon, and that the
// warning line says "sync folder" and not "/".
//
// @created-by T058
// @spec FR-020, FR-022
func TestExchangeCommandSkippedViaDaemonExits1(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	fakeExchangeDaemon(t, cfg, http.StatusOK, skippedExchangeResult())
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "warning: sync folder: sync folder is not available, run skipped\n") {
		t.Errorf("stdout has no folder warning:\n%s", stdout)
	}
}

// TestExchangeCommandSkippedLocalExits1 checks the same for the in-process run.
//
// @created-by T058
// @spec FR-020, FR-022
func TestExchangeCommandSkippedLocalExits1(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	stubExchangeLocal(t, time.Second, func(context.Context, cmdEnv) (apiproto.ExchangeResult, error) {
		return skippedExchangeResult(), nil
	})
	code, stdout, stderr := runExchangeCLI(t, cfg, "--json")
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, `"skipped": true`) {
		t.Errorf("JSON has no skipped flag:\n%s", stdout)
	}
}

// TestExchangeCommandDaemonWithoutAPIExitsAtOnce checks that a daemon that holds
// its lock without an API address gives a clear message and exit code 1 at once,
// without the lock wait and without a local run.
//
// @created-by T058
// @spec FR-020
func TestExchangeCommandDaemonWithoutAPIExitsAtOnce(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	var calls int
	stubExchangeLocal(t, 30*time.Second, func(context.Context, cmdEnv) (apiproto.ExchangeResult, error) {
		calls++
		return apiproto.ExchangeResult{}, nil
	})
	ri, err := json.Marshal(RunInfo{PID: 4242, StartedAt: time.Now(), Version: "t", DataDir: cfg.DataDir})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.RunInfoPath(cfg.DataDir), ri, 0o600); err != nil {
		t.Fatal(err)
	}
	lock, err := platform.AcquireLock(config.LockPath(cfg.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	start := time.Now()
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1", code)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("command took %v, want it to stop at once", elapsed)
	}
	if calls != 0 || stdout != "" {
		t.Errorf("local runs = %d, stdout = %q; want none", calls, stdout)
	}
	if !strings.Contains(stderr, "without the API") || !strings.Contains(stderr, "api_port") {
		t.Errorf("stderr = %q, want a message about the missing API and api_port", stderr)
	}
}

// TestExchangeLocalRunImportsAndRecordsState runs the real exchangeLocalRun with a
// temp data dir and a sync folder that holds the exported cards of a second
// instance. The run imports them and records the state with the trigger manual.
//
// @created-by T058
// @spec FR-020, FR-017
func TestExchangeLocalRunImportsAndRecordsState(t *testing.T) {
	ctx := context.Background()
	syncDir := t.TempDir()

	// Instance A writes a card and exports it into the sync folder.
	cfgA := config.Config{DataDir: t.TempDir(), InstanceName: "laptop", SyncDir: syncDir}
	instA, optA, err := loadInstance(cfgA)
	if err != nil {
		t.Fatalf("loadInstance A: %v", err)
	}
	pathA := config.StorePath(cfgA.DataDir)
	stA, err := store.Open(ctx, pathA, store.ReadWrite, optA)
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	defer func() { _ = stA.Close() }()
	src, err := stA.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "cc-a", Namespace: "personal", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	item, err := stA.CreateItem(ctx, store.Item{
		SourceID: src, ExternalID: "a-1", Kind: "session", Title: "from A",
		OccurredAt: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if _, err := stA.CreateCard(ctx, store.Card{
		ItemID: item, Namespace: "personal", Type: "note", Title: "Card of A",
		Summary: "Summary of A", Keywords: "alpha", AtomsJSON: "[]", Importance: 2,
		OccurredAt: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	}); err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	exp, err := runExchange(ctx, brainsync.Deps{Self: instA, SyncDir: syncDir, Writer: stA}, func() (*store.Store, error) {
		return store.Open(ctx, pathA, store.ReadOnly, optA)
	})
	if err != nil || exp.Export.Notes.Written != 1 {
		t.Fatalf("export of A: written %d, err = %v; want 1", exp.Export.Notes.Written, err)
	}

	// Instance B runs the real local exchange.
	cfgB := config.Config{DataDir: t.TempDir(), InstanceName: "desktop", SyncDir: syncDir}
	res, err := exchangeLocalRun(ctx, cmdEnv{Config: cfgB})
	if err != nil {
		t.Fatalf("exchangeLocalRun: %v", err)
	}
	if res.Skipped || res.Import.Imported != 1 || res.Import.Failed != 0 {
		t.Fatalf("result = %+v, want 1 imported card", res)
	}

	stB, err := store.Open(ctx, config.StorePath(cfgB.DataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer func() { _ = stB.Close() }()
	got, err := stB.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if !got.Found || got.State.Trigger != "manual" || got.State.Status != "ok" || got.State.Imported != 1 {
		t.Fatalf("state = %+v, want manual/ok with imported 1", got.State)
	}
}

// TestExchangeLocalRunSkippedWhenFolderMissing checks that the real in-process
// run reports Skipped for a missing sync folder and that the CLI exits with 1.
//
// @created-by T058
// @spec FR-022
func TestExchangeLocalRunSkippedWhenFolderMissing(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), InstanceName: "desktop", SyncDir: filepath.Join(t.TempDir(), "missing")}
	res, err := exchangeLocalRun(ctx, cmdEnv{Config: cfg})
	if err != nil {
		t.Fatalf("exchangeLocalRun: %v", err)
	}
	if !res.Skipped || len(res.Warnings) != 1 || res.Warnings[0].Kind != "folder_unavailable" {
		t.Fatalf("result = %+v, want skipped with folder_unavailable", res)
	}
	if code := printExchangeResult(&bytes.Buffer{}, res, false); code != ExitFailure {
		t.Errorf("exit code = %d, want 1", code)
	}
}
