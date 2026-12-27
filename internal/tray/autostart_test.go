package tray

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// @created-by T043
// @spec FR-054

const testExe = `C:\bin\memortex-tray.exe`

// fakeAutostart is an in-memory platform.Autostart. It keeps one record per
// value name, like the registry.
type fakeAutostart struct {
	records      map[string]string
	installErr   error
	uninstallErr error
	installs     int
	uninstalled  []string
}

func newFakeAutostart() *fakeAutostart {
	return &fakeAutostart{records: map[string]string{}}
}

func (f *fakeAutostart) Install(name, command string) error {
	f.installs++
	if f.installErr != nil {
		return f.installErr
	}
	f.records[name] = command
	return nil
}

func (f *fakeAutostart) Uninstall(name string) error {
	f.uninstalled = append(f.uninstalled, name)
	if f.uninstallErr != nil {
		return f.uninstallErr
	}
	if _, ok := f.records[name]; !ok {
		return platform.ErrNotInstalled
	}
	delete(f.records, name)
	return nil
}

func (f *fakeAutostart) Status(name string) (platform.AutostartInfo, error) {
	c, ok := f.records[name]
	return platform.AutostartInfo{Supported: true, Installed: ok, Command: c}, nil
}

// useFakeAutostart replaces the seams for one test.
func useFakeAutostart(t *testing.T, f *fakeAutostart) {
	t.Helper()
	oldNew, oldExe := newAutostart, executable
	newAutostart = func() platform.Autostart { return f }
	executable = func() (string, error) { return testExe, nil }
	t.Cleanup(func() { newAutostart, executable = oldNew, oldExe })
}

// autostartGetenv points the default folders into a temp folder and returns
// the getenv and the default data folder.
func autostartGetenv(t *testing.T) (func(string) string, string) {
	t.Helper()
	base := t.TempDir()
	vars := map[string]string{
		"APPDATA":         filepath.Join(base, "roaming"),
		"LOCALAPPDATA":    filepath.Join(base, "local"),
		"XDG_CONFIG_HOME": filepath.Join(base, "config"),
		"XDG_DATA_HOME":   filepath.Join(base, "share"),
	}
	getenv := func(k string) string { return vars[k] }
	home, _ := os.UserHomeDir()
	_, def, err := config.DefaultPaths(runtime.GOOS, getenv, home)
	if err != nil {
		t.Fatal(err)
	}
	return getenv, def
}

// runAutostartMain runs Main with captured output.
func runAutostartMain(getenv func(string) string, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Main(args, &out, &errb, getenv)
	return code, out.String(), errb.String()
}

func TestInstallAutostartDefault(t *testing.T) {
	fake := newFakeAutostart()
	useFakeAutostart(t, fake)
	getenv, def := autostartGetenv(t)

	code, stdout, stderr := runAutostartMain(getenv, "install-autostart")

	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	wantName := platform.TrayValueName(def, true)
	wantCmd := platform.TrayCommand(testExe, platform.Overrides{})
	if got, ok := fake.records[wantName]; !ok || got != wantCmd {
		t.Errorf("records = %v, want %q = %q", fake.records, wantName, wantCmd)
	}
	if !strings.Contains(stdout, "autostart installed") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestInstallAutostartTwiceKeepsOneRecord(t *testing.T) {
	fake := newFakeAutostart()
	useFakeAutostart(t, fake)
	getenv, _ := autostartGetenv(t)

	if code, _, stderr := runAutostartMain(getenv, "install-autostart"); code != 0 {
		t.Fatalf("first run: exit = %d, stderr = %q", code, stderr)
	}
	// The second run uses another program path: the record must show the
	// current one.
	executable = func() (string, error) { return `D:\new\memortex-tray.exe`, nil }
	if code, _, stderr := runAutostartMain(getenv, "install-autostart"); code != 0 {
		t.Fatalf("second run: exit = %d, stderr = %q", code, stderr)
	}

	if fake.installs != 2 || len(fake.records) != 1 {
		t.Fatalf("installs = %d, records = %v, want 2 installs and one record", fake.installs, fake.records)
	}
	want := platform.TrayCommand(`D:\new\memortex-tray.exe`, platform.Overrides{})
	for _, cmd := range fake.records {
		if cmd != want {
			t.Errorf("command = %q, want %q", cmd, want)
		}
	}
}

func TestInstallAutostartFlagsGoIntoCommand(t *testing.T) {
	fake := newFakeAutostart()
	useFakeAutostart(t, fake)
	getenv, _ := autostartGetenv(t)
	cfg := filepath.Join(t.TempDir(), "c.toml")
	data := filepath.Join(t.TempDir(), "d")

	code, stdout, stderr := runAutostartMain(getenv, "install-autostart", "--config", cfg, "--data-dir", data)

	if code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	wantName := platform.TrayValueName(data, false)
	wantCmd := platform.TrayCommand(testExe, platform.Overrides{ConfigPath: cfg, DataDir: data})
	if got, ok := fake.records[wantName]; !ok || got != wantCmd {
		t.Errorf("records = %v, want %q = %q", fake.records, wantName, wantCmd)
	}
	if !strings.Contains(stdout, "autostart installed") {
		t.Errorf("stdout = %q", stdout)
	}
}

func TestInstallAutostartFlagsBeforeCommand(t *testing.T) {
	fake := newFakeAutostart()
	useFakeAutostart(t, fake)
	getenv, _ := autostartGetenv(t)
	data := filepath.Join(t.TempDir(), "d")

	if code, _, stderr := runAutostartMain(getenv, "--data-dir", data, "install-autostart"); code != 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr)
	}
	if _, ok := fake.records[platform.TrayValueName(data, false)]; !ok {
		t.Errorf("records = %v", fake.records)
	}
}

func TestInstallAutostartUnsupported(t *testing.T) {
	fake := newFakeAutostart()
	fake.installErr = platform.ErrUnsupported
	useFakeAutostart(t, fake)
	getenv, _ := autostartGetenv(t)

	code, stdout, stderr := runAutostartMain(getenv, "install-autostart")

	if code != 1 || stdout != "" || stderr != "autostart: not supported on this platform\n" {
		t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestInstallAutostartExecutableError(t *testing.T) {
	fake := newFakeAutostart()
	useFakeAutostart(t, fake)
	executable = func() (string, error) { return "", errors.New("no path") }
	getenv, _ := autostartGetenv(t)

	code, _, stderr := runAutostartMain(getenv, "install-autostart")

	if code != 1 || !strings.Contains(stderr, "no path") || fake.installs != 0 {
		t.Errorf("exit = %d, stderr = %q, installs = %d", code, stderr, fake.installs)
	}
}

func TestUninstallAutostart(t *testing.T) {
	getenv, def := autostartGetenv(t)
	name := platform.TrayValueName(def, true)
	cases := []struct {
		name     string
		seed     bool
		err      error
		wantExit int
		wantOut  string // part of stdout
		wantErr  string // part of stderr
	}{
		{"installed", true, nil, 0, "autostart removed", ""},
		{"not installed", false, nil, 0, "not installed", ""},
		{"unsupported", false, platform.ErrUnsupported, 1, "", "autostart: not supported on this platform"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := newFakeAutostart()
			fake.uninstallErr = c.err
			if c.seed {
				fake.records[name] = platform.TrayCommand(testExe, platform.Overrides{})
			}
			useFakeAutostart(t, fake)

			code, stdout, stderr := runAutostartMain(getenv, "uninstall-autostart")

			if code != c.wantExit {
				t.Errorf("exit = %d, want %d (stderr %q)", code, c.wantExit, stderr)
			}
			if len(fake.uninstalled) != 1 || fake.uninstalled[0] != name {
				t.Errorf("Uninstall calls = %v, want [%q]", fake.uninstalled, name)
			}
			if !strings.Contains(stdout, c.wantOut) || !strings.Contains(stderr, c.wantErr) {
				t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
			}
			if _, ok := fake.records[name]; ok {
				t.Errorf("record still present")
			}
		})
	}
}

func TestUninstallAutostartDataDirFlag(t *testing.T) {
	getenv, _ := autostartGetenv(t)
	data := filepath.Join(t.TempDir(), "d")
	name := platform.TrayValueName(data, false)
	fake := newFakeAutostart()
	fake.records[name] = platform.TrayCommand(testExe, platform.Overrides{DataDir: data})
	useFakeAutostart(t, fake)

	code, _, stderr := runAutostartMain(getenv, "uninstall-autostart", "--data-dir", data)

	if code != 0 || len(fake.records) != 0 {
		t.Errorf("exit = %d, stderr = %q, records = %v", code, stderr, fake.records)
	}
}
