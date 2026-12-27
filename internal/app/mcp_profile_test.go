package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// mcpProfileEnv returns an isolated environment for `memortex mcp` with a config file that holds
// configTOML and an empty database, so a search call succeeds.
//
// @created-by T018
// @spec FR-011
func mcpProfileEnv(t *testing.T, configTOML string) []string {
	t.Helper()
	env, dataDir := mcpStdioEnv(t)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), filepath.Join(dataDir, "memortex.db"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("create database: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	cfgDir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cfgDir) })
	cfgPath := filepath.Join(cfgDir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(configTOML), 0o600); err != nil {
		t.Fatal(err)
	}
	// The later entry wins when a key appears twice.
	return append(env, "MEMORTEX_CONFIG="+cfgPath)
}

// runMCPFailing runs `memortex mcp <args>` with a client that sends initialize and tools/list on
// stdin. It returns the exit code, stdout and stderr after the process ends.
//
// @created-by T018
// @spec FR-011
func runMCPFailing(t *testing.T, env []string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"profile-test","version":"0"}}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
	cmd := exec.CommandContext(t.Context(), buildMCPBinary(t), append([]string{"mcp"}, args...)...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader(input)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code = 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run mcp: %v", err)
		}
		code = exitErr.ExitCode()
	}
	return code, out.String(), errOut.String()
}

// startMCPArgs starts `memortex mcp <args>` and returns a session driven over stdin.
//
// @created-by T018
// @spec FR-011
func startMCPArgs(t *testing.T, env []string, args ...string) *mcpSession {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), buildMCPBinary(t), append([]string{"mcp"}, args...)...)
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	s := &mcpSession{cmd: cmd, stdin: stdin, lines: make(chan string, 64), stderr: &bytes.Buffer{}, done: make(chan error, 1)}
	cmd.Stderr = s.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
		close(s.lines)
		s.done <- cmd.Wait()
	}()
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
	})
	return s
}

// searchEffectiveScope runs a search call in a started session and returns effective_scope. An
// empty scope leaves the argument out.
//
// @created-by T018
// @spec FR-006
func searchEffectiveScope(t *testing.T, s *mcpSession, scope string) string {
	t.Helper()
	handshake(t, s)
	args := `{"query":"sqlite"`
	if scope != "" {
		args += `,"scope":"` + scope + `"`
	}
	args += `}`
	s.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search","arguments":`+args+`}}`)
	resp := s.recv(t)
	res, _ := resp["result"].(map[string]any)
	if isErr, _ := res["isError"].(bool); isErr {
		text, _ := toolText(t, resp)
		t.Fatalf("search returned an error: %s", text)
	}
	structured, _ := res["structuredContent"].(map[string]any)
	got, _ := structured["effective_scope"].(string)
	return got
}

// TestMCPProfileMissingExitsWithUsageError checks that an unknown profile ends the command with
// exit code 2 and the fixed stderr line, and that no tool is served.
//
// @created-by T018
// @spec FR-011
func TestMCPProfileMissingExitsWithUsageError(t *testing.T) {
	env := mcpProfileEnv(t, "[mcp.profiles.docs-writer]\nmax_scope = 'team'\ndefault_scope = 'team'\n")
	code, stdout, stderr := runMCPFailing(t, env, "--profile", "missing")
	if code != ExitUsage {
		t.Errorf("exit code = %d, want %d; stderr = %q", code, ExitUsage, stderr)
	}
	want := `mcp: profile "missing": not defined in config`
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty: no tool may be served", stdout)
	}
}

// TestMCPProfileInvalidExitsWithUsageError checks that a profile with a problem ends the command
// with exit code 2 and the problem text of the config, and that no tool is served.
//
// @created-by T018
// @spec FR-011
func TestMCPProfileInvalidExitsWithUsageError(t *testing.T) {
	env := mcpProfileEnv(t, "[mcp.profiles.bad]\nmax_scope = 'team'\ndefault_scope = 'all'\n")
	code, stdout, stderr := runMCPFailing(t, env, "--profile", "bad")
	if code != ExitUsage {
		t.Errorf("exit code = %d, want %d; stderr = %q", code, ExitUsage, stderr)
	}
	if !strings.Contains(stderr, `mcp: profile "bad": `) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, `mcp: profile "bad": `)
	}
	if !strings.Contains(stderr, "default_scope") {
		t.Errorf("stderr = %q, want the problem text that names default_scope", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty: no tool may be served", stdout)
	}
}

// TestMCPNoProfileUsesInstanceDefaultScope checks that `mcp` without --profile uses the built-in
// default profile with the [mcp] default_scope of the config. The test fails when the command
// drops the key.
//
// @created-by T018
// @spec FR-006
func TestMCPNoProfileUsesInstanceDefaultScope(t *testing.T) {
	env := mcpProfileEnv(t, "[mcp]\ndefault_scope = 'team'\n")
	s := startMCPArgs(t, env)
	if got := searchEffectiveScope(t, s, ""); got != "team" {
		t.Errorf("effective_scope = %q, want %q", got, "team")
	}
	s.closeAndWait(t)
}

// TestMCPProfileFlagAppliesCeiling checks that --profile docs-writer applies the ceiling of the
// profile: a search with the scope all gets the effective scope team. The test fails when the
// command ignores --profile.
//
// @created-by T018
// @spec FR-006
func TestMCPProfileFlagAppliesCeiling(t *testing.T) {
	env := mcpProfileEnv(t, "[mcp.profiles.docs-writer]\nmax_scope = 'team'\ndefault_scope = 'team'\n")
	s := startMCPArgs(t, env, "--profile", "docs-writer")
	if got := searchEffectiveScope(t, s, "all"); got != "team" {
		t.Errorf("effective_scope = %q, want %q", got, "team")
	}
	s.closeAndWait(t)
}

// TestResolveMCPProfile checks the profile resolution: the built-in profile without a flag, a
// valid profile, and fixed messages for a bad name, an unknown profile and an invalid profile.
// A bad name is never echoed.
//
// @created-by T020
// @spec FR-011
func TestResolveMCPProfile(t *testing.T) {
	cfg := config.Config{
		MCPDefaultScope: "team",
		MCPProfiles: map[string]config.MCPProfile{
			"ok":  {MaxScope: "team", DefaultScope: "team"},
			"bad": {Problem: "default_scope is required"},
		},
	}
	p, msg := resolveMCPProfile(cfg, "")
	if msg != "" || p.Name != "default" || p.DefaultScope != "team" {
		t.Errorf("no flag: got %+v, %q", p, msg)
	}
	p, msg = resolveMCPProfile(cfg, "ok")
	if msg != "" || p.Name != "ok" || p.MaxScope != "team" {
		t.Errorf("valid: got %+v, %q", p, msg)
	}
	if _, msg = resolveMCPProfile(cfg, "bad"); msg != `mcp: profile "bad": default_scope is required` {
		t.Errorf("invalid: msg = %q", msg)
	}
	if _, msg = resolveMCPProfile(cfg, "nope"); msg != `mcp: profile "nope": not defined in config` {
		t.Errorf("unknown: msg = %q", msg)
	}
	long := "SECRET" + strings.Repeat("x", 100)
	_, msg = resolveMCPProfile(cfg, long)
	if msg != "mcp: profile name is not valid" || strings.Contains(msg, "SECRET") {
		t.Errorf("bad name: msg = %q, want a fixed message without the name", msg)
	}
}

// TestMCPSessionLogHoldsProfileName checks that the MCP session log line names the profile and
// that a call argument never reaches stderr.
//
// @created-by T020
// @spec FR-011
func TestMCPSessionLogHoldsProfileName(t *testing.T) {
	env := mcpProfileEnv(t, "[mcp.profiles.docs-writer]\nmax_scope = 'team'\ndefault_scope = 'team'\n")
	env = append(env, "MEMORTEX_LOG_LEVEL=debug")
	s := startMCPArgs(t, env, "--profile", "docs-writer")
	handshake(t, s)
	s.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search","arguments":{"query":"zebra-needle-query"}}}`)
	_ = s.recv(t)
	s.closeAndWait(t)
	logs := s.stderr.String()
	if !strings.Contains(logs, "profile=docs-writer") {
		t.Errorf("stderr = %q, want it to hold profile=docs-writer", logs)
	}
	if strings.Contains(logs, "zebra-needle-query") {
		t.Errorf("stderr = %q, must not hold call arguments", logs)
	}
}
