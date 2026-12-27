package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// newLoggerCfg returns a config for the logger tests.
func newLoggerCfg(dataDir string) config.Config {
	return config.Config{DataDir: dataDir, LogLevel: "info", LogMaxSizeMB: 1, LogMaxFiles: 2}
}

// TestNewLoggerRunMode checks that run mode writes JSON to the file and writes
// nothing to a stderr that is not a terminal.
//
// @created-by T047
// @spec FR-023
func TestNewLoggerRunMode(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	logger, closeLog, err := newLogger(newLoggerCfg(dir), &stderr, logModeRun)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	logger.Info("hello")
	if err := closeLog(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, _ := os.ReadFile(config.LogPath(dir))
	if !strings.Contains(string(data), `"msg":"hello"`) {
		t.Errorf("log file = %q, want a JSON hello record", data)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty (not a terminal)", stderr.String())
	}
}

// TestNewLoggerRunModeTerminal checks that run mode adds a text handler when
// stderr is a terminal.
//
// @created-by T047
// @spec FR-023
func TestNewLoggerRunModeTerminal(t *testing.T) {
	old := stderrIsTerminal
	stderrIsTerminal = func(io.Writer) bool { return true }
	defer func() { stderrIsTerminal = old }()
	var stderr bytes.Buffer
	logger, closeLog, err := newLogger(newLoggerCfg(t.TempDir()), &stderr, logModeRun)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	defer func() { _ = closeLog() }()
	logger.Info("hello", "token", "sk-ant-api03-TESTSECRET")
	if !strings.Contains(stderr.String(), "msg=hello") {
		t.Errorf("stderr = %q, want a text hello record", stderr.String())
	}
	if strings.Contains(stderr.String(), "TESTSECRET") {
		t.Errorf("stderr leaks a secret: %q", stderr.String())
	}
}

// TestNewLoggerMCPMode checks that mcp mode logs to stderr only, even when
// stderr is not a terminal, and never opens the daemon log file. newLogger
// never gets stdout; T050 checks that the real mcp command keeps stdout empty.
//
// @created-by T047
// @spec FR-023
// @spec FR-027
func TestNewLoggerMCPMode(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	logger, closeLog, err := newLogger(newLoggerCfg(dir), &stderr, logModeMCP)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	logger.Info("hello", "token", "sk-ant-api03-TESTSECRET")
	if err := closeLog(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !strings.Contains(stderr.String(), "msg=hello") {
		t.Errorf("stderr = %q, want a text hello record", stderr.String())
	}
	if strings.Contains(stderr.String(), "TESTSECRET") {
		t.Errorf("stderr leaks a secret: %q", stderr.String())
	}
	// Only the run daemon owns the log file, so mcp creates no logs folder.
	if _, err := os.Stat(filepath.Dir(config.LogPath(dir))); !os.IsNotExist(err) {
		t.Errorf("mcp mode touched the logs folder (stat err %v), want no log file", err)
	}
}

// TestNewLoggerZeroRotationSettings checks that a hand-built Config with zero
// rotation settings falls back to the config defaults and still logs to the
// file.
//
// @spec FR-024
func TestNewLoggerZeroRotationSettings(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, LogLevel: "info"}
	logger, closeLog, err := newLogger(cfg, io.Discard, logModeRun)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	logger.Info("hello")
	if err := closeLog(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, _ := os.ReadFile(config.LogPath(dir))
	if !strings.Contains(string(data), `"msg":"hello"`) {
		t.Errorf("log file = %q, want a JSON hello record", data)
	}
}

// TestNewLoggerBadLevel checks that an unknown level is an error.
//
// @created-by T047
// @spec FR-023
func TestNewLoggerBadLevel(t *testing.T) {
	cfg := newLoggerCfg(t.TempDir())
	cfg.LogLevel = "loud"
	if _, _, err := newLogger(cfg, io.Discard, logModeRun); err == nil {
		t.Error("newLogger with level loud: want an error")
	}
}

// TestNewLoggerLogFolderBlocked checks that a regular file named logs gives one
// warning and stderr-only logging, not a failure.
//
// @created-by T047
// @spec FR-027
func TestNewLoggerLogFolderBlocked(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "logs"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	logger, closeLog, err := newLogger(newLoggerCfg(dir), &stderr, logModeRun)
	if err != nil {
		t.Fatalf("newLogger: %v", err)
	}
	defer func() { _ = closeLog() }()
	logger.Info("hello")
	if n := strings.Count(stderr.String(), "log file disabled"); n != 1 {
		t.Errorf("warning count = %d, want 1; stderr = %q", n, stderr.String())
	}
	if !strings.Contains(stderr.String(), "msg=hello") {
		t.Errorf("stderr = %q, want the record on stderr", stderr.String())
	}
}

// TestRunDaemonLogFolderBlocked checks that the daemon still reaches ready and
// exits 0 when the logs folder cannot be created.
//
// @created-by T047
// @spec FR-027
func TestRunDaemonLogFolderBlocked(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "logs"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hooks := &runHooks{afterReady: func(*slog.Logger) { cancel() }}
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, newLoggerCfg(dir), &stderr, hooks) }()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Fatalf("exit = %d, want %d; stderr = %q", code, ExitOK, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}
	if n := strings.Count(stderr.String(), "log file disabled"); n != 1 {
		t.Errorf("warning count = %d, want 1; stderr = %q", n, stderr.String())
	}
	if !strings.Contains(stderr.String(), "msg=ready") {
		t.Errorf("stderr = %q, want the ready record", stderr.String())
	}
}
