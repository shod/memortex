package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

// Check ids. The ids never change between versions (data-model.md). The
// agent checks add the agent name: "agent.<name>.mcp_entry" and so on. When no
// agent is detected, each agent check has one SKIP result with the id
// "agent.<suffix>", for example "agent.mcp_entry".
//
// @created-by T011
const (
	IDDaemon     = "daemon"
	IDDatabase   = "database"
	IDWriteProbe = "write_probe"
	IDCollector  = "collector"
	IDLLM        = "llm"
	// IDCodexInstructions is the id of the Codex instruction file check.
	//
	// @created-by T001
	IDCodexInstructions = "codex_instructions"
	SuffixEntry         = "mcp_entry"
	SuffixHandshake     = "mcp_handshake"
	SuffixHook          = "hook"
	SuffixRetention     = "retention"
)

// Limits and thresholds used by the checks.
//
// @created-by T017
// @modified-by T025
const (
	// collectorWindow is the age of the last session after which the collector check warns.
	collectorWindow = 7 * 24 * time.Hour
	// maxMessageLen is the longest piece of outside text that goes into a message.
	maxMessageLen = 200
	// agentClaudeCode is the name of the Claude Code agent.
	agentClaudeCode = "claude-code"
	// hintStartDaemon is the hint of the checks that need the daemon.
	hintStartDaemon = "start the daemon (`memortex run`), then run `memortex doctor` again."
)

// ErrNoDatabase is the error that Deps.SchemaVersion returns, possibly wrapped,
// when the database file does not exist yet (before the first run). The
// database check gives WARN for it. Any other error gives FAIL.
//
// @created-by T011
var ErrNoDatabase = errors.New("database file not found")

// Options tunes the list of checks.
//
// @created-by T011
type Options struct {
	// LLM turns on check 9 (the LLM provider call). Off gives SKIP.
	LLM bool
	// Exists tells whether a file exists. The MCP entry check uses it to test
	// the binary path. When nil, the check uses os.Stat and accepts a file only.
	Exists func(path string) bool
}

// Checks returns the checks in the fixed order of research R10: daemon,
// database, then per agent the MCP entry and the MCP handshake, then the write
// probe, then per agent the hook and the retention, then the collector, then
// the LLM check, then the Codex instruction file check. It calls Deps.Agents once, to build the agent checks. The
// result is passed to Run. A check that depends on another check shares its
// outcome through the list (check 4 needs check 3, checks 5 and 8 need check 1).
// A collector switch that is off turns its collection checks into SKIP.
//
// @created-by T011
// @modified-by T017, T025, T001
func Checks(ctx context.Context, d Deps, opts Options) []Check {
	var agents []Agent
	if d.Agents != nil {
		for _, a := range d.Agents(ctx) {
			if a.Installed {
				agents = append(agents, a)
			}
		}
	}
	exists := opts.Exists
	if exists == nil {
		exists = defaultExists
	}
	var daemonOK atomic.Bool

	list := []Check{
		{ID: IDDaemon, Name: "daemon", Limit: DefaultLimit, Run: func(c context.Context) Result {
			res := checkDaemon(c, d)
			daemonOK.Store(res.Status == StatusOK)
			return res
		}},
		{ID: IDDatabase, Name: "database", Limit: DefaultLimit, Run: func(c context.Context) Result {
			return checkDatabase(c, d)
		}},
	}
	entryOK := make([]*atomic.Bool, len(agents))
	for i := range agents {
		entryOK[i] = new(atomic.Bool)
	}
	list = append(list, entryChecks(agents, entryOK, exists)...)
	list = append(list, handshakeChecks(d, agents, entryOK)...)
	list = append(list, Check{ID: IDWriteProbe, Name: "write probe", Limit: DefaultLimit, Run: func(c context.Context) Result {
		if !daemonOK.Load() {
			return daemonDown("the daemon is not running, so the write probe did not run")
		}
		return checkProbe(c, d)
	}})
	list = append(list, agentChecks(agents, SuffixHook, "session hook", LongLimit, func(c context.Context, a Agent) Result {
		return checkHook(c, d, a)
	})...)
	list = append(list, agentChecks(agents, SuffixRetention, "retention", DefaultLimit, func(c context.Context, a Agent) Result {
		return checkRetention(c, d, a)
	})...)
	list = append(list, Check{ID: IDCollector, Name: "collector", Limit: DefaultLimit, Run: func(c context.Context) Result {
		if d.ClaudeCodeOff && d.CodexOff {
			return skip("the agent collectors are off in the config")
		}
		if !daemonOK.Load() {
			return daemonDown("the daemon is not running, so the last session is unknown")
		}
		return checkCollector(c, d)
	}})
	list = append(list, Check{ID: IDLLM, Name: "llm provider", Limit: LLMLimit, Run: func(c context.Context) Result {
		return checkLLM(c, d, opts)
	}})
	list = append(list, Check{ID: IDCodexInstructions, Name: "codex instructions", Limit: DefaultLimit, Run: func(c context.Context) Result {
		return checkCodexInstructions(c, d)
	}})
	return list
}

// agentChecks builds one check per agent for one suffix. With no agent it builds
// one SKIP check with the id "agent.<suffix>".
//
// @created-by T017
func agentChecks(agents []Agent, suffix, label string, limit time.Duration, run func(context.Context, Agent) Result) []Check {
	if len(agents) == 0 {
		return []Check{noAgentCheck(suffix, label)}
	}
	out := make([]Check, 0, len(agents))
	for _, a := range agents {
		out = append(out, Check{
			ID:    "agent." + a.Name + "." + suffix,
			Name:  a.Name + ": " + label,
			Limit: limit,
			Run: func(c context.Context) Result {
				return run(c, a)
			},
		})
	}
	return out
}

// noAgentCheck is the SKIP check of an agent check when no agent is detected.
//
// @created-by T017
func noAgentCheck(suffix, label string) Check {
	return Check{
		ID:    "agent." + suffix,
		Name:  "agent: " + label,
		Limit: DefaultLimit,
		Run: func(context.Context) Result {
			return Result{Status: StatusSkip, Message: "no agent detected"}
		},
	}
}

// entryChecks builds the MCP entry checks. Each one records its outcome in
// entryOK for the handshake check of the same agent.
//
// @created-by T017
func entryChecks(agents []Agent, entryOK []*atomic.Bool, exists func(string) bool) []Check {
	if len(agents) == 0 {
		return []Check{noAgentCheck(SuffixEntry, "MCP entry")}
	}
	out := make([]Check, 0, len(agents))
	for i, a := range agents {
		out = append(out, Check{
			ID:    "agent." + a.Name + "." + SuffixEntry,
			Name:  a.Name + ": MCP entry",
			Limit: DefaultLimit,
			Run: func(context.Context) Result {
				res := checkEntry(a, exists)
				entryOK[i].Store(res.Status == StatusOK)
				return res
			},
		})
	}
	return out
}

// handshakeChecks builds the MCP handshake checks. Each one is skipped when the
// MCP entry check of the same agent is not OK.
//
// @created-by T017
func handshakeChecks(d Deps, agents []Agent, entryOK []*atomic.Bool) []Check {
	if len(agents) == 0 {
		return []Check{noAgentCheck(SuffixHandshake, "MCP handshake")}
	}
	out := make([]Check, 0, len(agents))
	for i, a := range agents {
		out = append(out, Check{
			ID:    "agent." + a.Name + "." + SuffixHandshake,
			Name:  a.Name + ": MCP handshake",
			Limit: LongLimit,
			Run: func(c context.Context) Result {
				if !entryOK[i].Load() {
					return Result{Status: StatusSkip, Message: "the MCP entry check is not OK"}
				}
				return checkHandshake(c, d, a)
			},
		})
	}
	return out
}

// checkDaemon is check 1. It asks the daemon API for its status.
//
// @created-by T017
func checkDaemon(ctx context.Context, d Deps) Result {
	if d.Status == nil {
		return fail("the daemon status call is not available", "reinstall memortex, then run `memortex doctor` again.")
	}
	st, err := d.Status(ctx)
	if err != nil {
		return fail("the daemon API does not answer: "+safe(err.Error()), hintStartDaemon)
	}
	return Result{Status: StatusOK, Message: "running, API answers (v" + safe(st.Version) + ")"}
}

// checkDatabase is check 2. It compares the schema version with the binary.
//
// @created-by T017
func checkDatabase(ctx context.Context, d Deps) Result {
	if d.SchemaVersion == nil {
		return fail("the schema version call is not available", "reinstall memortex, then run `memortex doctor` again.")
	}
	found, want, err := d.SchemaVersion(ctx)
	switch {
	case errors.Is(err, ErrNoDatabase):
		return Result{
			Status:  StatusWarn,
			Message: "the database file does not exist yet",
			Hint:    "start the daemon once (`memortex run`); it creates the database.",
		}
	case err != nil:
		return fail("cannot open the database: "+safe(err.Error()), "check the data folder and its rights, then restart the daemon (`memortex run`).")
	case found > want:
		return fail(fmt.Sprintf("schema %d is newer than the binary expects (%d)", found, want), "update memortex to the version that wrote this database.")
	case found < want:
		return fail(fmt.Sprintf("schema %d is older than the binary expects (%d)", found, want), "restart the daemon (`memortex run`); it migrates the database.")
	}
	return Result{Status: StatusOK, Message: fmt.Sprintf("schema %d (expected %d)", found, want)}
}

// checkEntry is check 3. It tests the MCP entry of one agent and its binary path.
//
// @created-by T017
func checkEntry(a Agent, exists func(string) bool) Result {
	e := a.MCPEntry
	if !e.Found {
		return Result{
			Status:  StatusWarn,
			Message: "no MCP entry for memortex",
			Hint:    "add a memortex MCP server to the agent (command: `memortex mcp`).",
		}
	}
	if !exists(e.Command) {
		return fail("the binary is not found: "+safe(e.Command), "fix the path in "+safe(orDefault(e.Source, "the agent settings"))+" or reinstall memortex.")
	}
	msg := e.Command
	if len(e.Args) > 0 {
		msg += " " + strings.Join(e.Args, " ")
	}
	return Result{Status: StatusOK, Message: safe(msg)}
}

// checkHandshake is check 4. It starts the MCP server and lists the tools.
//
// @created-by T017
func checkHandshake(ctx context.Context, d Deps, a Agent) Result {
	if d.Handshake == nil {
		return fail("the MCP handshake call is not available", "reinstall memortex, then run `memortex doctor` again.")
	}
	tools, err := d.Handshake(ctx, a)
	if err != nil {
		return fail("the MCP handshake failed: "+safe(err.Error()), "run the MCP command by hand (`memortex mcp`) and read its error.")
	}
	return Result{Status: StatusOK, Message: fmt.Sprintf("%d tools", len(tools))}
}

// checkProbe is check 5. It runs the write probe through the daemon API.
//
// @created-by T017
func checkProbe(ctx context.Context, d Deps) Result {
	if d.Probe == nil {
		return fail("the write probe call is not available", "reinstall memortex, then run `memortex doctor` again.")
	}
	const hint = "check the data folder rights, then restart the daemon (`memortex run`)."
	ans, err := d.Probe(ctx)
	if err != nil {
		return fail("the write probe call failed: "+safe(err.Error()), hint)
	}
	if !ans.OK {
		msg := "the daemon refused the write: " + safe(ans.Error)
		if ans.FailedStep != "" {
			msg += " (step " + safe(ans.FailedStep) + ")"
		}
		return fail(msg, hint)
	}
	return Result{Status: StatusOK, Message: "the write was rolled back (" + safe(strings.Join(ans.Steps, ", ")) + ")"}
}

// checkHook is check 6. It runs the SessionStart hook command of one agent. The
// exit codes for "unknown project" and "no project" are normal outside a project.
//
// @created-by T017
func checkHook(ctx context.Context, d Deps, a Agent) Result {
	if !a.Hook.Found {
		return Result{
			Status:  StatusWarn,
			Message: "not found in " + safe(orDefault(orDefault(a.Hook.Source, a.SettingsPath), "the agent settings")),
			Hint:    "see docs/session-start-hook.md (optional).",
		}
	}
	if d.RunHook == nil {
		return fail("the hook run call is not available", "reinstall memortex, then run `memortex doctor` again.")
	}
	exit, out, err := d.RunHook(ctx, a.Hook.Command)
	if err != nil {
		return fail("the hook command does not start: "+safe(err.Error()), "fix the hook command in the agent settings; see docs/session-start-hook.md.")
	}
	text := safe(out)
	low := strings.ToLower(text)
	switch {
	case exit == 0:
		return Result{Status: StatusOK, Message: "the hook command runs (exit 0)"}
	case strings.Contains(low, "store not found"):
		return fail("the hook cannot find the store: "+text, "start the daemon once (`memortex run`) so that it creates the store.")
	case strings.Contains(low, "unknown project"), strings.Contains(low, "no project"):
		return Result{Status: StatusOK, Message: "the hook command runs: " + text}
	}
	return fail(fmt.Sprintf("the hook command exited with %d: %s", exit, text), "run the hook command by hand and read its error.")
}

// checkRetention is check 7. Retention returns an empty string when the
// setting is fine and a description of the problem when it is not. For Claude
// Code with its collector off the check is SKIP.
//
// @created-by T017
// @modified-by T025
// @spec FR-009
func checkRetention(ctx context.Context, d Deps, a Agent) Result {
	if d.ClaudeCodeOff && a.Name == agentClaudeCode {
		return skip("the collector is off in the config")
	}
	problem := ""
	if d.Retention != nil {
		problem = d.Retention(ctx, a)
	}
	if strings.TrimSpace(problem) == "" {
		return Result{Status: StatusOK, Message: "cleanupPeriodDays is 365 or more"}
	}
	return Result{
		Status:  StatusWarn,
		Message: safe(problem),
		Hint:    "set cleanupPeriodDays to 365 or more in the agent settings, so that the agent keeps old sessions.",
	}
}

// checkCollector is check 8. It warns when no session was collected in 7 days.
//
// @created-by T017
func checkCollector(ctx context.Context, d Deps) Result {
	const hint = "use the agent for a while and check the daemon log (`memortex run`); the collector reads new sessions."
	if d.LastSession == nil {
		return Result{Status: StatusWarn, Message: "the last session call is not available", Hint: hint}
	}
	at, ok, err := d.LastSession(ctx)
	if err != nil {
		return Result{Status: StatusWarn, Message: "cannot read the last session: " + safe(err.Error()), Hint: hint}
	}
	if !ok {
		return Result{Status: StatusWarn, Message: "no session collected yet", Hint: hint}
	}
	now := time.Now()
	if d.Now != nil {
		now = d.Now()
	}
	age := now.Sub(at)
	if age > collectorWindow {
		return Result{Status: StatusWarn, Message: "last session " + ago(age), Hint: hint}
	}
	return Result{Status: StatusOK, Message: "last session " + ago(age)}
}

// NotRunError is an error of Deps.LLM that stopped the check before a provider
// call. The result shows Message and Hint as they are, without the text of a
// failed call. Both are fixed texts of the program.
//
// @created-by T003
type NotRunError struct {
	Message string
	Hint    string
}

// Error returns the message.
func (e *NotRunError) Error() string { return e.Message }

// checkLLM is check 9. It makes one provider call, and only with the --llm flag.
//
// @created-by T017
func checkLLM(ctx context.Context, d Deps, opts Options) Result {
	if !opts.LLM {
		return Result{Status: StatusSkip, Message: "not checked; use --llm"}
	}
	if d.LLM == nil {
		return fail("the LLM provider call is not available", "reinstall memortex, then run `memortex doctor --llm` again.")
	}
	if err := d.LLM(ctx); err != nil {
		var notRun *NotRunError
		if errors.As(err, &notRun) {
			return fail(safe(notRun.Message), notRun.Hint)
		}
		return fail("the LLM provider call failed: "+safe(err.Error()), "check the provider settings and the credentials, then run `memortex doctor --llm` again.")
	}
	return Result{Status: StatusOK, Message: "the provider answers"}
}

// checkCodexInstructions is check 10. It warns when Codex loads the global
// instruction file of the user in the card calls. All texts are fixed: no path
// and no file text goes into the report.
//
// @created-by T001
func checkCodexInstructions(ctx context.Context, d Deps) Result {
	if d.CodexInstructions == nil {
		return skip("the check is not available")
	}
	switch d.CodexInstructions(ctx) {
	case CodexInstructionsNotCodex:
		return skip("the provider is not codex-cli")
	case CodexInstructionsNoFile:
		return Result{Status: StatusOK, Message: "no global instruction file of Codex"}
	case CodexInstructionsFound:
		return Result{
			Status:  StatusWarn,
			Message: "Codex loads the global instruction file in each card call; its text goes to OpenAI without masking",
			Hint: "remove from the file the text that must not go to OpenAI or change the cards, " +
				"or select another provider; see the README, section `codex-cli`.",
		}
	case CodexInstructionsUnknown:
	}
	return skip("the provider is unknown; the check did not run")
}

// daemonDown is the FAIL result of a check that needs the daemon.
//
// @created-by T017
func daemonDown(msg string) Result {
	return fail(msg, hintStartDaemon)
}

// skip builds a SKIP result.
//
// @created-by T025
func skip(msg string) Result {
	return Result{Status: StatusSkip, Message: msg}
}

// fail builds a FAIL result.
//
// @created-by T017
func fail(msg, hint string) Result {
	return Result{Status: StatusFail, Message: msg, Hint: hint}
}

// safe redacts outside text, joins its lines and cuts it to maxMessageLen.
//
// @created-by T017
func safe(s string) string {
	s = strings.Join(strings.Fields(redact.Redact(s).Text), " ")
	if len(s) > maxMessageLen {
		s = s[:maxMessageLen] + "..."
	}
	return s
}

// orDefault returns s, or def when s is empty.
//
// @created-by T017
func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ago formats an age as a short phrase.
//
// @created-by T017
func ago(age time.Duration) string {
	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return fmt.Sprintf("%d minutes ago", int(age.Minutes()))
	case age < 48*time.Hour:
		return fmt.Sprintf("%d hours ago", int(age.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(age.Hours()/24))
}

// defaultExists tells whether the command path exists. A bare command name is
// searched in PATH. A path must be a file, not a folder.
//
// @created-by T017
func defaultExists(path string) bool {
	if path == "" {
		return false
	}
	if !strings.ContainsAny(path, `/\`) {
		_, err := exec.LookPath(path)
		return err == nil
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
