package app

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// recordingAutostart is a fake platform.Autostart that records its calls.
//
// @created-by T041
// @spec FR-019
type recordingAutostart struct {
	installErr   error
	uninstallErr error
	info         platform.AutostartInfo
	statusErr    error

	gotName    string
	gotCommand string
}

func (a *recordingAutostart) Install(name, command string) error {
	a.gotName, a.gotCommand = name, command
	return a.installErr
}

func (a *recordingAutostart) Uninstall(name string) error {
	a.gotName = name
	return a.uninstallErr
}

func (a *recordingAutostart) Status(name string) (platform.AutostartInfo, error) {
	a.gotName = name
	return a.info, a.statusErr
}

// autostartEnv builds a cmdEnv with the global flags set as given. The default
// folder variables point into a temp folder, and Config.DataDir is the default
// data folder, as config.Resolve gives it when nothing overrides it. Values in
// env replace the default folder variables.
func autostartEnv(t *testing.T, fake *recordingAutostart, flags map[string]string, env map[string]string) (cmdEnv, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	var o config.Overrides
	fs.StringVar(&o.ConfigPath, "config", "", "")
	fs.StringVar(&o.DataDir, "data-dir", "", "")
	for k, v := range flags {
		if err := fs.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	base := t.TempDir()
	vars := map[string]string{
		"APPDATA":         filepath.Join(base, "roaming"),
		"LOCALAPPDATA":    filepath.Join(base, "local"),
		"XDG_CONFIG_HOME": filepath.Join(base, "config"),
		"XDG_DATA_HOME":   filepath.Join(base, "share"),
	}
	for k, v := range env {
		vars[k] = v
	}
	getenv := func(k string) string { return vars[k] }
	_, defData, err := config.DefaultPaths(runtime.GOOS, getenv, base)
	if err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	return cmdEnv{
		Stdout:     &out,
		Stderr:     &errb,
		Getenv:     getenv,
		Config:     config.Config{DataDir: defData},
		Flags:      fs,
		Autostart:  fake,
		Executable: func() (string, error) { return `C:\bin\memortex.exe`, nil },
	}, &out, &errb
}

func TestInstallAutostartDefault(t *testing.T) {
	fake := &recordingAutostart{}
	env, out, _ := autostartEnv(t, fake, nil, map[string]string{"SYSTEMROOT": `D:\Win`})
	if code := installAutostartCommand(t.Context(), env, nil); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if out.String() != "autostart installed: memortex\n" {
		t.Errorf("stdout = %q", out.String())
	}
	want := platform.Command(`D:\Win`, absPath(`C:\bin\memortex.exe`), platform.Overrides{})
	if fake.gotCommand != want {
		t.Errorf("command = %q, want %q", fake.gotCommand, want)
	}
	if strings.Contains(fake.gotCommand, "--config") || strings.Contains(fake.gotCommand, "--data-dir") {
		t.Errorf("overrides written without being given: %q", fake.gotCommand)
	}
}

func TestInstallAutostartSystemRootFallback(t *testing.T) {
	fake := &recordingAutostart{}
	env, _, _ := autostartEnv(t, fake, nil, nil)
	installAutostartCommand(t.Context(), env, nil)
	if !strings.HasPrefix(fake.gotCommand, `"C:\Windows\System32\conhost.exe"`) {
		t.Errorf("command = %q", fake.gotCommand)
	}
}

func TestInstallAutostartWithFlagsAndEnv(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "c.toml")
	data := filepath.Join(t.TempDir(), "d")
	fake := &recordingAutostart{}
	env, out, _ := autostartEnv(t, fake, map[string]string{"config": cfg}, map[string]string{"MEMORTEX_DATA_DIR": data})
	env.Config.DataDir = data
	if code := installAutostartCommand(t.Context(), env, nil); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	wantName := platform.ValueName(data, false)
	if out.String() != "autostart installed: "+wantName+"\n" || fake.gotName != wantName {
		t.Errorf("stdout = %q, name = %q, want %q", out.String(), fake.gotName, wantName)
	}
	if !strings.Contains(fake.gotCommand, ` --config "`+cfg+`"`) || !strings.Contains(fake.gotCommand, ` --data-dir "`+data+`"`) {
		t.Errorf("command = %q", fake.gotCommand)
	}
}

func TestInstallAutostartFlagBeatsEnv(t *testing.T) {
	flagCfg := filepath.Join(t.TempDir(), "flag.toml")
	fake := &recordingAutostart{}
	env, _, _ := autostartEnv(t, fake, map[string]string{"config": flagCfg}, map[string]string{"MEMORTEX_CONFIG": "env.toml"})
	installAutostartCommand(t.Context(), env, nil)
	if !strings.Contains(fake.gotCommand, flagCfg) || strings.Contains(fake.gotCommand, "env.toml") {
		t.Errorf("command = %q", fake.gotCommand)
	}
}

func TestUninstallAutostart(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "custom data")
	customName := platform.ValueName(custom, false)
	cases := []struct {
		name     string
		err      error
		dataDir  string // --data-dir flag; also the resolved Config.DataDir
		wantName string
		wantOut  string
		wantErr  string // exact stderr, or a part of it when errPart is set
		errPart  bool
		wantExit int
	}{
		{"installed", nil, "", "memortex", "autostart removed: memortex\n", "", false, ExitOK},
		{"missing", platform.ErrNotInstalled, "", "memortex", "autostart not installed\n", "", false, ExitOK},
		{"unsupported", platform.ErrUnsupported, "", "memortex", "", "autostart: not supported on this platform\n", false, ExitFailure},
		{"data dir override", nil, custom, customName, "autostart removed: " + customName + "\n", "", false, ExitOK},
		{"other error", errors.New("boom"), "", "memortex", "", "remove autostart: boom", true, ExitFailure},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fake := &recordingAutostart{uninstallErr: c.err}
			var flags map[string]string
			if c.dataDir != "" {
				flags = map[string]string{"data-dir": c.dataDir}
			}
			env, out, errb := autostartEnv(t, fake, flags, nil)
			if c.dataDir != "" {
				env.Config.DataDir = c.dataDir
			}
			if code := uninstallAutostartCommand(t.Context(), env, nil); code != c.wantExit {
				t.Errorf("exit = %d, want %d", code, c.wantExit)
			}
			if fake.gotName != c.wantName {
				t.Errorf("value name = %q, want %q", fake.gotName, c.wantName)
			}
			errOK := errb.String() == c.wantErr
			if c.errPart {
				errOK = strings.Contains(errb.String(), c.wantErr)
			}
			if out.String() != c.wantOut || !errOK {
				t.Errorf("stdout = %q, stderr = %q", out.String(), errb.String())
			}
		})
	}
}

func TestInstallAutostartExecutableError(t *testing.T) {
	fake := &recordingAutostart{}
	env, out, errb := autostartEnv(t, fake, nil, nil)
	env.Executable = func() (string, error) { return "", errors.New("no path") }
	if code := installAutostartCommand(t.Context(), env, nil); code != ExitFailure {
		t.Errorf("exit = %d, want %d", code, ExitFailure)
	}
	if out.Len() != 0 || !strings.Contains(errb.String(), "find program path") || !strings.Contains(errb.String(), "no path") {
		t.Errorf("stdout = %q, stderr = %q", out.String(), errb.String())
	}
	if fake.gotName != "" || fake.gotCommand != "" {
		t.Errorf("Install was called: name %q, command %q", fake.gotName, fake.gotCommand)
	}
}

// A data_dir from the config file is not the default data folder: it gets the
// hashed value name, and it is not copied into the command (the command reads
// the same config file at logon).
func TestAutostartDataDirFromConfigFile(t *testing.T) {
	fake := &recordingAutostart{}
	env, out, _ := autostartEnv(t, fake, nil, nil)
	home := t.TempDir()
	cfgPath, _, err := config.DefaultPaths(runtime.GOOS, env.Getenv, home)
	if err != nil {
		t.Fatal(err)
	}
	fileData := filepath.Join(t.TempDir(), "file data")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("data_dir = '"+fileData+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Resolve(config.Overrides{}, env.Getenv, runtime.GOOS, home)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != fileData {
		t.Fatalf("resolved data dir = %q, want %q from the config file", cfg.DataDir, fileData)
	}
	env.Config = cfg

	if code := installAutostartCommand(t.Context(), env, nil); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	wantName := platform.ValueName(fileData, false)
	if wantName == "memortex" || fake.gotName != wantName || out.String() != "autostart installed: "+wantName+"\n" {
		t.Errorf("name = %q, stdout = %q, want %q", fake.gotName, out.String(), wantName)
	}
	if strings.Contains(fake.gotCommand, "--data-dir") || strings.Contains(fake.gotCommand, "--config") {
		t.Errorf("overrides written without being given: %q", fake.gotCommand)
	}

	fake.gotName = ""
	if code := uninstallAutostartCommand(t.Context(), env, nil); code != ExitOK || fake.gotName != wantName {
		t.Errorf("uninstall exit = %d, name = %q, want %q", code, fake.gotName, wantName)
	}
}

// The default data folder keeps the plain name when it is written with a
// trailing separator, and on Windows also in another letter case.
func TestAutostartDefaultDataDirForms(t *testing.T) {
	env, _, _ := autostartEnv(t, &recordingAutostart{}, nil, nil)
	def := env.Config.DataDir
	forms := []string{def, def + string(filepath.Separator)}
	if runtime.GOOS == "windows" {
		forms = append(forms, strings.ToUpper(def))
	}
	for _, f := range forms {
		env.Config.DataDir = f
		if name, _ := env.autostartTarget(); name != "memortex" {
			t.Errorf("value name for %q = %q, want memortex", f, name)
		}
	}
}

// A relative and an absolute form of one data folder give the same value name:
// the hash of the absolute path.
func TestAutostartValueNameUsesAbsolutePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	abs := filepath.Join(dir, "rel data")

	relEnv, _, _ := autostartEnv(t, &recordingAutostart{}, map[string]string{"data-dir": "rel data"}, nil)
	relEnv.Config.DataDir = "rel data"
	absEnv, _, _ := autostartEnv(t, &recordingAutostart{}, map[string]string{"data-dir": abs}, nil)
	absEnv.Config.DataDir = abs

	relName, _ := relEnv.autostartTarget()
	absName, _ := absEnv.autostartTarget()
	want := platform.ValueName(abs, false)
	if relName != want || absName != want {
		t.Errorf("relative name = %q, absolute name = %q, want both %q", relName, absName, want)
	}
}

func TestInstallAutostartUnsupported(t *testing.T) {
	fake := &recordingAutostart{installErr: platform.ErrUnsupported}
	env, out, errb := autostartEnv(t, fake, nil, nil)
	if code := installAutostartCommand(t.Context(), env, nil); code != ExitFailure {
		t.Errorf("exit = %d", code)
	}
	if out.Len() != 0 || errb.String() != "autostart: not supported on this platform\n" {
		t.Errorf("stdout = %q, stderr = %q", out.String(), errb.String())
	}
}

func TestInstallAutostartOtherError(t *testing.T) {
	fake := &recordingAutostart{installErr: errors.New("boom")}
	env, out, errb := autostartEnv(t, fake, nil, nil)
	if code := installAutostartCommand(t.Context(), env, nil); code != ExitFailure {
		t.Errorf("exit = %d", code)
	}
	if out.Len() != 0 || !strings.Contains(errb.String(), "boom") {
		t.Errorf("stdout = %q, stderr = %q", out.String(), errb.String())
	}
}

func TestStatusCommandAutostart(t *testing.T) {
	fake := &recordingAutostart{info: platform.AutostartInfo{Supported: true, Installed: true, Command: `"x" run`, TargetExists: true}}
	env, out, _ := autostartEnv(t, fake, nil, nil)
	env.Config.ConfigPath = filepath.Join(t.TempDir(), "c.toml")
	statusCommand(t.Context(), env, nil)
	for _, want := range []string{"autostart:", "installed", `"x" run`, "exists"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status output lacks %q:\n%s", want, out.String())
		}
	}
	if fake.gotName != "memortex" {
		t.Errorf("value name = %q", fake.gotName)
	}
}

func TestPlatformAutostartStatusUnsupported(t *testing.T) {
	a := platformAutostartStatus{backend: &recordingAutostart{statusErr: platform.ErrUnsupported}, valueName: "x"}
	info, err := a.Status()
	if err != nil || info.Supported {
		t.Errorf("info = %+v, err = %v", info, err)
	}
}
