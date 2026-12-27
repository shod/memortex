package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
)

// switchClaudeSession is the id of the session in the dialog_bugfix fixture.
//
// @created-by T001
const switchClaudeSession = "sess-bugfix"

// switchEnv is the world of a collector switch test: a short temp home with one
// Claude Code session and one Codex session in the default folders, and a data
// folder with a config file. The config file and the database stay between two
// runs, so a test can restart the daemon with other switches.
//
// @created-by T001
// @spec FR-001
type switchEnv struct {
	// home is HOME and USERPROFILE of the test.
	home string
	// base holds the paths of apiTestConfig: the config file and the data folder.
	base config.Config
	// cfg is the Config that config.Resolve read from the file (writeConfig).
	cfg config.Config
}

// newSwitchEnv builds the environment. It points every home variable to a short
// temp folder, so no test reads the real session folders, and it makes sure that
// no run starts the real claude command. The database has the low session limits
// that let the small fixtures make segments; it has no source row.
//
// @created-by T001
// @spec FR-001
func newSwitchEnv(t *testing.T) *switchEnv {
	t.Helper()
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")

	// A short temp dir: a long t.TempDir() name looks like a secret in redact.
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))

	e := &switchEnv{home: home, base: apiTestConfig(t, 0)}
	seedSwitchSession(t,
		filepath.Join(home, ".claude", "projects", "C--Projects-demo", switchClaudeSession+".jsonl"),
		filepath.Join("..", "collector", "claudecode", "testdata", "dialog_bugfix.jsonl"))
	seedSwitchSession(t,
		filepath.Join(home, ".codex", "sessions", "2026", "11", "27", "rollout-2026-11-27T09-00-00-"+codexWiringSession+".jsonl"),
		filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"))

	if err := os.MkdirAll(e.base.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	ctx := t.Context()
	st, err := store.Open(ctx, config.StorePath(e.base.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	}()
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	return e
}

// seedSwitchSession copies the session fixture to path and creates its folders.
//
// @created-by T001
func seedSwitchSession(t *testing.T, path, fixture string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(fixture))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
}

// writeConfig writes the config file and reads it back with config.Resolve, the
// same way as the run command. collectors holds the lines of the [collectors]
// table; "" writes no table. With apiOn the API listens on a free loopback port;
// without it api_port is 0. A test that calls POST /sync, GET /status or
// GET /sources needs the API.
//
// @created-by T001
// @spec FR-001
func (e *switchEnv) writeConfig(t *testing.T, collectors string, apiOn bool) {
	t.Helper()
	port := 0
	if apiOn {
		port = loopbackPort(t)
	}
	body := "api_port = " + strconv.Itoa(port) + "\n" +
		"log_level = " + strconv.Quote(e.base.LogLevel) + "\n" +
		"shutdown_timeout = " + strconv.Quote(e.base.ShutdownTimeout.String()) + "\n"
	if collectors != "" {
		body += "\n[collectors]\n" + collectors + "\n"
	}
	if err := os.WriteFile(e.base.ConfigPath, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.Resolve(
		config.Overrides{ConfigPath: e.base.ConfigPath, DataDir: e.base.DataDir},
		func(string) string { return "" }, runtime.GOOS, e.home)
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	e.cfg = cfg
}

// switchRun is a daemon started by switchEnv.start. It stops like an apiRun.
//
// @created-by T001
type switchRun struct {
	*apiRun
	sched atomic.Pointer[scheduler.Scheduler]
}

// start runs the daemon with the last written config and the given fake carder
// provider, and waits until it is ready. It uses the ready hook, not the log
// file as startAPIRun does: the log keeps the "ready" line of an earlier run
// over the same data folder. The cleanup stops the daemon if the test did not.
//
// @created-by T001
// @spec FR-001
func (e *switchEnv) start(t *testing.T, provider carder.Provider) *switchRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &switchRun{apiRun: &apiRun{cfg: e.cfg, cancel: cancel, done: make(chan int, 1), stderr: &bytes.Buffer{}}}
	ready := make(chan struct{})
	hooks := &runHooks{
		tick:       20 * time.Millisecond,
		provider:   provider,
		afterStart: func(s *scheduler.Scheduler, _ *store.Store) { r.sched.Store(s) },
		afterReady: func(*slog.Logger) { close(ready) },
	}
	go func() { r.done <- runDaemonWith(ctx, r.cfg, r.stderr, hooks) }()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-r.done:
			r.done <- code
		case <-time.After(perfslack.Scale(15 * time.Second)):
			t.Error("daemon did not stop at cleanup")
		}
	})

	select {
	case <-ready:
	case code := <-r.done:
		r.done <- code
		t.Fatalf("daemon ended with %d before it was ready\nstderr: %s", code, r.stderr.String())
	case <-time.After(perfslack.Scale(30 * time.Second)):
		t.Fatal("daemon was not ready in time")
	}
	return r
}

// syncUntil asks the scheduler to sync all sources until done returns true. It
// fails the test when the daemon ends or the time is over.
//
// @created-by T001
func (r *switchRun) syncUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(perfslack.Scale(60 * time.Second))
	for !done() {
		select {
		case code := <-r.done:
			r.done <- code
			t.Fatalf("daemon ended with %d while the test waited for %s\nstderr: %s", code, what, r.stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen in time", what)
		}
		if s := r.sched.Load(); s != nil {
			s.TriggerAll()
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// switchClaudeStored tells whether the store holds the item of the seeded Claude
// Code session. It opens the store read-only, so the daemon keeps its own
// connection. For the Codex session use codexItemStored.
//
// @created-by T001
func switchClaudeStored(ctx context.Context, dataDir string) bool {
	ro, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return false
	}
	defer func() { _ = ro.Close() }()
	srcs, err := ro.ListSources(ctx)
	if err != nil {
		return false
	}
	for _, s := range srcs {
		if s.Kind != claudeCodeKind {
			continue
		}
		_, err := ro.GetItemByExternalID(ctx, s.ID, switchClaudeSession)
		return err == nil
	}
	return false
}

// withSwitchStore opens the store of dataDir, calls f and closes the store. A
// store error fails the test, so a negative check cannot pass because the store
// did not open.
//
// @created-by T010
func withSwitchStore(t *testing.T, dataDir string, mode store.Mode, f func(*store.Store)) {
	t.Helper()
	var opts []store.Option
	if mode == store.ReadWrite {
		opts = append(opts, storetest.WithInstance())
	}
	st, err := store.Open(t.Context(), config.StorePath(dataDir), mode, opts...)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	}()
	f(st)
}

// seedSwitchSources stores source rows before a daemon start.
//
// @created-by T010
func seedSwitchSources(t *testing.T, dataDir string, srcs ...store.Source) {
	t.Helper()
	withSwitchStore(t, dataDir, store.ReadWrite, func(st *store.Store) {
		for _, src := range srcs {
			if _, err := st.UpsertSource(t.Context(), src); err != nil {
				t.Fatalf("seed source %s: %v", src.Kind, err)
			}
		}
	})
}

// switchSourceRows returns the source rows by kind.
//
// @created-by T010
func switchSourceRows(t *testing.T, dataDir string) map[string]store.Source {
	t.Helper()
	rows := map[string]store.Source{}
	withSwitchStore(t, dataDir, store.ReadOnly, func(st *store.Store) {
		srcs, err := st.ListSources(t.Context())
		if err != nil {
			t.Fatalf("list sources: %v", err)
		}
		for _, s := range srcs {
			rows[s.Kind] = s
		}
	})
	return rows
}

// switchLastRuns returns the last sync run of each source that has one.
//
// @created-by T010
func switchLastRuns(t *testing.T, dataDir string) map[int64]store.SyncRun {
	t.Helper()
	var runs map[int64]store.SyncRun
	withSwitchStore(t, dataDir, store.ReadOnly, func(st *store.Store) {
		var err error
		if runs, err = st.LastSyncRuns(t.Context()); err != nil {
			t.Fatalf("last sync runs: %v", err)
		}
	})
	return runs
}

// switchItemExists tells whether the source of the kind holds the item. A store
// error other than "not found" fails the test.
//
// @created-by T010
func switchItemExists(t *testing.T, dataDir, kind, externalID string) bool {
	t.Helper()
	src, ok := switchSourceRows(t, dataDir)[kind]
	if !ok {
		return false
	}
	found := false
	withSwitchStore(t, dataDir, store.ReadOnly, func(st *store.Store) {
		_, err := st.GetItemByExternalID(t.Context(), src.ID, externalID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("get item: %v", err)
		}
		found = err == nil
	})
	return found
}

// TestSwitchHelpersSmoke proves that the helpers drive the real path with no
// [collectors] table: config file, daemon, both default sources and, with the
// API on, GET /status.
//
// @created-by T001
// @spec FR-001
func TestSwitchHelpersSmoke(t *testing.T) {
	for _, tc := range []struct {
		name  string
		apiOn bool
	}{
		{"API off", false},
		{"API on", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSwitchEnv(t)
			e.writeConfig(t, "", tc.apiOn)
			answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
			if err != nil {
				t.Fatalf("read answer: %v", err)
			}
			r := e.start(t, answerProvider{text: string(answer)})

			ctx := t.Context()
			r.syncUntil(t, "the sync of both agent sessions", func() bool {
				_, codexStored := codexItemStored(ctx, e.cfg.DataDir, codexWiringSession)
				return codexStored && switchClaudeStored(ctx, e.cfg.DataDir)
			})

			if _, has := runJSONFields(t, e.cfg.DataDir)["api_addr"]; has != tc.apiOn {
				t.Errorf("run.json has api_addr = %v, want %v", has, tc.apiOn)
			}
			if tc.apiOn {
				ep, err := apiclient.Discover(apiclient.DiscoverOptions{
					ConfigPath: e.cfg.ConfigPath, DataDir: e.cfg.DataDir,
					Getenv: func(string) string { return "" },
				})
				if err != nil {
					t.Fatalf("Discover: %v", err)
				}
				if _, err := apiclient.New(ep).Status(ctx); err != nil {
					t.Fatalf("Status: %v", err)
				}
			}
			if code := r.stop(t); code != ExitOK {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
			}
		})
	}
}
