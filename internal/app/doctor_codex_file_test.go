package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/store"
)

// codexFileMarker is the text of the instruction file. It must not appear in a report.
const codexFileMarker = "codexfilemarker"

// codexFileSetup holds the folders of one doctor run. Every folder is below a
// short temp dir.
//
// @created-by T002
type codexFileSetup struct {
	home, codexHome, data, config string
	// env holds CODEX_HOME for the command; empty means that it is not set.
	env string
}

// newCodexFileSetup writes a config file with the given provider. CODEX_HOME
// points at an own folder that exists and is empty.
//
// @created-by T002
func newCodexFileSetup(t *testing.T, provider string) codexFileSetup {
	t.Helper()
	root := shortTempDir(t)
	s := codexFileSetup{
		home: filepath.Join(root, "home"), codexHome: filepath.Join(root, "codexhome"),
		data: filepath.Join(root, "data"), config: filepath.Join(root, "config.toml"),
	}
	s.env = s.codexHome
	for _, dir := range []string{s.home, s.codexHome, s.data} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	content := "api_port = 0\nshutdown_timeout = \"5s\"\n[collectors]\nclaude_code = false\ncodex = false\n" +
		"[llm]\nprovider = \"" + provider + "\"\n"
	if err := os.WriteFile(s.config, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return s
}

// writeInstructions writes dir/name with the given content.
//
// @created-by T002
func writeInstructions(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// run runs `memortex doctor` through the dispatcher. The home folder holds no
// agent folder, so the doctor starts no program.
//
// @created-by T002
func (s codexFileSetup) run(t *testing.T, args ...string) (code int, stdout string) {
	t.Helper()
	getenv := func(k string) string {
		switch k {
		case "APPDATA", "LOCALAPPDATA", "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			return s.home
		case "CODEX_HOME":
			return s.env
		}
		return ""
	}
	var out, errOut bytes.Buffer
	argv := append([]string{"--config", s.config, "--data-dir", s.data, "doctor"}, args...)
	code = Main(argv, &out, &errOut, getenv)
	return code, out.String()
}

// result runs `memortex doctor --json` and returns the codex_instructions result.
//
// @created-by T002
func (s codexFileSetup) result(t *testing.T) doctor.Result {
	t.Helper()
	_, out := s.run(t, "--json")
	return codexInstructionsResult(t, out)
}

func codexInstructionsResult(t *testing.T, out string) doctor.Result {
	t.Helper()
	var rep doctor.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("report is not JSON: %v: %s", err, out)
	}
	for _, res := range rep.Results {
		if res.ID == doctor.IDCodexInstructions {
			return res
		}
	}
	t.Fatalf("no result %s in: %s", doctor.IDCodexInstructions, out)
	return doctor.Result{}
}

// TestDoctorCommandWarnsAboutCodexInstructions runs the doctor against a real
// daemon, so that no other check fails: the warning keeps the exit code 0 and
// the report holds neither the text nor the path of the file.
//
// @created-by T002
func TestDoctorCommandWarnsAboutCodexInstructions(t *testing.T) {
	s := newCodexFileSetup(t, "codex-cli")
	writeInstructions(t, s.codexHome, "AGENTS.md", codexFileMarker)
	// The daemon needs the API, which the other cases keep off.
	content, err := os.ReadFile(s.config)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	content = bytes.Replace(content, []byte("api_port = 0"), []byte("api_port = "+strconv.Itoa(loopbackPort(t))), 1)
	if err := os.WriteFile(s.config, content, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	// The daemon resolves its home folder from the process environment.
	t.Setenv("HOME", s.home)
	t.Setenv("USERPROFILE", s.home)
	t.Setenv("CODEX_HOME", s.codexHome)
	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	emb, err := StartEmbedded(t.Context(), EmbeddedOptions{ConfigPath: s.config, DataDir: s.data})
	if err != nil {
		t.Fatalf("StartEmbedded: %v", err)
	}
	defer emb.Stop()

	for _, args := range [][]string{nil, {"--json"}} {
		code, out := s.run(t, args...)

		if code != ExitOK {
			t.Errorf("%v: exit code = %d, want %d: %s", args, code, ExitOK, out)
		}
		// "codexhome" is the folder of the file. It has no separator, so JSON
		// cannot hide it by escaping.
		for _, secret := range []string{codexFileMarker, "AGENTS", "codexhome"} {
			if strings.Contains(out, secret) {
				t.Errorf("%v: report contains %q: %s", args, secret, out)
			}
		}
		if args == nil {
			if !strings.Contains(out, "WARN") || !strings.Contains(out, "codex instructions") {
				t.Errorf("text report has no warning: %s", out)
			}
			continue
		}
		if res := codexInstructionsResult(t, out); res.Status != doctor.StatusWarn {
			t.Errorf("result = %+v, want WARN", res)
		}
	}
}

// TestDoctorCommandCodexInstructionStates checks the other states through the
// doctor command.
//
// @created-by T002
// @modified-by review-fix
func TestDoctorCommandCodexInstructionStates(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		prepare  func(t *testing.T, s *codexFileSetup)
		status   doctor.Status
		message  string
	}{
		{
			name: "no file", provider: "codex-cli",
			prepare: func(*testing.T, *codexFileSetup) {},
			status:  doctor.StatusOK, message: "no global instruction file of Codex",
		},
		{
			name: "empty files", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				writeInstructions(t, s.codexHome, "AGENTS.md", "")
				writeInstructions(t, s.codexHome, "AGENTS.override.md", "")
			},
			status: doctor.StatusOK, message: "no global instruction file of Codex",
		},
		{
			name: "folder with the file name", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				writeInstructions(t, filepath.Join(s.codexHome, "AGENTS.md"), "note.txt", codexFileMarker)
			},
			status: doctor.StatusOK, message: "no global instruction file of Codex",
		},
		{
			name: "only the override file", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				writeInstructions(t, s.codexHome, "AGENTS.override.md", codexFileMarker)
			},
			status: doctor.StatusWarn, message: "Codex loads the global instruction file",
		},
		{
			name: "no CODEX_HOME", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				s.env = ""
				writeInstructions(t, filepath.Join(s.home, ".codex"), "AGENTS.md", codexFileMarker)
			},
			status: doctor.StatusWarn, message: "Codex loads the global instruction file",
		},
		{
			name: "CODEX_HOME wins over the home folder", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				writeInstructions(t, filepath.Join(s.home, ".codex"), "AGENTS.md", codexFileMarker)
			},
			status: doctor.StatusOK, message: "no global instruction file of Codex",
		},
		{
			name: "relative CODEX_HOME", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				s.env = "codexhome"
				writeInstructions(t, filepath.Join(s.home, ".codex"), "AGENTS.md", codexFileMarker)
			},
			status: doctor.StatusSkip, message: "the provider is unknown",
		},
		{
			name: "another provider", provider: "claude-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				writeInstructions(t, s.codexHome, "AGENTS.md", codexFileMarker)
			},
			status: doctor.StatusSkip, message: "the provider is not codex-cli",
		},
		{
			name: "other schema version", provider: "codex-cli",
			prepare: func(t *testing.T, s *codexFileSetup) {
				writeInstructions(t, s.codexHome, "AGENTS.md", codexFileMarker)
				cfg := config.Config{DataDir: s.data}
				withStore(t, cfg, func(*store.Store) {})
				db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(s.data)))
				if err != nil {
					t.Fatalf("open database: %v", err)
				}
				_, err = db.ExecContext(t.Context(), `PRAGMA user_version = 9999`)
				if closeErr := db.Close(); err != nil || closeErr != nil {
					t.Fatalf("set user_version: %v, close: %v", err, closeErr)
				}
			},
			status: doctor.StatusSkip, message: "the provider is unknown",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newCodexFileSetup(t, tc.provider)
			tc.prepare(t, &s)

			res := s.result(t)

			if res.Status != tc.status || !strings.Contains(res.Message, tc.message) {
				t.Errorf("result = %+v, want %s with %q", res, tc.status, tc.message)
			}
		})
	}
}

// TestCodexInstructionFileStatError checks that a file that cannot be checked
// counts as a file: the doctor must warn, not report "OK".
//
// @created-by review-fix
func TestCodexInstructionFileStatError(t *testing.T) {
	stat := func(path string) (fs.FileInfo, error) {
		return nil, &fs.PathError{Op: "stat", Path: path, Err: fs.ErrPermission}
	}
	// A crash on the nil FileInfo must show as a failed test, not stop the run.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("codexInstructionFile panicked: %v", r)
		}
	}()

	if !codexInstructionFile("dir", stat) {
		t.Error("codexInstructionFile = false, want true for a stat error")
	}
}

// TestCodexHomeDir checks the choice of the Codex home folder.
//
// @created-by review-fix
func TestCodexHomeDir(t *testing.T) {
	abs := shortTempDir(t)
	tests := []struct {
		name, codexHome, home, dir string
		ok                         bool
	}{
		{name: "CODEX_HOME", codexHome: abs, home: "h", dir: abs, ok: true},
		{name: "home folder", home: abs, dir: filepath.Join(abs, ".codex"), ok: true},
		{name: "no home folder"},
		{name: "relative CODEX_HOME", codexHome: "codex", home: abs},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir, ok := codexHomeDir(tc.codexHome, tc.home)

			if ok != tc.ok || (tc.ok && dir != tc.dir) {
				t.Errorf("codexHomeDir = %q, %v, want %q, %v", dir, ok, tc.dir, tc.ok)
			}
		})
	}
}
