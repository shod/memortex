package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fixture returns the path of a file in testdata.
//
// @created-by T008
func fixture(name string) string { return filepath.Join("testdata", name) }

// wantError asserts that err is a *Error with the given path, line
// and a message that contains msgPart. Column is checked only when wantCol > 0.
//
// @created-by T008
func wantError(t *testing.T, err error, path string, line, wantCol int, msgPart string) {
	t.Helper()
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("error = %v (%T), want *Error", err, err)
	}
	if ce.Path != path {
		t.Errorf("Path = %q, want %q", ce.Path, path)
	}
	if ce.Line != line {
		t.Errorf("Line = %d, want %d", ce.Line, line)
	}
	if wantCol > 0 && ce.Column != wantCol {
		t.Errorf("Column = %d, want %d", ce.Column, wantCol)
	}
	if ce.Msg == "" || !strings.Contains(ce.Msg, msgPart) {
		t.Errorf("Msg = %q, want it to contain %q", ce.Msg, msgPart)
	}
}

// TestErrorFormat checks the text of Error.
//
// @created-by T008
// @spec FR-009
func TestErrorFormat(t *testing.T) {
	withPos := &Error{Path: "c.toml", Line: 3, Column: 7, Msg: "bad"}
	if got, want := withPos.Error(), "config error: c.toml:3:7: bad"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	noPos := &Error{Path: "c.toml", Msg: "bad"}
	if got, want := noPos.Error(), "config error: c.toml: bad"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestLoadMissingFile checks that a missing file gives defaults (an empty File).
//
// @created-by T008
// @spec FR-009
func TestLoadMissingFile(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "absent.toml"))
	if err != nil {
		t.Fatalf("Load(missing) error = %v, want nil", err)
	}
	if !reflect.DeepEqual(got, File{}) {
		t.Errorf("Load(missing) = %+v, want zero File", got)
	}
}

// TestLoadEmpty checks that a file with no keys sets nothing.
//
// @created-by T008
// @spec FR-009
func TestLoadEmpty(t *testing.T) {
	got, err := Load(fixture("empty.toml"))
	if err != nil {
		t.Fatalf("Load(empty) error = %v", err)
	}
	if !reflect.DeepEqual(got, File{}) {
		t.Errorf("Load(empty) = %+v, want zero File", got)
	}
}

// TestLoadValid checks that every key of valid.toml is decoded.
//
// @created-by T008
// @spec FR-009
func TestLoadValid(t *testing.T) {
	got, err := Load(fixture("valid.toml"))
	if err != nil {
		t.Fatalf("Load(valid) error = %v", err)
	}
	if got.DataDir == nil || *got.DataDir != `D:\brain data\tést` {
		t.Errorf("DataDir = %v", got.DataDir)
	}
	if got.LogLevel == nil || *got.LogLevel != "debug" {
		t.Errorf("LogLevel = %v", got.LogLevel)
	}
	if got.LogMaxSizeMB == nil || *got.LogMaxSizeMB != 20 {
		t.Errorf("LogMaxSizeMB = %v", got.LogMaxSizeMB)
	}
	if got.LogMaxFiles == nil || *got.LogMaxFiles != 7 {
		t.Errorf("LogMaxFiles = %v", got.LogMaxFiles)
	}
	if got.ShutdownTimeout == nil || *got.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %v", got.ShutdownTimeout)
	}
}

// TestLoadBadFixtures checks that each bad fixture gives a *Error with
// the file path, a line and a message.
//
// Line rule: all fixtures keep the faulty key on line 1, so Load must report
// line 1 (for a semantic error such as an out-of-range value it finds the key
// line itself).
//
// @created-by T008
// @spec FR-009
func TestLoadBadFixtures(t *testing.T) {
	tests := []struct {
		file    string
		line    int
		msgPart string
	}{
		{"unknown-key.toml", 1, "log_format"},
		{"bad-type.toml", 1, "log_max_files"},
		{"bad-level.toml", 1, "log_level"},
		{"syntax-error.toml", 1, ""},
		{"out-of-range.toml", 1, "log_max_size_mb"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			path := fixture(tt.file)
			_, err := Load(path)
			wantError(t, err, path, tt.line, 0, tt.msgPart)
		})
	}
}

// TestLoadRanges checks the boundaries of every numeric, duration and level
// setting. The error must name the key.
//
// @created-by T008
// @spec FR-009
func TestLoadRanges(t *testing.T) {
	tests := []struct {
		name    string
		content string
		key     string
		ok      bool
	}{
		{"size min", "log_max_size_mb = 1\n", "log_max_size_mb", true},
		{"size max", "log_max_size_mb = 1024\n", "log_max_size_mb", true},
		{"size zero", "log_max_size_mb = 0\n", "log_max_size_mb", false},
		{"size over", "log_max_size_mb = 1025\n", "log_max_size_mb", false},
		{"files min", "log_max_files = 1\n", "log_max_files", true},
		{"files max", "log_max_files = 100\n", "log_max_files", true},
		{"files zero", "log_max_files = 0\n", "log_max_files", false},
		{"files over", "log_max_files = 101\n", "log_max_files", false},
		{"timeout min", "shutdown_timeout = \"1s\"\n", "shutdown_timeout", true},
		{"timeout max", "shutdown_timeout = \"120s\"\n", "shutdown_timeout", true},
		{"timeout under", "shutdown_timeout = \"999ms\"\n", "shutdown_timeout", false},
		{"timeout over", "shutdown_timeout = \"121s\"\n", "shutdown_timeout", false},
		{"timeout not duration", "shutdown_timeout = \"soon\"\n", "shutdown_timeout", false},
		{"level debug", "log_level = \"debug\"\n", "log_level", true},
		{"level info", "log_level = \"info\"\n", "log_level", true},
		{"level warn", "log_level = \"warn\"\n", "log_level", true},
		{"level error", "log_level = \"error\"\n", "log_level", true},
		{"level upper", "log_level = \"INFO\"\n", "log_level", false},
		{"level unknown", "log_level = \"trace\"\n", "log_level", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			if tt.ok {
				if err != nil {
					t.Fatalf("Load error = %v, want nil", err)
				}
				return
			}
			wantError(t, err, path, 1, 0, tt.key)
		})
	}
}

// TestResolveDefaults checks the defaults when nothing is set and no file exists.
//
// @created-by T008
// @spec FR-009
// @spec FR-010
func TestResolveDefaults(t *testing.T) {
	env := mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
	got, err := Resolve(Overrides{}, env, "linux", "/home/u")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	want := Config{
		ConfigPath:              "/cfg/memortex/config.toml",
		DataDir:                 "/data/memortex",
		LogLevel:                "info",
		LogMaxSizeMB:            10,
		LogMaxFiles:             5,
		ShutdownTimeout:         10 * time.Second,
		APIPort:                 47821,
		PanelPort:               47822,
		InstanceName:            defaultInstanceName(),
		InstanceMode:            "normal",
		MCPDefaultScope:         "all",
		MarkdownMaxSegmentChars: DefaultMarkdownMaxSegmentChars,
		MarkdownMaxFileBytes:    DefaultMarkdownMaxFileBytes,
		Due:                     defaultDue(),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Resolve = %+v, want %+v", got, want)
	}
}

// TestResolveFileValues checks that file values replace defaults and that the
// config path is taken from the flag.
//
// @created-by T008
// @spec FR-009
func TestResolveFileValues(t *testing.T) {
	path := fixture("valid.toml")
	got, err := Resolve(Overrides{ConfigPath: path}, mapEnv(nil), "linux", "/home/u")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	want := Config{
		ConfigPath:              path,
		DataDir:                 `D:\brain data\tést`,
		LogLevel:                "debug",
		LogMaxSizeMB:            20,
		LogMaxFiles:             7,
		ShutdownTimeout:         15 * time.Second,
		APIPort:                 47821,
		PanelPort:               47822,
		InstanceName:            defaultInstanceName(),
		InstanceMode:            "normal",
		MCPDefaultScope:         "all",
		MarkdownMaxSegmentChars: DefaultMarkdownMaxSegmentChars,
		MarkdownMaxFileBytes:    DefaultMarkdownMaxFileBytes,
		Due:                     defaultDue(),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Resolve = %+v, want %+v", got, want)
	}
}

// TestResolveConfigPathPriority checks flag > MEMORTEX_CONFIG > default path.
//
// @created-by T008
// @spec FR-010
func TestResolveConfigPathPriority(t *testing.T) {
	base := map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"}
	withEnv := map[string]string{
		"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data",
		"MEMORTEX_CONFIG": fixture("empty.toml"),
	}
	tests := []struct {
		name  string
		flags Overrides
		env   map[string]string
		want  string
	}{
		{"default", Overrides{}, base, "/cfg/memortex/config.toml"},
		{"env over default", Overrides{}, withEnv, fixture("empty.toml")},
		{"flag over env", Overrides{ConfigPath: fixture("valid.toml")}, withEnv, fixture("valid.toml")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.flags, mapEnv(tt.env), "linux", "/home/u")
			if err != nil {
				t.Fatalf("Resolve error = %v", err)
			}
			if got.ConfigPath != tt.want {
				t.Errorf("ConfigPath = %q, want %q", got.ConfigPath, tt.want)
			}
		})
	}
}

// TestResolvePriority checks flag > environment > file > default for the data
// folder and the log level.
//
// @created-by T008
// @spec FR-010
func TestResolvePriority(t *testing.T) {
	file := fixture("valid.toml") // data_dir = D:\brain data\tést, log_level = debug
	empty := fixture("empty.toml")
	tests := []struct {
		name      string
		flags     Overrides
		env       map[string]string
		wantDir   string
		wantLevel string
	}{
		{"default", Overrides{ConfigPath: empty}, nil, "/home/u/.local/share/memortex", "info"},
		{"file over default", Overrides{ConfigPath: file}, nil, `D:\brain data\tést`, "debug"},
		{
			"env over file",
			Overrides{ConfigPath: file},
			map[string]string{"MEMORTEX_DATA_DIR": "/env/data", "MEMORTEX_LOG_LEVEL": "warn"},
			"/env/data", "warn",
		},
		{
			"flag over env",
			Overrides{ConfigPath: file, DataDir: "/flag/data", LogLevel: "error"},
			map[string]string{"MEMORTEX_DATA_DIR": "/env/data", "MEMORTEX_LOG_LEVEL": "warn"},
			"/flag/data", "error",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.flags, mapEnv(tt.env), "linux", "/home/u")
			if err != nil {
				t.Fatalf("Resolve error = %v", err)
			}
			if got.DataDir != tt.wantDir {
				t.Errorf("DataDir = %q, want %q", got.DataDir, tt.wantDir)
			}
			if got.LogLevel != tt.wantLevel {
				t.Errorf("LogLevel = %q, want %q", got.LogLevel, tt.wantLevel)
			}
		})
	}
}

// TestResolveEmptyEnvIgnored checks that empty environment values are ignored.
//
// @created-by T008
// @spec FR-010
func TestResolveEmptyEnvIgnored(t *testing.T) {
	env := map[string]string{
		"MEMORTEX_CONFIG": "", "MEMORTEX_DATA_DIR": "", "MEMORTEX_LOG_LEVEL": "",
	}
	got, err := Resolve(Overrides{ConfigPath: fixture("valid.toml")}, mapEnv(env), "linux", "/home/u")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if got.DataDir != `D:\brain data\tést` || got.LogLevel != "debug" {
		t.Errorf("empty env must fall through to the file: got dir %q level %q", got.DataDir, got.LogLevel)
	}

	// An empty MEMORTEX_CONFIG must not replace the default config path.
	env2 := map[string]string{"MEMORTEX_CONFIG": "", "XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"}
	got, err = Resolve(Overrides{}, mapEnv(env2), "linux", "/home/u")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if got.ConfigPath != "/cfg/memortex/config.toml" {
		t.Errorf("ConfigPath = %q, want the default path", got.ConfigPath)
	}
}

// TestResolveBadValues checks that a bad level from a flag or from the
// environment gives a *Error without a line, and that a bad file gives
// an error with its path and line.
//
// @created-by T008
// @spec FR-009
// @spec FR-010
func TestResolveBadValues(t *testing.T) {
	empty := fixture("empty.toml")
	t.Run("flag level", func(t *testing.T) {
		_, err := Resolve(Overrides{ConfigPath: empty, LogLevel: "loud"}, mapEnv(nil), "linux", "/home/u")
		var ce *Error
		if !errors.As(err, &ce) {
			t.Fatalf("error = %v, want *Error", err)
		}
		if ce.Line != 0 || !strings.Contains(ce.Msg, "log level") {
			t.Errorf("got Line %d Msg %q", ce.Line, ce.Msg)
		}
	})
	t.Run("env level", func(t *testing.T) {
		env := map[string]string{"MEMORTEX_LOG_LEVEL": "loud"}
		_, err := Resolve(Overrides{ConfigPath: empty}, mapEnv(env), "linux", "/home/u")
		var ce *Error
		if !errors.As(err, &ce) {
			t.Fatalf("error = %v, want *Error", err)
		}
		if ce.Line != 0 || !strings.Contains(ce.Msg, "log level") {
			t.Errorf("got Line %d Msg %q", ce.Line, ce.Msg)
		}
	})
	t.Run("bad file", func(t *testing.T) {
		path := fixture("unknown-key.toml")
		_, err := Resolve(Overrides{ConfigPath: path}, mapEnv(nil), "linux", "/home/u")
		wantError(t, err, path, 1, 0, "log_format")
	})
}

// TestLoadQuotedKeyPosition checks that a quoted key gets its real position.
//
// @spec FR-010
func TestLoadQuotedKeyPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "# comment\n  \"log_level\" = \"verbose\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	wantError(t, err, path, 2, 3, "log_level")
}

// TestKeyPositionNotFound checks that an unknown position is 0, 0, so the
// error text has no ":<line>:<column>".
//
// @spec FR-010
func TestKeyPositionNotFound(t *testing.T) {
	if line, col := keyPosition([]byte("log_levelx = 1\n"), "log_level"); line != 0 || col != 0 {
		t.Fatalf("keyPosition = %d:%d, want 0:0", line, col)
	}
	if line, col := keyPosition([]byte("x = 1\n'log_level' = \"v\"\n"), "log_level"); line != 2 || col != 1 {
		t.Fatalf("keyPosition single-quoted = %d:%d, want 2:1", line, col)
	}
	e := &Error{Path: "c.toml", Msg: "log_level: bad"}
	if got, want := e.Error(), "config error: c.toml: log_level: bad"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

// TestAPIPort checks the api_port key: default when absent, 0 (API off),
// the 1024..65535 range, and the error position.
//
// @created-by T002
// @spec FR-001
func TestAPIPort(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    int
		ok      bool
	}{
		{"absent", "", 47821, true},
		{"zero is off", "api_port = 0\n", 0, true},
		{"min", "api_port = 1024\n", 1024, true},
		{"max", "api_port = 65535\n", 65535, true},
		{"custom", "api_port = 50000\n", 50000, true},
		{"one", "api_port = 1\n", 0, false},
		{"below min", "api_port = 1023\n", 0, false},
		{"above max", "api_port = 65536\n", 0, false},
		{"negative", "api_port = -1\n", 0, false},
		{"string", "api_port = \"8080\"\n", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			env := mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
			got, err := Resolve(Overrides{ConfigPath: path}, env, "linux", "/home/u")
			if !tt.ok {
				wantError(t, err, path, 1, 0, "api_port")
				var ce *Error
				if errors.As(err, &ce) && ce.Column < 1 {
					t.Errorf("Column = %d, want a known column", ce.Column)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if got.APIPort != tt.want {
				t.Errorf("APIPort = %d, want %d", got.APIPort, tt.want)
			}
		})
	}
}

// TestPanelPort checks the panel_port key: default 47822 when absent, the
// 1024..65535 range, and the key name in the error.
//
// @created-by T005
// @spec FR-004
func TestPanelPort(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    int
		ok      bool
	}{
		{"absent", "", 47822, true},
		{"min", "panel_port = 1024\n", 1024, true},
		{"max", "panel_port = 65535\n", 65535, true},
		{"custom", "panel_port = 50000\n", 50000, true},
		{"below min", "panel_port = 80\n", 0, false},
		{"above max", "panel_port = 70000\n", 0, false},
		{"zero", "panel_port = 0\n", 0, false},
		{"string", "panel_port = \"8080\"\n", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			env := mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
			got, err := Resolve(Overrides{ConfigPath: path}, env, "linux", "/home/u")
			if !tt.ok {
				wantError(t, err, path, 1, 0, "panel_port")
				return
			}
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if got.PanelPort != tt.want {
				t.Errorf("PanelPort = %d, want %d", got.PanelPort, tt.want)
			}
		})
	}
}

// TestPanelPortDiffersFromAPIPort checks that panel_port equal to api_port is a
// config error, also when api_port is set to a custom value.
//
// @created-by T005
// @spec FR-004
func TestPanelPortDiffersFromAPIPort(t *testing.T) {
	tests := []struct {
		name    string
		content string
		ok      bool
	}{
		{"equal custom", "api_port = 50000\npanel_port = 50000\n", false},
		{"equal to api default", "panel_port = 47821\n", false},
		{"different", "api_port = 50000\npanel_port = 50001\n", true},
		{"api off", "api_port = 0\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			env := mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
			_, err := Resolve(Overrides{ConfigPath: path}, env, "linux", "/home/u")
			if tt.ok {
				if err != nil {
					t.Fatalf("Resolve error = %v, want nil", err)
				}
				return
			}
			var ce *Error
			if !errors.As(err, &ce) {
				t.Fatalf("error = %v (%T), want *Error", err, err)
			}
			want := "panel_port must differ from api_port"
			if !strings.Contains(ce.Msg, want) {
				t.Errorf("Msg = %q, want it to contain %q", ce.Msg, want)
			}
		})
	}
}

// writeWorktreeConfig writes content to a temp config.toml and resolves it.
//
// @created-by T007
func writeWorktreeConfig(t *testing.T, content string) (Config, string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
	cfg, err := Resolve(Overrides{ConfigPath: path}, env, "linux", "/home/u")
	return cfg, path, err
}

// TestWorktreeRootsValid checks that valid entries resolve as they are written.
// The TOML input is literal text, so the tests pass on every OS.
//
// @created-by T007
// @spec FR-004
// @spec FR-005
func TestWorktreeRootsValid(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{"not set", "", nil},
		{"no projects table", "log_level = 'info'\n", nil},
		{"empty list", "[projects]\nworktree_roots = []\n", nil},
		{
			"four forms",
			`[projects]
worktree_roots = ['C:\Work\orca', 'C:/Work/orca/', '/home/alex/orca', '\\server\share\orca']
`,
			[]string{`C:\Work\orca`, `C:/Work/orca/`, `/home/alex/orca`, `\\server\share\orca`},
		},
		{
			"empty and blank entries are dropped",
			"[projects]\nworktree_roots = ['', '   ', '/home/alex/orca']\n",
			[]string{`/home/alex/orca`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := writeWorktreeConfig(t, tt.content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if len(cfg.WorktreeRoots) != len(tt.want) {
				t.Fatalf("WorktreeRoots = %q, want %q", cfg.WorktreeRoots, tt.want)
			}
			for i := range tt.want {
				if cfg.WorktreeRoots[i] != tt.want[i] {
					t.Errorf("WorktreeRoots[%d] = %q, want %q", i, cfg.WorktreeRoots[i], tt.want[i])
				}
			}
		})
	}
}

// TestWorktreeRootsInvalid checks the error for relative paths, drive roots and
// unknown keys. The error line is the line of worktree_roots.
//
// @created-by T007
// @spec FR-004
// @spec FR-010
func TestWorktreeRootsInvalid(t *testing.T) {
	tests := []struct {
		name    string
		content string
		msg     string
	}{
		{"relative name", "[projects]\nworktree_roots = ['orca']\n", `projects.worktree_roots: "orca" is not an absolute path`},
		{"relative dot", `[projects]
worktree_roots = ['.\orca']
`, `projects.worktree_roots: ".\orca" is not an absolute path`},
		{"relative two parts", `[projects]
worktree_roots = ['Work\orca']
`, `projects.worktree_roots: "Work\orca" is not an absolute path`},
		{"after valid entry", "[projects]\nworktree_roots = ['/home/alex/orca', 'orca']\n", `"orca" is not an absolute path`},
		{"drive root with slash", `[projects]
worktree_roots = ['C:\']
`, `projects.worktree_roots: "C:\" is a drive root`},
		{"drive letter only", "[projects]\nworktree_roots = ['C:']\n", `projects.worktree_roots: "C:" is a drive root`},
		{"unix root", "[projects]\nworktree_roots = ['/']\n", `projects.worktree_roots: "/" is a drive root`},
		{"unc share only", `[projects]
worktree_roots = ['\\server\share']
`, `projects.worktree_roots: "\\server\share" is a drive root`},
		{"single leading backslash", `[projects]
worktree_roots = ['\Work\orca']
`, `projects.worktree_roots: "\Work\orca" is not an absolute path`},
		{"drive root with dotdot", `[projects]
worktree_roots = ['C:\..']
`, `projects.worktree_roots: "C:\.." is not an absolute path`},
		{"unix root with dotdot", "[projects]\nworktree_roots = ['/..']\n", `projects.worktree_roots: "/.." is not an absolute path`},
		{"trailing dot segment", `[projects]
worktree_roots = ['C:\Work\.']
`, `projects.worktree_roots: "C:\Work\." is not an absolute path`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			wantError(t, err, path, 2, 0, tt.msg)
		})
	}
}

// TestWorktreeRootsErrorText checks the full error text against the contract:
// the key appears once, with the line and column of worktree_roots.
//
// @created-by T007
// @spec FR-009
// @spec FR-010
func TestWorktreeRootsErrorText(t *testing.T) {
	_, path, err := writeWorktreeConfig(t, "[projects]\nworktree_roots = ['orca']\n")
	if err == nil {
		t.Fatal("Resolve error = nil, want an error")
	}
	want := "config error: " + path + `:2:1: projects.worktree_roots: "orca" is not an absolute path`
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestWorktreeRootsUnknownKey checks that an unknown key in [projects] is an
// error with its position.
//
// @created-by T007
// @spec FR-010
func TestWorktreeRootsUnknownKey(t *testing.T) {
	_, path, err := writeWorktreeConfig(t, "[projects]\nbogus = 1\n")
	wantError(t, err, path, 2, 0, "unknown key projects.bogus")
}

// TestObsidianDirValid checks that a missing table, a missing key and an empty
// value turn the export off, and that absolute Windows and Linux paths are kept
// as written.
//
// @created-by T004
// @spec FR-001
func TestObsidianDirValid(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"no export table", "", ""},
		{"table without key", "[export]\n", ""},
		{"empty value", "[export]\nobsidian_dir = ''\n", ""},
		{
			"absolute Windows path",
			"[export]\nobsidian_dir = 'C:" + `\Users\me\Obsidian\Brain\memortex` + "'\n",
			`C:\Users\me\Obsidian\Brain\memortex`,
		},
		{
			"absolute Linux path",
			"[export]\nobsidian_dir = '/home/me/Obsidian/Brain/memortex'\n",
			"/home/me/Obsidian/Brain/memortex",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := writeWorktreeConfig(t, tt.content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if cfg.ObsidianDir != tt.want {
				t.Errorf("ObsidianDir = %q, want %q", cfg.ObsidianDir, tt.want)
			}
		})
	}
}

// TestObsidianDirInvalid checks the exact contract messages for a relative
// path, a drive root and a folder inside data_dir. The error points at the
// obsidian_dir key.
//
// @created-by T004
// @spec FR-001
func TestObsidianDirInvalid(t *testing.T) {
	tests := []struct {
		name    string
		content string
		msg     string
	}{
		{"relative name", "[export]\nobsidian_dir = 'vault'\n", "export.obsidian_dir must be an absolute path"},
		{"relative dot", "[export]\nobsidian_dir = './vault'\n", "export.obsidian_dir must be an absolute path"},
		{"relative Windows", "[export]\nobsidian_dir = 'Obsidian" + `\` + "Brain'\n", "export.obsidian_dir must be an absolute path"},
		{"Windows drive root", "[export]\nobsidian_dir = 'C:" + `\` + "'\n", "export.obsidian_dir must not be a drive root"},
		{"Linux root", "[export]\nobsidian_dir = '/'\n", "export.obsidian_dir must not be a drive root"},
		{
			"inside data_dir",
			"data_dir = '/data/brain'\n[export]\nobsidian_dir = '/data/brain/export'\n",
			"export.obsidian_dir must not be inside data_dir",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			var ce *Error
			if !errors.As(err, &ce) {
				t.Fatalf("error = %v (%T), want *Error", err, err)
			}
			wantLine := 2
			if strings.HasPrefix(tt.content, "data_dir") {
				wantLine = 3
			}
			wantError(t, err, path, wantLine, 1, tt.msg)
		})
	}
}

// TestObsidianDirUnknownKey checks that an unknown key in [export] is an error
// with its position.
//
// @created-by T004
// @spec FR-001
func TestObsidianDirUnknownKey(t *testing.T) {
	_, path, err := writeWorktreeConfig(t, "[export]\nbogus = 1\n")
	wantError(t, err, path, 2, 0, "unknown key export.bogus")
}

// TestCheckExportDir checks the rules the export command applies to --dir.
//
// @created-by T023
// @spec FR-001
func TestCheckExportDir(t *testing.T) {
	cases := []struct {
		name, dir, data, want string
	}{
		{"empty is fine", "", `C:\data`, ""},
		{"relative", "rel/path", `C:\data`, "must be an absolute path"},
		{"drive root", `C:\`, `C:\data`, "must not be a drive root"},
		{"inside data dir", `C:\data\vault`, `C:\data`, "must not be inside data_dir"},
		{"data dir itself", `c:\data`, `C:\data\`, "must not be inside data_dir"},
		{"outside", `C:\vault`, `C:\data`, ""},
		{"posix outside", "/home/u/vault", "/home/u/.brain", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CheckExportDir(c.dir, c.data); got != c.want {
				t.Errorf("CheckExportDir(%q, %q) = %q, want %q", c.dir, c.data, got, c.want)
			}
		})
	}
}

// syncConfig resolves a config file in testdata.
//
// @created-by T012
func syncConfig(t *testing.T, name string) (Config, string, error) {
	t.Helper()
	path := fixture(name)
	env := mapEnv(map[string]string{"XDG_CONFIG_HOME": "/cfg", "XDG_DATA_HOME": "/data"})
	cfg, err := Resolve(Overrides{ConfigPath: path}, env, "linux", "/home/u")
	return cfg, path, err
}

// TestSyncValidFixture checks that [instance] and [sync] are read, with the
// two filters as lists.
//
// @created-by T012
// @spec FR-002
// @spec FR-014
func TestSyncValidFixture(t *testing.T) {
	cfg, _, err := syncConfig(t, "sync-valid.toml")
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil", err)
	}
	if cfg.InstanceName != "home-pc" {
		t.Errorf("InstanceName = %q, want %q", cfg.InstanceName, "home-pc")
	}
	if cfg.SyncDir != "/home/me/sync" {
		t.Errorf("SyncDir = %q, want %q", cfg.SyncDir, "/home/me/sync")
	}
	if want := []string{"acme-b2c", "acme-store"}; !reflect.DeepEqual(cfg.SyncImportProjects, want) {
		t.Errorf("SyncImportProjects = %q, want %q", cfg.SyncImportProjects, want)
	}
	if want := []string{"personal"}; !reflect.DeepEqual(cfg.SyncImportNamespaces, want) {
		t.Errorf("SyncImportNamespaces = %q, want %q", cfg.SyncImportNamespaces, want)
	}
	if want := []string{"acme-b2c"}; !reflect.DeepEqual(cfg.SyncExportProjects, want) {
		t.Errorf("SyncExportProjects = %q, want %q", cfg.SyncExportProjects, want)
	}
}

// TestSyncExportProjects checks that sync.export_projects loads in order
// without trimming, that an absent key gives a nil list, and that a value that
// is not a list is an error with its position.
//
// @created-by T004
func TestSyncExportProjects(t *testing.T) {
	t.Run("list keeps order", func(t *testing.T) {
		cfg, path, err := writeWorktreeConfig(t, "[sync]\nexport_projects = ['a', ' b ']\n")
		if err != nil {
			t.Fatalf("Resolve error = %v, want nil", err)
		}
		want := []string{"a", " b "}
		if !reflect.DeepEqual(cfg.SyncExportProjects, want) {
			t.Errorf("Config.SyncExportProjects = %q, want %q", cfg.SyncExportProjects, want)
		}
		file, err := Load(path)
		if err != nil {
			t.Fatalf("Load error = %v, want nil", err)
		}
		if !reflect.DeepEqual(file.SyncExportProjects, want) {
			t.Errorf("File.SyncExportProjects = %q, want %q", file.SyncExportProjects, want)
		}
	})
	t.Run("absent key is nil", func(t *testing.T) {
		cfg, path, err := writeWorktreeConfig(t, "[sync]\ndir = ''\n")
		if err != nil {
			t.Fatalf("Resolve error = %v, want nil", err)
		}
		if cfg.SyncExportProjects != nil {
			t.Errorf("Config.SyncExportProjects = %#v, want nil", cfg.SyncExportProjects)
		}
		file, err := Load(path)
		if err != nil {
			t.Fatalf("Load error = %v, want nil", err)
		}
		if file.SyncExportProjects != nil {
			t.Errorf("File.SyncExportProjects = %#v, want nil", file.SyncExportProjects)
		}
	})
	t.Run("not a list is an error", func(t *testing.T) {
		_, path, err := writeWorktreeConfig(t, "[sync]\nexport_projects = 'a'\n")
		wantError(t, err, path, 2, 0, "invalid value for sync.export_projects")
		var ce *Error
		if errors.As(err, &ce) && ce.Column < 1 {
			t.Errorf("Column = %d, want >= 1", ce.Column)
		}
	})
}

// TestInstanceNameDefault checks that an absent name is the host name.
//
// @created-by T012
// @spec FR-002
func TestInstanceNameDefault(t *testing.T) {
	host, err := os.Hostname()
	if err != nil || host == "" {
		t.Skipf("no host name: %v", err)
	}
	for _, content := range []string{"", "[instance]\n", "[sync]\ndir = ''\n"} {
		cfg, _, err := writeWorktreeConfig(t, content)
		if err != nil {
			t.Fatalf("Resolve error = %v, want nil", err)
		}
		if cfg.InstanceName != host {
			t.Errorf("content %q: InstanceName = %q, want %q", content, cfg.InstanceName, host)
		}
	}
}

// TestInstanceNameTrimmed checks that a set name is trimmed and 64 characters
// are allowed.
//
// @created-by T012
// @spec FR-002
func TestInstanceNameTrimmed(t *testing.T) {
	long := strings.Repeat("a", 64)
	for content, want := range map[string]string{
		"[instance]\nname = '  work-pc '\n":   "work-pc",
		"[instance]\nname = '" + long + "'\n": long,
	} {
		cfg, _, err := writeWorktreeConfig(t, content)
		if err != nil {
			t.Fatalf("Resolve error = %v, want nil", err)
		}
		if cfg.InstanceName != want {
			t.Errorf("InstanceName = %q, want %q", cfg.InstanceName, want)
		}
	}
}

// TestInstanceNameInvalid checks that an empty, blank or too long name is an
// error with the line and column of the name key.
//
// @created-by T012
// @spec FR-002
func TestInstanceNameInvalid(t *testing.T) {
	tests := []struct{ name, content string }{
		{"empty", "[instance]\nname = ''\n"},
		{"blank", "[instance]\nname = '   '\n"},
		{"65 characters", "[instance]\nname = '" + strings.Repeat("a", 65) + "'\n"},
		{"65 after trim", "[instance]\nname = ' " + strings.Repeat("a", 65) + " '\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			wantError(t, err, path, 2, 1, "instance.name")
		})
	}
	t.Run("blank fixture", func(t *testing.T) {
		_, path, err := syncConfig(t, "instance-name-blank.toml")
		wantError(t, err, path, 2, 1, "instance.name")
	})
}

// TestInstanceUnknownKey checks that an unknown key in [instance] is an error.
//
// @created-by T012
// @spec FR-002
func TestInstanceUnknownKey(t *testing.T) {
	_, path, err := writeWorktreeConfig(t, "[instance]\nbogus = 1\n")
	wantError(t, err, path, 2, 0, "unknown key instance.bogus")
}

// TestSyncDirOff checks that an absent or empty dir turns the exchange off.
//
// @created-by T012
// @spec FR-001
func TestSyncDirOff(t *testing.T) {
	for _, content := range []string{"", "[sync]\n", "[sync]\ndir = ''\n", "[sync]\nimport_projects = ['a']\n"} {
		cfg, _, err := writeWorktreeConfig(t, content)
		if err != nil {
			t.Fatalf("content %q: Resolve error = %v, want nil", content, err)
		}
		if cfg.SyncDir != "" {
			t.Errorf("content %q: SyncDir = %q, want empty", content, cfg.SyncDir)
		}
	}
}

// TestSyncDirValid checks that absolute Windows and Linux folders are kept as
// written, also next to an export folder.
//
// @created-by T012
// @spec FR-001
func TestSyncDirValid(t *testing.T) {
	tests := []struct{ name, content, want string }{
		{"Windows", "[sync]\ndir = 'C:" + `\Users\me\OneDrive\memortex-sync` + "'\n", `C:\Users\me\OneDrive\memortex-sync`},
		{"Linux", "[sync]\ndir = '/home/me/sync'\n", "/home/me/sync"},
		{
			"beside export dir",
			"[export]\nobsidian_dir = '/home/me/vault'\n[sync]\ndir = '/home/me/vault-sync'\n",
			"/home/me/vault-sync",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := writeWorktreeConfig(t, tt.content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			if cfg.SyncDir != tt.want {
				t.Errorf("SyncDir = %q, want %q", cfg.SyncDir, tt.want)
			}
		})
	}
}

// TestSyncDirInvalid checks that a relative folder, a drive root, a folder
// inside data_dir and a folder equal to or inside export.obsidian_dir are
// errors that name sync.dir, with the line and column of the dir key.
//
// @created-by T012
// @spec FR-001
func TestSyncDirInvalid(t *testing.T) {
	const exportMsg = "sync.dir must not be equal to or inside export.obsidian_dir"
	tests := []struct {
		name    string
		content string
		line    int
		msg     string
	}{
		{"relative name", "[sync]\ndir = 'sync'\n", 2, "sync.dir must be an absolute path"},
		{"relative Windows", "[sync]\ndir = 'OneDrive" + `\` + "sync'\n", 2, "sync.dir must be an absolute path"},
		{"Windows drive root", "[sync]\ndir = 'C:" + `\` + "'\n", 2, "sync.dir must not be a drive root"},
		{"Linux root", "[sync]\ndir = '/'\n", 2, "sync.dir must not be a drive root"},
		{
			"inside data_dir",
			"data_dir = '/data/brain'\n[sync]\ndir = '/data/brain/sync'\n",
			3, "sync.dir must not be inside data_dir",
		},
		{
			"equal to data_dir",
			"data_dir = '/data/brain'\n[sync]\ndir = '/data/brain/'\n",
			3, "sync.dir must not be inside data_dir",
		},
		{
			"equal to export dir",
			"[export]\nobsidian_dir = '/home/me/vault'\n[sync]\ndir = '/home/me/vault'\n",
			4, exportMsg,
		},
		{
			"inside export dir",
			"[export]\nobsidian_dir = '/home/me/vault'\n[sync]\ndir = '/home/me/vault/sync'\n",
			4, exportMsg,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			wantError(t, err, path, tt.line, 1, tt.msg)
		})
	}
	t.Run("relative fixture", func(t *testing.T) {
		_, path, err := syncConfig(t, "sync-dir-relative.toml")
		wantError(t, err, path, 2, 1, "sync.dir must be an absolute path")
	})
}

// TestSyncUnknownKey checks that an unknown key in [sync] is an error.
//
// @created-by T012
// @spec FR-001
func TestSyncUnknownKey(t *testing.T) {
	_, path, err := writeWorktreeConfig(t, "[sync]\nbogus = 1\n")
	wantError(t, err, path, 2, 0, "unknown key sync.bogus")
}

// TestSyncFiltersDefault checks that absent filters are empty lists.
//
// @created-by T012
// @spec FR-014
func TestSyncFiltersDefault(t *testing.T) {
	cfg, _, err := writeWorktreeConfig(t, "[sync]\ndir = '/home/me/sync'\n")
	if err != nil {
		t.Fatalf("Resolve error = %v, want nil", err)
	}
	if len(cfg.SyncImportProjects) != 0 || len(cfg.SyncImportNamespaces) != 0 {
		t.Errorf("filters = %q, %q, want both empty", cfg.SyncImportProjects, cfg.SyncImportNamespaces)
	}
	if cfg.SyncDir != "/home/me/sync" {
		t.Errorf("SyncDir = %q, want %q", cfg.SyncDir, "/home/me/sync")
	}
}

// TestCasesTableIsFree checks that the old [cases] table is a free table of the core: any key
// and any value load with no error, and the core has no field for them (T052). The module
// "workflows" reads and checks the keys.
//
// @created-by T052
func TestCasesTableIsFree(t *testing.T) {
	for _, content := range []string{
		"[cases]\n",
		"[cases]\ntimer_interval = '9s'\n",
		"[cases]\ntimer_interval = 'soon'\nother = 1\n",
	} {
		cfg, _, err := writeWorktreeConfig(t, content)
		if err != nil {
			t.Fatalf("Resolve(%q) error = %v, want nil", content, err)
		}
		if _, set := cfg.Legacy["cases"]; !set && content != "[cases]\n" {
			t.Errorf("Legacy[cases] is empty for %q", content)
		}
	}
}

// TestStopLimit checks the time limit of the daemon stop sequence:
// 3 x shutdown_timeout + 15 s.
//
// @created-by T002
func TestStopLimit(t *testing.T) {
	for _, tc := range []struct {
		shutdownTimeout time.Duration
		want            time.Duration
	}{
		{time.Second, 18 * time.Second},
		{DefaultShutdownTimeout, 45 * time.Second},
		{120 * time.Second, 375 * time.Second},
	} {
		if got := StopLimit(tc.shutdownTimeout); got != tc.want {
			t.Errorf("StopLimit(%s) = %s, want %s", tc.shutdownTimeout, got, tc.want)
		}
	}
}

// TestLLMProvider checks that [llm] provider accepts the three provider names
// and stays empty when the key is not set.
//
// @created-by T001
func TestLLMProvider(t *testing.T) {
	for _, tc := range []struct{ name, content, want string }{
		{"no file content", "", ""},
		{"empty table", "[llm]\n", ""},
		{"claude-cli", "[llm]\nprovider = 'claude-cli'\n", "claude-cli"},
		{"anthropic-api", "[llm]\nprovider = 'anthropic-api'\n", "anthropic-api"},
		{"codex-cli", "[llm]\nprovider = 'codex-cli'\n", "codex-cli"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, path, err := writeWorktreeConfig(t, tc.content)
			if err != nil {
				t.Fatalf("Resolve error = %v", err)
			}
			if cfg.LLMProvider != tc.want {
				t.Errorf("LLMProvider = %q, want %q", cfg.LLMProvider, tc.want)
			}
			file, err := Load(path)
			if err != nil {
				t.Fatalf("Load error = %v", err)
			}
			if file.LLMProvider != tc.want {
				t.Errorf("File.LLMProvider = %q, want %q", file.LLMProvider, tc.want)
			}
		})
	}
}

// TestLLMProviderInvalid checks that another value or an unknown key in [llm]
// stops the load with an error that names the key and the allowed values.
//
// @created-by T001
func TestLLMProviderInvalid(t *testing.T) {
	for _, tc := range []struct{ name, content, key string }{
		{"other value", "[llm]\nprovider = 'openai'\n", "llm.provider"},
		{"empty value", "[llm]\nprovider = ''\n", "llm.provider"},
		{"other case", "[llm]\nprovider = 'Codex-CLI'\n", "llm.provider"},
		{"unknown key", "[llm]\nmodel = 'x'\n", "unknown key llm.model"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tc.content)
			for _, want := range []string{tc.key, "provider", "claude-cli", "anthropic-api", "codex-cli"} {
				wantError(t, err, path, 2, 0, want)
			}
		})
	}
}
