package tui

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/version"
)

// runProgram starts the Bubble Tea program for the model and waits for it to end.
// The model asks for the alternate screen in its View. Tests replace this
// variable so they never open a terminal.
//
// @created-by T002
// @modified-by T014
var runProgram = func(m tea.Model) error {
	_, err := tea.NewProgram(m).Run()
	return err
}

// usageText is the help text. It uses the double-dash spelling that the
// contract documents (Go's flag package prints a single dash).
//
// @created-by T014
const usageText = `Usage: memortex-tui [--config <path>] [--data-dir <path>]

Terminal interface of the second brain. It talks to a running memortex.

Options:
  --config <path>     path to the config folder or file (env MEMORTEX_CONFIG)
  --data-dir <path>   path to the data folder (env MEMORTEX_DATA_DIR)
  --version           print the version and exit
  --help              print this help and exit
`

// Main is the entry point of memortex-tui. It returns the process exit code:
// 0 for a normal end, 1 when the terminal cannot start, 2 for a usage error.
//
// @created-by T002
// @modified-by T014
// @spec FR-003
// @spec FR-004
// @modified-by T007
// @modified-by T019
func Main(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("memortex-tui", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are printed below, in our own format
	var o config.Overrides
	var showVersion bool
	fs.StringVar(&o.ConfigPath, "config", "", "")
	fs.StringVar(&o.DataDir, "data-dir", "", "")
	fs.BoolVar(&showVersion, "version", false, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(stdout, usageText)
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "memortex-tui: %v\n\n%s", err, usageText)
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "memortex-tui: unexpected argument %q\n\n%s", fs.Arg(0), usageText)
		return 2
	}
	if showVersion {
		_, _ = fmt.Fprintf(stdout, "memortex-tui %s (%s, %s)\n", version.Version, version.Commit, version.BuildDate)
		return 0
	}

	// The model closes the event stream when it quits, so nothing is left open
	// after runProgram returns.
	m := newModel(newAPIBackend(o, getenv), time.Now, time.Local)
	// The start theme has no color; tea.ColorProfileMsg replaces it once the
	// terminal reports its profile (T008, FR-002).
	m.ascii = asciiMode(getenv)
	m.theme = newTheme(colorprofile.NoTTY, m.ascii)
	// T019, FR-005: NO_COLOR (set and not empty) keeps the NoTTY theme.
	m.noColor = getenv("NO_COLOR") != ""
	if err := runProgram(m); err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tui: %v\n", err)
		return 1
	}
	return 0
}
