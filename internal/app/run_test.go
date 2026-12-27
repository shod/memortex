package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
)

// logRecords parses the JSON lines of the daemon log.
//
// @created-by T020
func logRecords(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q: %v", line, err)
		}
		out = append(out, rec)
	}
	return out
}

// TestRunDaemonLifecycle checks the folder, store and run.json handling and the
// ready and stopped log lines of a run that is cancelled after ready.
//
// @created-by T020
// @spec FR-003
// @spec FR-012
func TestRunDaemonLifecycle(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "new data", "dir")
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	runPath := config.RunInfoPath(dataDir)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemon(ctx, cfg, &stderr) }()

	// run.json is written right after the lock, before the store opens, so
	// wait for the "ready" log line before checking the files.
	readyWait := perfslack.Scale(5 * time.Second)
	deadline := time.Now().Add(readyWait)
	for {
		data, _ := os.ReadFile(config.LogPath(dataDir))
		if strings.Contains(string(data), `"msg":"ready"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ready log line did not appear within %v", readyWait)
		}
		time.Sleep(10 * time.Millisecond)
	}
	ri, err := ReadRunInfo(runPath)
	if err != nil {
		t.Fatalf("read run.json after ready: %v", err)
	}
	if ri.PID != os.Getpid() || ri.DataDir != dataDir {
		t.Errorf("run.json = %+v, want pid %d and data dir %s", ri, os.Getpid(), dataDir)
	}
	for _, p := range []string{config.StorePath(dataDir), config.LogPath(dataDir)} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runDaemon did not return after cancel")
	}

	if _, err := os.Stat(runPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("run.json still exists after stop: %v", err)
	}
	var msgs []string
	var stopped map[string]any
	for _, rec := range logRecords(t, config.LogPath(dataDir)) {
		msg, _ := rec["msg"].(string)
		msgs = append(msgs, msg)
		if msg == "stopped" {
			stopped = rec
		}
	}
	readyAt, stoppedAt := indexOf(msgs, "ready"), indexOf(msgs, "stopped")
	if readyAt < 0 || stoppedAt < readyAt {
		t.Errorf("log messages = %v, want ready before stopped", msgs)
	}
	if stopped["reason"] != "context" {
		t.Errorf("stopped reason = %v, want context", stopped["reason"])
	}
}

// indexOf returns the index of want in s, or -1.
//
// @created-by T020
func indexOf(s []string, want string) int {
	for i, v := range s {
		if v == want {
			return i
		}
	}
	return -1
}

// TestRunDaemonCannotCreateDataDir checks that a data folder under a regular
// file gives exit 1 and a stderr message that names the path.
//
// @created-by T020
// @spec FR-003
func TestRunDaemonCannotCreateDataDir(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(blocker, "data")

	var stderr bytes.Buffer
	code := runDaemon(context.Background(), config.Config{DataDir: dataDir, LogLevel: "info"}, &stderr)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stderr.String(), dataDir) {
		t.Errorf("stderr = %q, want it to name %q", stderr.String(), dataDir)
	}
}

// configRun is a daemon run started from a configuration file by
// startConfigRun.
//
// @created-by T043
type configRun struct {
	cfgPath string
	dataDir string
	before  os.FileInfo
	logger  *slog.Logger
	cancel  context.CancelFunc
	done    chan int
	stderr  *bytes.Buffer
}

// startConfigRun writes content to a new configuration file, resolves the
// configuration from it, starts runDaemonWith and waits for the afterReady
// hook, which hands over the real daemon logger.
//
// @created-by T043
func startConfigRun(t *testing.T, content []byte, wantLevel string) *configRun {
	t.Helper()
	root := t.TempDir()
	r := &configRun{
		cfgPath: filepath.Join(root, "config.toml"),
		dataDir: filepath.Join(root, "data"),
		done:    make(chan int, 1),
		stderr:  &bytes.Buffer{},
	}
	if err := os.WriteFile(r.cfgPath, content, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.Resolve(
		config.Overrides{ConfigPath: r.cfgPath, DataDir: r.dataDir},
		func(string) string { return "" }, runtime.GOOS, root)
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	if cfg.LogLevel != wantLevel {
		t.Fatalf("resolved log level = %q, want %s", cfg.LogLevel, wantLevel)
	}
	if r.before, err = os.Stat(r.cfgPath); err != nil {
		t.Fatalf("stat config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	t.Cleanup(cancel)
	ready := make(chan *slog.Logger, 1)
	hooks := &runHooks{
		tick:       20 * time.Millisecond,
		afterReady: func(l *slog.Logger) { ready <- l },
	}
	go func() { r.done <- runDaemonWith(ctx, cfg, r.stderr, hooks) }()

	select {
	case r.logger = <-ready:
	case code := <-r.done:
		t.Fatalf("runDaemon returned %d before ready\nstderr: %s", code, r.stderr.String())
	case <-time.After(5 * time.Second):
		t.Fatal("afterReady hook was not called within 5s")
	}
	return r
}

// stop cancels the run and checks that it ends with code 0.
//
// @created-by T043
func (r *configRun) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	select {
	case code := <-r.done:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want 0\nstderr: %s", code, r.stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runDaemon did not return after cancel")
	}
}

// debugProbe is the message the tests log at debug level through the daemon
// logger.
//
// @created-by T043
const debugProbe = "debug probe"

// hasDebugProbe reports whether the log of dataDir has the debug probe record.
//
// @created-by T043
func hasDebugProbe(t *testing.T, dataDir string) bool {
	t.Helper()
	for _, rec := range logRecords(t, config.LogPath(dataDir)) {
		if rec["msg"] == debugProbe {
			return true
		}
	}
	return false
}

// TestRunDaemonIgnoresConfigFileChanges checks that the configuration file is
// read once, before the daemon starts, and is never written by the daemon. The
// test rewrites the file while the daemon runs, with another log level and an
// unknown key (an error if the file were read again). The daemon keeps its
// level, stops cleanly with code 0 and leaves the file as the test wrote it.
// The running level is observed through the real daemon logger (afterReady
// hook): a debug probe logged after the edit must not reach the log. A control
// run that starts with log_level = "debug" proves that the probe is visible
// when the level allows it. The test sits here and not in lifecycle_test.go
// because the running configuration is observed through runDaemon.
//
// @created-by T043
// @spec FR-011
func TestRunDaemonIgnoresConfigFileChanges(t *testing.T) {
	t.Run("edit while running", func(t *testing.T) {
		r := startConfigRun(t, []byte("log_level = \"info\"\n"), "info")

		// The daemon did not touch the file during start-up.
		afterStart, err := os.Stat(r.cfgPath)
		if err != nil {
			t.Fatalf("stat config after start: %v", err)
		}
		if !afterStart.ModTime().Equal(r.before.ModTime()) || afterStart.Size() != r.before.Size() {
			t.Errorf("config file changed during start: %v/%d -> %v/%d",
				r.before.ModTime(), r.before.Size(), afterStart.ModTime(), afterStart.Size())
		}

		// Save the file while the daemon runs, then probe the running level.
		edited := []byte("log_level = \"debug\"\nunknown_key = 1\n")
		if err := os.WriteFile(r.cfgPath, edited, 0o600); err != nil {
			t.Fatalf("rewrite config: %v", err)
		}
		if r.logger.Enabled(context.Background(), slog.LevelDebug) {
			t.Error("daemon logger has debug enabled after the file edit, the level changed at run time")
		}
		r.logger.Debug(debugProbe)

		r.stop(t)

		if strings.Contains(r.stderr.String(), "config error") {
			t.Errorf("stderr has a config error: %s", r.stderr.String())
		}
		for _, rec := range logRecords(t, config.LogPath(r.dataDir)) {
			if rec["level"] == "DEBUG" {
				t.Errorf("debug record in the log, the level changed at run time: %v", rec)
			}
			if msg, _ := rec["msg"].(string); strings.Contains(msg, "config error") {
				t.Errorf("config error in the log: %v", rec)
			}
		}
		if hasDebugProbe(t, r.dataDir) {
			t.Errorf("log has the %q record, the level changed at run time", debugProbe)
		}
		got, err := os.ReadFile(r.cfgPath)
		if err != nil {
			t.Fatalf("read config after stop: %v", err)
		}
		if !bytes.Equal(got, edited) {
			t.Errorf("config file after stop = %q, want the test edit %q", got, edited)
		}
	})

	t.Run("debug from start control", func(t *testing.T) {
		r := startConfigRun(t, []byte("log_level = \"debug\"\n"), "debug")
		if !r.logger.Enabled(context.Background(), slog.LevelDebug) {
			t.Error("daemon logger has debug disabled, want enabled for log_level = debug")
		}
		r.logger.Debug(debugProbe)
		r.stop(t)
		if !hasDebugProbe(t, r.dataDir) {
			t.Errorf("log has no %q record, the probe cannot be observed", debugProbe)
		}
	})
}
