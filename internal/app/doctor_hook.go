package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// maxHookOutput is the longest part of the hook output that doctor keeps.
//
// @created-by T018
const maxHookOutput = 4096

// hookShell runs one shell command line in dir and returns its exit code and
// combined output. The real one is runShellCommand; tests replace it.
//
// @created-by T018
// @spec FR-001
type hookShell func(ctx context.Context, dir, command string) (exit int, out string, err error)

// capBuffer keeps the first max bytes written to it and drops the rest. Write
// never fails, so the child process never blocks on a full pipe.
//
// @created-by T018
type capBuffer struct {
	buf bytes.Buffer
	max int
}

// Write stores what still fits and reports the whole input as written.
//
// @created-by T018
func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// runShellCommand runs the command line with the system shell in dir. A command
// that starts and exits with a non-zero code is not an error: the exit code is
// the result. A start error or a time-out is an error.
//
// @created-by T018
// @spec FR-001
func runShellCommand(ctx context.Context, dir, command string) (int, string, error) {
	cmd := shellCommand(ctx, command)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second // a grandchild that keeps the pipe open must not block us
	out := &capBuffer{max: maxHookOutput}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	text := out.buf.String()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return -1, text, fmt.Errorf("the hook command did not finish: %w", ctxErr)
	}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, text, nil
	case errors.As(err, &exitErr):
		return exitErr.ExitCode(), text, nil
	}
	return -1, text, err
}

// runHookIn runs the hook command with shell in a new temporary working folder,
// which it removes afterwards. The folder has no project, so the hook cannot
// depend on the folder doctor runs in.
//
// @created-by T018
// @spec FR-001
func runHookIn(ctx context.Context, shell hookShell, command string) (int, string, error) {
	dir, err := os.MkdirTemp("", "memortex-doctor-")
	if err != nil {
		return -1, "", fmt.Errorf("create the temporary folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	return shell(ctx, dir, command)
}
