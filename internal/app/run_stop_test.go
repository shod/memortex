package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
)

// runStopResult is what one daemon run of runStopDaemon leaves behind.
//
// @created-by T003
type runStopResult struct {
	code     int
	dataDir  string
	exits    chan int
	records  []map[string]any
	dumpPath string
}

// runStopDaemon runs the daemon in a new data folder, stops it as soon as it is
// ready and waits for the end of the run. The stop watchdog gets a fake exit
// that only records the code, so it never ends the test process.
//
// @created-by T003
func runStopDaemon(t *testing.T, slowStop, limit time.Duration) runStopResult {
	t.Helper()
	// A short name: a long t.TempDir() path looks like a secret to pkg/redact.
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	exits := make(chan int, 1)
	hooks := &runHooks{
		registry:      scheduler.NewRegistry(),
		claudeCommand: filepath.Join(dir, "no-claude"),
		slowStop:      slowStop,
		stopLimit:     limit,
		exit:          func(code int) { exits <- code },
		afterReady:    func(*slog.Logger) { cancel(errStopSignal) },
	}
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runDaemonWith(ctx, config.Config{DataDir: dir, LogLevel: "info"}, &stderr, hooks)
	}()

	res := runStopResult{
		dataDir:  dir,
		exits:    exits,
		dumpPath: filepath.Join(filepath.Dir(config.LogPath(dir)), "memortex-stop-dump.txt"),
	}
	select {
	case res.code = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("daemon did not stop within 30s")
	}
	res.records = logRecords(t, config.LogPath(dir))
	return res
}

// stopSteps returns the step names of the "stop step" records, in log order.
//
// @created-by T003
func stopSteps(records []map[string]any) []string {
	var steps []string
	for _, rec := range records {
		if rec["msg"] == "stop step" {
			step, _ := rec["step"].(string)
			steps = append(steps, step)
		}
	}
	return steps
}

// TestRunStopLogsSteps checks that a normal stop logs one "stop step" line
// before each step, ends with code 0 and leaves the watchdog silent.
//
// @created-by T003
func TestRunStopLogsSteps(t *testing.T) {
	res := runStopDaemon(t, 0, 0)

	if res.code != ExitOK {
		t.Errorf("exit code = %d, want %d", res.code, ExitOK)
	}
	want := []string{"api", "watchers", "lifecycle", "run_info"}
	if got := stopSteps(res.records); !slices.Equal(got, want) {
		t.Errorf("stop steps = %v, want %v", got, want)
	}
	select {
	case code := <-res.exits:
		t.Errorf("watchdog called exit(%d) on a stop in time", code)
	default:
	}
	if _, err := os.Stat(res.dumpPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dump file exists after a stop in time (err = %v)", err)
	}
}

// TestRunStopLimitEndsProcess checks that a stop that takes longer than the
// limit calls exit with code 1, logs the error line and writes the dump. It
// fails when the stop sequence does not start the watchdog.
//
// @created-by T003
func TestRunStopLimitEndsProcess(t *testing.T) {
	res := runStopDaemon(t, 2*time.Second, 100*time.Millisecond)

	if res.code != ExitFailure {
		t.Errorf("exit code of the run = %d, want %d", res.code, ExitFailure)
	}
	select {
	case code := <-res.exits:
		if code != ExitFailure {
			t.Errorf("exit code of the watchdog = %d, want %d", code, ExitFailure)
		}
	default:
		t.Fatal("watchdog did not call exit although the stop passed the limit")
	}
	if !slices.ContainsFunc(res.records, func(rec map[string]any) bool {
		return rec["msg"] == "stop did not end in time, exiting"
	}) {
		t.Error("log has no \"stop did not end in time, exiting\" record")
	}
	info, err := os.Stat(res.dumpPath)
	if err != nil {
		t.Fatalf("dump file: %v", err)
	}
	if info.Size() == 0 {
		t.Error("dump file is empty")
	}
}

// TestStopGuardLimit checks the limit that a run gives to the watchdog: it
// comes from shutdown_timeout, and the test-only override replaces it.
//
// @created-by T003
func TestStopGuardLimit(t *testing.T) {
	cases := []struct {
		name                            string
		shutdownTimeout, override, want time.Duration
	}{
		{"default shutdown_timeout", 10 * time.Second, 0, 45 * time.Second},
		{"short shutdown_timeout", 2 * time.Second, 0, 21 * time.Second},
		{"override", 10 * time.Second, time.Millisecond, time.Millisecond},
	}
	for _, tc := range cases {
		cfg := config.Config{ShutdownTimeout: tc.shutdownTimeout}
		if got := stopGuardLimit(cfg, tc.override); got != tc.want {
			t.Errorf("%s: stopGuardLimit = %s, want %s", tc.name, got, tc.want)
		}
	}
}

// openPendingRequest sends the head of a PATCH /settings request without its
// body and waits for "100 Continue": the handler then reads the body, so the
// request stays active. The caller closes the connection.
//
// @created-by T003
func openPendingRequest(ctx context.Context, cfg config.Config) (net.Conn, error) {
	token, err := os.ReadFile(config.TokenPath(cfg.ConfigPath))
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.APIPort))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	err = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err == nil {
		_, err = fmt.Fprintf(conn, "PATCH /settings HTTP/1.1\r\nHost: %s\r\n"+
			"Authorization: Bearer %s\r\nContent-Type: application/json\r\n"+
			"Content-Length: 2\r\nExpect: 100-continue\r\n\r\n", addr, strings.TrimSpace(string(token)))
	}
	var status string
	if err == nil {
		status, err = bufio.NewReader(conn).ReadString('\n')
	}
	if err == nil && !strings.Contains(status, "100 Continue") {
		err = fmt.Errorf("answer = %q, want 100 Continue", status)
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// TestRunStopLimitNamesStep checks that the error line of the watchdog names
// the step that blocks. A pending API request keeps the "api" step busy for
// shutdown_timeout, which is longer than the limit.
//
// @created-by T003
func TestRunStopLimitNamesStep(t *testing.T) {
	// A short name: a long t.TempDir() path looks like a secret to pkg/redact.
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	cfg := config.Config{
		ConfigPath:      filepath.Join(dir, "config.toml"),
		DataDir:         filepath.Join(dir, "data"),
		LogLevel:        "info",
		ShutdownTimeout: 2 * time.Second,
		APIPort:         loopbackPort(t),
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	exits := make(chan int, 1)
	var conn net.Conn
	hooks := &runHooks{
		registry:      scheduler.NewRegistry(),
		claudeCommand: filepath.Join(dir, "no-claude"),
		stopLimit:     200 * time.Millisecond,
		exit:          func(code int) { exits <- code },
		afterReady: func(*slog.Logger) {
			c, err := openPendingRequest(ctx, cfg)
			if err != nil {
				t.Errorf("open a pending request: %v", err)
			}
			conn = c
			cancel(errStopSignal)
		},
	}
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, cfg, &stderr, hooks) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("daemon did not stop within 30s")
	}
	if conn != nil {
		_ = conn.Close()
	}

	select {
	case <-exits:
	default:
		t.Fatal("watchdog did not call exit although the stop passed the limit")
	}
	lines := timeoutRecords(logRecords(t, config.LogPath(cfg.DataDir)))
	if len(lines) != 1 {
		t.Fatalf("%q records = %d, want 1", stopTimeoutMsg, len(lines))
	}
	if lines[0]["step"] != "api" {
		t.Errorf("step = %v, want api", lines[0]["step"])
	}
}
