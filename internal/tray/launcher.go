package tray

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// Launcher is the seam for starting programs and opening folders. The
// platform-backed implementation is added by a later task.
//
// @created-by T006
// @spec FR-040
type Launcher interface {
	// FindProgram looks for a program by name. It returns the path (empty when
	// not found) and the folders that were searched.
	FindProgram(name string) (path string, searched []string)
	// StartDaemon starts the daemon program at path without waiting for it.
	StartDaemon(path string) error
	// DaemonLockHeld reports whether another process holds the daemon lock.
	DaemonLockHeld() bool
	// OpenFolder opens dir in the file manager.
	OpenFolder(dir string) error
	// OpenPanel starts the panel program (`memortex-panel open`).
	OpenPanel(path string) error
	// OpenTUI starts the TUI program in a new console.
	OpenTUI(path string) error
}

// findProgramIn looks for a program in the tray folder first, then with
// lookPath (FR-027). It returns the path (empty when not found) and the
// folders that were searched.
//
// @created-by T028
// @modified-by T035
// @spec FR-027
func findProgramIn(name, exeDir string, lookPath func(string) (string, error)) (path string, searched []string) {
	file := name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if exeDir != "" {
		searched = append(searched, exeDir)
		candidate := filepath.Join(exeDir, file)
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate, searched
		}
	}
	searched = append(searched, "PATH")
	if p, err := lookPath(name); err == nil && p != "" {
		return p, searched
	}
	return "", searched
}

// platformLauncher is the Launcher over internal/platform.
//
// @created-by T035
// @spec FR-025
// @spec FR-027
type platformLauncher struct {
	dataDir    string
	overrides  platform.Overrides
	systemRoot string
	// runPanel runs `memortex-panel open` and waits for it to exit. It returns the
	// stderr of the command and the exit error. A nil value means the default
	// runner (T041). Tests set it to fake the exit code, stderr and timeout.
	//
	// @created-by T039
	runPanel panelRunFunc
}

// panelOpenTimeout is the longest wait for `memortex-panel open` to exit (R9).
//
// @created-by T039
// @spec FR-041
const panelOpenTimeout = 10 * time.Second

// panelRunFunc runs the panel program with args, waits for it to exit and
// returns its stderr and the exit error. The context carries the timeout.
//
// @created-by T039
type panelRunFunc func(ctx context.Context, path string, args []string) (stderr string, err error)

// panelOpenArgs returns the arguments of `memortex-panel open`: the tray
// --config and --data-dir overrides, and no token (R9). Empty overrides are
// skipped.
//
// @created-by T039
// @modified-by T041
// @spec FR-041
func panelOpenArgs(o platform.Overrides) []string {
	args := []string{"open"}
	if o.ConfigPath != "" {
		args = append(args, "--config", o.ConfigPath)
	}
	if o.DataDir != "" {
		args = append(args, "--data-dir", o.DataDir)
	}
	return args
}

// runPanelCommand is the default panelRunFunc. It runs the program, captures
// stderr and waits for the exit or the context deadline.
//
// @created-by T041
// @spec FR-041
func runPanelCommand(ctx context.Context, path string, args []string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // path comes from FindProgram, args are built by panelOpenArgs
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.String(), err
}

// FindProgram looks in the folder of the tray program, then in PATH.
func (l platformLauncher) FindProgram(name string) (string, []string) {
	dir := ""
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	return findProgramIn(name, dir, exec.LookPath)
}

// StartDaemon starts the daemon without a console window and without waiting.
func (l platformLauncher) StartDaemon(path string) error {
	return platform.StartDetached(platform.DaemonStartCommand(runtime.GOOS, l.systemRoot, path, l.overrides))
}

// DaemonLockHeld reports whether another process holds the daemon lock. A
// probe error counts as "not held", so a broken probe never blocks a start.
func (l platformLauncher) DaemonLockHeld() bool {
	held, err := platform.ProbeLock(config.LockPath(l.dataDir))
	return err == nil && held
}

// OpenFolder opens dir in the file manager.
func (l platformLauncher) OpenFolder(dir string) error { return platform.OpenFolder(dir) }

// OpenPanel runs `memortex-panel open` with the tray overrides and waits at most
// panelOpenTimeout. On failure the error holds the first stderr line only.
//
// @created-by T041
// @spec FR-041
func (l platformLauncher) OpenPanel(path string) error {
	run := l.runPanel
	if run == nil {
		run = runPanelCommand
	}
	ctx, cancel := context.WithTimeout(context.Background(), panelOpenTimeout)
	defer cancel()
	stderr, err := run(ctx, path, panelOpenArgs(l.overrides))
	if err == nil {
		return nil
	}
	if line, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n"); strings.TrimSpace(line) != "" {
		if looksSecret(line) {
			// The panel may print its login address with a token (FR-014, FR-043).
			return errors.New("the panel did not start; see its own log")
		}
		return errors.New(strings.TrimSpace(line))
	}
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		return errors.New("the panel did not answer in time")
	}
	return err
}

// secretLikeRe matches what can carry a secret in a program output line: a
// login query or a Bearer header, or a long run of token characters.
var secretLikeRe = regexp.MustCompile(`(?i)([?&]t=|[?&]token=|bearer\s|token[=:\s]+\S|[A-Za-z0-9_-]{24,})`)

// looksSecret reports whether a line of program output may hold a token.
//
// @created-by T048
// @spec FR-014
func looksSecret(line string) bool { return secretLikeRe.MatchString(line) }

// OpenTUI starts the TUI in a new console with the tray overrides.
//
// @created-by T041
// @spec FR-040
func (l platformLauncher) OpenTUI(path string) error {
	var args []string
	if l.overrides.ConfigPath != "" {
		args = append(args, "--config", l.overrides.ConfigPath)
	}
	if l.overrides.DataDir != "" {
		args = append(args, "--data-dir", l.overrides.DataDir)
	}
	return platform.StartInNewConsole(path, args)
}
