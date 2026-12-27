package app

import (
	"bytes"
	"context"
	"log/slog"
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

// codexResumeSession is the id of the session in the codex_resume fixtures.
const codexResumeSession = "00000000-0000-4000-8000-000000000003"

// codexSegmentCount returns the number of stored segments of a codex item. It opens the store
// read-only for each call, so the daemon keeps its own connection. It returns -1 while the item
// does not exist.
func codexSegmentCount(ctx context.Context, dataDir, sessionID string) int {
	ro, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return -1
	}
	defer func() { _ = ro.Close() }()
	srcs, err := ro.ListSources(ctx)
	if err != nil {
		return -1
	}
	for _, s := range srcs {
		if s.Kind != codexKind {
			continue
		}
		it, err := ro.GetItemByExternalID(ctx, s.ID, sessionID)
		if err != nil {
			return -1
		}
		segs, err := ro.ListSegmentsByItem(ctx, it.ID)
		if err != nil {
			return -1
		}
		return len(segs)
	}
	return -1
}

// codexItemStored tells whether the codex source row exists and holds the item. It opens the
// store read-only for each call, so the daemon keeps its own connection.
func codexItemStored(ctx context.Context, dataDir, sessionID string) (sourceFound, itemFound bool) {
	ro, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return false, false
	}
	defer func() { _ = ro.Close() }()
	srcs, err := ro.ListSources(ctx)
	if err != nil {
		return false, false
	}
	for _, s := range srcs {
		if s.Kind != codexKind {
			continue
		}
		_, err := ro.GetItemByExternalID(ctx, s.ID, sessionID)
		return true, err == nil
	}
	return false, false
}

// TestRunCreatesAndSyncsCodexSource goes through the real start path (runDaemonWith with the
// default registry): the daemon creates the codex source row and the scheduler job syncs a
// Codex session from the default root ($CODEX_HOME/sessions). A removed ensureCodexSource call
// or a missing codex registration fails this test. HOME, USERPROFILE and CODEX_HOME point to a
// short temp folder, so the test never sees the real home folder.
//
// @created-by T020
// @spec FR-001
// @spec FR-002
func TestRunCreatesAndSyncsCodexSource(t *testing.T) {
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")
	ctx := t.Context()

	// A short temp dir: a long t.TempDir() name looks like a secret in redact.
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	codexHome := filepath.Join(home, ".codex")
	t.Setenv("CODEX_HOME", codexHome)

	data, err := os.ReadFile(filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	dayDir := filepath.Join(codexHome, "sessions", "2026", "11", "27")
	if err := os.MkdirAll(dayDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dayDir, "rollout-2026-11-27T09-00-00-"+codexWiringSession+".jsonl"), data, 0o600); err != nil {
		t.Fatalf("write session: %v", err)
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

	sourceFound, itemFound := false, false
	deadline := time.Now().Add(60 * time.Second)
	for !itemFound {
		select {
		case code := <-exit:
			t.Fatalf("daemon ended with %d before the codex item was stored\nstderr: %s", code, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("codex source row = %v, codex item = %v after 60s\nstderr: %s", sourceFound, itemFound, stderr.String())
		}
		if s := sched.Load(); s != nil {
			s.TriggerAll()
		}
		sourceFound, itemFound = codexItemStored(ctx, dataDir, codexWiringSession)
		time.Sleep(50 * time.Millisecond)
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
	if !sourceFound {
		t.Error("the codex source row does not exist")
	}
}

// TestRunWatcherSyncsAppendedCodexLines goes through the real daemon path (runDaemonWith with the
// default registry): after the first sync, new lines are appended to the codex session file. The
// test never triggers a sync by hand after the append. The new segments must reach the store
// through the watcher, the trigger, the scheduler job and the dirty sync (US2, FR-005).
// The daemon path takes no injected clock, so the watcher uses its real quiet time (5 s).
//
// @created-by T024
// @spec FR-005
// @spec FR-006
func TestRunWatcherSyncsAppendedCodexLines(t *testing.T) {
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

	testdata := filepath.Join("..", "collector", "codex", "testdata")
	part, err := os.ReadFile(filepath.Join(testdata, "codex_resume.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	full, err := os.ReadFile(filepath.Join(testdata, "codex_resume_appended.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !strings.HasPrefix(string(full), string(part)) {
		t.Fatal("resume fixture: the second file does not start with the first one")
	}
	dayDir := filepath.Join(codexHome, "sessions", "2026", "11", "27")
	if err := os.MkdirAll(dayDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	session := filepath.Join(dayDir, "rollout-2026-11-27T09-00-00-"+codexResumeSession+".jsonl")
	if err := os.WriteFile(session, part, 0o600); err != nil {
		t.Fatalf("write session: %v", err)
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
	ready := make(chan struct{})
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stderr bytes.Buffer
	exit := make(chan int, 1)
	hooks := &runHooks{
		tick:       20 * time.Millisecond,
		afterStart: func(s *scheduler.Scheduler, _ *store.Store) { sched.Store(s) },
		afterReady: func(*slog.Logger) { close(ready) },
	}
	go func() { exit <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	// waitFor polls until cond is true; it fails when the daemon ends or the time is over.
	waitFor := func(what string, limit time.Duration, trigger bool, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(limit)
		for !cond() {
			select {
			case code := <-exit:
				t.Fatalf("daemon ended with %d while the test waited for %s\nstderr: %s", code, what, stderr.String())
			default:
			}
			if time.Now().After(deadline) {
				cancel()
				t.Fatalf("%s did not happen within %s\nstderr: %s", what, limit, stderr.String())
			}
			if s := sched.Load(); trigger && s != nil {
				s.TriggerAll()
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// The watchers start before "ready", so the watch of the session folder is added soon after.
	select {
	case <-ready:
	case <-time.After(60 * time.Second):
		cancel()
		t.Fatalf("daemon was not ready within 60s\nstderr: %s", stderr.String())
	}
	before := 0
	waitFor("the first sync of the codex session", 60*time.Second, true, func() bool {
		before = codexSegmentCount(ctx, dataDir, codexResumeSession)
		return before > 0
	})

	// From here on the test triggers nothing: only the watcher can start the next sync.
	f, err := os.OpenFile(session, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	if _, err := f.Write(full[len(part):]); err != nil {
		_ = f.Close()
		t.Fatalf("append: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close session: %v", err)
	}
	waitFor("the new segments after the append", 90*time.Second, false, func() bool {
		return codexSegmentCount(ctx, dataDir, codexResumeSession) > before
	})

	cancel()
	select {
	case code := <-exit:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("daemon did not stop within 15s")
	}
}
