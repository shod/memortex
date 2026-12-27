package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// exchangeHarness runs an exchangeRunner on a fake clock. Each run sends on
// ran; the run function fails while failing is set.
type exchangeHarness struct {
	clock   *fakeExportClock
	runner  *exchangeRunner
	ran     chan struct{}
	failing atomic.Bool
	skipped atomic.Bool // the run reports an unavailable sync folder
	logs    *exportLogBuffer
}

func startExchangeHarness(t *testing.T) *exchangeHarness {
	t.Helper()
	h := &exchangeHarness{
		clock: newFakeExportClock(),
		ran:   make(chan struct{}, 16),
		logs:  &exportLogBuffer{},
	}
	run := func(context.Context) (brainsync.Report, error) {
		h.ran <- struct{}{}
		if h.failing.Load() {
			return brainsync.Report{}, &exportTestError{cause: "/secret/path " + exportTitleMarker}
		}
		if h.skipped.Load() {
			return brainsync.Report{Skipped: true}, nil
		}
		return brainsync.Report{}, nil
	}
	h.runner = newExchangeRunner(h.clock, run, slog.New(slog.NewTextHandler(h.logs, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = h.runner.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return h
}

func (h *exchangeHarness) expectRun(t *testing.T) {
	t.Helper()
	select {
	case <-h.ran:
	case <-time.After(exportWait):
		t.Fatal("expected a run, none happened")
	}
}

func (h *exchangeHarness) expectNoRun(t *testing.T) {
	t.Helper()
	select {
	case <-h.ran:
		t.Fatal("unexpected run")
	case <-time.After(exportSettle):
	}
}

// waitPending waits until the fake clock holds n timers that did not fire.
func (h *exchangeHarness) waitPending(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(exportWait)
	for h.clock.pending() != n {
		if time.Now().After(deadline) {
			t.Fatalf("pending timers = %d, want %d", h.clock.pending(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestExchangeRunnerRunsAtStart(t *testing.T) {
	h := startExchangeHarness(t)
	h.expectRun(t)
	h.expectNoRun(t)
}

func TestExchangeRunnerRunsOnTimer(t *testing.T) {
	h := startExchangeHarness(t)
	h.expectRun(t)
	h.waitPending(t, 1)

	h.clock.advance(exchangeInterval - time.Second)
	h.expectNoRun(t)
	h.clock.advance(time.Second)
	h.expectRun(t)

	h.waitPending(t, 1)
	h.clock.advance(exchangeInterval)
	h.expectRun(t)
}

func TestExchangeRunnerDebouncesWakes(t *testing.T) {
	h := startExchangeHarness(t)
	h.expectRun(t)
	h.waitPending(t, 1)

	h.runner.Wake()
	h.waitPending(t, 2)
	h.clock.advance(exchangeDebounce - time.Second)
	h.expectNoRun(t)

	// A second Wake restarts the quiet time.
	h.runner.Wake()
	h.waitPending(t, 3) // the dropped timer is still pending on the fake clock
	h.clock.advance(exchangeDebounce - time.Second)
	h.expectNoRun(t)
	h.clock.advance(time.Second)
	h.expectRun(t)
	// Both Wakes gave one run.
	h.expectNoRun(t)
}

func TestExchangeRunnerSurvivesFailingRun(t *testing.T) {
	h := startExchangeHarness(t)
	h.failing.Store(true)
	h.expectRun(t) // the start run fails
	h.waitPending(t, 1)

	h.clock.advance(exchangeInterval)
	h.expectRun(t) // the runner still runs after the failure

	h.failing.Store(false)
	h.waitPending(t, 1)
	h.clock.advance(exchangeInterval)
	h.expectRun(t)

	text := h.logs.text()
	if !strings.Contains(text, "exchange.failed") {
		t.Fatalf("no exchange.failed record in log: %s", text)
	}
	for _, bad := range []string{"/secret/path", exportTitleMarker} {
		if strings.Contains(text, bad) {
			t.Fatalf("log holds %q: %s", bad, text)
		}
	}
}

func TestRunExchangeBusyLockReturnsErrLocked(t *testing.T) {
	dir := t.TempDir()
	self := brainsync.Instance{ID: "01JZ0000000000000000000000", Name: "laptop"}
	folder := filepath.Join(dir, brainsync.FolderName(self))
	held, err := func() (*platform.Lock, error) {
		if err := os.MkdirAll(folder, 0o750); err != nil {
			return nil, err
		}
		return platform.AcquireLock(filepath.Join(folder, exchangeLockName))
	}()
	if err != nil {
		t.Fatalf("hold lock: %v", err)
	}
	defer func() { _ = held.Release() }()

	opened := false
	_, err = runExchange(context.Background(), brainsync.Deps{Self: self, SyncDir: dir},
		func() (*store.Store, error) { opened = true; return nil, errors.New("must not open") })
	if !errors.Is(err, platform.ErrLocked) {
		t.Fatalf("err = %v, want ErrLocked", err)
	}
	if opened {
		t.Fatal("the store was opened while the lock was held")
	}
}

// TestCopiedDatabaseKeepsInstance checks that a copied memortex.db does not give
// its instance to the new data dir: the dir keeps the id of its own
// instance.json, and the cards of the copy stay with origin A and are read-only
// there (US3 scenario 4, FR-001, FR-016).
//
// @created-by T046
// @spec FR-001, FR-016
func TestCopiedDatabaseKeepsInstance(t *testing.T) {
	t.Run("data dir with instance.json", func(t *testing.T) { checkCopiedDatabase(t, true) })
	t.Run("data dir without instance.json", func(t *testing.T) { checkCopiedDatabase(t, false) })
}

// checkCopiedDatabase is the body of TestCopiedDatabaseKeepsInstance. With
// hasOwnB false, data dir B has no instance.json when memortex.db is copied, so
// loadInstance must create a new id that differs from the id of A.
func checkCopiedDatabase(t *testing.T, hasOwnB bool) {
	t.Helper()
	ctx := t.Context()
	dirA, dirB := t.TempDir(), t.TempDir()
	cfgA := config.Config{DataDir: dirA, InstanceName: "laptop"}
	cfgB := config.Config{DataDir: dirB, InstanceName: "desktop"}

	// Data dir B already has its own identity, or gets one at the first start.
	var ownB brainsync.Instance
	if hasOwnB {
		var err error
		if ownB, err = brainsync.LoadOrCreateInstance(dirB, cfgB.InstanceName); err != nil {
			t.Fatalf("create instance B: %v", err)
		}
	}

	// Data dir A gets one card.
	instA, optA, err := loadInstance(cfgA)
	if err != nil {
		t.Fatalf("loadInstance A: %v", err)
	}
	if hasOwnB && instA.ID == ownB.ID {
		t.Fatalf("both data dirs have the id %s", instA.ID)
	}
	stA, err := store.Open(ctx, config.StorePath(dirA), store.ReadWrite, optA)
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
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
	cardID, err := stA.CreateCard(ctx, store.Card{
		ItemID: item, Namespace: "personal", Type: "note", Title: "Card of A",
		Summary: "Summary of A", Keywords: "alpha", AtomsJSON: "[]", Importance: 2,
		OccurredAt: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if err := stA.Close(); err != nil {
		t.Fatalf("close A: %v", err)
	}

	// Copy memortex.db of A into B.
	data, err := os.ReadFile(config.StorePath(dirA))
	if err != nil {
		t.Fatalf("read memortex.db of A: %v", err)
	}
	if err := os.WriteFile(config.StorePath(dirB), data, 0o600); err != nil {
		t.Fatalf("write memortex.db of B: %v", err)
	}

	// The daemon wiring on B.
	instB, optB, err := loadInstance(cfgB)
	if err != nil {
		t.Fatalf("loadInstance B: %v", err)
	}
	if hasOwnB && instB.ID != ownB.ID {
		t.Errorf("instance id of B = %s, want its own %s", instB.ID, ownB.ID)
	}
	if instB.ID == "" {
		t.Error("instance id of B is empty")
	}
	if instB.ID == instA.ID {
		t.Errorf("B took the instance id of A: %s", instA.ID)
	}
	stB, err := store.Open(ctx, config.StorePath(dirB), store.ReadWrite, optB)
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer func() { _ = stB.Close() }()
	if _, err := stB.EnsureCardIdentity(ctx); err != nil {
		t.Fatalf("EnsureCardIdentity: %v", err)
	}

	card, err := stB.GetCard(ctx, cardID)
	if err != nil {
		t.Fatalf("GetCard on B: %v", err)
	}
	if card.Origin != instA.ID {
		t.Errorf("origin of the copied card = %q, want %q", card.Origin, instA.ID)
	}
	err = stB.UpdateCard(ctx, card)
	var fe *store.ForeignCardError
	if !errors.Is(err, store.ErrForeignCard) || !errors.As(err, &fe) {
		t.Fatalf("UpdateCard on B = %v, want *ForeignCardError", err)
	}
	if fe.Origin != instA.ID {
		t.Errorf("ForeignCardError origin = %q, want %q", fe.Origin, instA.ID)
	}
	if err := stB.DeleteCard(ctx, cardID); !errors.Is(err, store.ErrForeignCard) {
		t.Errorf("DeleteCard on B = %v, want ErrForeignCard", err)
	}
}

// TestExchangeRunnerRecordsStateAndWarnings checks that a run writes the state
// row and the warnings of its report, and that a later clean run replaces them:
// the warning goes away without the file being read again.
//
// @created-by T050
// @spec FR-017, FR-021
func TestExchangeRunnerRecordsStateAndWarnings(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	const folder = "cloudpc--01JZ8K3M5N7P9Q2R4S6T8V0W1X"
	var rep atomic.Pointer[brainsync.Report]
	first := brainsync.Report{
		Warnings: []brainsync.Warning{{Folder: folder, RelPath: "cards/a.md", Kind: brainsync.WarnPartial, Message: "a.md: partial file, will retry"}},
		Import:   store.ImportReport{Created: 2, Blocked: 1},
		// One bad file (the partial warning) is skipped and counted too.
		SkippedBad: 1,
	}
	rep.Store(&first)
	run := func(context.Context) (brainsync.Report, error) { return *rep.Load(), nil }

	r := newExchangeRunner(newFakeExportClock(), run, slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil)))
	r.state = st
	r.runOnce(ctx, "manual")

	got, err := st.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if !got.Found || got.State.Trigger != "manual" || got.State.Status != "partial" ||
		got.State.Imported != 2 || got.State.Skipped != 2 {
		t.Fatalf("state = %+v, want manual/partial with imported 2, skipped 2 (1 blocked card, 1 bad file)", got.State)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].RelPath != "cards/a.md" || got.Warnings[0].Kind != "partial" {
		t.Fatalf("warnings = %+v, want the partial warning", got.Warnings)
	}

	// The next run finds no problem (the file is fixed or deleted): the warning goes away.
	second := brainsync.Report{}
	rep.Store(&second)
	r.runOnce(ctx, "timer")
	got, err = st.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if got.State.Status != "ok" || got.State.Trigger != "timer" || len(got.Warnings) != 0 {
		t.Fatalf("status = %+v, want ok/timer and no warnings", got)
	}
}

// TestExchangeRunnerRecordsUnavailableFolder checks that a skipped run (the sync
// folder is not available) is recorded as status skipped with one
// folder_unavailable warning, and that the runner does not stop: the next run,
// with the folder back, records ok and no folder warning.
//
// @created-by T051
// @spec FR-022
func TestExchangeRunnerRecordsUnavailableFolder(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	var rep atomic.Pointer[brainsync.Report]
	down := brainsync.Report{
		Skipped:  true,
		Warnings: []brainsync.Warning{{Kind: brainsync.WarnFolderUnavailable, Message: "sync folder is not available, run skipped"}},
	}
	rep.Store(&down)
	var runs atomic.Int32
	run := func(context.Context) (brainsync.Report, error) {
		runs.Add(1)
		return *rep.Load(), nil
	}
	r := newExchangeRunner(newFakeExportClock(), run, slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil)))
	r.state = st

	r.runOnce(ctx, "timer")
	got, err := st.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if !got.Found || got.State.Status != "skipped" || got.State.Error != "" {
		t.Fatalf("state = %+v, want status skipped and no error", got.State)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Kind != "folder_unavailable" ||
		got.Warnings[0].Folder != "" || got.Warnings[0].RelPath != "" {
		t.Fatalf("warnings = %+v, want one folder_unavailable warning", got.Warnings)
	}

	// The folder is back: the runner still runs, and the folder warning goes away.
	up := brainsync.Report{}
	rep.Store(&up)
	r.runOnce(ctx, "timer")
	if runs.Load() != 2 {
		t.Fatalf("runs = %d, want 2", runs.Load())
	}
	got, err = st.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if got.State.Status != "ok" || len(got.Warnings) != 0 {
		t.Fatalf("after the folder returned: %+v, want ok and no warnings", got)
	}
}

// TestExchangeRunnerKeepsScheduleWhenFolderUnavailable checks that skipped runs
// do not stop the loop: the timer still triggers the next run.
//
// @created-by T051
// @spec FR-022
func TestExchangeRunnerKeepsScheduleWhenFolderUnavailable(t *testing.T) {
	h := startExchangeHarness(t)
	h.expectRun(t)
	h.waitPending(t, 1)
	h.skipped.Store(true)
	h.clock.advance(exchangeInterval)
	h.expectRun(t) // skipped run
	h.waitPending(t, 1)
	h.clock.advance(exchangeInterval)
	h.expectRun(t) // the schedule is kept
}

// TestExchangeStatusPartialOnFailedNotes checks that a report with a failed
// note, for example a filtered note that could not be removed, records the run
// status partial.
//
// @created-by T013
// @spec FR-004, FR-021
func TestExchangeStatusPartialOnFailedNotes(t *testing.T) {
	rep := brainsync.Report{}
	rep.Export.Notes.Failed = 1
	if got := exchangeStatus(rep, nil); got != "partial" {
		t.Errorf("exchangeStatus with a failed note = %q, want partial", got)
	}

	ctx := context.Background()
	st, err := store.Open(ctx, config.StorePath(t.TempDir()), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	run := func(context.Context) (brainsync.Report, error) { return rep, nil }
	r := newExchangeRunner(newFakeExportClock(), run, slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil)))
	r.state = st
	r.runOnce(ctx, "manual")

	got, err := st.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if !got.Found || got.State.Status != "partial" {
		t.Errorf("state = %+v, want status partial", got.State)
	}
}

// exchangeFilteredReport returns a report whose tombstones and filtered counts
// differ from the number of removed card keys, to show where the mapping reads.
func exchangeFilteredReport() brainsync.Report {
	var rep brainsync.Report
	rep.Export.Notes = obsidian.Report{
		Removed:         3,
		RemovedCardKeys: []string{"card:a", "card:b", "card:c"},
	}
	rep.Export.Tombstones = 1
	rep.Export.FilteredOut = 2
	return rep
}

// TestRecordExchangeTombstonesFromExportReport checks that the stored
// tombstone count comes from ExportReport.Tombstones, not from the number of
// removed card keys.
//
// @created-by T014
// @spec FR-008
func TestRecordExchangeTombstonesFromExportReport(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	now := time.Now()
	if err := recordExchange(ctx, st, "manual", now, now, exchangeFilteredReport(), nil); err != nil {
		t.Fatalf("recordExchange: %v", err)
	}
	got, err := st.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if got.State.TombstonesWritten != 1 {
		t.Errorf("TombstonesWritten = %d, want 1 (ExportReport.Tombstones, not 3 removed keys)", got.State.TombstonesWritten)
	}
}

// TestExchangeResultFilteredFromExportReport checks that the answer takes
// tombstones and filtered from ExportReport, not from the removed card keys.
//
// @created-by T014
// @spec FR-008
func TestExchangeResultFilteredFromExportReport(t *testing.T) {
	got := exchangeResult(exchangeFilteredReport()).Export
	if got.Tombstones != 1 {
		t.Errorf("Export.Tombstones = %d, want 1", got.Tombstones)
	}
	if got.Filtered != 2 {
		t.Errorf("Export.Filtered = %d, want 2", got.Filtered)
	}
	if got.Removed != 3 {
		t.Errorf("Export.Removed = %d, want 3", got.Removed)
	}
}

// TestExportFilterFor checks that the helper keeps the projects and lists the
// source name of every Markdown source that opts out: by the config entry, and by
// the no_sync flag on the source row (enabled or disabled, entry broken or gone).
//
// @created-by T003
// @modified-by phase-1-review
func TestExportFilterFor(t *testing.T) {
	cfg := config.Config{
		SyncExportProjects: []string{"a"},
		MarkdownSources: []config.MarkdownSource{
			{Name: "open", Sync: true},
			{Name: "private", Sync: false},
			{Name: "notes", Sync: false},
		},
	}
	got := exportFilterFor(cfg, nil)
	if len(got.Projects) != 1 || got.Projects[0] != "a" {
		t.Errorf("Projects = %v, want [a]", got.Projects)
	}
	want := []string{"markdown:private", "markdown:notes"}
	if strings.Join(got.ExcludeSources, ",") != strings.Join(want, ",") {
		t.Errorf("ExcludeSources = %v, want %v", got.ExcludeSources, want)
	}

	open := config.Config{MarkdownSources: []config.MarkdownSource{{Name: "open", Sync: true}}}
	none := exportFilterFor(open, nil)
	if none.ExcludeSources != nil {
		t.Errorf("ExcludeSources = %v, want nil when no source opts out", none.ExcludeSources)
	}

	rows := []store.Source{
		{Kind: "markdown", Name: "markdown:disabled", ConfigJSON: `{"root":"/x","no_sync":true}`, Enabled: false},
		{Kind: "markdown", Name: "markdown:gone", ConfigJSON: `{"root":"/x","no_sync":true}`, Enabled: true},
		{Kind: "markdown", Name: "markdown:open", ConfigJSON: `{"root":"/x"}`, Enabled: true},
		{Kind: "markdown", Name: "markdown:broken", ConfigJSON: `{not json`, Enabled: true},
		{Kind: "claude_code", Name: "cc-main", ConfigJSON: `{"no_sync":true}`, Enabled: true},
		{Kind: "claude_code", Name: "cc-bad", ConfigJSON: `{not json`, Enabled: true},
		{Kind: "markdown", Name: "markdown:private", ConfigJSON: `{"root":"/x","no_sync":true}`, Enabled: true},
	}
	byRows := exportFilterFor(cfg, rows)
	// Config entries first, then the rows; "markdown:private" is listed once.
	wantRows := []string{"markdown:private", "markdown:notes", "markdown:disabled", "markdown:gone", "markdown:broken"}
	if strings.Join(byRows.ExcludeSources, ",") != strings.Join(wantRows, ",") {
		t.Errorf("ExcludeSources = %v, want %v", byRows.ExcludeSources, wantRows)
	}
	if none := exportFilterFor(open, rows[2:3]); none.ExcludeSources != nil {
		t.Errorf("ExcludeSources = %v, want nil for a row without no_sync", none.ExcludeSources)
	}
}

// exchangeSelf is the own instance of the export filter tests. Its id is the one
// of storetest.WithInstance.
var exchangeSelf = brainsync.Instance{ID: storetest.InstanceID, Name: "laptop"}

// Seed values of the export filter tests.
const (
	exchangeKeptProject    = "kept"
	exchangeDroppedProject = "dropped"
	exchangeExcludedSource = "markdown:private"
)

// exchangeFilterStore is a store with a card that the export filters of these
// tests select, a card of another project and a card of an excluded source. All
// three cards share one entity and have links to each other. Filler cards that no
// test filter selects keep the selected cards under half of all cards, so the
// store reads the rows of the selected cards only.
type exchangeFilterStore struct {
	dir                     string // data dir
	writer                  *store.Store
	kept, dropped, excluded store.Card
}

// open opens the snapshot store in the way the daemon does.
func (s exchangeFilterStore) open(ctx context.Context) (*store.Store, error) {
	return store.Open(ctx, config.StorePath(s.dir), store.ReadOnly, storetest.WithInstance())
}

// deps returns the exchange dependencies for one sync folder.
func (s exchangeFilterStore) deps(syncDir string, filter brainsync.ExportFilter) brainsync.Deps {
	return brainsync.Deps{Self: exchangeSelf, SyncDir: syncDir, ExportFilter: filter, Writer: s.writer}
}

// exchangeShortDir returns a temp dir with a short path: a long t.TempDir() name
// looks like a secret to pkg/redact.
func exchangeShortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func exchangeFilterCard(title string) store.Card {
	return store.Card{
		Type: "note", Title: title, Summary: "Summary of the " + title + ".", AtomsJSON: "[]", Importance: 2,
		OccurredAt: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	}
}

func seedExchangeFilterStore(t *testing.T) exchangeFilterStore {
	t.Helper()
	ctx := t.Context()
	s := exchangeFilterStore{dir: exchangeShortDir(t)}
	st, err := store.Open(ctx, config.StorePath(s.dir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s.writer = st

	seeded := storetest.SeedCards(t, st,
		[]store.Card{exchangeFilterCard("kept card"), exchangeFilterCard("dropped card")},
		exchangeKeptProject, exchangeDroppedProject)
	s.kept, s.dropped = seeded[0], seeded[1]

	// The excluded card is in the kept project: only its source excludes it.
	source, err := st.UpsertSource(ctx, store.Source{Kind: "manual", Name: exchangeExcludedSource, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	card := exchangeFilterCard("excluded card")
	card.ProjectID, card.Seq = s.kept.ProjectID, 1
	if card.ItemID, err = st.CreateItem(ctx, store.Item{
		SourceID: source, ExternalID: "private-1", Kind: "note",
		ProjectID: card.ProjectID, OccurredAt: card.OccurredAt,
	}); err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	id, err := st.CreateCard(ctx, card)
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	if s.excluded, err = st.GetCard(ctx, id); err != nil {
		t.Fatalf("GetCard: %v", err)
	}

	entity, err := st.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: "SQLite", DisplayName: "SQLite"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	// Three filler cards of the dropped project and the excluded source.
	for i := range 3 {
		filler := exchangeFilterCard(fmt.Sprintf("filler card %d", i))
		filler.ProjectID, filler.Seq = s.dropped.ProjectID, 1
		if filler.ItemID, err = st.CreateItem(ctx, store.Item{
			SourceID: source, ExternalID: fmt.Sprintf("filler-%d", i), Kind: "note",
			ProjectID: filler.ProjectID, OccurredAt: filler.OccurredAt,
		}); err != nil {
			t.Fatalf("CreateItem: %v", err)
		}
		if _, err := st.CreateCard(ctx, filler); err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
	}

	for _, c := range []store.Card{s.kept, s.dropped, s.excluded} {
		if err := st.LinkCardEntity(ctx, c.ID, entity); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	for _, l := range []store.CardLink{
		{SrcCardID: s.kept.ID, DstCardID: s.dropped.ID},
		{SrcCardID: s.excluded.ID, DstCardID: s.kept.ID},
		{SrcCardID: s.dropped.ID, DstCardID: s.excluded.ID},
	} {
		if err := st.UpsertCardLink(ctx, l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	return s
}

// poisonCardEntities adds an entity row that no reader can scan to the card. A
// snapshot that reads the entity rows of this card fails.
func (s exchangeFilterStore) poisonCardEntities(t *testing.T, cardID int64) {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(s.dir)))
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(t.Context(),
		`INSERT INTO card_entities(card_id, entity_id) VALUES (?, 'not-a-number')`, cardID); err != nil {
		t.Fatalf("poison card_entities: %v", err)
	}
}

// TestRunExchangePassesExportFilterToSnapshot checks the wiring of the export
// filter into the store snapshot. The files do not show it, because brainsync
// filters the snapshot again. So a card that the filter does not select gets a
// row that fails the read: the exchange passes only when the store skips it.
//
// @created-by T003
func TestRunExchangePassesExportFilterToSnapshot(t *testing.T) {
	cases := []struct {
		name   string
		filter brainsync.ExportFilter
		poison func(exchangeFilterStore) int64
	}{
		{
			name:   "projects",
			filter: brainsync.ExportFilter{Projects: []string{exchangeKeptProject}},
			poison: func(s exchangeFilterStore) int64 { return s.dropped.ID },
		},
		{
			name:   "excluded sources",
			filter: brainsync.ExportFilter{ExcludeSources: []string{exchangeExcludedSource}},
			poison: func(s exchangeFilterStore) int64 { return s.excluded.ID },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := seedExchangeFilterStore(t)
			s.poisonCardEntities(t, tc.poison(s))
			open := func() (*store.Store, error) { return s.open(ctx) }

			// Control: without a filter the snapshot reads the bad row and fails.
			if _, err := runExchange(ctx, s.deps(exchangeShortDir(t), brainsync.ExportFilter{}), open); err == nil {
				t.Fatal("runExchange without a filter passed, the bad row has no effect")
			}

			rep, err := runExchange(ctx, s.deps(exchangeShortDir(t), tc.filter), open)
			if err != nil {
				t.Fatalf("runExchange read the rows of a card that is not selected: %v", err)
			}
			if rep.Export.Notes.Written == 0 {
				t.Fatalf("export = %+v, want notes of the selected cards", rep.Export)
			}
		})
	}
}

// writtenAtRE matches the write time of instance.json.
var writtenAtRE = regexp.MustCompile(`"written_at": "[^"]*"`)

// exchangeTree returns the files of a sync folder by relative path, without the
// write time of the header.
func exchangeTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	fsys := os.DirFS(root)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == exchangeLockName {
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		out[p] = writtenAtRE.ReplaceAllString(string(data), `"written_at": ""`)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", filepath.Base(root), err)
	}
	return out
}

// TestExchangeFilesSameWithAndWithoutStoreFilter checks that the store filter
// does not change the files of the exchange. The reference reads the full
// snapshot and leaves the filtering to brainsync. A first run without a filter
// lets the filtered run also remove notes.
//
// @created-by T003
func TestExchangeFilesSameWithAndWithoutStoreFilter(t *testing.T) {
	ctx := t.Context()
	s := seedExchangeFilterStore(t)
	storeDir, refDir := exchangeShortDir(t), exchangeShortDir(t)
	open := func() (*store.Store, error) { return s.open(ctx) }
	full := func(c context.Context) (store.ExportSnapshot, error) {
		return s.writer.ExportSnapshot(c, store.ExportOptions{OwnOnly: true})
	}
	run := func(filter brainsync.ExportFilter) {
		t.Helper()
		if _, err := runExchange(ctx, s.deps(storeDir, filter), open); err != nil {
			t.Fatalf("runExchange: %v", err)
		}
		ref := s.deps(refDir, filter)
		ref.Snapshot = full
		if _, err := brainsync.Run(ctx, ref); err != nil {
			t.Fatalf("reference run: %v", err)
		}
		got, want := exchangeTree(t, storeDir), exchangeTree(t, refDir)
		gotPaths, wantPaths := slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want))
		if !slices.Equal(gotPaths, wantPaths) {
			t.Fatalf("files with the store filter = %v, want %v", gotPaths, wantPaths)
		}
		for _, p := range wantPaths {
			if got[p] != want[p] {
				t.Errorf("%s differs:\nwith store filter:\n%s\nwithout:\n%s", p, got[p], want[p])
			}
		}
	}

	run(brainsync.ExportFilter{})
	all := len(exchangeTree(t, storeDir))
	run(brainsync.ExportFilter{
		Projects:       []string{exchangeKeptProject},
		ExcludeSources: []string{exchangeExcludedSource},
	})
	if left := len(exchangeTree(t, storeDir)); left >= all {
		t.Errorf("files after the filtered run = %d, want fewer than %d", left, all)
	}
}
