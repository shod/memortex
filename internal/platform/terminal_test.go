package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// TestIsTerminalRegularFile checks that a regular file and nil are not
// terminals.
//
// @created-by T047
// @spec FR-023
func TestIsTerminalRegularFile(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "plain.txt"))
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	defer func() { _ = f.Close() }()
	if IsTerminal(f) {
		t.Error("IsTerminal(regular file) = true, want false")
	}
	if IsTerminal(nil) {
		t.Error("IsTerminal(nil) = true, want false")
	}
}

// TestIsTerminalPipe checks that a pipe is not a terminal.
//
// @created-by T047
// @spec FR-023
func TestIsTerminalPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	if IsTerminal(r) || IsTerminal(w) {
		t.Error("IsTerminal(pipe) = true, want false")
	}
}

// TestNewConsoleCommand checks the command that opens a program in a terminal
// window on each operating system.
//
// @created-by T038
// @spec FR-043
func TestNewConsoleCommand(t *testing.T) {
	const exe = `C:\tray\memortex-tui.exe`
	args := []string{"--config", "c.toml"}

	lookup := func(found ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			for _, f := range found {
				if f == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", exec.ErrNotFound
		}
	}
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	tests := []struct {
		name     string
		goos     string
		getenv   func(string) string
		lookPath func(string) (string, error)
		want     ConsoleCommand
		wantErr  error
	}{
		{
			name:     "windows starts the program in a new console",
			goos:     "windows",
			getenv:   env(nil),
			lookPath: lookup(),
			want:     ConsoleCommand{Argv: []string{exe, "--config", "c.toml"}, NewConsole: true},
		},
		{
			name:     "linux prefers x-terminal-emulator",
			goos:     "linux",
			getenv:   env(map[string]string{"TERMINAL": "xterm"}),
			lookPath: lookup("x-terminal-emulator", "xterm"),
			want:     ConsoleCommand{Argv: []string{"x-terminal-emulator", "-e", exe, "--config", "c.toml"}},
		},
		{
			name:     "linux falls back to TERMINAL",
			goos:     "linux",
			getenv:   env(map[string]string{"TERMINAL": "xterm"}),
			lookPath: lookup("xterm"),
			want:     ConsoleCommand{Argv: []string{"xterm", "-e", exe, "--config", "c.toml"}},
		},
		{
			name:     "linux with TERMINAL missing from PATH",
			goos:     "linux",
			getenv:   env(map[string]string{"TERMINAL": "xterm"}),
			lookPath: lookup(),
			wantErr:  ErrNoTerminal,
		},
		{
			name:     "linux with no terminal at all",
			goos:     "linux",
			getenv:   env(nil),
			lookPath: lookup(),
			wantErr:  ErrNoTerminal,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewConsoleCommand(tc.goos, exe, args, tc.getenv, tc.lookPath)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("NewConsoleCommand = %+v, want %+v", got, tc.want)
			}
		})
	}
}
