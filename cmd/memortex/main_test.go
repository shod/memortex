package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// binPath is the path of the memortex binary that TestMain builds once.
//
// @created-by T016
var binPath string

// runTimeout limits one runBin call.
//
// @created-by T016
const runTimeout = 30 * time.Second

// TestMain builds the binary with CGO_ENABLED=0 into a temp folder, runs the
// tests, and removes the folder.
//
// @created-by T016
// @spec FR-001
func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

// runMain holds the body of TestMain so that deferred cleanup runs before exit.
//
// @created-by T016
func runMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "memortex-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create temp dir:", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()

	name := "memortex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binPath = filepath.Join(dir, name)

	build := exec.CommandContext(context.Background(), "go", "build", "-o", binPath, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build memortex: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// testEnv returns the environment for one subprocess test. It points
// MEMORTEX_DATA_DIR and MEMORTEX_CONFIG at temp paths (the config file does not
// exist) and keeps only a minimal base, so a test never touches the real
// profile. Callers may add or replace keys in the returned map.
//
// @created-by T016
// @modified-by T027
// @spec FR-008
func testEnv(t *testing.T) map[string]string {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	appData := filepath.Join(root, "appdata")
	localAppData := filepath.Join(root, "localappdata")
	tmp := filepath.Join(root, "tmp")
	for _, d := range []string{home, appData, localAppData, tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("create %s: %v", d, err)
		}
	}
	env := map[string]string{
		"MEMORTEX_DATA_DIR": filepath.Join(root, "data"),
		"MEMORTEX_CONFIG":   filepath.Join(root, "config", "missing.toml"),
		"HOME":              home,
		"USERPROFILE":       home,
		"APPDATA":           appData,
		"LOCALAPPDATA":      localAppData,
		"TEMP":              tmp,
		"TMP":               tmp,
		"TMPDIR":            tmp,
		// A missing claude or codex command keeps the carder off: subprocess
		// tests never make a paid LLM call (tasks.md 005, "No paid calls in
		// tests").
		"MEMORTEX_TEST_CLAUDE_COMMAND": "brain-test-no-such-claude-command",
		"MEMORTEX_TEST_CODEX_COMMAND":  "brain-test-no-such-codex-command",
	}
	for _, k := range []string{"PATH", "SYSTEMROOT", "SystemRoot", "COMSPEC"} {
		if v, ok := os.LookupEnv(k); ok {
			env[k] = v
		}
	}
	return env
}

// environ converts an environment map to the KEY=VALUE form of exec.Cmd.Env.
//
// @created-by T016
func environ(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

// syncBuffer is a bytes.Buffer that is safe for a writer goroutine and a reader.
//
// @created-by T016
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p to the buffer.
//
// @created-by T016
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns the text written so far.
//
// @created-by T016
func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// runBin runs the binary to completion with exactly the given environment and
// returns its output and exit code. It fails the test on a timeout or when the
// process cannot start.
//
// @created-by T016
// @spec FR-001
func runBin(t *testing.T, env map[string]string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = environ(env)
	var outBuf, errBuf syncBuffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("memortex %v timed out after %s\nstdout: %s\nstderr: %s",
			args, runTimeout, outBuf.String(), errBuf.String())
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run memortex %v: %v", args, err)
		}
		return outBuf.String(), errBuf.String(), exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), 0
}

// daemonProc is a running memortex subprocess started by startBin.
//
// @created-by T016
type daemonProc struct {
	Cmd    *exec.Cmd
	Stdout *syncBuffer
	Stderr *syncBuffer

	logPath string
	done    chan struct{}
	waitErr error
}

// startBin starts the binary in the background in its own process group and
// registers a cleanup that kills it if it is still alive at the end of the test.
//
// @created-by T016
// @spec FR-001
func startBin(t *testing.T, env map[string]string, args ...string) *daemonProc {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), binPath, args...)
	cmd.Env = environ(env)
	cmd.SysProcAttr = newProcessGroupAttr()
	p := &daemonProc{
		Cmd:     cmd,
		Stdout:  &syncBuffer{},
		Stderr:  &syncBuffer{},
		logPath: filepath.Join(env["MEMORTEX_DATA_DIR"], "logs", "memortex.log"),
		done:    make(chan struct{}),
	}
	cmd.Stdout = p.Stdout
	cmd.Stderr = p.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start memortex %v: %v", args, err)
	}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = cmd.Process.Kill()
			<-p.done
		}
	})
	return p
}

// WaitForLog polls the log file until a JSON line with the given msg appears
// and returns that line as a map. It fails the test after the timeout or when
// the process exits first without having logged the message.
//
// @created-by T016
// @spec FR-008
func (p *daemonProc) WaitForLog(t *testing.T, msg string, timeout time.Duration) map[string]any {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if rec := findLogLine(p.logPath, msg); rec != nil {
			return rec
		}
		select {
		case <-p.done:
			// One last read: the line may have been written just before exit.
			if rec := findLogLine(p.logPath, msg); rec != nil {
				return rec
			}
			t.Fatalf("process exited before log message %q\nstdout: %s\nstderr: %s",
				msg, p.Stdout.String(), p.Stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("log message %q not seen within %s\nstdout: %s\nstderr: %s",
				msg, timeout, p.Stdout.String(), p.Stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// findLogLine returns the first JSON line of the log file whose msg equals msg,
// or nil when the file is missing or has no such line.
//
// @created-by T016
func findLogLine(path, msg string) map[string]any {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec map[string]any
		if json.Unmarshal([]byte(line), &rec) != nil {
			continue // a partial line that is still being written
		}
		if rec["msg"] == msg {
			return rec
		}
	}
	return nil
}

// Stop asks the process to shut down gracefully (SIGTERM, or CTRL_BREAK on
// Windows) and waits for it to exit. It returns the exit code.
//
// @created-by T016
// @spec FR-001
func (p *daemonProc) Stop(t *testing.T, timeout time.Duration) int {
	t.Helper()
	select {
	case <-p.done:
	default:
		if err := interrupt(p.Cmd.Process); err != nil {
			t.Fatalf("send shutdown signal: %v", err)
		}
	}
	return p.WaitExit(t, timeout)
}

// Kill ends the process at once and waits for it to exit.
//
// @created-by T016
func (p *daemonProc) Kill(t *testing.T) {
	t.Helper()
	_ = p.Cmd.Process.Kill()
	p.WaitExit(t, runTimeout)
}

// WaitExit waits for the process to exit and returns its exit code. It fails
// the test after the timeout.
//
// @created-by T016
func (p *daemonProc) WaitExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(timeout):
		t.Fatalf("process did not exit within %s\nstdout: %s\nstderr: %s",
			timeout, p.Stdout.String(), p.Stderr.String())
	}
	var exitErr *exec.ExitError
	if errors.As(p.waitErr, &exitErr) {
		return exitErr.ExitCode()
	}
	if p.waitErr != nil {
		t.Fatalf("wait for process: %v", p.waitErr)
	}
	return 0
}

// TestVersion checks that the version command prints the version line and exits 0.
//
// @created-by T016
// @spec FR-001
func TestVersion(t *testing.T) {
	stdout, stderr, code := runBin(t, testEnv(t), "version")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.HasPrefix(stdout, "memortex ") {
		t.Fatalf("stdout = %q, want a line starting with %q", stdout, "memortex ")
	}
	lines := strings.Split(strings.TrimRight(stdout, "\r\n"), "\n")
	if len(lines) != 2 || strings.TrimSpace(lines[1]) != "edition: community" {
		t.Fatalf("stdout = %q, want the version line and the edition line", stdout)
	}
}

// TestStartBinHarness checks startBin on a command that exits by itself.
//
// @created-by T016
func TestStartBinHarness(t *testing.T) {
	p := startBin(t, testEnv(t), "version")
	if code := p.WaitExit(t, runTimeout); code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
	if !strings.HasPrefix(p.Stdout.String(), "memortex ") {
		t.Fatalf("stdout = %q, want the version line", p.Stdout.String())
	}
	if code := p.Stop(t, time.Second); code != 0 {
		t.Fatalf("Stop on an exited process = %d, want 0", code)
	}
}

// apiTestConfigPath returns the config file path of a test environment.
//
// @created-by T011
// @spec FR-001
func apiTestConfigPath(env map[string]string) string { return env["MEMORTEX_CONFIG"] }

// writeAPIConfig writes a config.toml for the test environment with the given
// api_port and shutdown_timeout, and creates its folder.
//
// @created-by T011
// @spec FR-001
func writeAPIConfig(t *testing.T, env map[string]string, port int, shutdown string) {
	t.Helper()
	path := apiTestConfigPath(env)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create config folder: %v", err)
	}
	body := fmt.Sprintf("api_port = %d\nshutdown_timeout = %q\n", port, shutdown)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// freeLoopbackPort returns a port on 127.0.0.1 that was free a moment ago.
//
// @created-by T011
// @spec FR-001
func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find a free port: %v", err)
	}
	defer func() { _ = ln.Close() }()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", ln.Addr())
	}
	return addr.Port
}

// readRunJSON reads run.json of the test environment as a generic map.
//
// @created-by T011
// @spec FR-004
func readRunJSON(t *testing.T, env map[string]string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(env["MEMORTEX_DATA_DIR"], "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse run.json: %v\n%s", err, data)
	}
	return m
}

// statusJSON runs "status --json" and returns the decoded report. The daemon
// is running, so the exit code must be 0.
//
// @created-by T011
// @spec FR-004
func statusJSON(t *testing.T, env map[string]string) map[string]any {
	t.Helper()
	stdout, stderr, code := runBin(t, env, "status", "--json")
	if code != 0 {
		t.Fatalf("status --json: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	var rep map[string]any
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("status --json is not valid JSON: %v\n%s", err, stdout)
	}
	return rep
}

// apiStatusLine runs "status" and returns the value of the API line.
//
// @created-by T011
// @spec FR-001
func apiStatusLine(t *testing.T, env map[string]string) string {
	t.Helper()
	stdout, stderr, code := runBin(t, env, "status")
	if code != 0 {
		t.Fatalf("status: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	v, ok := statusField(stdout, "API")
	if !ok {
		t.Fatalf("status has no API line\nstdout: %s", stdout)
	}
	return v
}

// apiObject returns the "api" object of a status JSON report.
//
// @created-by T011
// @spec FR-001
func apiObject(t *testing.T, rep map[string]any) map[string]any {
	t.Helper()
	obj, ok := rep["api"].(map[string]any)
	if !ok {
		t.Fatalf(`status --json has no "api" object: %v`, rep["api"])
	}
	return obj
}

// TestAPIRunServesOnLoopback runs the daemon with a free api_port and checks
// api.token, api_addr in run.json, the loopback address, GET /status with the
// token, and the status command output.
//
// @created-by T011
// @spec FR-001
// @spec FR-003
// @spec FR-004
func TestAPIRunServesOnLoopback(t *testing.T) {
	env := testEnv(t)
	port := freeLoopbackPort(t)
	writeAPIConfig(t, env, port, "5s")

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	tokenPath := filepath.Join(filepath.Dir(apiTestConfigPath(env)), "api.token")
	tokenData, err := os.ReadFile(tokenPath)
	if err != nil || strings.TrimSpace(string(tokenData)) == "" {
		t.Fatalf("api.token next to the config: err = %v, content length = %d", err, len(tokenData))
	}

	wantAddr := fmt.Sprintf("127.0.0.1:%d", port)
	if got := readRunJSON(t, env)["api_addr"]; got != wantAddr {
		t.Fatalf("run.json api_addr = %v, want %s", got, wantAddr)
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+wantAddr+"/status", http.NoBody)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tokenData)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /status on %s: %v", wantAddr, err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /status = %d, want 200\n%s", resp.StatusCode, body)
	}
	var st map[string]any
	if err := json.Unmarshal(body, &st); err != nil || st["state"] != "running" {
		t.Errorf("GET /status state = %v (err %v), want running\n%s", st["state"], err, body)
	}

	if got := apiStatusLine(t, env); got != "on "+wantAddr {
		t.Errorf("status API line = %q, want %q", got, "on "+wantAddr)
	}
	api := apiObject(t, statusJSON(t, env))
	if api["state"] != "on" || api["addr"] != wantAddr {
		t.Errorf("status --json api = %v, want state on, addr %s", api, wantAddr)
	}
	if _, has := api["reason"]; has {
		t.Errorf("status --json api has reason while on: %v", api)
	}
}

// TestAPIPortZeroIsOff checks that api_port = 0 starts no listener and writes
// neither a token nor api_addr.
//
// @created-by T011
// @spec FR-001
func TestAPIPortZeroIsOff(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, 0, "5s")

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	if _, has := readRunJSON(t, env)["api_addr"]; has {
		t.Errorf("run.json has api_addr while the API is off")
	}
	tokenPath := filepath.Join(filepath.Dir(apiTestConfigPath(env)), "api.token")
	if _, err := os.Stat(tokenPath); err == nil {
		t.Errorf("api.token exists while the API is off")
	}
	if got := apiStatusLine(t, env); got != "off (api_port = 0)" {
		t.Errorf("status API line = %q, want %q", got, "off (api_port = 0)")
	}
	api := apiObject(t, statusJSON(t, env))
	if api["state"] != "off" {
		t.Errorf("status --json api.state = %v, want off", api["state"])
	}
	for _, key := range []string{"addr", "reason"} {
		if _, has := api[key]; has {
			t.Errorf("status --json api has %q while off: %v", key, api)
		}
	}
}

// countErrorLogs counts the records of the daemon log whose level is ERROR and
// whose msg starts with msgPrefix.
//
// @created-by T011
// @spec FR-008
func countErrorLogs(t *testing.T, path, msgPrefix string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		var rec map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &rec) != nil {
			continue
		}
		if level, _ := rec["level"].(string); strings.EqualFold(level, "error") && strings.HasPrefix(fmt.Sprint(rec["msg"]), msgPrefix) {
			n++
		}
	}
	return n
}

// TestAPIPortInUse holds the port, starts the daemon on it, and checks that
// the daemon keeps running, logs one error, and status shows failed.
//
// @created-by T011
// @spec FR-008
func TestAPIPortInUse(t *testing.T) {
	env := testEnv(t)
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold a port: %v", err)
	}
	defer func() { _ = ln.Close() }()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", ln.Addr())
	}
	writeAPIConfig(t, env, addr.Port, "5s")

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	select {
	case <-p.done:
		t.Fatalf("daemon exited on a busy port\nstderr: %s", p.Stderr.String())
	default:
	}
	// Count only the API start error: the test env has no claude command, so the
	// carder logs its own unrelated error.
	if n := countErrorLogs(t, p.logPath, "api"); n != 1 {
		t.Errorf("error log records = %d, want 1", n)
	}
	if _, has := readRunJSON(t, env)["api_addr"]; has {
		t.Errorf("run.json has api_addr while the API failed")
	}
	if got := apiStatusLine(t, env); got != "failed (port_in_use)" {
		t.Errorf("status API line = %q, want %q", got, "failed (port_in_use)")
	}
	api := apiObject(t, statusJSON(t, env))
	if api["state"] != "failed" || api["reason"] != "port_in_use" {
		t.Errorf("status --json api = %v, want state failed, reason port_in_use", api)
	}
	if _, has := api["addr"]; has {
		t.Errorf("status --json api has addr while failed: %v", api)
	}
}

// TestAPITokenError makes api.token a folder, so the token cannot be read or
// written on any OS, and checks that the daemon runs with api failed.
//
// @created-by T011
// @spec FR-003
func TestAPITokenError(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	tokenPath := filepath.Join(filepath.Dir(apiTestConfigPath(env)), "api.token")
	if err := os.Mkdir(tokenPath, 0o700); err != nil {
		t.Fatalf("create blocking folder: %v", err)
	}

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	if got := apiStatusLine(t, env); got != "failed (token_error)" {
		t.Errorf("status API line = %q, want %q", got, "failed (token_error)")
	}
	api := apiObject(t, statusJSON(t, env))
	if api["state"] != "failed" || api["reason"] != "token_error" {
		t.Errorf("status --json api = %v, want state failed, reason token_error", api)
	}
	if _, has := readRunJSON(t, env)["api_addr"]; has {
		t.Errorf("run.json has api_addr while the token failed")
	}
}

// TestAPIStopWithOpenRequest keeps a half-sent request open and stops the
// daemon: it must exit within shutdown_timeout (plus a small margin).
//
// @created-by T011
// @spec FR-008
func TestAPIStopWithOpenRequest(t *testing.T) {
	env := testEnv(t)
	port := freeLoopbackPort(t)
	const shutdown = 2 * time.Second
	writeAPIConfig(t, env, port, shutdown.String())

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatalf("open a connection to the API on %s: %v", addr, err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "GET /status HTTP/1.1\r\nHost: "+addr+"\r\nX-Open: 1\r\n"); err != nil {
		t.Fatalf("send a partial request: %v", err)
	}

	start := time.Now()
	p.Stop(t, shutdown+3*time.Second)
	if took := time.Since(start); took > shutdown+2*time.Second {
		t.Errorf("stop took %s, want within shutdown_timeout %s", took, shutdown)
	}
}
