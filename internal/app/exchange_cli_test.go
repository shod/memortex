package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/pkg/apiproto"
)

// exchangeCLIResult is the sample answer of the contract.
func exchangeCLIResult() apiproto.ExchangeResult {
	return apiproto.ExchangeResult{
		Export:     apiproto.ExchangeExport{Written: 3, Updated: 1, Removed: 0, Tombstones: 1},
		Import:     apiproto.ExchangeImport{Imported: 50, Updated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1},
		DurationMS: 1800,
		Warnings: []apiproto.ExchangeWarning{{
			Folder: "cloudpc--01J000000000000000000000C9", Path: "cards/p/01J000000000000000000000CA.md",
			Kind: "partial", Message: "partial file, will retry",
		}},
	}
}

// exchangeCLIConfig returns a config with a data folder, a config path and a
// sync folder.
func exchangeCLIConfig(t *testing.T, syncDir string) config.Config {
	t.Helper()
	root := t.TempDir()
	cfg := config.Config{
		DataDir:    filepath.Join(root, "data"),
		ConfigPath: filepath.Join(root, "cfg", "config.toml"),
		SyncDir:    syncDir,
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cfg.ConfigPath), 0o700); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// fakeExchangeDaemon serves POST /exchange and writes run.json and the token,
// so that apiclient.Discover finds it. It counts the calls.
func fakeExchangeDaemon(t *testing.T, cfg config.Config, status int, body any) *atomic.Int64 {
	t.Helper()
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/exchange" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	ri, err := json.Marshal(RunInfo{
		PID: 4242, StartedAt: time.Now(), Version: "t", DataDir: cfg.DataDir,
		APIAddr: strings.TrimPrefix(srv.URL, "http://"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.RunInfoPath(cfg.DataDir), ri, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.TokenPath(cfg.ConfigPath), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &calls
}

// runExchangeCLI runs exchangeCommand with the contract flags.
func runExchangeCLI(t *testing.T, cfg config.Config, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	fs := flag.NewFlagSet("exchange", flag.ContinueOnError)
	fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	done := make(chan int, 1)
	go func() { done <- exchangeCommand(context.Background(), env, fs.Args()) }()
	select {
	case code = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("exchangeCommand did not return within 10s")
	}
	return code, out.String(), errOut.String()
}

// stubExchangeLocal replaces the in-process run and the lock wait for one test.
// The tests that use it must not run in parallel.
func stubExchangeLocal(t *testing.T, wait time.Duration, fn func(context.Context, cmdEnv) (apiproto.ExchangeResult, error)) {
	t.Helper()
	oldRun, oldWait := exchangeLocal, exchangeLockWait
	exchangeLocal, exchangeLockWait = fn, wait
	t.Cleanup(func() { exchangeLocal, exchangeLockWait = oldRun, oldWait })
}

// TestExchangeCommandTextOutput checks the three text lines and the warning
// line with a running (fake) daemon. The result has failed 1, so the exit code
// is 1 (the lines are checked first).
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandTextOutput(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	calls := fakeExchangeDaemon(t, cfg, http.StatusOK, exchangeCLIResult())
	code, stdout, stderr := runExchangeCLI(t, cfg)
	want := "exchange: export written 3, updated 1, removed 0, tombstones 1, filtered 0\n" +
		"exchange: import imported 50, updated 2, deleted 1, unchanged 940, skipped 4, failed 1\n" +
		"exchange: duration 1.8s\n" +
		"warning: cloudpc--01J000000000000000000000C9/cards/p/01J000000000000000000000CA.md: partial file, will retry\n"
	if stdout != want {
		t.Errorf("stdout =\n%q\nwant\n%q", stdout, want)
	}
	if calls.Load() != 1 {
		t.Errorf("POST /exchange calls = %d, want 1", calls.Load())
	}
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1 (failed > 0); stderr: %s", code, stderr)
	}
}

// TestExchangeCommandJSONOutput checks that --json prints the body of the API.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandJSONOutput(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	res := exchangeCLIResult()
	res.Import.Failed = 0
	fakeExchangeDaemon(t, cfg, http.StatusOK, res)
	code, stdout, stderr := runExchangeCLI(t, cfg, "--json")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, stderr)
	}
	var got apiproto.ExchangeResult
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	if got.Export != res.Export || got.Import != res.Import || got.DurationMS != 1800 ||
		len(got.Warnings) != 1 || got.Warnings[0].Kind != "partial" {
		t.Errorf("JSON = %+v, want %+v", got, res)
	}
}

// TestExchangeCommandWarningsDoNotFail checks that a run with warnings and
// failed 0 exits with 0.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandWarningsDoNotFail(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	res := exchangeCLIResult()
	res.Import.Failed = 0
	fakeExchangeDaemon(t, cfg, http.StatusOK, res)
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitOK {
		t.Errorf("exit code = %d, want 0; stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "warning: ") {
		t.Errorf("stdout has no warning line:\n%s", stdout)
	}
}

// TestExchangeCommandOff checks the exit code 2 and the message when sync.dir
// is not set. No daemon is needed to know that.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandOff(t *testing.T) {
	cfg := exchangeCLIConfig(t, "")
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitUsage {
		t.Fatalf("exit code = %d, want 2; stderr: %s", code, stderr)
	}
	want := "exchange is off: set [sync] dir in " + cfg.ConfigPath
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// TestExchangeCommandAPIBusy checks that a busy answer of the daemon gives the
// exit code 1 and no result lines.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandAPIBusy(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	fakeExchangeDaemon(t, cfg, http.StatusConflict,
		apiproto.ErrorBody{Error: apiproto.APIError{Code: "busy", Message: "an exchange run is in progress"}})
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr)
	}
	if strings.Contains(stdout, "exchange: export") {
		t.Errorf("stdout has result lines:\n%s", stdout)
	}
	if strings.TrimSpace(stderr) == "" {
		t.Error("stderr is empty, want a message")
	}
}

// TestExchangeCommandNoDaemonRunsLocally checks that with no daemon the command
// holds the daemon lock while it runs in its own process, prints the result,
// and frees the lock after.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandNoDaemonRunsLocally(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	var calls int
	var lockedDuringRun bool
	stubExchangeLocal(t, time.Second, func(context.Context, cmdEnv) (apiproto.ExchangeResult, error) {
		calls++
		l, err := platform.AcquireLock(config.LockPath(cfg.DataDir))
		lockedDuringRun = err != nil
		if err == nil {
			_ = l.Release()
		}
		res := exchangeCLIResult()
		res.Import.Failed = 0
		return res, nil
	})
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, stderr)
	}
	if calls != 1 {
		t.Errorf("local runs = %d, want 1", calls)
	}
	if !lockedDuringRun {
		t.Error("the daemon lock was free during the local run, want it held")
	}
	if !strings.Contains(stdout, "exchange: export written 3, updated 1, removed 0, tombstones 1, filtered 0\n") {
		t.Errorf("stdout has no export line:\n%s", stdout)
	}
	l, err := platform.AcquireLock(config.LockPath(cfg.DataDir))
	if err != nil {
		t.Fatalf("the daemon lock is still held after the command: %v", err)
	}
	_ = l.Release()
}

// TestExchangeCommandBusyLockExits1 checks that a daemon lock that stays busy
// longer than the wait gives exit code 1 and does not run the exchange.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandBusyLockExits1(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	var calls int
	stubExchangeLocal(t, 300*time.Millisecond, func(context.Context, cmdEnv) (apiproto.ExchangeResult, error) {
		calls++
		return apiproto.ExchangeResult{}, nil
	})
	lock, err := platform.AcquireLock(config.LockPath(cfg.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()

	start := time.Now()
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr)
	}
	if calls != 0 {
		t.Errorf("local runs = %d, want 0", calls)
	}
	if elapsed := time.Since(start); elapsed < 250*time.Millisecond {
		t.Errorf("command returned after %v, want it to wait for the lock", elapsed)
	}
	if stdout != "" || strings.TrimSpace(stderr) == "" {
		t.Errorf("stdout = %q, stderr = %q; want empty stdout and a message", stdout, stderr)
	}
}

// TestExchangeCommandLocalFailedExits1 checks that failed > 0 in the local run
// gives exit code 1 after the lines are printed.
//
// @created-by T055
// @spec FR-020
func TestExchangeCommandLocalFailedExits1(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	stubExchangeLocal(t, time.Second, func(context.Context, cmdEnv) (apiproto.ExchangeResult, error) {
		return exchangeCLIResult(), nil
	})
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want 1; stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "failed 1\n") {
		t.Errorf("stdout has no failed count:\n%s", stdout)
	}
}

// TestExchangeCommandFilteredCount checks the export line with the filtered
// count, in the text and in the JSON output.
//
// @created-by T014
// @spec FR-008
func TestExchangeCommandFilteredCount(t *testing.T) {
	res := exchangeCLIResult()
	res.Export = apiproto.ExchangeExport{Written: 0, Updated: 0, Removed: 12, Tombstones: 0, Filtered: 9}
	res.Import.Failed = 0

	var text bytes.Buffer
	printExchangeResult(&text, res, false)
	wantLine := "exchange: export written 0, updated 0, removed 12, tombstones 0, filtered 9\n"
	if !strings.HasPrefix(text.String(), wantLine) {
		t.Errorf("text output =\n%q\nwant prefix\n%q", text.String(), wantLine)
	}

	var js bytes.Buffer
	printExchangeResult(&js, res, true)
	var raw struct {
		Export map[string]int `json:"export"`
	}
	if err := json.Unmarshal(js.Bytes(), &raw); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, js.String())
	}
	if v, ok := raw.Export["filtered"]; !ok || v != 9 {
		t.Errorf(`export.filtered = %d (present %v), want 9`, v, ok)
	}
}
