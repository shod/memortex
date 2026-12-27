package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// IsTerminal reports whether f is attached to a terminal (a console on
// Windows, a tty on Linux and macOS). A regular file, a pipe or nil is not.
//
// @created-by T047
// @spec FR-023
func IsTerminal(f *os.File) bool {
	if f == nil {
		return false
	}
	return isTerminal(f)
}

// ErrNoTerminal reports that no terminal emulator was found to host a console
// program.
//
// @created-by T038
// @spec FR-043
var ErrNoTerminal = errors.New("no terminal emulator found")

// ConsoleCommand describes how to start a console program in its own terminal
// window. NewConsole is true when the program runs in a new console of its
// own (Windows CREATE_NEW_CONSOLE) and Argv is the program itself.
//
// @created-by T038
// @spec FR-043
type ConsoleCommand struct {
	Argv       []string
	NewConsole bool
}

// NewConsoleCommand builds the command that runs exe with args in a terminal
// window. On "windows" the program itself starts in a new console. On the
// others it runs through x-terminal-emulator, else the program named by the
// TERMINAL variable, else it returns ErrNoTerminal. getenv and lookPath are
// injected so a test needs no real terminal.
//
// @created-by T038
// @modified-by T040
// @spec FR-043
func NewConsoleCommand(goos, exe string, args []string, getenv func(string) string, lookPath func(string) (string, error)) (ConsoleCommand, error) {
	if goos == "windows" {
		return ConsoleCommand{Argv: append([]string{exe}, args...), NewConsole: true}, nil
	}
	candidates := []string{"x-terminal-emulator"}
	if t := getenv("TERMINAL"); t != "" {
		candidates = append(candidates, t)
	}
	for _, term := range candidates {
		if _, err := lookPath(term); err != nil {
			continue
		}
		argv := append([]string{term, "-e", exe}, args...)
		return ConsoleCommand{Argv: argv}, nil
	}
	return ConsoleCommand{}, ErrNoTerminal
}

// StartInNewConsole starts exe with args in a terminal window of its own and
// returns once the process has started, without waiting for it to end. It
// returns ErrNoTerminal when no terminal emulator is available.
//
// @created-by T040
// @spec FR-043
func StartInNewConsole(exe string, args []string) error {
	cc, err := NewConsoleCommand(runtime.GOOS, exe, args, os.Getenv, exec.LookPath)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(context.Background(), cc.Argv[0], cc.Argv[1:]...) //nolint:gosec // argv is built by NewConsoleCommand from the TUI path
	cmd.SysProcAttr = newConsoleAttr(cc.NewConsole)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
