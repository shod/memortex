package tui

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/internal/version"
)

// Tests for Main (contracts/cli.md, "Command line"; research R11, R12).
// runProgram is replaced by a fake, so no terminal starts.
//
// @created-by T013
// @spec FR-003
// @spec FR-004
// @spec FR-062

// programRecorder replaces runProgram and records the models it gets.
//
// @created-by T013
type programRecorder struct {
	models []tea.Model
	err    error
}

// fakeProgram installs a recorder as runProgram and restores the old value at
// the end of the test.
//
// @created-by T013
func fakeProgram(t *testing.T, err error) *programRecorder {
	t.Helper()
	rec := &programRecorder{err: err}
	old := runProgram
	runProgram = func(m tea.Model) error {
		rec.models = append(rec.models, m)
		return rec.err
	}
	t.Cleanup(func() { runProgram = old })
	return rec
}

// runMain runs Main and returns the exit code and both outputs.
//
// @created-by T013
func runMain(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Main(args, &out, &errOut, noEnv)
	return code, out.String(), errOut.String()
}

// @created-by T013
func TestMainVersion(t *testing.T) {
	oldV, oldC, oldD := version.Version, version.Commit, version.BuildDate
	version.Version, version.Commit, version.BuildDate = "1.2.3", "abc123", "2026-11-04T10:00:00Z"
	t.Cleanup(func() { version.Version, version.Commit, version.BuildDate = oldV, oldC, oldD })
	rec := fakeProgram(t, nil)

	code, stdout, stderr := runMain("--version")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %q", code, stderr)
	}
	want := "memortex-tui 1.2.3 (abc123, 2026-11-04T10:00:00Z)"
	if got := strings.TrimSpace(stdout); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if len(rec.models) != 0 {
		t.Fatal("--version started the program")
	}
}

// @created-by T013
func TestMainHelp(t *testing.T) {
	rec := fakeProgram(t, nil)

	code, stdout, stderr := runMain("--help")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %q", code, stderr)
	}
	for _, want := range []string{"--config", "--data-dir"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("help output lacks %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "--log-level") {
		t.Errorf("help output lists --log-level:\n%s", stdout)
	}
	if len(rec.models) != 0 {
		t.Fatal("--help started the program")
	}
}

// @created-by T013
func TestMainBadFlag(t *testing.T) {
	cases := map[string][]string{
		"unknown flag":      {"--bogus"},
		"log-level flag":    {"--log-level", "debug"},
		"log-level equals":  {"--log-level=debug"},
		"unexpected arg":    {"search"},
		"config no value":   {"--config"},
		"data-dir no value": {"--data-dir"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			rec := fakeProgram(t, nil)

			code, stdout, stderr := runMain(args...)

			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if strings.TrimSpace(stderr) == "" {
				t.Error("no message on stderr")
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if len(rec.models) != 0 {
				t.Fatal("a bad flag started the program")
			}
		})
	}
}

// A missing daemon (no run.json) is not an error exit: the program starts and
// shows the connection state (FR-004).
//
// @created-by T013
func TestMainMissingDaemonStartsProgram(t *testing.T) {
	rec := fakeProgram(t, nil)
	l := newLayout(t, testToken(21), "") // api.token only, no run.json

	var out, errOut bytes.Buffer
	code := Main([]string{"--config", l.configPath, "--data-dir", l.dataDir}, &out, &errOut, noEnv)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %q", code, errOut.String())
	}
	if len(rec.models) != 1 {
		t.Fatalf("program started %d times, want 1", len(rec.models))
	}
	if rec.models[0] == nil {
		t.Fatal("program got a nil model")
	}
}

// The folders also come from the environment, as for memortex.
//
// @created-by T013
func TestMainReadsEnvironment(t *testing.T) {
	rec := fakeProgram(t, nil)
	l := newLayout(t, testToken(22), "")
	env := func(k string) string {
		switch k {
		case "MEMORTEX_CONFIG":
			return l.configPath
		case "MEMORTEX_DATA_DIR":
			return l.dataDir
		}
		return ""
	}

	var out, errOut bytes.Buffer
	code := Main(nil, &out, &errOut, env)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %q", code, errOut.String())
	}
	if len(rec.models) != 1 {
		t.Fatalf("program started %d times, want 1", len(rec.models))
	}
}

// @created-by T013
func TestMainTerminalStartError(t *testing.T) {
	fakeProgram(t, errors.New("no tty available"))
	l := newLayout(t, testToken(23), "")

	var out, errOut bytes.Buffer
	code := Main([]string{"--config", l.configPath, "--data-dir", l.dataDir}, &out, &errOut, noEnv)

	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "no tty available") {
		t.Errorf("stderr = %q, want the start error", errOut.String())
	}
}

// Neither output stream may carry the token (FR-007, R11).
//
// @created-by T013
func TestMainOutputsHideToken(t *testing.T) {
	token := testToken(24)
	l := newLayout(t, token, "")
	base := []string{"--config", l.configPath, "--data-dir", l.dataDir}
	cases := map[string]struct {
		args []string
		err  error
	}{
		"run":         {args: base},
		"start error": {args: base, err: errors.New("no tty available")},
		"version":     {args: []string{"--version"}},
		"help":        {args: []string{"--help"}},
		"bad flag":    {args: append([]string{"--bogus"}, base...)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fakeProgram(t, tc.err)
			var out, errOut bytes.Buffer

			Main(tc.args, &out, &errOut, noEnv)

			if strings.Contains(out.String(), token) || strings.Contains(errOut.String(), token) {
				t.Fatal("an output stream contains the token")
			}
		})
	}
}

// NO_COLOR set and not empty sets the model flag; an empty value does not.
//
// @created-by T019
// @spec FR-005
func TestMainNoColorFromEnvironment(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{{"1", true}, {"", false}} {
		rec := fakeProgram(t, nil)
		env := func(k string) string {
			if k == "NO_COLOR" {
				return tc.value
			}
			return ""
		}
		var out, errOut bytes.Buffer
		if code := Main(nil, &out, &errOut, env); code != 0 {
			t.Fatalf("NO_COLOR=%q: exit code = %d; stderr: %q", tc.value, code, errOut.String())
		}
		m, ok := rec.models[0].(Model)
		if !ok {
			t.Fatalf("NO_COLOR=%q: model type = %T, want Model", tc.value, rec.models[0])
		}
		if m.noColor != tc.want {
			t.Errorf("NO_COLOR=%q: noColor = %v, want %v", tc.value, m.noColor, tc.want)
		}
	}
}
