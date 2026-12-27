package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The exit codes of the stop command (spec 261226-stop-command).
//
// @created-by T003
const (
	exitStopFailure    = 1
	exitStopNotRunning = 5
)

// TestStopCommandStopsDaemon checks the stop command with the real program: it
// stops the running daemon through the API, the daemon exits with code 0, and a
// second stop reports that no daemon runs.
//
// The test config always sets api_port, so no process uses the default port of
// a real daemon.
//
// @created-by T003
func TestStopCommandStopsDaemon(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	// Read the token while the daemon runs, to check that no output has it.
	data, err := os.ReadFile(filepath.Join(filepath.Dir(apiTestConfigPath(env)), "api.token"))
	if err != nil {
		t.Fatalf("read api.token: %v", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		t.Fatal("api.token is empty")
	}

	stdout, stderr, code := runBin(t, env, "stop")
	if code != 0 {
		t.Fatalf("stop: exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "memortex stopped" {
		t.Errorf("stop: stdout = %q, want %q", got, "memortex stopped")
	}
	if strings.Contains(stdout+stderr, token) {
		t.Error("stop: the output contains the API token")
	}
	if code := p.WaitExit(t, runTimeout); code != 0 {
		t.Fatalf("daemon after stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
	if strings.Contains(p.Stdout.String()+p.Stderr.String(), token) {
		t.Error("daemon: the output contains the API token")
	}

	stdout, stderr, code = runBin(t, env, "stop")
	if code != exitStopNotRunning {
		t.Fatalf("second stop: exit code = %d, want %d\nstdout: %s\nstderr: %s",
			code, exitStopNotRunning, stdout, stderr)
	}
	if got := strings.TrimSpace(stdout); got != "memortex is not running" {
		t.Errorf("second stop: stdout = %q, want %q", got, "memortex is not running")
	}
	if strings.Contains(stdout+stderr, token) {
		t.Error("second stop: the output contains the API token")
	}
}

// TestStopCommandAPIOffKeepsDaemon checks the stop command against a daemon
// with the API off: it fails with exit code 1, says that the API is off, and the
// daemon keeps running.
//
// @created-by T003
func TestStopCommandAPIOffKeepsDaemon(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, 0, "5s")

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	stdout, stderr, code := runBin(t, env, "stop")
	if code != exitStopFailure {
		t.Fatalf("stop: exit code = %d, want %d\nstdout: %s\nstderr: %s",
			code, exitStopFailure, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("stop: stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "its API is off") {
		t.Errorf("stop: stderr = %q, want it to say that the API is off", stderr)
	}
	select {
	case <-p.done:
		t.Fatalf("daemon exited after a failed stop\nstderr: %s", p.Stderr.String())
	default:
	}
	// status exits with code 0 only while the daemon runs.
	if got := apiStatusLine(t, env); got != "off (api_port = 0)" {
		t.Errorf("status API line = %q, want %q", got, "off (api_port = 0)")
	}
	if code := p.Stop(t, runTimeout); code != 0 {
		t.Errorf("signal stop: exit code = %d, want 0\nstderr: %s", code, p.Stderr.String())
	}
}
