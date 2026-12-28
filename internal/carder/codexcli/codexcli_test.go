package codexcli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
)

// @created-by T007
// @modified-by T009
// @spec FR-001 FR-003 FR-004 FR-005 FR-006 FR-007 FR-008 FR-011 FR-014

var (
	buildOnce sync.Once
	fakeBin   string
	buildErr  error
)

// fakeCommand builds testdata/fakecodex once and returns the binary path.
func fakeCommand(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "fakecodex")
		if err != nil {
			buildErr = err
			return
		}
		name := "fakecodex"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		fakeBin = filepath.Join(dir, name)
		out, err := exec.CommandContext(context.Background(), "go", "build", "-o", fakeBin, "./testdata/fakecodex").CombinedOutput()
		if err != nil {
			buildErr = errors.New(string(out) + err.Error())
		}
	})
	if buildErr != nil {
		t.Fatalf("build fake command: %v", buildErr)
	}
	return fakeBin
}

// helperEnv turns the test binary into a command for one test. "linger" answers,
// leaves a child that holds stdout and exits; "hold" is that child.
//
// @created-by T009
const helperEnv = "CODEXCLI_TEST_HELPER"

func runHelper(mode string) {
	if mode == "hold" {
		time.Sleep(30 * time.Second)
		return
	}
	out, err := os.ReadFile(os.Getenv("FAKECODEX_OUT"))
	if err != nil {
		os.Exit(1)
	}
	_, _ = os.Stdout.Write(out)
	child := exec.CommandContext(context.Background(), os.Args[0])
	child.Env = append(os.Environ(), helperEnv+"=hold")
	child.Stdout = os.Stdout
	child.Dir = os.TempDir()
	if err := child.Start(); err != nil {
		os.Exit(1)
	}
	pid := filepath.Join(os.Getenv("FAKECODEX_RECORD"), "child.pid")
	_ = os.WriteFile(pid, []byte(strconv.Itoa(child.Process.Pid)), 0o600)
}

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
		if mode == "spawn" || mode == "listen" {
			runTreeHelper(mode, os.Getenv("FAKECODEX_RECORD"))
		} else {
			runHelper(mode)
		}
		os.Exit(0)
	}
	code := m.Run()
	if fakeBin != "" {
		_ = os.RemoveAll(filepath.Dir(fakeBin))
	}
	os.Exit(code)
}

// shortDir makes a temp folder with a short name, so that a path in a message
// does not look like a secret.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

type run struct {
	p   *Provider
	rec string
}

// setup makes a provider over the fake command that prints the fixture. An
// empty fixture name prints nothing.
func setup(t *testing.T, fixtureName string) run {
	t.Helper()
	rec := shortDir(t)
	work := filepath.Join(shortDir(t), "llm work")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	out := ""
	if fixtureName != "" {
		abs, err := filepath.Abs(filepath.Join("testdata", fixtureName))
		if err != nil {
			t.Fatal(err)
		}
		out = abs
	}
	t.Setenv("FAKECODEX_OUT", out)
	t.Setenv("FAKECODEX_RECORD", rec)
	t.Setenv("FAKECODEX_STDERR", "")
	t.Setenv("FAKECODEX_SLEEP", "")
	t.Setenv("FAKECODEX_EXIT", "")
	t.Setenv("FAKECODEX_REPEAT", "")
	return run{p: New(fakeCommand(t), work), rec: rec}
}

// request is a card call of a default install: the model setting is "haiku".
func request() carder.Request {
	return carder.Request{
		System:  "system prompt with spaces",
		Input:   "<meta>m</meta><content>hello</content>",
		Schema:  carder.CardSchema,
		Model:   "haiku",
		Timeout: 10 * time.Second,
	}
}

// strictCopy returns the strict form of the schema of the request and the path
// of the file that the provider writes it to.
func strictCopy(t *testing.T, r run, req carder.Request) ([]byte, string) {
	t.Helper()
	strict, _, err := strictSchema(req.Schema)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(strict)
	return strict, filepath.Join(r.p.workDir, "codex-schema-"+hex.EncodeToString(sum[:8])+".json")
}

// commandArgs is the argument list of contracts/codex-command.md. An empty model
// or system prompt gives no argument.
func commandArgs(schemaPath, model, system string) []string {
	args := []string{
		"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules",
		"--sandbox", "read-only", "--web-search", "disabled", "--no-read-memories", "--no-subagents",
		"--output-schema", schemaPath,
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	if system != "" {
		args = append(args, system)
	}
	return args
}

func record(t *testing.T, r run, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.rec, name))
	if err != nil {
		t.Fatalf("the fake command did not record %s: %v", name, err)
	}
	return raw
}

func recordedArgs(t *testing.T, r run) []string {
	t.Helper()
	var args []string
	if err := json.Unmarshal(record(t, r, "args.json"), &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func wantNotStarted(t *testing.T, r run) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(r.rec, "args.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the command was started (stat error = %v)", err)
	}
}

func call(t *testing.T, r run, req carder.Request) carder.Response {
	t.Helper()
	resp, err := r.p.Call(context.Background(), req)
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	return resp
}

func wantKind(t *testing.T, err error, kind string) *carder.CallError {
	t.Helper()
	var ce *carder.CallError
	if !errors.As(err, &ce) {
		t.Fatalf("error = %v, want *CallError", err)
	}
	if ce.Kind != kind {
		t.Errorf("Kind = %q, want %q", ce.Kind, kind)
	}
	return ce
}

// fakeSecret is built at run time so that the secrets scanner does not flag
// this file.
func fakeSecret() string {
	return "ghp_" + strings.Repeat("a1B2c3D4e5F6", 3)
}

func TestNewKeepsCommandAndWorkDir(t *testing.T) {
	p := New("codex", "work")
	if p.command != "codex" || p.workDir != "work" {
		t.Errorf("New() = %+v, want command codex and workDir work", p)
	}
}

func TestName(t *testing.T) {
	if got := New("codex", t.TempDir()).Name(); got != "codex-cli" {
		t.Errorf("Name() = %q, want codex-cli", got)
	}
}

func TestReadyMissingCommand(t *testing.T) {
	p := New(filepath.Join(shortDir(t), "no-such-codex"), shortDir(t))
	err := p.Ready(context.Background())
	if !errors.Is(err, carder.ErrNotReady) {
		t.Fatalf("Ready() = %v, want ErrNotReady", err)
	}
	if want := carder.NotReady("codex command not found").Error(); err.Error() != want {
		t.Errorf("Ready() = %q, want %q", err, want)
	}
}

func TestReadyFound(t *testing.T) {
	p := New(fakeCommand(t), shortDir(t))
	if err := p.Ready(context.Background()); err != nil {
		t.Fatalf("Ready() = %v, want nil", err)
	}
}

func TestCallAnswerAndUsage(t *testing.T) {
	r := setup(t, "ok.jsonl")
	// Noise on stderr does not fail a good call.
	t.Setenv("FAKECODEX_STDERR", "Reading additional input from stdin... "+fakeSecret())
	resp := call(t, r, request())

	raw, err := os.ReadFile(filepath.Join("testdata", "ok.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := readEvents(raw).answer
	if resp.Text != want {
		t.Errorf("Text = %q, want %q", resp.Text, want)
	}
	if resp.TokensIn != 11941 || resp.TokensOut != 208 {
		t.Errorf("tokens = %d/%d, want 11941/208", resp.TokensIn, resp.TokensOut)
	}
	if resp.CostReported || resp.CostUSD != 0 {
		t.Errorf("cost = %v reported=%v, want 0 false", resp.CostUSD, resp.CostReported)
	}
}

func TestCallArgsStdinWorkDirAndSchema(t *testing.T) {
	r := setup(t, "ok.jsonl")
	req := request()
	call(t, r, req)

	strict, schemaPath := strictCopy(t, r, req)
	got, want := recordedArgs(t, r), commandArgs(schemaPath, "", req.System)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("args = %q\nwant   %q", got, want)
	}
	if stdin := record(t, r, "stdin.txt"); string(stdin) != req.Input {
		t.Errorf("stdin = %q, want %q", stdin, req.Input)
	}
	gotDir, _ := filepath.EvalSymlinks(string(record(t, r, "cwd.txt")))
	wantDir, _ := filepath.EvalSymlinks(r.p.workDir)
	if gotDir != wantDir || !strings.Contains(gotDir, "llm work") {
		t.Errorf("working folder = %q, want %q", gotDir, wantDir)
	}
	if schema := record(t, r, "schema.json"); string(schema) != string(strict) {
		t.Errorf("schema file = %s\nwant the strict copy %s", schema, strict)
	}
}

func TestCallCreatesWorkDir(t *testing.T) {
	r := setup(t, "ok.jsonl")
	r.p.workDir = filepath.Join(r.p.workDir, "new folder")
	call(t, r, request())
	if info, err := os.Stat(r.p.workDir); err != nil || !info.IsDir() {
		t.Errorf("the work folder was not created: %v", err)
	}
}

func TestCallModelRule(t *testing.T) {
	tests := []struct {
		name  string
		model string
		arg   string // value of -m; no -m when empty
		want  string // Response.Model
	}{
		{name: "empty", model: "", want: "codex-default"},
		{name: "haiku", model: "haiku", want: "codex-default"},
		{name: "sonnet", model: "sonnet", want: "codex-default"},
		{name: "opus", model: "opus", want: "codex-default"},
		{name: "a claude model", model: "claude-haiku-4-5", want: "codex-default"},
		{name: "a codex model", model: "gpt-5-mini", arg: "gpt-5-mini", want: "gpt-5-mini"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := setup(t, "ok.jsonl")
			req := request()
			req.Model = tt.model
			resp := call(t, r, req)

			_, schemaPath := strictCopy(t, r, req)
			got, want := recordedArgs(t, r), commandArgs(schemaPath, tt.arg, req.System)
			if !slices.Equal(got, want) {
				t.Errorf("args = %q\nwant   %q", got, want)
			}
			if resp.Model != tt.want {
				t.Errorf("Model = %q, want %q", resp.Model, tt.want)
			}
		})
	}
}

func TestCallEmptySystemGivesNoPrompt(t *testing.T) {
	r := setup(t, "ok.jsonl")
	req := request()
	req.System = ""
	call(t, r, req)

	_, schemaPath := strictCopy(t, r, req)
	got, want := recordedArgs(t, r), commandArgs(schemaPath, "", "")
	if !slices.Equal(got, want) {
		t.Errorf("args = %q\nwant   %q", got, want)
	}
}

func TestCallDropsNullKeys(t *testing.T) {
	r := setup(t, "ok_with_nulls.jsonl")
	resp := call(t, r, request())

	var answer struct {
		Cards []map[string]any `json:"cards"`
	}
	var top map[string]any
	if err := json.Unmarshal([]byte(resp.Text), &top); err != nil {
		t.Fatalf("Text is not JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(resp.Text), &answer); err != nil {
		t.Fatalf("Text is not a card answer: %v", err)
	}
	if _, ok := top["skip_reason"]; ok {
		t.Errorf("Text keeps the null key skip_reason: %s", resp.Text)
	}
	if len(answer.Cards) != 1 {
		t.Fatalf("cards = %d, want 1", len(answer.Cards))
	}
	if _, ok := answer.Cards[0]["project_hint"]; ok {
		t.Errorf("Text keeps the null key project_hint: %s", resp.Text)
	}
	if answer.Cards[0]["title"] == nil {
		t.Errorf("Text lost the card title: %s", resp.Text)
	}
}

func TestCallUsageLimit(t *testing.T) {
	tests := []struct{ name, exit string }{
		{name: "exit 0", exit: ""},
		// The error event wins over the exit code.
		{name: "exit 1", exit: "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := setup(t, "limit.jsonl")
			t.Setenv("FAKECODEX_EXIT", tt.exit)
			before := time.Now()
			_, err := r.p.Call(context.Background(), request())
			after := time.Now()
			var le *carder.LimitError
			if !errors.As(err, &le) {
				t.Fatalf("Call() error = %v, want *LimitError", err)
			}
			if le.RetryAt.Before(before.Add(time.Hour)) || le.RetryAt.After(after.Add(time.Hour)) {
				t.Errorf("RetryAt = %v, want now+1h", le.RetryAt)
			}
		})
	}
}

func TestCallNoAnswer(t *testing.T) {
	r := setup(t, "empty.jsonl")
	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "empty")
	if want := "codex returned no answer"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
}

func TestCallExitWithoutEvent(t *testing.T) {
	r := setup(t, "")
	secret := fakeSecret()
	t.Setenv("FAKECODEX_STDERR", "boom: "+secret+"\n")
	t.Setenv("FAKECODEX_EXIT", "3")
	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "exit")
	if !strings.HasPrefix(ce.SafeMsg, "codex exited with code 3: boom") {
		t.Errorf("SafeMsg = %q, want the exit code and the stderr text", ce.SafeMsg)
	}
	if strings.Contains(ce.SafeMsg, secret) {
		t.Error("SafeMsg holds the secret of stderr")
	}
}

func TestCallOldCommand(t *testing.T) {
	r := setup(t, "")
	t.Setenv("FAKECODEX_STDERR", "error: unexpected argument '--no-subagents' found\n")
	t.Setenv("FAKECODEX_EXIT", "2")
	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "version")
	if want := "the codex command is too old; update Codex"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
}

func TestCallOutputTooLarge(t *testing.T) {
	old := maxOutputBytes
	maxOutputBytes = 64 << 10
	t.Cleanup(func() { maxOutputBytes = old })

	r := setup(t, "ok.jsonl")
	// About 200 MiB: far more than the limit and the pipe buffer.
	t.Setenv("FAKECODEX_REPEAT", "200000")
	req := request()
	req.Timeout = time.Minute
	resp, err := r.p.Call(context.Background(), req)
	ce := wantKind(t, err, "output")
	if want := "codex output is too large"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
	if resp.Text != "" {
		t.Error("Call() returned an answer with the error")
	}
	// The fake command writes done.txt only when each write succeeded.
	if _, err := os.Stat(filepath.Join(r.rec, "done.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the command was not stopped at the limit (stat error = %v)", err)
	}
}

func TestCallWorkDirFailures(t *testing.T) {
	tests := []struct {
		name  string
		want  string
		block func(t *testing.T, r run)
	}{
		{
			name: "the work folder is a file",
			want: "cannot create the LLM working folder",
			block: func(t *testing.T, r run) {
				if err := os.Remove(r.p.workDir); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(r.p.workDir, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "the schema file cannot be written",
			want: "cannot write the codex schema file",
			block: func(t *testing.T, r run) {
				_, schemaPath := strictCopy(t, r, request())
				if err := os.Mkdir(schemaPath, 0o700); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := setup(t, "ok.jsonl")
			tt.block(t, r)
			_, err := r.p.Call(context.Background(), request())
			ce := wantKind(t, err, "workdir")
			if ce.SafeMsg != tt.want {
				t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, tt.want)
			}
			wantNotStarted(t, r)
		})
	}
}

func TestCallTimeoutKillsProcess(t *testing.T) {
	r := setup(t, "ok.jsonl")
	t.Setenv("FAKECODEX_SLEEP", "30s")
	req := request()
	req.Timeout = 300 * time.Millisecond
	start := time.Now()
	_, err := r.p.Call(context.Background(), req)
	ce := wantKind(t, err, "timeout")
	if want := "codex command timed out after 300ms"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("Call took %v, the process was not killed", d)
	}
}

func TestCallCanceled(t *testing.T) {
	r := setup(t, "ok.jsonl")
	t.Setenv("FAKECODEX_SLEEP", "30s")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := r.p.Call(ctx, request())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("Call took %v, the process was not killed", d)
	}
}

// A process that the command leaves behind does not spoil a good answer.
func TestCallChildHoldsOutput(t *testing.T) {
	r := setup(t, "ok.jsonl")
	t.Setenv(helperEnv, "linger")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r.p.command = self
	t.Cleanup(func() {
		pid, err := strconv.Atoi(string(record(t, r, "child.pid")))
		if err != nil {
			t.Fatal(err)
		}
		if child, err := os.FindProcess(pid); err == nil {
			_ = child.Kill()
			// The wait works on Windows, where a live child locks the test binary.
			_, _ = child.Wait()
		}
	})
	req := request()
	req.Timeout = time.Minute
	if resp := call(t, r, req); resp.TokensOut != 208 || resp.Text == "" {
		t.Errorf("response = %+v, want the answer of ok.jsonl", resp)
	}
}

func TestCallCommandCannotStart(t *testing.T) {
	r := setup(t, "ok.jsonl")
	r.p.command = filepath.Join(shortDir(t), "no-such-codex")
	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "start")
	if want := "cannot run the codex command"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
}

// lowerStderrCap sets the stderr limit for one test.
func lowerStderrCap(t *testing.T, limit int) {
	t.Helper()
	old := maxStderrBytes
	maxStderrBytes = limit
	t.Cleanup(func() { maxStderrBytes = old })
}

// An environment variable of Windows holds less than 32767 characters.
const largeStderr = 30000

func TestCallStderrCap(t *testing.T) {
	lowerStderrCap(t, 8)
	r := setup(t, "")
	t.Setenv("FAKECODEX_STDERR", "boom: "+strings.Repeat("x ", largeStderr/2))
	t.Setenv("FAKECODEX_EXIT", "3")
	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "exit")
	if want := "codex exited with code 3: boom: x"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
}

// The command writes stderr before the answer, so it must go on after the cap.
func TestCallStderrCapKeepsCommandRunning(t *testing.T) {
	lowerStderrCap(t, 100)
	r := setup(t, "ok.jsonl")
	t.Setenv("FAKECODEX_STDERR", strings.Repeat("x", largeStderr))
	if resp := call(t, r, request()); resp.Text == "" {
		t.Error("Call() returned no answer")
	}
}

func TestHeadWriter(t *testing.T) {
	w := &headWriter{limit: 5}
	for _, part := range []string{"abc", "defg", "hij"} {
		if n, err := w.Write([]byte(part)); n != len(part) || err != nil {
			t.Errorf("Write(%q) = %d, %v, want %d, nil", part, n, err, len(part))
		}
	}
	if got := w.buf.String(); got != "abcde" {
		t.Errorf("kept = %q, want abcde", got)
	}
}

func TestCallWithoutSchema(t *testing.T) {
	r := setup(t, "ok_with_nulls.jsonl")
	req := request()
	req.Schema = nil
	req.System = ""
	resp := call(t, r, req)

	want := commandArgs("", "", "")
	at := slices.Index(want, "--output-schema")
	want = slices.Delete(want, at, at+2)
	if got := recordedArgs(t, r); !slices.Equal(got, want) {
		t.Errorf("args = %q\nwant   %q", got, want)
	}
	entries, err := os.ReadDir(r.p.workDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("files in the work folder = %v, want none", entries)
	}
	// Without a schema no key is known to be optional.
	raw, err := os.ReadFile(filepath.Join("testdata", "ok_with_nulls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if answer := readEvents(raw).answer; resp.Text != answer {
		t.Errorf("Text = %q, want %q", resp.Text, answer)
	}
}

func TestCallSchemaOverLimit(t *testing.T) {
	r := setup(t, "ok.jsonl")
	req := request()
	req.Schema = []byte(strings.Repeat(`{"items":`, maxSchemaDepth+1) + `{}` + strings.Repeat(`}`, maxSchemaDepth+1))
	_, err := r.p.Call(context.Background(), req)
	ce := wantKind(t, err, "schema")
	if ce.SafeMsg != schemaText {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, schemaText)
	}
	wantNotStarted(t, r)
}

// The timeout stops the whole process tree, not only the command (FR-014).
func TestCallTimeoutStopsChildProcess(t *testing.T) {
	r := setup(t, "ok.jsonl")
	t.Setenv(helperEnv, "spawn")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r.p.command = self
	req := request()
	req.Timeout = 3 * time.Second
	_, err = r.p.Call(context.Background(), req)
	if ce := wantKind(t, err, "timeout"); !strings.HasPrefix(ce.SafeMsg, "codex command timed out") {
		t.Errorf("SafeMsg = %q, want the timeout text", ce.SafeMsg)
	}
	wantChildStopped(t, r.rec)
}

// cmd.exe cuts an argument at the first line end, so a .cmd or .bat command
// gets the system prompt on stdin.
func TestPromptOnStdin(t *testing.T) {
	dir := shortDir(t)
	req := carder.Request{System: "line one\nline two", Input: "the input"}
	for name, moved := range map[string]bool{"codex.cmd": true, "codex.BAT": true, "codex.exe": false, "codex": false} {
		got := promptOnStdin(filepath.Join(dir, name), req)
		want := req
		if moved {
			want = carder.Request{Input: "line one\nline two\n\nthe input"}
		}
		if got.System != want.System || got.Input != want.Input {
			t.Errorf("%s: system %q, input %q, want %q and %q", name, got.System, got.Input, want.System, want.Input)
		}
	}
	empty := promptOnStdin(filepath.Join(dir, "codex.cmd"), carder.Request{Input: "the input"})
	if empty.Input != "the input" {
		t.Errorf("input without a system prompt = %q, want it unchanged", empty.Input)
	}
}

func TestCallThroughCmdShim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a .cmd shim runs only on Windows")
	}
	r := setup(t, "ok.jsonl")
	shim := filepath.Join(shortDir(t), "codex.cmd")
	if err := os.WriteFile(shim, []byte("@\""+r.p.command+"\" %*\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.p.command = shim
	req := request()
	req.System = "first line of the system prompt\nsecond line\n\nlast line"

	if resp := call(t, r, req); resp.Text == "" || resp.TokensOut != 208 {
		t.Errorf("response = %+v, want the answer of ok.jsonl", resp)
	}
	args := recordedArgs(t, r)
	i := slices.Index(args, "--output-schema")
	if i < 0 || i+1 >= len(args) {
		t.Fatalf("args = %q, want --output-schema", args)
	}
	if want := commandArgs(args[i+1], "", ""); !reflect.DeepEqual(args, want) {
		t.Errorf("args = %q, want %q (no prompt argument)", args, want)
	}
	if got, want := string(record(t, r, "stdin.txt")), req.System+"\n\n"+req.Input; got != want {
		t.Errorf("stdin = %q, want %q", got, want)
	}
}

func TestCallExitKeepsFirstStderrLine(t *testing.T) {
	r := setup(t, "")
	t.Setenv("FAKECODEX_STDERR", "\n  boom happened\r\nsecond line with session text\n")
	t.Setenv("FAKECODEX_EXIT", "3")
	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "exit")
	if want := "codex exited with code 3: boom happened"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
}

func TestCallExitDropsStderrThatQuotesInput(t *testing.T) {
	for _, marker := range []string{"<stdin>", "</META>", "<Content>"} {
		r := setup(t, "")
		t.Setenv("FAKECODEX_STDERR", "bad input "+marker+" session text\n")
		t.Setenv("FAKECODEX_EXIT", "3")
		_, err := r.p.Call(context.Background(), request())
		ce := wantKind(t, err, "exit")
		if want := "codex exited with code 3"; ce.SafeMsg != want {
			t.Errorf("%s: SafeMsg = %q, want %q", marker, ce.SafeMsg, want)
		}
	}
}

func TestModelName(t *testing.T) {
	p := New("codex", "work")
	for setting, want := range map[string]string{
		"haiku": defaultModel, "claude-x": defaultModel, "": defaultModel, "gpt-x": "gpt-x",
	} {
		if got := carder.ModelName(p, setting); got != want {
			t.Errorf("ModelName(%q) = %q, want %q", setting, got, want)
		}
	}
}

// cmdShim writes a codex.cmd in a folder with a space. The shim calls target.
//
// @created-by T011
func cmdShim(t *testing.T, target string) string {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("a .cmd shim runs only on Windows")
	}
	dir := filepath.Join(shortDir(t), "shim dir")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "codex.cmd")
	if err := os.WriteFile(shim, []byte("@\""+target+"\" %*\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return shim
}

func TestCallThroughCmdShimWithSpaces(t *testing.T) {
	r := setup(t, "ok.jsonl")
	r.p.command = cmdShim(t, r.p.command)
	req := request()
	req.Model = "gpt-5-mini"

	if resp := call(t, r, req); resp.Text == "" || resp.TokensOut != 208 {
		t.Errorf("response = %+v, want the answer of ok.jsonl", resp)
	}
	strict, schemaPath := strictCopy(t, r, req)
	if !strings.Contains(schemaPath, " ") {
		t.Fatalf("schema path %q has no space", schemaPath)
	}
	if got, want := recordedArgs(t, r), commandArgs(schemaPath, req.Model, ""); !slices.Equal(got, want) {
		t.Errorf("args = %q\nwant   %q", got, want)
	}
	if got, want := string(record(t, r, "stdin.txt")), req.System+"\n\n"+req.Input; got != want {
		t.Errorf("stdin = %q, want %q", got, want)
	}
	if schema := record(t, r, "schema.json"); string(schema) != string(strict) {
		t.Errorf("schema file = %s\nwant the strict copy %s", schema, strict)
	}
}

func TestCallThroughCmdShimUnsafeWorkDir(t *testing.T) {
	r := setup(t, "ok.jsonl")
	r.p.command = cmdShim(t, r.p.command)
	r.p.workDir = filepath.Join(r.p.workDir, "a&b")

	_, err := r.p.Call(context.Background(), request())
	ce := wantKind(t, err, "workdir")
	if want := "the LLM working folder path is not supported for a codex script command"; ce.SafeMsg != want {
		t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
	}
	wantNotStarted(t, r)
}

// The tree is cmd.exe, the program of the shim and its child.
func TestCallThroughCmdShimTimeoutStopsProcesses(t *testing.T) {
	r := setup(t, "ok.jsonl")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r.p.command = cmdShim(t, self)
	t.Setenv(helperEnv, "spawn")
	req := request()
	req.Timeout = 3 * time.Second

	start := time.Now()
	_, err = r.p.Call(context.Background(), req)
	if ce := wantKind(t, err, "timeout"); !strings.HasPrefix(ce.SafeMsg, "codex command timed out") {
		t.Errorf("SafeMsg = %q, want the timeout text", ce.SafeMsg)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("Call took %v, the process was not killed", d)
	}
	wantChildStopped(t, r.rec)
}

func TestCallModelName(t *testing.T) {
	tests := []struct {
		model string
		valid bool
	}{
		{model: "gpt-5-mini", valid: true},
		{model: "gpt-5.2-codex", valid: true},
		{model: "o4-mini", valid: true},
		{model: strings.Repeat("a", 100), valid: true},
		{model: strings.Repeat("a", 101)},
		{model: strings.Repeat("a", 200)},
		{model: "a b"},
		{model: "x&calc"},
		{model: "-rf"},
		{model: `"q"`},
		{model: "gpt\n"},
	}
	for _, tt := range tests {
		t.Run(strconv.Quote(tt.model), func(t *testing.T) {
			r := setup(t, "ok.jsonl")
			req := request()
			req.Model = tt.model
			resp, err := r.p.Call(context.Background(), req)
			if tt.valid {
				if err != nil {
					t.Fatalf("Call() error = %v", err)
				}
				args := recordedArgs(t, r)
				if i := slices.Index(args, "-m"); i < 0 || args[i+1] != tt.model || resp.Model != tt.model {
					t.Errorf("args = %q, model %q, want -m %q", args, resp.Model, tt.model)
				}
				return
			}
			ce := wantKind(t, err, "model")
			if want := "llm.model is not a valid model name for codex"; ce.SafeMsg != want {
				t.Errorf("SafeMsg = %q, want %q", ce.SafeMsg, want)
			}
			wantNotStarted(t, r)
			if got := carder.ModelName(r.p, tt.model); got != defaultModel {
				t.Errorf("ModelName() = %q, want %q", got, defaultModel)
			}
		})
	}
}
