package tray

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/version"
	"github.com/shod/memortex/pkg/apiclient"
)

// runShell starts the tray shell and blocks until the user exits. Tests
// replace it, so no real tray starts.
//
// @created-by T008
// @modified-by T009
// @modified-by T020
// @spec FR-001
var runShell = runSystray

// usageText is the help text. It uses the double-dash spelling that the
// contract documents.
//
// @created-by T009
// @modified-by review-phase-6
const usageText = `Usage: memortex-tray [--config <path>] [--data-dir <path>]
       memortex-tray install-autostart [--config <path>] [--data-dir <path>]
       memortex-tray uninstall-autostart [--config <path>] [--data-dir <path>]

Tray application of the second brain. It talks to a running memortex.

Options:
  --config <path>     path to the config folder or file (env MEMORTEX_CONFIG)
  --data-dir <path>   path to the data folder (env MEMORTEX_DATA_DIR)
  --version           print the version and exit
  --help              print this help and exit
`

// Main is the entry point of the memortex-tray command. It returns the process
// exit code: 0 for a normal end (also when another copy already runs), 1 when
// the start fails, 2 for a usage error. A missing daemon is not an error: the
// tray starts and shows "daemon not running".
//
// @created-by T002
// @modified-by T009
// @modified-by T046
// @modified-by T003
// @spec FR-001
// @spec FR-003
// @spec FR-007
func Main(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if runtime.GOOS == "windows" {
		platform.AttachParentConsole() // before any print
	}

	fs := flag.NewFlagSet("memortex-tray", flag.ContinueOnError)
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
		_, _ = fmt.Fprintf(stderr, "memortex-tray: %v\n\n%s", err, usageText)
		return 2
	}
	if cmd := fs.Arg(0); cmd == cmdInstallAutostart || cmd == cmdUninstallAutostart {
		// No tray lock and no shell: only the autostart record changes.
		return runAutostart(cmd, platform.Overrides{ConfigPath: o.ConfigPath, DataDir: o.DataDir}, fs.Args()[1:], stdout, stderr, getenv)
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: unexpected argument %q\n\n%s", fs.Arg(0), usageText)
		return 2
	}
	if showVersion {
		_, _ = fmt.Fprintf(stdout, "memortex-tray %s (%s, %s)\n", version.Version, version.Commit, version.BuildDate)
		return 0
	}

	home, _ := os.UserHomeDir() // an empty home is handled by config.Resolve
	cfg, err := config.Resolve(o, getenv, runtime.GOOS, home)
	var cfgErr *config.Error
	if err != nil && o.DataDir != "" && errors.As(err, &cfgErr) && cfgErr.Path == "default paths" {
		// No default config location (for example no APPDATA), but the data
		// folder is given: start with the built-in defaults.
		cfg, err = config.Config{DataDir: o.DataDir}, nil
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: create data folder: %v\n", err)
		return 1
	}

	lock, err := platform.AcquireLock(config.TrayLockPath(cfg.DataDir))
	if err != nil {
		if errors.Is(err, platform.ErrLocked) {
			_, _ = fmt.Fprintln(stderr, "memortex-tray is already running")
			return 0
		}
		_, _ = fmt.Fprintf(stderr, "memortex-tray: take the tray lock: %v\n", err)
		return 1
	}
	defer func() { _ = lock.Release() }()

	log, closeLog := openLog(cfg, stderr)
	defer func() { _ = closeLog() }()

	api := newAPIDaemon(func() (apiclient.Endpoint, error) {
		return apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: o.ConfigPath, DataDir: o.DataDir, Getenv: getenv})
	})
	c := newController(api, log)
	c.launcher = platformLauncher{
		dataDir:    cfg.DataDir,
		overrides:  platform.Overrides{ConfigPath: o.ConfigPath, DataDir: o.DataDir},
		systemRoot: getenv("SystemRoot"),
	}
	c.logDirFallback = func() string { return filepath.Dir(config.LogPath(cfg.DataDir)) }
	c.restartWait = restartWaitFor(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := runShell(ctx, c); err != nil {
		log.Error("tray shell stopped", "err", err)
		_, _ = fmt.Fprintf(stderr, "memortex-tray: %v\n", err)
		return 1
	}
	return 0
}

// openLog opens the tray log file. When the file cannot be opened, it warns on
// stderr and logs to stderr instead, so the tray still starts. The returned
// function closes the log file.
//
// @created-by T009
// @spec FR-007
func openLog(cfg config.Config, stderr io.Writer) (*slog.Logger, func() error) {
	level, err := logging.ParseLevel(cfg.LogLevel)
	if err != nil {
		level = slog.LevelInfo
	}
	sizeMB := cfg.LogMaxSizeMB
	if sizeMB < 1 {
		sizeMB = config.DefaultLogMaxSizeMB
	}
	files := cfg.LogMaxFiles
	if files < 1 {
		files = config.DefaultLogMaxFiles
	}
	rw, err := logging.NewRotatingWriter(config.TrayLogPath(cfg.DataDir), int64(sizeMB)*1024*1024, files)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "memortex-tray: log file disabled: %v\n", err)
		return logging.New(stderr, level), func() error { return nil }
	}
	return logging.New(rw, level), rw.Close
}
