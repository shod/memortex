package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// collectorSecret is a value text that must never show in an error or a
// problem of the [collectors] table.
const collectorSecret = "sekret-value"

// collectorsResolve writes content to a config file and resolves it. It returns
// the config, the file path and the Resolve error.
//
// @created-by T002
// @spec FR-001
func collectorsResolve(t *testing.T, content string) (Config, string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"}
	cfg, err := Resolve(Overrides{ConfigPath: path}, mapEnv(env), "linux", "/home/u")
	return cfg, path, err
}

// checkCollectors asserts the switches, the answer of Off for each known kind
// and the list of OffKinds.
//
// @created-by T002
// @spec FR-001
func checkCollectors(t *testing.T, got, want Collectors, offKinds []string) {
	t.Helper()
	if got != want {
		t.Errorf("Collectors = %+v, want %+v", got, want)
	}
	for _, kind := range []string{"claude_code", "codex", "cursor"} {
		if off, wantOff := got.Off(kind), slices.Contains(offKinds, kind); off != wantOff {
			t.Errorf("Off(%q) = %v, want %v", kind, off, wantOff)
		}
	}
	if kinds := got.OffKinds(); !slices.Equal(kinds, offKinds) {
		t.Errorf("OffKinds() = %v, want %v", kinds, offKinds)
	}
}

// TestCollectorsSwitches checks the resolved switches of valid [collectors]
// tables. A known key, cursor included, gives no problem.
//
// @created-by T002
// @spec FR-001
func TestCollectorsSwitches(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    Collectors
		off     []string
	}{
		{name: "empty file", content: ""},
		{name: "no table", content: "log_level = \"debug\"\n"},
		{name: "empty table", content: "[collectors]\n"},
		{name: "all true", content: "[collectors]\nclaude_code = true\ncodex = true\ncursor = true\n"},
		{
			name:    "claude_code off",
			content: "[collectors]\nclaude_code = false\n",
			want:    Collectors{ClaudeCodeOff: true},
			off:     []string{"claude_code"},
		},
		{
			name:    "codex off",
			content: "[collectors]\ncodex = false\n",
			want:    Collectors{CodexOff: true},
			off:     []string{"codex"},
		},
		{
			name:    "cursor off",
			content: "[collectors]\ncursor = false\n",
			want:    Collectors{CursorOff: true},
			off:     []string{"cursor"},
		},
		{
			name:    "all off, written in reverse order",
			content: "[collectors]\ncursor = false\ncodex = false\nclaude_code = false\n",
			want:    Collectors{ClaudeCodeOff: true, CodexOff: true, CursorOff: true},
			off:     []string{"claude_code", "codex", "cursor"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, _, err := collectorsResolve(t, c.content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			checkCollectors(t, cfg.Collectors, c.want, c.off)
			if len(cfg.CollectorProblems) != 0 {
				t.Errorf("CollectorProblems = %v, want none", cfg.CollectorProblems)
			}
		})
	}
}

// TestCollectorsOffKinds checks Off and OffKinds on hand-built values: the
// fixed order of the kinds and false for a kind without a switch.
//
// @created-by T002
// @spec FR-001
func TestCollectorsOffKinds(t *testing.T) {
	cases := []struct {
		name string
		in   Collectors
		off  []string
	}{
		{name: "zero value"},
		{name: "claude_code and cursor", in: Collectors{CursorOff: true, ClaudeCodeOff: true}, off: []string{"claude_code", "cursor"}},
		{name: "codex and cursor", in: Collectors{CursorOff: true, CodexOff: true}, off: []string{"codex", "cursor"}},
		{name: "all", in: Collectors{ClaudeCodeOff: true, CodexOff: true, CursorOff: true}, off: []string{"claude_code", "codex", "cursor"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			checkCollectors(t, c.in, c.in, c.off)
			for _, kind := range []string{"markdown", "gemini", ""} {
				if c.in.Off(kind) {
					t.Errorf("Off(%q) = true, want false", kind)
				}
			}
		})
	}
}

// TestCollectorsWrongType checks that a known key with a value that is not a
// boolean stops the start with an error that names the key and shows no value.
//
// @created-by T002
// @spec FR-010
func TestCollectorsWrongType(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		key       string
		line, col int // line 0: the position is not checked
	}{
		{name: "string", content: "[collectors]\ncodex = \"off\"\n", key: "codex", line: 2, col: 1},
		{name: "secret string", content: "[collectors]\n  claude_code = \"" + collectorSecret + "\"\n", key: "claude_code", line: 2, col: 3},
		{name: "number", content: "[collectors]\ncodex = 0\n", key: "codex", line: 2, col: 1},
		{name: "cursor array", content: "[collectors]\ncursor = [\"" + collectorSecret + "\"]\n", key: "cursor", line: 2, col: 1},
		{name: "sub-table", content: "[collectors.codex]\nenabled = \"" + collectorSecret + "\"\n", key: "codex"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, path, err := collectorsResolve(t, c.content)
			var ce *Error
			if !errors.As(err, &ce) {
				t.Fatalf("Resolve error = %v, want a *config.Error", err)
			}
			if ce.Path != path {
				t.Errorf("error Path = %q, want %q", ce.Path, path)
			}
			if want := "collectors." + c.key + ": must be true or false"; ce.Msg != want {
				t.Errorf("error Msg = %q, want %q", ce.Msg, want)
			}
			if c.line != 0 && (ce.Line != c.line || ce.Column != c.col) {
				t.Errorf("error position = %d:%d, want %d:%d", ce.Line, ce.Column, c.line, c.col)
			}
		})
	}
}

// TestCollectorsNotATable checks that a collectors key that is not a table
// stops the start with an error that names the key and shows no value.
//
// @created-by T002
// @spec FR-010
func TestCollectorsNotATable(t *testing.T) {
	cases := []struct{ name, content string }{
		{name: "boolean", content: "collectors = true\n"},
		{name: "secret string", content: "collectors = \"" + collectorSecret + "\"\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := collectorsResolve(t, c.content)
			var ce *Error
			if !errors.As(err, &ce) {
				t.Fatalf("Resolve error = %v, want a *config.Error", err)
			}
			if !strings.Contains(ce.Msg, "collectors") {
				t.Errorf("error Msg = %q, want it to name the key collectors", ce.Msg)
			}
			// The key is known, so the error must be about its type.
			if strings.Contains(ce.Msg, "unknown key") {
				t.Errorf("error Msg = %q, want a type error", ce.Msg)
			}
			if strings.Contains(ce.Error(), collectorSecret) {
				t.Errorf("error text = %q, want no value text", ce.Error())
			}
		})
	}
}

// TestCollectorsUnknownKeys checks that each unknown key of [collectors] gives
// one problem with its position and no error. The known keys still apply.
//
// @created-by T002
// @spec FR-010
func TestCollectorsUnknownKeys(t *testing.T) {
	content := "[collectors]\ngemini = false\ncodex = false\n  windsurf = \"" + collectorSecret + "\"\n"
	cfg, path, err := collectorsResolve(t, content)
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil (unknown keys go to CollectorProblems)", err)
	}
	checkCollectors(t, cfg.Collectors, Collectors{CodexOff: true}, []string{"codex"})
	if len(cfg.CollectorProblems) != 2 {
		t.Fatalf("CollectorProblems = %v, want exactly 2", cfg.CollectorProblems)
	}
	for _, want := range []struct {
		key       string
		line, col int
	}{
		{key: "collectors.gemini", line: 2, col: 1},
		{key: "collectors.windsurf", line: 4, col: 3},
	} {
		i := slices.IndexFunc(cfg.CollectorProblems, func(p *Error) bool { return strings.Contains(p.Msg, want.key) })
		if i < 0 {
			t.Errorf("CollectorProblems = %v, want one that names %s", cfg.CollectorProblems, want.key)
			continue
		}
		p := cfg.CollectorProblems[i]
		if p.Path != path {
			t.Errorf("%s: problem Path = %q, want %q", want.key, p.Path, path)
		}
		if p.Line != want.line || p.Column != want.col {
			t.Errorf("%s: problem position = %d:%d, want %d:%d", want.key, p.Line, p.Column, want.line, want.col)
		}
		if strings.Contains(p.Msg, collectorSecret) {
			t.Errorf("%s: problem Msg = %q, want no value text", want.key, p.Msg)
		}
	}
}

// TestCollectorsUnknownSubTable checks that an unknown sub-table of
// [collectors] gives one problem and no error.
//
// @created-by T002
// @spec FR-010
func TestCollectorsUnknownSubTable(t *testing.T) {
	cfg, _, err := collectorsResolve(t, "[collectors.gemini]\nenabled = \""+collectorSecret+"\"\n")
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil (unknown keys go to CollectorProblems)", err)
	}
	checkCollectors(t, cfg.Collectors, Collectors{}, nil)
	if len(cfg.CollectorProblems) != 1 {
		t.Fatalf("CollectorProblems = %v, want exactly 1", cfg.CollectorProblems)
	}
	msg := cfg.CollectorProblems[0].Msg
	if !strings.Contains(msg, "collectors.gemini") || strings.Contains(msg, collectorSecret) {
		t.Errorf("problem Msg = %q, want it to name collectors.gemini and show no value", msg)
	}
}

// TestCollectorsSubTablePosition checks that a sub-table of [collectors] gets
// the position of its header, in the error of a known key and in the problem of
// an unknown key.
//
// @created-by T003
// @spec FR-010
func TestCollectorsSubTablePosition(t *testing.T) {
	_, _, err := collectorsResolve(t, "log_level = \"info\"\n  [collectors.codex]\nenabled = true\n")
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("Resolve error = %v, want a *config.Error", err)
	}
	if ce.Line != 2 || ce.Column != 3 {
		t.Errorf("error position = %d:%d, want 2:3", ce.Line, ce.Column)
	}

	cfg, _, err := collectorsResolve(t, "[collectors]\ncodex = true\n[collectors.gemini]\nenabled = true\n")
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil", err)
	}
	if len(cfg.CollectorProblems) != 1 {
		t.Fatalf("CollectorProblems = %v, want exactly 1", cfg.CollectorProblems)
	}
	if p := cfg.CollectorProblems[0]; p.Line != 3 || p.Column != 1 {
		t.Errorf("problem position = %d:%d, want 3:1", p.Line, p.Column)
	}
}
