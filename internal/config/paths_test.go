package config

import (
	"path/filepath"
	"runtime"
	"testing"
)

// mapEnv returns an environment lookup backed by a map. Missing keys give "".
//
// @created-by T005
func mapEnv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// TestDefaultPaths checks the default paths per operating system.
//
// Join rule: the result uses the separator of the target system, not of the
// host. For goos == "windows" parts are joined with a backslash. For every
// other value of goos (Linux) parts are joined with a forward slash. This keeps
// the test the same on every host. The base directory is used as given, with
// no cleaning, so spaces and Cyrillic letters stay intact.
//
// @created-by T005
// @spec FR-008
func TestDefaultPaths(t *testing.T) {
	tests := []struct {
		name       string
		goos       string
		env        map[string]string
		home       string
		wantConfig string
		wantData   string
	}{
		{
			name:       "windows uses APPDATA and LOCALAPPDATA",
			goos:       "windows",
			env:        map[string]string{"APPDATA": `C:\Users\alex\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\alex\AppData\Local`},
			home:       `C:\Users\alex`,
			wantConfig: `C:\Users\alex\AppData\Roaming\memortex\config.toml`,
			wantData:   `C:\Users\alex\AppData\Local\memortex`,
		},
		{
			name:       "windows keeps spaces",
			goos:       "windows",
			env:        map[string]string{"APPDATA": `C:\Users\Alex Smith\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\Alex Smith\AppData\Local`},
			home:       `C:\Users\Alex Smith`,
			wantConfig: `C:\Users\Alex Smith\AppData\Roaming\memortex\config.toml`,
			wantData:   `C:\Users\Alex Smith\AppData\Local\memortex`,
		},
		{
			name:       "windows keeps Cyrillic",
			goos:       "windows",
			env:        map[string]string{"APPDATA": `C:\Users\Oléh\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\Oléh\AppData\Local`},
			home:       `C:\Users\Oléh`,
			wantConfig: `C:\Users\Oléh\AppData\Roaming\memortex\config.toml`,
			wantData:   `C:\Users\Oléh\AppData\Local\memortex`,
		},
		{
			name:       "linux uses XDG variables",
			goos:       "linux",
			env:        map[string]string{"XDG_CONFIG_HOME": "/custom/config", "XDG_DATA_HOME": "/custom/data"},
			home:       "/home/alex",
			wantConfig: "/custom/config/memortex/config.toml",
			wantData:   "/custom/data/memortex",
		},
		{
			name:       "linux falls back to home when XDG is unset",
			goos:       "linux",
			env:        map[string]string{},
			home:       "/home/alex",
			wantConfig: "/home/alex/.config/memortex/config.toml",
			wantData:   "/home/alex/.local/share/memortex",
		},
		{
			name:       "linux treats empty XDG as unset",
			goos:       "linux",
			env:        map[string]string{"XDG_CONFIG_HOME": "", "XDG_DATA_HOME": ""},
			home:       "/home/alex",
			wantConfig: "/home/alex/.config/memortex/config.toml",
			wantData:   "/home/alex/.local/share/memortex",
		},
		{
			name:       "linux fallback is per variable",
			goos:       "linux",
			env:        map[string]string{"XDG_DATA_HOME": "/custom/data"},
			home:       "/home/alex",
			wantConfig: "/home/alex/.config/memortex/config.toml",
			wantData:   "/custom/data/memortex",
		},
		{
			name:       "linux keeps spaces and Cyrillic",
			goos:       "linux",
			env:        map[string]string{"XDG_CONFIG_HOME": "/home/olég/my config", "XDG_DATA_HOME": "/home/olég/my data"},
			home:       "/home/olég",
			wantConfig: "/home/olég/my config/memortex/config.toml",
			wantData:   "/home/olég/my data/memortex",
		},
		{
			name:       "linux fallback keeps spaces and Cyrillic in home",
			goos:       "linux",
			env:        map[string]string{},
			home:       "/home/olég smith",
			wantConfig: "/home/olég smith/.config/memortex/config.toml",
			wantData:   "/home/olég smith/.local/share/memortex",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotConfig, gotData, err := DefaultPaths(tt.goos, mapEnv(tt.env), tt.home)
			if err != nil {
				t.Fatalf("DefaultPaths: unexpected error: %v", err)
			}
			if gotConfig != tt.wantConfig {
				t.Errorf("configPath = %q, want %q", gotConfig, tt.wantConfig)
			}
			if gotData != tt.wantData {
				t.Errorf("dataDir = %q, want %q", gotData, tt.wantData)
			}
		})
	}
}

// TestDefaultPathsWindowsMissingEnv checks that a missing APPDATA or
// LOCALAPPDATA on Windows is an error. The home folder is not a fallback there.
//
// @created-by T005
// @spec FR-008
func TestDefaultPathsWindowsMissingEnv(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"APPDATA missing", map[string]string{"LOCALAPPDATA": `C:\Users\alex\AppData\Local`}},
		{"APPDATA empty", map[string]string{"APPDATA": "", "LOCALAPPDATA": `C:\Users\alex\AppData\Local`}},
		{"LOCALAPPDATA missing", map[string]string{"APPDATA": `C:\Users\alex\AppData\Roaming`}},
		{"both missing", map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotConfig, gotData, err := DefaultPaths("windows", mapEnv(tt.env), `C:\Users\alex`)
			if err == nil {
				t.Fatalf("DefaultPaths: want error, got config=%q data=%q", gotConfig, gotData)
			}
		})
	}
}

// TestDefaultPathsLinuxNoHome checks that an empty home is an error when an
// XDG fallback is needed, so no root-level path is built. When both XDG
// variables are set, home is not needed.
//
// @spec FR-008
func TestDefaultPathsLinuxNoHome(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"no XDG", map[string]string{}},
		{"only XDG_CONFIG_HOME", map[string]string{"XDG_CONFIG_HOME": "/custom/config"}},
		{"only XDG_DATA_HOME", map[string]string{"XDG_DATA_HOME": "/custom/data"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotConfig, gotData, err := DefaultPaths("linux", mapEnv(tt.env), "")
			if err == nil || err.Error() != "HOME is not set" {
				t.Fatalf("DefaultPaths: err = %v, want %q (config=%q data=%q)", err, "HOME is not set", gotConfig, gotData)
			}
			if gotConfig != "" || gotData != "" {
				t.Errorf("paths = %q, %q, want empty", gotConfig, gotData)
			}
		})
	}

	env := map[string]string{"XDG_CONFIG_HOME": "/custom/config", "XDG_DATA_HOME": "/custom/data"}
	gotConfig, gotData, err := DefaultPaths("linux", mapEnv(env), "")
	if err != nil {
		t.Fatalf("DefaultPaths with both XDG set: unexpected error: %v", err)
	}
	if gotConfig != "/custom/config/memortex/config.toml" || gotData != "/custom/data/memortex" {
		t.Errorf("paths = %q, %q", gotConfig, gotData)
	}
}

// TestDerivedPaths checks the paths derived from the data folder.
//
// @created-by T006
// @spec FR-008
func TestDerivedPaths(t *testing.T) {
	dataDir := filepath.Join("base", "memortex")
	tests := []struct {
		name string
		fn   func(string) string
		want string
	}{
		{"StorePath", StorePath, filepath.Join(dataDir, "memortex.db")},
		{"LogPath", LogPath, filepath.Join(dataDir, "logs", "memortex.log")},
		{"LockPath", LockPath, filepath.Join(dataDir, "run.lock")},
		{"RunInfoPath", RunInfoPath, filepath.Join(dataDir, "run.json")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.fn(dataDir); got != tt.want {
				t.Errorf("%s(%q) = %q, want %q", tt.name, dataDir, got, tt.want)
			}
		})
	}
}

// TestLLMWorkDir checks the working folder for the LLM subprocess.
//
// @created-by T007
// @spec FR-008
func TestLLMWorkDir(t *testing.T) {
	dataDir := filepath.Join("base", "memortex")
	want := filepath.Join(dataDir, "llm-workdir")
	if got := LLMWorkDir(dataDir); got != want {
		t.Errorf("LLMWorkDir(%q) = %q, want %q", dataDir, got, want)
	}
}

// TestDefaultProfilePath checks that the default profile file sits next to the
// config file.
//
// @created-by T002
func TestDefaultProfilePath(t *testing.T) {
	tests := []struct {
		name       string
		configPath string
		want       string
	}{
		{"plain folder", filepath.Join("cfg", "memortex", "config.toml"), filepath.Join("cfg", "memortex", "profile.md")},
		{"folder with spaces", filepath.Join("Alex Smith", "memortex", "config.toml"), filepath.Join("Alex Smith", "memortex", "profile.md")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultProfilePath(tt.configPath); got != tt.want {
				t.Errorf("DefaultProfilePath(%q) = %q, want %q", tt.configPath, got, tt.want)
			}
		})
	}
}

// TestResolveProfilePath checks empty, relative and absolute settings.
//
// @created-by T002
func TestResolveProfilePath(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "My Config", "config.toml")
	configDir := filepath.Dir(configPath)
	abs := filepath.Join(t.TempDir(), "other folder", "me.md")

	tests := []struct {
		name    string
		setting string
		want    string
	}{
		{"empty gives default", "", filepath.Join(configDir, "profile.md")},
		{"relative file", "me.md", filepath.Join(configDir, "me.md")},
		{"relative with subfolder and spaces", filepath.Join("my notes", "me.md"), filepath.Join(configDir, "my notes", "me.md")},
		{"relative parent folder", filepath.Join("..", "me.md"), filepath.Join(filepath.Dir(configDir), "me.md")},
		{"absolute is kept", abs, abs},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveProfilePath(tt.setting, configPath); got != tt.want {
				t.Errorf("ResolveProfilePath(%q) = %q, want %q", tt.setting, got, tt.want)
			}
		})
	}
}

// @created-by T003
func TestTokenPath(t *testing.T) {
	base := t.TempDir()
	tests := []struct {
		name       string
		configPath string
	}{
		{"plain folder", filepath.Join(base, "memortex", "config.toml")},
		{"folder with spaces", filepath.Join(base, "My Config", "config.toml")},
		{"nested folder with spaces", filepath.Join(base, "a b", "c d", "config.toml")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := filepath.Join(filepath.Dir(tt.configPath), "api.token")
			if got := TokenPath(tt.configPath); got != want {
				t.Errorf("TokenPath(%q) = %q, want %q", tt.configPath, got, want)
			}
		})
	}
}

// TestTokenPathWindowsBackslashes checks a Windows style path with a space and
// backslashes. On other systems a backslash is a normal character, so the test
// only runs on Windows.
//
// @created-by T003
func TestTokenPathWindowsBackslashes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("backslash separators apply on Windows only")
	}
	got := TokenPath(`C:\Users\Test User\AppData\Roaming\memortex\config.toml`)
	want := `C:\Users\Test User\AppData\Roaming\memortex\api.token`
	if got != want {
		t.Errorf("TokenPath = %q, want %q", got, want)
	}
}

// TestTrayPaths checks the tray lock and log paths, including data folders
// with spaces.
//
// @created-by T004
func TestTrayPaths(t *testing.T) {
	base := t.TempDir()
	tests := []struct {
		name    string
		dataDir string
	}{
		{"plain folder", filepath.Join(base, "memortex")},
		{"folder with spaces", filepath.Join(base, "My Data", "shod brain")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantLock := filepath.Join(tt.dataDir, "tray.lock")
			if got := TrayLockPath(tt.dataDir); got != wantLock {
				t.Errorf("TrayLockPath(%q) = %q, want %q", tt.dataDir, got, wantLock)
			}
			wantLog := filepath.Join(tt.dataDir, "logs", "memortex-tray.log")
			if got := TrayLogPath(tt.dataDir); got != wantLog {
				t.Errorf("TrayLogPath(%q) = %q, want %q", tt.dataDir, got, wantLog)
			}
		})
	}
}

// TestTrayPathsWindowsBackslashes checks a Windows style data folder with
// spaces. It only runs on Windows, where a backslash is a separator.
//
// @created-by T004
func TestTrayPathsWindowsBackslashes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("backslash separators apply on Windows only")
	}
	dataDir := `C:\Users\Test User\AppData\Local\memortex`
	if got, want := TrayLockPath(dataDir), dataDir+`\tray.lock`; got != want {
		t.Errorf("TrayLockPath = %q, want %q", got, want)
	}
	if got, want := TrayLogPath(dataDir), dataDir+`\logs\memortex-tray.log`; got != want {
		t.Errorf("TrayLogPath = %q, want %q", got, want)
	}
}

// TestPanelPaths checks the panel file paths for a plain data folder and one
// with spaces.
//
// @created-by T005
// @spec FR-004
func TestPanelPaths(t *testing.T) {
	base := t.TempDir()
	tests := []struct {
		name    string
		dataDir string
	}{
		{"plain folder", filepath.Join(base, "memortex")},
		{"folder with spaces", filepath.Join(base, "My Data", "shod brain")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cases := []struct {
				name string
				got  string
				want string
			}{
				{"PanelLockPath", PanelLockPath(tt.dataDir), filepath.Join(tt.dataDir, "panel.lock")},
				{"PanelInfoPath", PanelInfoPath(tt.dataDir), filepath.Join(tt.dataDir, "panel.json")},
				{"PanelSecretPath", PanelSecretPath(tt.dataDir), filepath.Join(tt.dataDir, "panel.secret")},
				{"PanelLogPath", PanelLogPath(tt.dataDir), filepath.Join(tt.dataDir, "logs", "memortex-panel.log")},
			}
			for _, c := range cases {
				if c.got != c.want {
					t.Errorf("%s(%q) = %q, want %q", c.name, tt.dataDir, c.got, c.want)
				}
			}
		})
	}
}

// TestPanelPathsWindowsBackslashes checks a Windows style data folder with
// spaces. It only runs on Windows, where a backslash is a separator.
//
// @created-by T005
// @spec FR-004
func TestPanelPathsWindowsBackslashes(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("backslash separators apply on Windows only")
	}
	dataDir := `C:\Users\Test User\AppData\Local\memortex`
	if got, want := PanelLockPath(dataDir), dataDir+`\panel.lock`; got != want {
		t.Errorf("PanelLockPath = %q, want %q", got, want)
	}
	if got, want := PanelInfoPath(dataDir), dataDir+`\panel.json`; got != want {
		t.Errorf("PanelInfoPath = %q, want %q", got, want)
	}
	if got, want := PanelSecretPath(dataDir), dataDir+`\panel.secret`; got != want {
		t.Errorf("PanelSecretPath = %q, want %q", got, want)
	}
	if got, want := PanelLogPath(dataDir), dataDir+`\logs\memortex-panel.log`; got != want {
		t.Errorf("PanelLogPath = %q, want %q", got, want)
	}
}
