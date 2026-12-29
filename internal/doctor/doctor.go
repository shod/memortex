package doctor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

// Default time limits of one check.
//
// @created-by T004
const (
	// DefaultLimit is the time limit of most checks.
	DefaultLimit = 5 * time.Second
	// LongLimit is the time limit of the MCP handshake and the hook check.
	LongLimit = 8 * time.Second
	// LLMLimit is the time limit of the llm provider check. One real provider
	// call can take many seconds; the caller gives the call itself a shorter
	// limit, so the call error, not a check time-out, reaches the report.
	LLMLimit = 25 * time.Second
)

// Status is the outcome of one check. Only StatusFail changes the exit code.
//
// @created-by T003
type Status string

// Status values.
//
// @created-by T003
const (
	StatusOK   Status = "OK"
	StatusWarn Status = "WARN"
	StatusFail Status = "FAIL"
	StatusSkip Status = "SKIP"
)

// Result is the outcome of one check. Hint is required for WARN and FAIL.
//
// @created-by T003
type Result struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Status     Status `json:"status"`
	Message    string `json:"message"`
	Hint       string `json:"hint"`
	DurationMS int    `json:"duration_ms"`
}

// Summary holds the count of results per status.
//
// @created-by T003
type Summary struct {
	OK   int `json:"ok"`
	Warn int `json:"warn"`
	Fail int `json:"fail"`
	Skip int `json:"skip"`
}

// Report is the full output of one doctor run.
//
// @created-by T003
type Report struct {
	Version  string   `json:"version"`
	Results  []Result `json:"results"`
	Summary  Summary  `json:"summary"`
	ExitCode int      `json:"exit_code"`
}

// Check is one named check with its own time limit. Run fills ID, Name and
// DurationMS of the Result; the check function only sets Status, Message and Hint.
//
// @created-by T003
type Check struct {
	ID    string
	Name  string
	Limit time.Duration
	Run   func(ctx context.Context) Result
}

// DaemonState is what the daemon status call returns.
//
// @created-by T003
type DaemonState struct {
	Version string
	Address string
}

// Agent is one detected coding agent and its configuration.
//
// @created-by T003
type Agent struct {
	Name         string
	Installed    bool
	MCPEntry     MCPEntry
	Hook         Hook
	SettingsPath string
}

// MCPEntry is the MCP server entry of an agent.
//
// @created-by T003
type MCPEntry struct {
	Found   bool
	Scope   string
	Command string
	Args    []string
	Source  string
}

// Hook is the SessionStart hook command of an agent.
//
// @created-by T003
type Hook struct {
	Found   bool
	Command string
	Source  string
}

// ProbeAnswer is the answer of the write probe API call.
//
// @created-by T003
type ProbeAnswer struct {
	OK         bool
	Steps      []string
	FailedStep string
	Error      string
}

// CodexInstructionsState tells whether the next card calls load the global
// instruction file of Codex.
//
// @created-by T001
type CodexInstructionsState int

// CodexInstructionsState values. The zero value is the unknown provider, so a
// state that nobody set never reads as safe.
//
// @created-by T001
const (
	// CodexInstructionsUnknown means that the provider cannot be read.
	CodexInstructionsUnknown CodexInstructionsState = iota
	// CodexInstructionsNotCodex means that the provider is not codex-cli.
	CodexInstructionsNotCodex
	// CodexInstructionsNoFile means codex-cli with no global instruction file.
	CodexInstructionsNoFile
	// CodexInstructionsFound means codex-cli with a global instruction file.
	CodexInstructionsFound
)

// Deps holds every outside call of the checks. The engine imports no API
// client, store or SDK.
//
// ClaudeCodeOff and CodexOff are the collector switches of the config. The zero
// value means the collector is on.
//
// @created-by T003
// @modified-by T025, T001
type Deps struct {
	Status        func(ctx context.Context) (DaemonState, error)
	SchemaVersion func(ctx context.Context) (found, want int, err error)
	Agents        func(ctx context.Context) []Agent
	Handshake     func(ctx context.Context, a Agent) ([]string, error)
	Probe         func(ctx context.Context) (ProbeAnswer, error)
	RunHook       func(ctx context.Context, command string) (exit int, out string, err error)
	Retention     func(ctx context.Context, a Agent) string
	LastSession   func(ctx context.Context) (time.Time, bool, error)
	LLM           func(ctx context.Context) error
	Now           func() time.Time
	// ClaudeCodeOff is true when the claude_code collector is off.
	//
	// @created-by T025
	// @spec FR-009
	ClaudeCodeOff bool
	// CodexOff is true when the codex collector is off.
	//
	// @created-by T025
	// @spec FR-009
	CodexOff bool
	// CodexInstructions reports the state of the global instruction file of Codex.
	//
	// @created-by T001
	CodexInstructions func(ctx context.Context) CodexInstructionsState
}

// Run executes the checks in the given order and builds the report. Each check
// gets its own context with its time limit, and a panic or a time-out fails only
// that check. A check with no limit gets DefaultLimit.
//
// @created-by T004
func Run(ctx context.Context, checks []Check) Report {
	rep := Report{Results: make([]Result, 0, len(checks))}
	for _, c := range checks {
		res := runOne(ctx, c)
		switch res.Status {
		case StatusOK:
			rep.Summary.OK++
		case StatusWarn:
			rep.Summary.Warn++
		case StatusFail:
			rep.Summary.Fail++
		case StatusSkip:
			rep.Summary.Skip++
		}
		rep.Results = append(rep.Results, res)
	}
	if rep.Summary.Fail > 0 {
		rep.ExitCode = 1
	}
	return rep
}

// runOne runs one check with its time limit and recovers from a panic. The check
// runs in its own goroutine, so a check that ignores its context cannot block the run.
//
// @created-by T004
func runOne(parent context.Context, c Check) Result {
	limit := c.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()

	start := time.Now()
	done := make(chan Result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				msg := redact.Redact(fmt.Sprint(r)).Text
				done <- Result{
					Status:  StatusFail,
					Message: "the check panicked: " + msg,
					Hint:    "report this bug: run `memortex doctor --json` and open an issue",
				}
			}
		}()
		done <- c.Run(ctx)
	}()

	var res Result
	select {
	case res = <-done:
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			res = timeoutResult(limit)
		}
	case <-ctx.Done():
		res = timeoutResult(limit)
	}
	res.ID = c.ID
	res.Name = c.Name
	res.DurationMS = int(time.Since(start).Milliseconds())
	return res
}

// timeoutResult is the FAIL result of a check that ran out of time.
//
// @created-by T004
func timeoutResult(limit time.Duration) Result {
	return Result{
		Status:  StatusFail,
		Message: fmt.Sprintf("no answer within %s", limit),
		Hint:    "check that the daemon and the agent respond, then run `memortex doctor` again",
	}
}
