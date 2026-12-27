package panel

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/version"
)

// exitUsage is the exit code of a usage error (contracts/cli.md).
const exitUsage = 2

// usageText is the help text (double-dash spelling as in the contract).
const usageText = `Usage:
  memortex-panel [open]  [--config <path>] [--data-dir <path>]
  memortex-panel serve   [--config <path>] [--data-dir <path>] [--port <n>]
  memortex-panel --version

Local web panel of the second brain.

Commands:
  open    open the panel in the default browser (starts the server if needed)
  serve   run the panel server on 127.0.0.1

Options:
  --config <path>     path to the config folder or file (env MEMORTEX_CONFIG)
  --data-dir <path>   path to the data folder (env MEMORTEX_DATA_DIR)
  --port <n>          serve only: TCP port (default panel_port from config.toml)
  --version           print the version and exit
`

// Main is the entry point of the memortex-panel command. It returns the process
// exit code: 0 for success, 1 for a failure, 2 for a usage error, 4 when
// another server runs for the data folder.
//
// @created-by T002
// @modified-by T022
// @spec FR-001, FR-004, FR-005, FR-006, FR-012, FR-092
func Main(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	cmd, rest := "open", args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, rest = args[0], args[1:]
	}
	if cmd != "open" && cmd != "serve" {
		_, _ = fmt.Fprintf(stderr, "memortex-panel: unknown command %q\n\n%s", cmd, usageText)
		return exitUsage
	}

	fs := flag.NewFlagSet("memortex-panel "+cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors are printed below, in our own format
	var o config.Overrides
	var showVersion bool
	port := -1
	fs.StringVar(&o.ConfigPath, "config", "", "")
	fs.StringVar(&o.DataDir, "data-dir", "", "")
	fs.BoolVar(&showVersion, "version", false, "")
	if cmd == "serve" {
		fs.IntVar(&port, "port", -1, "")
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(stdout, usageText)
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "memortex-panel: %v\n\n%s", err, usageText)
		return exitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "memortex-panel: unexpected argument %q\n\n%s", fs.Arg(0), usageText)
		return exitUsage
	}
	if showVersion {
		_, _ = fmt.Fprintf(stdout, "memortex-panel %s (%s, %s)\n", version.Version, version.Commit, version.BuildDate)
		return 0
	}
	if port != -1 && (port < 1 || port > 65535) {
		_, _ = fmt.Fprintf(stderr, "memortex-panel: --port must be 1..65535, got %d\n\n%s", port, usageText)
		return exitUsage
	}

	home, _ := os.UserHomeDir() // an empty home is handled by config.Resolve
	cfg, err := config.Resolve(o, getenv, runtime.GOOS, home)
	var cfgErr *config.Error
	if err != nil && o.DataDir != "" && errors.As(err, &cfgErr) && cfgErr.Path == "default paths" {
		// No default config location, but the data folder is given: use the
		// built-in defaults.
		cfg, err = config.Config{DataDir: o.DataDir, PanelPort: config.DefaultPanelPort}, nil
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-panel: %v\n", err)
		return exitFailure
	}

	if cmd == "open" {
		exe, err := os.Executable()
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "memortex-panel: could not find the memortex-panel executable")
			return exitFailure
		}
		return runOpen(openOptions{Exe: exe, ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir}, stderr)
	}

	if port == -1 {
		port = cfg.PanelPort
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, serveOptions{DataDir: cfg.DataDir, ConfigPath: cfg.ConfigPath, Port: port, Stderr: stderr})
}
