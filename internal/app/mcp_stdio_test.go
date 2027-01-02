package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

var (
	mcpBinOnce sync.Once
	mcpBinPath string
	mcpBinErr  error
)

// buildMCPBinary builds cmd/memortex once per test binary and returns the
// path of the executable. The folder is under os.TempDir and is removed by the
// OS temp cleanup; a Windows process may still hold the file at exit.
//
// @created-by T030
// @spec FR-006
func buildMCPBinary(t *testing.T) string {
	t.Helper()
	mcpBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "memortex-mcp-bin-")
		if err != nil {
			mcpBinErr = err
			return
		}
		name := "memortex"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		mcpBinPath = filepath.Join(dir, name)
		build := exec.CommandContext(context.Background(), "go", "build", "-o", mcpBinPath,
			"github.com/shod/memortex/cmd/memortex")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := build.CombinedOutput(); err != nil {
			mcpBinErr = errors.New("build memortex: " + err.Error() + "\n" + string(out))
		}
	})
	if mcpBinErr != nil {
		t.Fatal(mcpBinErr)
	}
	return mcpBinPath
}

// mcpStdioEnv returns an isolated environment: data dir and config path under
// a temp root, no paid LLM command.
//
// @created-by T030
// @spec FR-006
func mcpStdioEnv(t *testing.T) (env []string, dataDir string) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	tmp := filepath.Join(root, "tmp")
	for _, d := range []string{home, tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dataDir = filepath.Join(root, "data")
	m := map[string]string{
		"MEMORTEX_DATA_DIR":            dataDir,
		"MEMORTEX_CONFIG":              filepath.Join(root, "config", "missing.toml"),
		"HOME":                         home,
		"USERPROFILE":                  home,
		"APPDATA":                      filepath.Join(root, "appdata"),
		"LOCALAPPDATA":                 filepath.Join(root, "localappdata"),
		"TEMP":                         tmp,
		"TMP":                          tmp,
		"TMPDIR":                       tmp,
		"MEMORTEX_TEST_CLAUDE_COMMAND": "brain-test-no-such-claude-command",
	}
	for _, k := range []string{"PATH", "SYSTEMROOT", "SystemRoot", "COMSPEC"} {
		if v, ok := os.LookupEnv(k); ok {
			m[k] = v
		}
	}
	for k, v := range m {
		env = append(env, k+"="+v)
	}
	return env, dataDir
}

// mcpSession is a running `memortex mcp` process driven over stdin.
type mcpSession struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan string
	stderr *bytes.Buffer
	done   chan error
}

func startMCP(t *testing.T, env []string) *mcpSession {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), buildMCPBinary(t), "mcp")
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

func (s *mcpSession) send(t *testing.T, msg string) {
	t.Helper()
	if _, err := io.WriteString(s.stdin, msg+"\n"); err != nil {
		t.Fatalf("write stdin: %v\nstderr: %s", err, s.stderr.String())
	}
}

// recv reads the next stdout line and checks it is a JSON-RPC 2.0 message.
func (s *mcpSession) recv(t *testing.T) map[string]any {
	t.Helper()
	select {
	case line, ok := <-s.lines:
		if !ok {
			t.Fatalf("stdout closed early\nstderr: %s", s.stderr.String())
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("stdout line is not JSON: %q: %v", line, err)
		}
		if m["jsonrpc"] != "2.0" {
			t.Fatalf("stdout line is not JSON-RPC 2.0: %q", line)
		}
		return m
	case <-time.After(10 * time.Second):
		t.Fatalf("no stdout line within 10s\nstderr: %s", s.stderr.String())
	}
	return nil
}

// closeAndWait closes stdin, drains stdout (every line must be JSON-RPC) and
// expects exit 0 within 2 seconds.
func (s *mcpSession) closeAndWait(t *testing.T) {
	t.Helper()
	_ = s.stdin.Close()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case line, ok := <-s.lines:
			if ok {
				var m map[string]any
				if err := json.Unmarshal([]byte(line), &m); err != nil || m["jsonrpc"] != "2.0" {
					t.Fatalf("extra stdout line is not JSON-RPC: %q", line)
				}
				continue
			}
			select {
			case err := <-s.done:
				if err != nil {
					t.Fatalf("exit not 0: %v\nstderr: %s", err, s.stderr.String())
				}
				return
			case <-deadline:
				t.Fatalf("process did not exit within 2s after EOF\nstderr: %s", s.stderr.String())
			}
		case <-deadline:
			t.Fatalf("process did not exit within 2s after EOF\nstderr: %s", s.stderr.String())
		}
	}
}

func handshake(t *testing.T, s *mcpSession) {
	t.Helper()
	s.send(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"stdio-test","version":"0"}}}`)
	resp := s.recv(t)
	if resp["id"] != float64(1) || resp["result"] == nil {
		t.Fatalf("bad initialize response: %v", resp)
	}
	s.send(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
}

// toolText returns the first text content and the isError flag of a tools/call result.
func toolText(t *testing.T, resp map[string]any) (string, bool) {
	t.Helper()
	res, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in response: %v", resp)
	}
	isErr, _ := res["isError"].(bool)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("empty content: %v", res)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	return text, isErr
}

// TestMCPStdioWithDatabase runs the real binary: initialize, tools/list and a
// search call, then EOF must end the process with exit 0 inside 2 seconds.
//
// @created-by T030
// @spec FR-006
// @spec FR-027
func TestMCPStdioWithDatabase(t *testing.T) {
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

	s := startMCP(t, env)
	handshake(t, s)

	s.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	list := s.recv(t)
	res, _ := list["result"].(map[string]any)
	tools, _ := res["tools"].([]any)
	// The exact tool list is checked in internal/mcpserver (TestListToolsExact).
	if !hasTool(tools, "search") {
		t.Fatalf("tools/list has no search tool: %v", list)
	}

	s.send(t, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search","arguments":{"query":"sqlite"}}}`)
	call := s.recv(t)
	if call["id"] != float64(3) {
		t.Fatalf("unexpected id in tools/call response: %v", call)
	}
	text, isErr := toolText(t, call)
	if isErr {
		t.Fatalf("search returned an error: %s", text)
	}

	s.closeAndWait(t)

	if _, err := os.Stat(filepath.Join(dataDir, "logs")); !os.IsNotExist(err) {
		t.Errorf("logs folder must not exist after mcp run, stat err = %v", err)
	}
}

// TestMCPStdioNoDatabase checks the error text when memortex.db does not exist
// and that the command creates neither the database nor the logs folder.
//
// @created-by T030
// @spec FR-005
// @spec FR-027
func TestMCPStdioNoDatabase(t *testing.T) {
	env, dataDir := mcpStdioEnv(t)
	s := startMCP(t, env)
	handshake(t, s)

	s.send(t, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search","arguments":{"query":"sqlite"}}}`)
	text, isErr := toolText(t, s.recv(t))
	if !isErr {
		t.Fatalf("want isError true, got text: %s", text)
	}
	dbPath := filepath.Join(dataDir, "memortex.db")
	want := "memortex database not found at " + dbPath + "; start the daemon: memortex run"
	if !strings.Contains(text, want) {
		t.Errorf("error text = %q, want it to contain %q", text, want)
	}

	s.closeAndWait(t)

	if _, err := os.Stat(filepath.Join(dataDir, "logs")); !os.IsNotExist(err) {
		t.Errorf("logs folder must not exist, stat err = %v", err)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Errorf("database must not be created, stat err = %v", err)
	}
}

// hasTool reports whether a tools/list result contains a tool with this name.
func hasTool(tools []any, name string) bool {
	for _, tool := range tools {
		if m, ok := tool.(map[string]any); ok && m["name"] == name {
			return true
		}
	}
	return false
}

// TestMCPStdioInstructions checks that the initialize answer of the real binary has the
// instructions, with and without a database.
//
// @created-by T001
func TestMCPStdioInstructions(t *testing.T) {
	for _, withDB := range []bool{true, false} {
		name := "no database"
		if withDB {
			name = "database"
		}
		t.Run(name, func(t *testing.T) {
			env, dataDir := mcpStdioEnv(t)
			if withDB {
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
			}

			s := startMCP(t, env)
			s.send(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"stdio-test","version":"0"}}}`)
			resp := s.recv(t)
			res, _ := resp["result"].(map[string]any)
			if text, _ := res["instructions"].(string); text == "" {
				t.Errorf("initialize answer has no instructions: %v", resp)
			}
			s.closeAndWait(t)
		})
	}
}
