package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeHome builds a fake home folder with the real Claude Code layout.
// A nil argument skips that file.
func writeHome(t *testing.T, claudeJSON, settings []byte) string {
	t.Helper()
	home := t.TempDir()
	if claudeJSON != nil {
		if err := os.WriteFile(filepath.Join(home, ".claude.json"), claudeJSON, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if settings != nil {
		dir := filepath.Join(home, ".claude")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), settings, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// @created-by T007
func TestClaudeCodeMCPEntryUserScope(t *testing.T) {
	a := newClaudeCode(writeHome(t, fixture(t, "claude.json"), nil))
	got, err := a.MCPEntry()
	if err != nil {
		t.Fatalf("MCPEntry error: %v", err)
	}
	if !got.Found {
		t.Fatal("Found = false, want true")
	}
	if got.Scope != "user" {
		t.Errorf("Scope = %q, want user", got.Scope)
	}
	if got.Command != "/usr/local/bin/memortex" {
		t.Errorf("Command = %q", got.Command)
	}
	if len(got.Args) != 1 || got.Args[0] != "mcp" {
		t.Errorf("Args = %v, want [mcp]", got.Args)
	}
	if !strings.HasSuffix(got.Source, ".claude.json") {
		t.Errorf("Source = %q, want suffix .claude.json", got.Source)
	}
}

// @created-by T007
func TestClaudeCodeMCPEntryProjectScope(t *testing.T) {
	// Remove the user-scope entry so only the project entry is left.
	data := string(fixture(t, "claude.json"))
	start := strings.Index(data, `"mcpServers"`)
	end := strings.Index(data, `"projects"`)
	if start < 0 || end < 0 || start > end {
		t.Fatal("unexpected fixture layout")
	}
	data = data[:start] + data[end:]
	a := newClaudeCode(writeHome(t, []byte(data), nil))
	got, err := a.MCPEntry()
	if err != nil {
		t.Fatalf("MCPEntry error: %v", err)
	}
	if !got.Found {
		t.Fatal("Found = false, want true")
	}
	if got.Scope != "project" {
		t.Errorf("Scope = %q, want project", got.Scope)
	}
	if got.Command != `C:\tools\memortex.exe` {
		t.Errorf("Command = %q", got.Command)
	}
	if !strings.HasSuffix(got.Source, ".claude.json") {
		t.Errorf("Source = %q, want suffix .claude.json", got.Source)
	}
}

// @created-by T007
func TestClaudeCodeMCPEntryNoEntry(t *testing.T) {
	a := newClaudeCode(writeHome(t, fixture(t, "claude_no_entry.json"), nil))
	got, err := a.MCPEntry()
	if err != nil {
		t.Fatalf("MCPEntry error: %v", err)
	}
	if got.Found {
		t.Errorf("Found = true, want false: %+v", got)
	}
}

// @created-by T007
func TestClaudeCodeMCPEntryMissingFile(t *testing.T) {
	a := newClaudeCode(t.TempDir())
	got, err := a.MCPEntry()
	if err != nil {
		t.Fatalf("MCPEntry error for a missing file: %v", err)
	}
	if got.Found {
		t.Errorf("Found = true, want false: %+v", got)
	}
}

// @created-by T007
func TestClaudeCodeHookFound(t *testing.T) {
	a := newClaudeCode(writeHome(t, nil, fixture(t, "settings_hook.json")))
	got, err := a.Hook()
	if err != nil {
		t.Fatalf("Hook error: %v", err)
	}
	if !got.Found {
		t.Fatal("Found = false, want true")
	}
	if !strings.Contains(got.Command, "memortex") {
		t.Errorf("Command = %q, want it to contain memortex", got.Command)
	}
	if !strings.HasSuffix(got.Source, "settings.json") {
		t.Errorf("Source = %q, want suffix settings.json", got.Source)
	}
}

// @created-by T007
func TestClaudeCodeHookNotFound(t *testing.T) {
	a := newClaudeCode(writeHome(t, nil, fixture(t, "settings_no_hook.json")))
	got, err := a.Hook()
	if err != nil {
		t.Fatalf("Hook error: %v", err)
	}
	if got.Found {
		t.Errorf("Found = true, want false: %+v", got)
	}
}

// @created-by T007
func TestClaudeCodeHookMissingFile(t *testing.T) {
	a := newClaudeCode(t.TempDir())
	got, err := a.Hook()
	if err != nil {
		t.Fatalf("Hook error for a missing file: %v", err)
	}
	if got.Found {
		t.Errorf("Found = true, want false: %+v", got)
	}
}

// @created-by T007
func TestClaudeCodeAcceptsUTF8BOM(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	home := writeHome(t,
		append(append([]byte{}, bom...), fixture(t, "claude.json")...),
		append(append([]byte{}, bom...), fixture(t, "settings_hook.json")...))
	a := newClaudeCode(home)

	entry, err := a.MCPEntry()
	if err != nil || !entry.Found {
		t.Errorf("MCPEntry with BOM: found=%v err=%v", entry.Found, err)
	}
	hook, err := a.Hook()
	if err != nil || !hook.Found {
		t.Errorf("Hook with BOM: found=%v err=%v", hook.Found, err)
	}
}

// @created-by T007
func TestClaudeCodeInvalidJSONHidesContent(t *testing.T) {
	const marker = "SECRET-MARKER-7f3a9c"
	broken := []byte(`{"mcpServers": ` + marker + ` not json`)
	a := newClaudeCode(writeHome(t, broken, broken))

	_, err := a.MCPEntry()
	if err == nil {
		t.Fatal("MCPEntry: want an error for invalid JSON")
	}
	if strings.Contains(err.Error(), marker) {
		t.Errorf("MCPEntry error leaks file content: %v", err)
	}
	_, err = a.Hook()
	if err == nil {
		t.Fatal("Hook: want an error for invalid JSON")
	}
	if strings.Contains(err.Error(), marker) {
		t.Errorf("Hook error leaks file content: %v", err)
	}
}

// @created-by T007
func TestDetectFindsClaudeCode(t *testing.T) {
	home := writeHome(t, fixture(t, "claude.json"), fixture(t, "settings_hook.json"))
	got := Detect(home)
	if len(got) != 1 {
		t.Fatalf("Detect returned %d agents, want 1", len(got))
	}
	if got[0].Name() != "claude-code" {
		t.Errorf("Name = %q, want claude-code", got[0].Name())
	}
	if !got[0].Installed() {
		t.Error("Installed = false, want true")
	}
	if !strings.HasSuffix(got[0].SettingsPath(), "settings.json") {
		t.Errorf("SettingsPath = %q", got[0].SettingsPath())
	}
}

// @created-by T007
func TestDetectEmptyHome(t *testing.T) {
	if got := Detect(t.TempDir()); len(got) != 0 {
		t.Errorf("Detect on an empty home returned %d agents, want 0", len(got))
	}
}
