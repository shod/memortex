package codexcli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/shod/memortex/internal/carder"
)

const (
	// providerName is the llm.provider setting value for this provider.
	//
	// @created-by T009
	providerName = "codex-cli"

	// defaultModel is the model name of a call without -m: the output of the
	// command does not name the model (research R6).
	//
	// @created-by T009
	defaultModel = "codex-default"

	// killGrace is how long Wait waits for pipes after the process is killed.
	//
	// @created-by T009
	killGrace = 2 * time.Second
)

// maxOutputBytes is the most stdout that one call reads from the codex command.
// It is a variable so that a test can lower it.
//
// @created-by T007
var maxOutputBytes = 64 << 20

// maxStderrBytes is the most stderr that one call keeps in memory. It is a
// variable so that a test can lower it.
//
// @created-by T009
var maxStderrBytes = 64 << 10

// errOutputLimit ends the copy of stdout at maxOutputBytes.
//
// @created-by T009
var errOutputLimit = errors.New("codexcli: the output is over the limit")

// validModel is the rule for a model name that goes to the command line.
//
// @created-by T011
var validModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,99}$`)

// Provider calls the codex command line tool.
//
// @created-by T007
// @modified-by T009
// @spec FR-001
type Provider struct {
	command string
	workDir string
}

// New returns a provider for the given command and LLM working folder.
//
// @created-by T007
func New(command, workDir string) *Provider {
	return &Provider{command: command, workDir: workDir}
}

// Name returns "codex-cli".
//
// @created-by T007
// @modified-by T009
func (p *Provider) Name() string { return providerName }

// ModelName returns the model that a call with this llm.model setting records.
// A setting that is not a valid model name gives "codex-default", so that the
// raw value does not reach llm_calls or the status.
//
// @created-by T011
// @spec FR-011
func (p *Provider) ModelName(setting string) string {
	if model := codexModel(setting); validModel.MatchString(model) {
		return model
	}
	return defaultModel
}

// Ready checks that the command exists.
//
// @created-by T007
// @modified-by T009
// @spec FR-012
func (p *Provider) Ready(_ context.Context) error {
	if _, err := exec.LookPath(p.command); err != nil {
		return carder.NotReady("codex command not found")
	}
	return nil
}

// Call runs the command once.
//
// @created-by T007
// @modified-by T009
// @spec FR-001 FR-003 FR-004 FR-005 FR-006 FR-007 FR-008 FR-011 FR-014
func (p *Provider) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	if err := ctx.Err(); err != nil {
		return carder.Response{}, err
	}
	if model := codexModel(req.Model); model != "" && !validModel.MatchString(model) {
		return carder.Response{}, &carder.CallError{Kind: "model", SafeMsg: "llm.model is not a valid model name for codex"}
	}
	schemaPath, keys, err := p.prepare(req.Schema)
	if err != nil {
		return carder.Response{}, err
	}

	runCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}
	// stop ends the command when its output is over the limit.
	cmdCtx, stop := context.WithCancel(runCtx)
	defer stop()

	req = promptOnStdin(p.command, req)
	args := buildArgs(req, schemaPath)
	cmd := exec.CommandContext(cmdCtx, p.command, args...) //nolint:gosec // command comes from the daemon config
	if cmd, err = forBatch(cmdCtx, cmd, p.command, args); err != nil {
		return carder.Response{}, err
	}
	cmd.Dir = p.workDir
	cmd.Stdin = strings.NewReader(req.Input)
	stdout := &limitWriter{limit: maxOutputBytes, stop: stop}
	stderr := &headWriter{limit: maxStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Cancel = func() error { return carder.KillTree(cmdCtx, cmd) }
	cmd.WaitDelay = killGrace
	carder.SetProcessGroup(cmd)

	startErr := cmd.Start()
	var waitErr error
	if startErr == nil {
		waitErr = cmd.Wait()
	}

	switch {
	case ctx.Err() != nil:
		return carder.Response{}, ctx.Err()
	case stdout.over:
		return carder.Response{}, &carder.CallError{Kind: "output", SafeMsg: "codex output is too large"}
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return carder.Response{}, &carder.CallError{Kind: "timeout", SafeMsg: "codex command timed out after " + req.Timeout.String()}
	case startErr != nil:
		return carder.Response{}, &carder.CallError{Kind: "start", SafeMsg: "cannot run the codex command"}
	}
	// The command ended well, but another process still holds a pipe.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}

	res := readEvents(stdout.buf.Bytes())
	// An error event says more than the exit code.
	if res.failed {
		return carder.Response{}, mapEventError(res.errMsg)
	}
	if waitErr != nil {
		return carder.Response{}, exitError(waitErr, stderr.buf.String())
	}
	return mapResponse(res, keys, p.ModelName(req.Model))
}

// prepare creates the work folder and writes the strict copy of the schema. It
// returns the path of that file and the places of the optional properties. A
// request without a schema gives no file and an empty path.
//
// @created-by T009
// @spec FR-003
func (p *Provider) prepare(schema []byte) (string, optionalKeys, error) {
	var strict []byte
	var keys optionalKeys
	if len(schema) > 0 {
		var err error
		if strict, keys, err = strictSchema(schema); err != nil {
			return "", nil, &carder.CallError{Kind: "schema", SafeMsg: schemaText}
		}
	}
	if err := os.MkdirAll(p.workDir, 0o700); err != nil {
		return "", nil, &carder.CallError{Kind: "workdir", SafeMsg: "cannot create the LLM working folder"}
	}
	if len(schema) == 0 {
		return "", nil, nil
	}
	path, err := schemaFile(p.workDir, strict)
	if err != nil {
		return "", nil, &carder.CallError{Kind: "workdir", SafeMsg: "cannot write the codex schema file"}
	}
	return path, keys, nil
}

// buildArgs returns the codex command arguments (contracts/codex-command.md).
// An empty schema path, model or system prompt gives no argument.
//
// @created-by T009
// @spec FR-007 FR-008 FR-009
func buildArgs(req carder.Request, schemaPath string) []string {
	args := []string{
		"exec", "--json", "--ephemeral", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules",
		"--sandbox", "read-only", "--web-search", "disabled", "--no-read-memories", "--no-subagents",
	}
	if schemaPath != "" {
		args = append(args, "--output-schema", schemaPath)
	}
	if model := codexModel(req.Model); model != "" {
		args = append(args, "-m", model)
	}
	if req.System != "" {
		args = append(args, req.System)
	}
	return args
}

// promptOnStdin moves the system prompt to the start of stdin when the command
// is a Windows script (.cmd or .bat). cmd.exe ends the command line at the
// first line end, so a multi-line prompt argument arrives broken. Without a
// prompt argument, Codex reads its instructions from stdin.
//
// @created-by T011
// @spec FR-001
func promptOnStdin(command string, req carder.Request) carder.Request {
	if _, ok := batchPath(command); ok && req.System != "" {
		req.Input = req.System + "\n\n" + req.Input
		req.System = ""
	}
	return req
}

// batchPath returns the resolved path of the command and reports whether it is
// a Windows script (.cmd or .bat).
//
// @created-by T011
func batchPath(command string) (string, bool) {
	if path, err := exec.LookPath(command); err == nil {
		command = path
	}
	ext := strings.ToLower(filepath.Ext(command))
	return command, ext == ".cmd" || ext == ".bat"
}

// codexModel returns the value for -m, or "" when the model setting is not a
// Codex model (research R8).
//
// @created-by T009
// @spec FR-011
func codexModel(model string) string {
	switch {
	case model == "haiku", model == "sonnet", model == "opus", strings.HasPrefix(model, "claude"):
		return ""
	}
	return model
}

// mapResponse converts the events of a successful call to a Response. The
// command reports no money, so the carder estimates the cost.
//
// @created-by T009
// @spec FR-004 FR-005
func mapResponse(res result, keys optionalKeys, model string) (carder.Response, error) {
	if strings.TrimSpace(res.answer) == "" {
		return carder.Response{}, &carder.CallError{Kind: "empty", SafeMsg: "codex returned no answer"}
	}
	return carder.Response{
		Text:      dropNulls(res.answer, keys),
		Model:     model,
		TokensIn:  res.tokensIn,
		TokensOut: res.tokensOut,
	}, nil
}

// exitError builds the CallError for a failed command without an error event.
// Only the exit code and the first line of stderr, redacted and cut, go into
// the text. A line that quotes the input of the call is left out.
//
// @created-by T009
// @spec FR-014
func exitError(waitErr error, stderr string) error {
	if strings.Contains(stderr, "unexpected argument") {
		return &carder.CallError{Kind: "version", SafeMsg: "the codex command is too old; update Codex"}
	}
	msg := "codex exited with an error"
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		msg = fmt.Sprintf("codex exited with code %d", exitErr.ExitCode())
	}
	if line := firstLine(stderr); !quotesInput(line) {
		if text := carder.SafeText(line); text != "" {
			msg += ": " + text
		}
	}
	return &carder.CallError{Kind: "exit", SafeMsg: msg}
}

// firstLine returns the first line of s that is not blank, without the space
// around it.
//
// @created-by T011
func firstLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// limitWriter keeps at most limit bytes. A write over the limit calls stop and
// fails, so the command is not read to its end. The buffer is not embedded:
// its ReadFrom would pass the limit by.
//
// @created-by T009
type limitWriter struct {
	buf   bytes.Buffer
	limit int
	over  bool
	stop  func()
}

// Write adds p to the buffer, or stops the command.
//
// @created-by T009
func (w *limitWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buf.Len() {
		w.over = true
		w.stop()
		return 0, errOutputLimit
	}
	return w.buf.Write(p)
}

// headWriter keeps the first limit bytes and drops the rest. It never fails, so
// the command goes on.
//
// @created-by T009
type headWriter struct {
	buf   bytes.Buffer
	limit int
}

// Write adds the part of p that fits.
//
// @created-by T009
func (w *headWriter) Write(p []byte) (int, error) {
	w.buf.Write(p[:max(0, min(len(p), w.limit-w.buf.Len()))])
	return len(p), nil
}

var _ carder.Provider = (*Provider)(nil)
