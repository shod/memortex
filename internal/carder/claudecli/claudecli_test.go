package claudecli

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
)

// @created-by T024
// @spec FR-014 FR-015 FR-017 FR-013a

var (
	buildOnce sync.Once
	fakeBin   string
	buildErr  error
)

// fakeCommand builds testdata/fakeclaude once and returns the binary path.
func fakeCommand(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fakeclaude")
		if err != nil {
			buildErr = err
			return
		}
		name := "fakeclaude"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		fakeBin = filepath.Join(dir, name)
		out, err := exec.CommandContext(context.Background(), "go", "build", "-o", fakeBin, "./testdata/fakeclaude").CombinedOutput()
		if err != nil {
			buildErr = errors.New(string(out) + err.Error())
		}
	})
	if buildErr != nil {
		t.Fatalf("build fake command: %v", buildErr)
	}
	return fakeBin
}

// helperEnv turns the test binary into the command of the process tree test.
//
// @created-by T011
const helperEnv = "CLAUDECLI_TEST_HELPER"

// runTreeHelper is the command of the process tree test. "spawn" starts a child
// and waits; "listen" is that child. The child listens on a local port, so the
// test can see on each OS whether it still runs.
//
// @created-by T011
func runTreeHelper(mode, recordDir string) {
	if mode == "spawn" {
		child := exec.CommandContext(context.Background(), os.Args[0])
		child.Env = append(os.Environ(), helperEnv+"=listen")
		child.Dir = os.TempDir()
		if err := child.Start(); err != nil {
			os.Exit(1)
		}
		time.Sleep(30 * time.Second)
		return
	}
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	tmp := filepath.Join(recordDir, "child.tmp")
	_ = os.WriteFile(tmp, []byte(l.Addr().String()+" "+strconv.Itoa(os.Getpid())), 0o600)
	_ = os.Rename(tmp, filepath.Join(recordDir, "child.addr"))
	time.Sleep(30 * time.Second)
}

// wantChildStopped fails when the child of the "spawn" helper still listens.
//
// @created-by T011
func wantChildStopped(t *testing.T, recordDir string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(recordDir, "child.addr"))
	if err != nil {
		t.Fatalf("the child did not start before the timeout: %v", err)
	}
	addr, pidText, _ := strings.Cut(string(raw), " ")
	pid, err := strconv.Atoi(pidText)
	if err != nil {
		t.Fatal(err)
	}
	// A child that is left over must not outlive the test: on Windows it locks
	// the test binary.
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		if child, err := os.FindProcess(pid); err == nil {
			_ = child.Kill()
			_, _ = child.Wait()
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", addr)
		if err != nil {
			return
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("the child process still runs after the timeout")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnv); mode != "" {
		runTreeHelper(mode, os.Getenv("FAKECLAUDE_RECORD"))
		os.Exit(0)
	}
	code := m.Run()
	if fakeBin != "" {
		_ = os.RemoveAll(filepath.Dir(fakeBin))
	}
	os.Exit(code)
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type run struct {
	p   *Provider
	rec string
}

// setup makes a provider over the fake command that prints the fixture.
func setup(t *testing.T, out string) run {
	t.Helper()
	rec := t.TempDir()
	work := filepath.Join(t.TempDir(), "llm work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKECLAUDE_OUT", fixture(t, out))
	t.Setenv("FAKECLAUDE_RECORD", rec)
	t.Setenv("FAKECLAUDE_SLEEP", "")
	t.Setenv("FAKECLAUDE_EXIT", "")
	return run{p: New(fakeCommand(t), work), rec: rec}
}

func request() carder.Request {
	return carder.Request{
		System:  "system prompt with spaces",
		Input:   "<meta>m</meta><content>hello</content>",
		Schema:  []byte(`{"type":"object"}`),
		Model:   "haiku",
		Timeout: 10 * time.Second,
	}
}

func TestName(t *testing.T) {
	if got := New("claude", t.TempDir()).Name(); got != "claude-cli" {
		t.Errorf("Name() = %q, want claude-cli", got)
	}
}

func TestReadyMissingCommand(t *testing.T) {
	p := New(filepath.Join(t.TempDir(), "no-such-claude"), t.TempDir())
	if err := p.Ready(context.Background()); !errors.Is(err, carder.ErrNotReady) {
		t.Fatalf("Ready() = %v, want ErrNotReady", err)
	}
}

func TestReadyFound(t *testing.T) {
	p := New(fakeCommand(t), t.TempDir())
	if err := p.Ready(context.Background()); err != nil {
		t.Fatalf("Ready() = %v, want nil", err)
	}
}

func TestCallArgsStdinAndWorkDir(t *testing.T) {
	r := setup(t, "success.json")
	req := request()
	if _, err := r.p.Call(context.Background(), req); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(r.rec, "args.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"-p", "--output-format", "json", "--model", req.Model,
		"--system-prompt", req.System, "--json-schema", string(req.Schema),
		"--tools", "", "--no-session-persistence", "--setting-sources", "",
		"--strict-mcp-config", "--disable-slash-commands",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args = %q\nwant   %q", got, want)
	}
	stdin, _ := os.ReadFile(filepath.Join(r.rec, "stdin.txt"))
	if string(stdin) != req.Input {
		t.Errorf("stdin = %q, want %q", stdin, req.Input)
	}
	cwd, _ := os.ReadFile(filepath.Join(r.rec, "cwd.txt"))
	gotDir, _ := filepath.EvalSymlinks(string(cwd))
	wantDir, _ := filepath.EvalSymlinks(r.p.workDir)
	if gotDir != wantDir || !strings.Contains(gotDir, "llm work") {
		t.Errorf("working folder = %q, want %q", gotDir, wantDir)
	}
}

// TestBuildArgsDropsSchemaDialect checks that the --json-schema value has no
// "$schema" key. Claude Code 2.1 rejects the 2020-12 meta-schema URL with
// "no schema with key or ref", so every call failed before the model ran.
//
// @spec FR-014
func TestBuildArgsDropsSchemaDialect(t *testing.T) {
	req := request()
	req.Schema = carder.CardSchema
	args := buildArgs(req)

	var value string
	for i, a := range args {
		if a == "--json-schema" && i+1 < len(args) {
			value = args[i+1]
		}
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(value), &got); err != nil {
		t.Fatalf("--json-schema value is not JSON: %v", err)
	}
	if _, ok := got["$schema"]; ok {
		t.Errorf("--json-schema value has a $schema key: %s", value)
	}
	if got["type"] != "object" || got["$defs"] == nil {
		t.Errorf("--json-schema value lost the schema body: %s", value)
	}
}

func TestCallStructuredOutput(t *testing.T) {
	r := setup(t, "success.json")
	resp, err := r.p.Call(context.Background(), request())
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	var obj map[string]string
	if err := json.Unmarshal([]byte(resp.Text), &obj); err != nil || obj["title"] != "Fix the parser" {
		t.Errorf("Text = %q (err %v), want the structured_output object", resp.Text, err)
	}
	if !resp.CostReported || resp.CostUSD != 0.0123 {
		t.Errorf("cost = %v reported=%v, want 0.0123 true", resp.CostUSD, resp.CostReported)
	}
	if resp.TokensIn != 200 || resp.TokensOut != 45 {
		t.Errorf("tokens = %d/%d, want 200/45", resp.TokensIn, resp.TokensOut)
	}
	if resp.Model != "claude-haiku-5-5" {
		t.Errorf("Model = %q, want claude-haiku-5-5", resp.Model)
	}
}

func TestCallResultOnly(t *testing.T) {
	r := setup(t, "result_only.json")
	resp, err := r.p.Call(context.Background(), request())
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if resp.Text != `{"title":"Plain result"}` {
		t.Errorf("Text = %q, want the result string", resp.Text)
	}
	if resp.TokensIn != 10 || resp.TokensOut != 5 || !resp.CostReported {
		t.Errorf("response = %+v", resp)
	}
}

func TestCallUsageLimitWithTime(t *testing.T) {
	r := setup(t, "usage_limit.json")
	_, err := r.p.Call(context.Background(), request())
	var le *carder.LimitError
	if !errors.As(err, &le) {
		t.Fatalf("Call() error = %v, want *LimitError", err)
	}
	if want := time.Unix(1893456000, 0); !le.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v", le.RetryAt, want)
	}
}

func TestCallUsageLimitNoTime(t *testing.T) {
	r := setup(t, "usage_limit_no_time.json")
	before := time.Now()
	_, err := r.p.Call(context.Background(), request())
	after := time.Now()
	var le *carder.LimitError
	if !errors.As(err, &le) {
		t.Fatalf("Call() error = %v, want *LimitError", err)
	}
	if le.RetryAt.Before(before.Add(time.Hour)) || le.RetryAt.After(after.Add(time.Hour)) {
		t.Errorf("RetryAt = %v, want now+1h (%v..%v)", le.RetryAt, before.Add(time.Hour), after.Add(time.Hour))
	}
}

func wantKind(t *testing.T, err error, kind string) {
	t.Helper()
	var ce *carder.CallError
	if !errors.As(err, &ce) {
		t.Fatalf("error = %v, want *CallError", err)
	}
	if ce.Kind != kind {
		t.Errorf("Kind = %q, want %q", ce.Kind, kind)
	}
}

func TestCallProviderError(t *testing.T) {
	r := setup(t, "error.json")
	_, err := r.p.Call(context.Background(), request())
	wantKind(t, err, "provider")
}

func TestCallExitWithoutJSON(t *testing.T) {
	r := setup(t, "broken.txt")
	t.Setenv("FAKECLAUDE_EXIT", "3")
	_, err := r.p.Call(context.Background(), request())
	wantKind(t, err, "exit")
}

func TestCallBrokenOutputIsCallError(t *testing.T) {
	r := setup(t, "broken.txt")
	_, err := r.p.Call(context.Background(), request())
	var ce *carder.CallError
	if !errors.As(err, &ce) {
		t.Fatalf("error = %v, want *CallError (never a crash)", err)
	}
}

func TestCallTimeoutKillsProcess(t *testing.T) {
	r := setup(t, "success.json")
	t.Setenv("FAKECLAUDE_SLEEP", "30s")
	req := request()
	req.Timeout = 300 * time.Millisecond
	start := time.Now()
	_, err := r.p.Call(context.Background(), req)
	wantKind(t, err, "timeout")
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("Call took %v, the process was not killed", d)
	}
}

func TestCallCanceled(t *testing.T) {
	r := setup(t, "success.json")
	t.Setenv("FAKECLAUDE_SLEEP", "30s")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	_, err := r.p.Call(ctx, request())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

// The timeout stops the whole process tree, not only the command.
func TestCallTimeoutStopsChildProcess(t *testing.T) {
	r := setup(t, "success.json")
	t.Setenv(helperEnv, "spawn")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r.p.command = self
	req := request()
	req.Timeout = 3 * time.Second
	_, err = r.p.Call(context.Background(), req)
	wantKind(t, err, "timeout")
	wantChildStopped(t, r.rec)
}
