package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFakeClaudeHome writes a ~/.claude.json with a memortex MCP entry that
// runs the given command with the args ["mcp"], and a settings.json copied from
// the phase 1 fixture, into the HOME of the test environment.
//
// @created-by T014
// @spec FR-001
func writeFakeClaudeHome(t *testing.T, env map[string]string, command string) {
	t.Helper()
	home := env["HOME"]
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"memortex": map[string]any{
				"type":    "stdio",
				"command": command,
				"args":    []string{"mcp"},
				"env":     map[string]string{},
			},
		},
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("encode .claude.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), data, 0o600); err != nil {
		t.Fatalf("write .claude.json: %v", err)
	}
	fixture, err := os.ReadFile(filepath.Join("..", "..", "internal", "agents", "testdata", "settings_retention_ok.json"))
	if err != nil {
		t.Fatalf("read settings fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatalf("create .claude folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), fixture, 0o600); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}
}

// doctorLine returns the first output line whose status word is status and
// whose text contains name. The second value is false when there is none.
//
// @created-by T014
// @spec FR-001
func doctorLine(out, status, name string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == status && strings.Contains(line, name) {
			return line, true
		}
	}
	return "", false
}

// assertNoToken fails when the token of the test environment appears in the
// output. It does nothing when no token file exists (the daemon was not run).
//
// @created-by T014
// @spec FR-001
func assertNoToken(t *testing.T, env map[string]string, outputs ...string) {
	t.Helper()
	tokenPath := filepath.Join(filepath.Dir(apiTestConfigPath(env)), "api.token")
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		return
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return
	}
	for _, out := range outputs {
		if strings.Contains(out, token) {
			t.Errorf("doctor output contains the API token")
		}
	}
}

// TestDoctorDaemonStopped runs doctor without a daemon: exit 1 and a FAIL line
// for the daemon check.
//
// @created-by T014
// @spec FR-001
func TestDoctorDaemonStopped(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	writeFakeClaudeHome(t, env, binPath)

	stdout, stderr, code := runBin(t, env, "doctor")
	if code != 1 {
		t.Errorf("exit code = %d, want 1\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if line, ok := doctorLine(stdout, "FAIL", "daemon"); !ok {
		t.Errorf("no FAIL line for daemon\nstdout: %s", stdout)
	} else if strings.Contains(line, "write probe") {
		t.Errorf("FAIL daemon line matched the wrong check: %q", line)
	}
	assertNoToken(t, env, stdout, stderr)
}

// TestDoctorDaemonRunning runs doctor against a running daemon and a fake
// Claude home that points at the built binary: exit 0 and OK for daemon. Only
// the absence of FAIL is claimed, so optional checks may be WARN.
//
// @created-by T014
// @spec FR-001
func TestDoctorDaemonRunning(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	writeFakeClaudeHome(t, env, binPath)

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	stdout, stderr, code := runBin(t, env, "doctor")
	if code != 0 {
		t.Errorf("exit code = %d, want 0\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if _, ok := doctorLine(stdout, "OK", "daemon"); !ok {
		t.Errorf("no OK line for daemon\nstdout: %s", stdout)
	}
	if line, ok := doctorLine(stdout, "FAIL", ""); ok {
		t.Errorf("unexpected FAIL line: %q\nstdout: %s", line, stdout)
	}
	assertNoToken(t, env, stdout, stderr)
}

// TestDoctorWrongBinaryPath points the MCP entry at a file that does not exist:
// exit 1, the MCP entry FAIL line names the path, and the handshake is SKIP.
//
// @created-by T014
// @spec FR-001
func TestDoctorWrongBinaryPath(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	missing := filepath.Join(env["HOME"], "no-such-dir", "memortex-missing")
	if filepath.Ext(binPath) != "" {
		missing += filepath.Ext(binPath)
	}
	writeFakeClaudeHome(t, env, missing)

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	stdout, stderr, code := runBin(t, env, "doctor")
	if code != 1 {
		t.Errorf("exit code = %d, want 1\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	line, ok := doctorLine(stdout, "FAIL", "MCP entry")
	if !ok {
		t.Errorf("no FAIL line for the MCP entry\nstdout: %s", stdout)
	} else if !strings.Contains(line, "no-such-dir") || !strings.Contains(line, filepath.Base(missing)) {
		// The whole path is not compared: the output goes through redact, which
		// masks the random test folder name as high entropy text.
		t.Errorf("MCP entry line does not name the path %q: %q", missing, line)
	}
	if _, ok := doctorLine(stdout, "SKIP", "MCP handshake"); !ok {
		t.Errorf("no SKIP line for the MCP handshake\nstdout: %s", stdout)
	}
	assertNoToken(t, env, stdout, stderr)
}

// TestDoctorJSON runs doctor --json against a running daemon: the output is one
// valid JSON document, exit_code equals the process exit code, and the content
// of api.token appears in neither the JSON nor the text output.
//
// @created-by T021
// @spec FR-012
func TestDoctorJSON(t *testing.T) {
	env := testEnv(t)
	writeAPIConfig(t, env, freeLoopbackPort(t), "5s")
	writeFakeClaudeHome(t, env, binPath)

	p := startBin(t, env, "run")
	p.WaitForLog(t, "ready", readyTimeout)

	tokenPath := filepath.Join(filepath.Dir(apiTestConfigPath(env)), "api.token")
	tokenData, err := os.ReadFile(tokenPath)
	if err != nil || strings.TrimSpace(string(tokenData)) == "" {
		t.Fatalf("api.token must exist and not be empty while the daemon runs: err = %v", err)
	}

	stdout, stderr, code := runBin(t, env, "doctor", "--json")

	var report struct {
		Version  string `json:"version"`
		Results  []any  `json:"results"`
		Summary  any    `json:"summary"`
		ExitCode *int   `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	if len(report.Results) == 0 {
		t.Errorf("JSON report has no results\nstdout: %s", stdout)
	}
	if report.ExitCode == nil {
		t.Errorf("JSON report has no exit_code\nstdout: %s", stdout)
	} else if *report.ExitCode != code {
		t.Errorf("exit_code = %d, process exit code = %d\nstdout: %s", *report.ExitCode, code, stdout)
	}

	textOut, textErr, _ := runBin(t, env, "doctor")
	assertNoToken(t, env, stdout, stderr, textOut, textErr)
}
