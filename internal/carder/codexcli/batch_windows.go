package codexcli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"github.com/shod/memortex/internal/carder"
)

// forBatch returns the process for a .cmd or .bat command. Windows runs a batch
// file through cmd.exe, and cmd.exe strips the first and the last quote of a
// line with more than one quoted part. A path with a space then does not start.
// So the provider starts cmd.exe itself with a raw command line. Another
// command gives cmd back.
//
// @created-by T011
// @spec FR-001
func forBatch(ctx context.Context, cmd *exec.Cmd, command string, args []string) (*exec.Cmd, error) {
	path, ok := batchPath(command)
	if !ok {
		return cmd, nil
	}
	if slices.ContainsFunc(args, unsafeForCmd) {
		return nil, &carder.CallError{Kind: "workdir", SafeMsg: "the LLM working folder path is not supported for a codex script command"}
	}
	shell := os.Getenv("ComSpec")
	if shell == "" {
		shell = "cmd.exe"
	}
	batch := exec.CommandContext(ctx, shell) //nolint:gosec // command comes from the daemon config
	batch.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(shell) + " " + batchCommandLine(path, args)}
	return batch, nil
}

// batchCommandLine returns the cmd.exe arguments that run the script. With /s,
// cmd.exe removes exactly the outer pair of quotes and keeps the inner ones.
//
// @created-by T011
func batchCommandLine(path string, args []string) string {
	var line strings.Builder
	line.WriteString(`/d /s /c ""` + filepath.FromSlash(path) + `"`)
	for _, arg := range args {
		if arg == "" || strings.Contains(arg, " ") {
			arg = `"` + arg + `"`
		}
		line.WriteString(" " + arg)
	}
	line.WriteString(`"`)
	return line.String()
}

// unsafeForCmd reports whether the argument holds a character that cmd.exe
// treats specially inside or outside quotes.
//
// @created-by T011
func unsafeForCmd(arg string) bool {
	return strings.ContainsAny(arg, `"%^&|<>!`) || strings.ContainsFunc(arg, unicode.IsControl)
}
