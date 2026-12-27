package platform

import (
	"strings"
	"testing"
)

// @created-by T038
// @spec FR-019
func TestValueName(t *testing.T) {
	tests := []struct {
		name      string
		dataDir   string
		isDefault bool
		want      string
	}{
		{"default folder", `C:\Users\me\AppData\Roaming\memortex`, true, "memortex"},
		{"default ignores path", "", true, "memortex"},
		// sha256("d:\data\brain") starts with cdfc5163: the rule is pinned here.
		{"custom folder", `D:\Data\Brain`, false, "memortex-cdfc5163"},
		{"custom folder other case", `d:\DATA\brain`, false, "memortex-cdfc5163"},
		// sha256("d:\données\cerveau") starts with b6143cda.
		{"custom non-ASCII folder", `D:\Données\Cerveau`, false, "memortex-b6143cda"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValueName(tc.dataDir, tc.isDefault); got != tc.want {
				t.Fatalf("ValueName(%q, %v) = %q, want %q", tc.dataDir, tc.isDefault, got, tc.want)
			}
		})
	}
}

// @created-by T038
// @spec FR-019
// @spec FR-020
func TestCommand(t *testing.T) {
	const root = `C:\Windows`
	const conhost = `"C:\Windows\System32\conhost.exe" --headless `
	tests := []struct {
		name string
		exe  string
		o    Overrides
		want string
	}{
		{
			"no overrides",
			`C:\bin\memortex.exe`,
			Overrides{},
			conhost + `"C:\bin\memortex.exe" run`,
		},
		{
			"spaces in exe",
			`C:\Program Files\shod brain\memortex.exe`,
			Overrides{},
			conhost + `"C:\Program Files\shod brain\memortex.exe" run`,
		},
		{
			"config only",
			`C:\bin\memortex.exe`,
			Overrides{ConfigPath: `C:\My Docs\config.toml`},
			conhost + `"C:\bin\memortex.exe" run --config "C:\My Docs\config.toml"`,
		},
		{
			"data dir only",
			`C:\bin\memortex.exe`,
			Overrides{DataDir: `D:\brain data`},
			conhost + `"C:\bin\memortex.exe" run --data-dir "D:\brain data"`,
		},
		{
			"both overrides, config first",
			`C:\bin\memortex.exe`,
			Overrides{ConfigPath: `C:\c.toml`, DataDir: `D:\data`},
			conhost + `"C:\bin\memortex.exe" run --config "C:\c.toml" --data-dir "D:\data"`,
		},
		{
			"non-ASCII paths",
			`C:\Utilisateurs\José\memortex.exe`,
			Overrides{DataDir: `D:\Données\Cerveau`},
			conhost + `"C:\Utilisateurs\José\memortex.exe" run --data-dir "D:\Données\Cerveau"`,
		},
		{
			// A trailing backslash is doubled, so it does not escape the closing quote.
			"drive root data dir",
			`C:\bin\memortex.exe`,
			Overrides{ConfigPath: `C:\c.toml`, DataDir: `D:\`},
			conhost + `"C:\bin\memortex.exe" run --config "C:\c.toml" --data-dir "D:\\"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Command(root, tc.exe, tc.o); got != tc.want {
				t.Fatalf("Command() =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// @created-by T042
// @spec FR-054
func TestTrayValueName(t *testing.T) {
	tests := []struct {
		name      string
		dataDir   string
		isDefault bool
		want      string
	}{
		{"default folder", `C:\Users\me\AppData\Roaming\memortex`, true, "shod-memortex-tray"},
		{"default ignores path", "", true, "shod-memortex-tray"},
		// Same hash as ValueName: sha256("d:\data\brain") starts with cdfc5163.
		{"custom folder", `D:\Data\Brain`, false, "shod-memortex-tray-cdfc5163"},
		{"custom folder other case", `d:\DATA\brain`, false, "shod-memortex-tray-cdfc5163"},
		{"custom non-ASCII folder", `D:\Données\Cerveau`, false, "shod-memortex-tray-b6143cda"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := TrayValueName(tc.dataDir, tc.isDefault); got != tc.want {
				t.Fatalf("TrayValueName(%q, %v) = %q, want %q", tc.dataDir, tc.isDefault, got, tc.want)
			}
		})
	}
}

// @created-by T042
// @spec FR-054
func TestTrayValueNameNeverEqualsDaemon(t *testing.T) {
	for _, tc := range []struct {
		dataDir   string
		isDefault bool
	}{
		{"", true},
		{`D:\Data\Brain`, false},
		{`D:\Données\Cerveau`, false},
	} {
		tray := TrayValueName(tc.dataDir, tc.isDefault)
		daemon := ValueName(tc.dataDir, tc.isDefault)
		if tray == "" || tray == daemon {
			t.Fatalf("TrayValueName(%q, %v) = %q, daemon = %q: must be non-empty and different",
				tc.dataDir, tc.isDefault, tray, daemon)
		}
	}
}

// @created-by T042
// @spec FR-054
func TestTrayCommand(t *testing.T) {
	tests := []struct {
		name string
		exe  string
		o    Overrides
		want string
	}{
		{"no overrides", `C:\bin\memortex-tray.exe`, Overrides{}, `"C:\bin\memortex-tray.exe"`},
		{
			"spaces in exe",
			`C:\Program Files\shod brain\memortex-tray.exe`,
			Overrides{},
			`"C:\Program Files\shod brain\memortex-tray.exe"`,
		},
		{
			"config only",
			`C:\bin\memortex-tray.exe`,
			Overrides{ConfigPath: `C:\My Docs\config.toml`},
			`"C:\bin\memortex-tray.exe" --config "C:\My Docs\config.toml"`,
		},
		{
			"data dir only",
			`C:\bin\memortex-tray.exe`,
			Overrides{DataDir: `D:\brain data`},
			`"C:\bin\memortex-tray.exe" --data-dir "D:\brain data"`,
		},
		{
			"both overrides, config first",
			`C:\bin\memortex-tray.exe`,
			Overrides{ConfigPath: `C:\c.toml`, DataDir: `D:\data`},
			`"C:\bin\memortex-tray.exe" --config "C:\c.toml" --data-dir "D:\data"`,
		},
		{
			// A trailing backslash is doubled, as in Command.
			"drive root data dir",
			`C:\bin\memortex-tray.exe`,
			Overrides{DataDir: `D:\`},
			`"C:\bin\memortex-tray.exe" --data-dir "D:\\"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := TrayCommand(tc.exe, tc.o)
			if got != tc.want {
				t.Fatalf("TrayCommand() =\n%s\nwant\n%s", got, tc.want)
			}
			if strings.Contains(got, "conhost") {
				t.Fatalf("TrayCommand() must not use conhost: %s", got)
			}
		})
	}
}
