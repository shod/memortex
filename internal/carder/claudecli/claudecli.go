// Package claudecli is the carder provider that runs the claude command.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/pkg/redact"
)

const (
	// providerName is the llm.provider setting value for this provider.
	//
	// @created-by T025
	providerName = "claude-cli"

	// defaultLimitWait is the pause when the limit text has no reset time.
	//
	// @created-by T025
	defaultLimitWait = time.Hour

	// maxSafeMsg is the length limit of error texts (log rule).
	//
	// @created-by T025
	maxSafeMsg = 500

	// killGrace is how long Wait waits for pipes after the process is killed.
	//
	// @created-by T025
	killGrace = 2 * time.Second
)

// resetRe finds the reset time (epoch seconds) in "usage limit reached|<epoch>".
//
// @created-by T025
var resetRe = regexp.MustCompile(`\|\s*(\d{9,11})\b`)

// Provider calls the claude command line tool.
//
// @created-by T024
// @modified-by T025
// @spec FR-014 FR-017 FR-013a
type Provider struct {
	command string
	workDir string
}

// New returns a provider for the given command and LLM working folder.
//
// @created-by T024
// @modified-by T025
func New(command, workDir string) *Provider {
	return &Provider{command: command, workDir: workDir}
}

// Name returns "claude-cli".
//
// @created-by T024
// @modified-by T025
func (p *Provider) Name() string { return providerName }

// Ready checks that the command exists.
//
// @created-by T024
// @modified-by T025
func (p *Provider) Ready(_ context.Context) error {
	if _, err := exec.LookPath(p.command); err != nil {
		return carder.NotReady("claude command not found")
	}
	return nil
}

// cliResult is the tolerant view of the JSON the claude command prints.
//
// @created-by T025
type cliResult struct {
	Subtype          string                     `json:"subtype"`
	IsError          bool                       `json:"is_error"`
	Result           string                     `json:"result"`
	StructuredOutput json.RawMessage            `json:"structured_output"`
	TotalCostUSD     float64                    `json:"total_cost_usd"`
	Usage            cliUsage                   `json:"usage"`
	ModelUsage       map[string]json.RawMessage `json:"modelUsage"`
}

// cliUsage holds the token counts of one call.
//
// @created-by T025
type cliUsage struct {
	InputTokens         int `json:"input_tokens"`
	CacheCreationTokens int `json:"cache_creation_input_tokens"`
	CacheReadTokens     int `json:"cache_read_input_tokens"`
	OutputTokens        int `json:"output_tokens"`
}

// Call runs the command once.
//
// @created-by T024
// @modified-by T025
func (p *Provider) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	if err := ctx.Err(); err != nil {
		return carder.Response{}, err
	}
	if err := os.MkdirAll(p.workDir, 0o700); err != nil {
		return carder.Response{}, &carder.CallError{Kind: "workdir", SafeMsg: "cannot create the LLM working folder"}
	}

	runCtx := ctx
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, p.command, buildArgs(req)...) //nolint:gosec // command comes from the daemon config
	cmd.Dir = p.workDir
	cmd.Stdin = strings.NewReader(req.Input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Cancel = func() error { return killTree(runCtx, cmd) }
	cmd.WaitDelay = killGrace

	runErr := cmd.Run()

	if err := ctx.Err(); err != nil {
		return carder.Response{}, err
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return carder.Response{}, &carder.CallError{Kind: "timeout", SafeMsg: "claude command timed out after " + req.Timeout.String()}
	}
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		return carder.Response{}, &carder.CallError{Kind: "start", SafeMsg: "cannot run the claude command"}
	}

	var res cliResult
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &res); err != nil {
		if runErr != nil {
			return carder.Response{}, exitError(exitErr, stderr.String())
		}
		return carder.Response{}, &carder.CallError{Kind: "parse", SafeMsg: "claude output is not valid JSON"}
	}
	if res.IsError {
		return carder.Response{}, mapError(res)
	}
	if runErr != nil {
		return carder.Response{}, exitError(exitErr, stderr.String())
	}
	return mapResponse(res, req.Model)
}

// buildArgs returns the claude command arguments (research R5).
//
// @created-by T025
func buildArgs(req carder.Request) []string {
	return []string{
		"-p", "--output-format", "json", "--model", req.Model,
		"--system-prompt", req.System, "--json-schema", cliSchema(req.Schema),
		"--tools", "", "--no-session-persistence", "--setting-sources", "",
		"--strict-mcp-config", "--disable-slash-commands",
	}
}

// cliSchema returns the schema for --json-schema without the "$schema" key.
// The claude command does not know the 2020-12 meta-schema URL and exits with
// "no schema with key or ref". The rest of the schema works without it. A
// schema that is not a JSON object is passed as it is.
//
// @spec FR-014
func cliSchema(schema []byte) string {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(schema, &m); err != nil {
		return string(schema)
	}
	if _, ok := m["$schema"]; !ok {
		return string(schema)
	}
	delete(m, "$schema")
	out, err := json.Marshal(m)
	if err != nil {
		return string(schema)
	}

	return string(out)
}

// mapResponse converts a successful CLI result to a Response.
//
// @created-by T025
func mapResponse(res cliResult, reqModel string) (carder.Response, error) {
	text := res.Result
	if so := bytes.TrimSpace(res.StructuredOutput); len(so) > 0 && string(so) != "null" {
		text = string(so)
	}
	if strings.TrimSpace(text) == "" {
		return carder.Response{}, &carder.CallError{Kind: "empty", SafeMsg: "claude returned no answer"}
	}
	model := reqModel
	if len(res.ModelUsage) > 0 {
		keys := make([]string, 0, len(res.ModelUsage))
		for k := range res.ModelUsage {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		model = keys[0]
	}
	return carder.Response{
		Text:         text,
		Model:        model,
		TokensIn:     res.Usage.InputTokens + res.Usage.CacheCreationTokens + res.Usage.CacheReadTokens,
		TokensOut:    res.Usage.OutputTokens,
		CostUSD:      res.TotalCostUSD,
		CostReported: true,
	}, nil
}

// mapError converts an is_error result to a LimitError or a CallError. The
// answer text is parsed but never copied into the error.
//
// @created-by T025
func mapError(res cliResult) error {
	if isLimitText(res.Result) {
		return &carder.LimitError{RetryAt: parseReset(res.Result, time.Now())}
	}
	msg := "claude reported an error"
	if st := safeToken(res.Subtype); st != "" {
		msg += ": " + st
	}
	return &carder.CallError{Kind: "provider", SafeMsg: msg}
}

// isLimitText reports whether the answer text is a usage or rate limit notice.
//
// @created-by T025
func isLimitText(s string) bool {
	l := strings.ToLower(s)
	return strings.Contains(l, "usage limit") ||
		strings.Contains(l, "rate limit") ||
		strings.Contains(l, "hit your limit") ||
		strings.Contains(l, "limit reached")
}

// parseReset reads the epoch seconds after "|"; without it, now + 1 h.
//
// @created-by T025
func parseReset(s string, now time.Time) time.Time {
	if m := resetRe.FindStringSubmatch(s); m != nil {
		if sec, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			return time.Unix(sec, 0)
		}
	}
	return now.Add(defaultLimitWait)
}

// exitError builds the CallError for a non-zero exit. Only the exit code and
// redacted, cut stderr go into the text; stdout and stdin never do.
//
// @created-by T025
func exitError(exitErr *exec.ExitError, stderr string) error {
	msg := "claude exited with an error"
	if exitErr != nil {
		msg = fmt.Sprintf("claude exited with code %d", exitErr.ExitCode())
	}
	if tail := safeText(stderr); tail != "" {
		msg += ": " + tail
	}
	return &carder.CallError{Kind: "exit", SafeMsg: msg}
}

// safeText redacts, trims and cuts a text to maxSafeMsg characters.
//
// @created-by T025
func safeText(s string) string {
	s = strings.TrimSpace(redact.Default().Redact(s).Text)
	if utf8.RuneCountInString(s) <= maxSafeMsg {
		return s
	}
	return string([]rune(s)[:maxSafeMsg])
}

// safeToken keeps a short identifier such as a subtype; anything else is dropped.
//
// @created-by T025
func safeToken(s string) string {
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return ""
		}
	}
	return s
}

// killTree stops the process; on Windows it stops the child processes too.
//
// @created-by T025
func killTree(ctx context.Context, cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		kill := exec.CommandContext(context.WithoutCancel(ctx), "taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)) //nolint:gosec // pid is our own child
		_ = kill.Run()
	}
	return cmd.Process.Kill()
}

var _ carder.Provider = (*Provider)(nil)
