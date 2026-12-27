package app

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// codexBackfillProgress returns the codex source id and its backfill progress. It opens the
// store read-only for each call, so the daemon keeps its own connection. It returns id 0 while
// the source row does not exist.
func codexBackfillProgress(ctx context.Context, dataDir string) (int64, store.Progress) {
	ro, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return 0, store.Progress{}
	}
	defer func() { _ = ro.Close() }()
	srcs, err := ro.ListSources(ctx)
	if err != nil {
		return 0, store.Progress{}
	}
	all, err := ro.BackfillProgress(ctx)
	if err != nil {
		return 0, store.Progress{}
	}
	for _, s := range srcs {
		if s.Kind == codexKind {
			return s.ID, all[s.ID]
		}
	}
	return 0, store.Progress{}
}

// TestRunCodexBackfillProgressInStatus goes through the real daemon path (runDaemonWith with
// the default registry): Codex sessions in day folders and in the archive root are imported on
// the first start, and the status report that the daemon data serves shows the codex source
// (US3, FR-011). The status shows "N of M sessions processed" only while the backfill is not
// complete, so the test checks three states: the finished backfill (no backfill line, the store
// counts N of N), and, after the daemon stops, one more unread file (the status line is
// "N of N+1").
//
// @created-by T027
// @spec FR-011
func TestRunCodexBackfillProgressInStatus(t *testing.T) {
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")
	ctx := t.Context()

	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	codexHome := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codexHome)

	fixture, err := os.ReadFile(filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	const dayCount, archiveCount = 3, 2
	const total = dayCount + archiveCount
	for i := 1; i <= total; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", 100+i)
		data := bytes.ReplaceAll(fixture, []byte(codexWiringSession), []byte(id))
		dir := filepath.Join(codexHome, "sessions", "2026", "11", fmt.Sprintf("%02d", 20+i))
		if i > dayCount {
			dir = filepath.Join(codexHome, "archived_sessions")
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "rollout-2026-11-27T09-00-00-"+id+".jsonl"), data, 0o600); err != nil {
			t.Fatalf("write session: %v", err)
		}
	}

	dataDir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dataDir) })
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	seed, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := seed.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	var sched atomic.Pointer[scheduler.Scheduler]
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stderr bytes.Buffer
	exit := make(chan int, 1)
	hooks := &runHooks{
		tick:       20 * time.Millisecond,
		afterStart: func(s *scheduler.Scheduler, _ *store.Store) { sched.Store(s) },
	}
	go func() { exit <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	var srcID int64
	var p store.Progress
	deadline := time.Now().Add(60 * time.Second)
	for p.Total != total || p.Processed != total {
		select {
		case code := <-exit:
			t.Fatalf("daemon ended with %d before the backfill finished\nstderr: %s", code, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("codex progress = %+v after 60s, want %d of %d\nstderr: %s", p, total, total, stderr.String())
		}
		if s := sched.Load(); s != nil {
			s.TriggerAll()
		}
		srcID, p = codexBackfillProgress(ctx, dataDir)
		time.Sleep(50 * time.Millisecond)
	}

	// The status of the finished backfill: the codex source is listed, with no backfill line.
	report, err := BuildStatus(ctx, cfg, fakeProbe{held: true}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var found *SourceStatus
	for i := range report.Sources {
		if report.Sources[i].Kind == codexKind {
			found = &report.Sources[i]
		}
	}
	if found == nil {
		t.Fatalf("the status has no codex source: %+v", report.Sources)
	}
	if found.ID != srcID || !found.Enabled {
		t.Errorf("codex source in status = %+v, want id %d and enabled", *found, srcID)
	}
	if found.Backfill != nil {
		t.Errorf("finished backfill is still reported: %+v", *found.Backfill)
	}

	cancel()
	select {
	case code := <-exit:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("daemon did not stop within 15s")
	}

	// FR-022: the finished runs of the codex source keep the counters. Each of the five files
	// is read once (32 lines, no bad lines), so the sums over all runs are exact. The stored
	// segments (3 per file) are the lower bound of segments_new.
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	var runs, itemsNew, segmentsNew, segmentsSkipped, linesTotal, parseErrors, notOK int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(items_new),0), COALESCE(SUM(segments_new),0),
		COALESCE(SUM(segments_skipped),0), COALESCE(SUM(lines_total),0), COALESCE(SUM(parse_errors),0),
		COALESCE(SUM(status NOT IN ('ok','partial')),0)
		FROM sync_runs WHERE source_id = ? AND finished_at IS NOT NULL`, srcID).Scan(
		&runs, &itemsNew, &segmentsNew, &segmentsSkipped, &linesTotal, &parseErrors, &notOK)
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatalf("read the codex sync runs: %v", err)
	}
	if runs == 0 || notOK != 0 {
		t.Errorf("codex sync runs = %d (%d not ok), want at least one and all ok", runs, notOK)
	}
	if itemsNew != total || segmentsNew < 3*total || segmentsSkipped != 0 || linesTotal != 32*total || parseErrors != 0 {
		t.Errorf("codex run sums: items_new %d, segments_new %d, skipped %d, lines %d, parse_errors %d; want %d, at least %d, 0, %d, 0",
			itemsNew, segmentsNew, segmentsSkipped, linesTotal, parseErrors, total, 3*total, 32*total)
	}

	// One more codex file that no sync has read yet: the status reports "N of N+1".
	rw, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	_, err = rw.UpsertSourceFile(ctx, store.SourceFile{SourceID: srcID, Path: "codex/unread.jsonl", State: "active"})
	if cerr := rw.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatalf("add an unread file: %v", err)
	}
	report, err = BuildStatus(ctx, cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	var out bytes.Buffer
	if err := report.WriteText(&out); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	want := fmt.Sprintf("backfill: %d of %d sessions processed", total, total+1)
	if !strings.Contains(out.String(), want) {
		t.Errorf("status text has no %q:\n%s", want, out.String())
	}
}
