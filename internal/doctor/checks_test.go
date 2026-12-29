package doctor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	testBinary = `C:\tools\memortex.exe`
	agentID    = "agent.claude-code."
)

var testNow = time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)

// fakeDeps is a configurable set of outside calls. Every function counts its calls.
//
// @created-by T011
type fakeDeps struct {
	status        error
	found, want   int
	schemaErr     error
	agents        []Agent
	handshakeErr  error
	tools         []string
	probe         ProbeAnswer
	probeErr      error
	hookExit      int
	hookOut       string
	hookErr       error
	retention     string
	lastSession   time.Time
	lastSessionOK bool
	lastErr       error

	statusCalls, probeCalls, lastCalls, handshakeCalls, hookCalls int
}

// newFake returns the deps of a healthy installation: every check is OK.
//
// @created-by T011
func newFake() *fakeDeps {
	return &fakeDeps{
		found: 7, want: 7,
		agents: []Agent{{
			Name:      "claude-code",
			Installed: true,
			MCPEntry:  MCPEntry{Found: true, Scope: "user", Command: testBinary, Args: []string{"mcp"}, Source: "~/.claude.json"},
			Hook:      Hook{Found: true, Command: "memortex hook session-start", Source: "~/.claude/settings.json"},
		}},
		tools:         []string{"search", "get_card", "recent", "record_note", "about_me", "get_decisions", "a", "b", "c", "d", "e"},
		probe:         ProbeAnswer{OK: true, Steps: []string{"insert", "read", "rollback"}},
		lastSession:   testNow.Add(-2 * time.Hour),
		lastSessionOK: true,
	}
}

// deps builds the Deps value that counts calls on the fake.
//
// @created-by T011
func (f *fakeDeps) deps() Deps {
	return Deps{
		Status: func(context.Context) (DaemonState, error) {
			f.statusCalls++
			return DaemonState{Version: "0.2.0", Address: "127.0.0.1:47821"}, f.status
		},
		SchemaVersion: func(context.Context) (int, int, error) { return f.found, f.want, f.schemaErr },
		Agents:        func(context.Context) []Agent { return f.agents },
		Handshake: func(context.Context, Agent) ([]string, error) {
			f.handshakeCalls++
			return f.tools, f.handshakeErr
		},
		Probe: func(context.Context) (ProbeAnswer, error) {
			f.probeCalls++
			return f.probe, f.probeErr
		},
		RunHook: func(context.Context, string) (int, string, error) {
			f.hookCalls++
			return f.hookExit, f.hookOut, f.hookErr
		},
		Retention: func(context.Context, Agent) string { return f.retention },
		LastSession: func(context.Context) (time.Time, bool, error) {
			f.lastCalls++
			return f.lastSession, f.lastSessionOK, f.lastErr
		},
		LLM: func(context.Context) error { return nil },
		Now: func() time.Time { return testNow },
	}
}

// runChecks builds the checks for the fake and runs them. The binary path exists.
//
// @created-by T011
func runChecks(t *testing.T, f *fakeDeps, opts Options) Report {
	t.Helper()
	if opts.Exists == nil {
		opts.Exists = func(string) bool { return true }
	}
	return Run(context.Background(), Checks(context.Background(), f.deps(), opts))
}

// @created-by T011
func TestChecksOrder(t *testing.T) {
	rep := runChecks(t, newFake(), Options{})
	want := []string{
		"daemon", "database",
		agentID + "mcp_entry", agentID + "mcp_handshake",
		"write_probe",
		agentID + "hook", agentID + "retention",
		"collector",
	}
	if len(rep.Results) < len(want) {
		t.Fatalf("results = %d, want at least %d", len(rep.Results), len(want))
	}
	for i, id := range want {
		if rep.Results[i].ID != id {
			t.Errorf("result %d id = %q, want %q", i, rep.Results[i].ID, id)
		}
	}
}

// @created-by T011
func TestChecksAllHealthy(t *testing.T) {
	rep := runChecks(t, newFake(), Options{})
	ids := []string{
		"daemon", "database", agentID + "mcp_entry", agentID + "mcp_handshake",
		"write_probe", agentID + "hook", agentID + "retention", "collector",
	}
	for _, id := range ids {
		res := find(t, rep, id)
		if res.Status != StatusOK {
			t.Errorf("%s = %s (%s), want OK", id, res.Status, res.Message)
		}
		if res.Hint != "" {
			t.Errorf("%s: OK result has a hint %q", id, res.Hint)
		}
	}
	if rep.Summary.Fail != 0 || rep.ExitCode != 0 {
		t.Errorf("fail = %d, exit = %d, want 0 and 0", rep.Summary.Fail, rep.ExitCode)
	}
	if got := find(t, rep, agentID+"mcp_handshake").Message; !strings.Contains(got, "11 tools") {
		t.Errorf("handshake message = %q, want it to count 11 tools", got)
	}
	if got := find(t, rep, agentID+"mcp_entry").Message; !strings.Contains(got, testBinary) {
		t.Errorf("entry message = %q, want it to name %q", got, testBinary)
	}
}

// rule is one row of the table in data-model.md.
//
// @created-by T011
type rule struct {
	name    string
	id      string
	mutate  func(f *fakeDeps)
	opts    Options
	want    Status
	message string // a part that the message must contain, may be empty
}

// @created-by T011
func TestChecksRules(t *testing.T) {
	missing := Options{Exists: func(string) bool { return false }}
	cases := []rule{
		// 1 daemon
		{name: "daemon answers", id: "daemon", mutate: func(*fakeDeps) {}, want: StatusOK, message: "0.2.0"},
		{name: "daemon does not answer", id: "daemon", mutate: func(f *fakeDeps) { f.status = errors.New("connection refused") }, want: StatusFail, message: "connection refused"},
		// 2 database
		{name: "schema equal", id: "database", mutate: func(*fakeDeps) {}, want: StatusOK, message: "7"},
		{name: "schema newer than binary", id: "database", mutate: func(f *fakeDeps) { f.found, f.want = 9, 7 }, want: StatusFail, message: "9"},
		{name: "schema older than binary", id: "database", mutate: func(f *fakeDeps) { f.found, f.want = 5, 7 }, want: StatusFail, message: "5"},
		{name: "database cannot open", id: "database", mutate: func(f *fakeDeps) { f.schemaErr = errors.New("file is not a database") }, want: StatusFail},
		{name: "database file missing", id: "database", mutate: func(f *fakeDeps) { f.schemaErr = fmt.Errorf("open: %w", ErrNoDatabase) }, want: StatusWarn},
		// 3 mcp_entry
		{name: "entry ok", id: agentID + "mcp_entry", mutate: func(*fakeDeps) {}, want: StatusOK, message: testBinary},
		{name: "entry binary path missing", id: agentID + "mcp_entry", mutate: func(*fakeDeps) {}, opts: missing, want: StatusFail, message: testBinary},
		{name: "no entry for the agent", id: agentID + "mcp_entry", mutate: func(f *fakeDeps) { f.agents[0].MCPEntry = MCPEntry{} }, want: StatusWarn},
		// 4 mcp_handshake
		{name: "handshake ok", id: agentID + "mcp_handshake", mutate: func(*fakeDeps) {}, want: StatusOK},
		{name: "handshake fails", id: agentID + "mcp_handshake", mutate: func(f *fakeDeps) { f.handshakeErr = errors.New("tools/list failed") }, want: StatusFail, message: "tools/list failed"},
		{name: "handshake skipped, path missing", id: agentID + "mcp_handshake", mutate: func(*fakeDeps) {}, opts: missing, want: StatusSkip},
		{name: "handshake skipped, no entry", id: agentID + "mcp_handshake", mutate: func(f *fakeDeps) { f.agents[0].MCPEntry = MCPEntry{} }, want: StatusSkip},
		// 5 write_probe
		{name: "probe ok", id: "write_probe", mutate: func(*fakeDeps) {}, want: StatusOK},
		{name: "probe step fails", id: "write_probe", mutate: func(f *fakeDeps) {
			f.probe = ProbeAnswer{OK: false, FailedStep: "insert", Error: "permission denied"}
		}, want: StatusFail, message: "permission denied"},
		{name: "probe call fails", id: "write_probe", mutate: func(f *fakeDeps) { f.probeErr = errors.New("401 unauthorized") }, want: StatusFail},
		// 6 hook
		{name: "hook exit 0", id: agentID + "hook", mutate: func(*fakeDeps) {}, want: StatusOK},
		{name: "hook unknown project", id: agentID + "hook", mutate: func(f *fakeDeps) {
			f.hookExit, f.hookOut = 1, "memortex: unknown project"
		}, want: StatusOK, message: "unknown project"},
		{name: "hook no project", id: agentID + "hook", mutate: func(f *fakeDeps) {
			f.hookExit, f.hookOut = 2, "memortex: no project"
		}, want: StatusOK, message: "no project"},
		{name: "hook store not found", id: agentID + "hook", mutate: func(f *fakeDeps) {
			f.hookExit, f.hookOut = 1, "memortex: store not found"
		}, want: StatusFail, message: "store not found"},
		{name: "hook does not start", id: agentID + "hook", mutate: func(f *fakeDeps) { f.hookErr = errors.New("executable not found") }, want: StatusFail, message: "executable not found"},
		{name: "hook missing", id: agentID + "hook", mutate: func(f *fakeDeps) { f.agents[0].Hook = Hook{} }, want: StatusWarn},
		// 7 retention
		{name: "retention ok", id: agentID + "retention", mutate: func(*fakeDeps) {}, want: StatusOK},
		{name: "retention below 365", id: agentID + "retention", mutate: func(f *fakeDeps) { f.retention = "cleanupPeriodDays = 30, below 365" }, want: StatusWarn, message: "30"},
		{name: "retention not set", id: agentID + "retention", mutate: func(f *fakeDeps) { f.retention = "cleanupPeriodDays is not set" }, want: StatusWarn},
		// 8 collector
		{name: "recent session", id: "collector", mutate: func(*fakeDeps) {}, want: StatusOK},
		{name: "session 6 days ago", id: "collector", mutate: func(f *fakeDeps) { f.lastSession = testNow.Add(-6 * 24 * time.Hour) }, want: StatusOK},
		{name: "no session for 7 days", id: "collector", mutate: func(f *fakeDeps) { f.lastSession = testNow.Add(-8 * 24 * time.Hour) }, want: StatusWarn},
		{name: "no session at all", id: "collector", mutate: func(f *fakeDeps) { f.lastSessionOK = false }, want: StatusWarn},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			tc.mutate(f)
			rep := runChecks(t, f, tc.opts)
			res := find(t, rep, tc.id)
			if res.Status != tc.want {
				t.Fatalf("%s = %s (%q), want %s", tc.id, res.Status, res.Message, tc.want)
			}
			if tc.message != "" && !strings.Contains(res.Message, tc.message) {
				t.Errorf("message = %q, want it to contain %q", res.Message, tc.message)
			}
			if (res.Status == StatusWarn || res.Status == StatusFail) && strings.TrimSpace(res.Hint) == "" {
				t.Errorf("%s %s has no hint", tc.id, res.Status)
			}
			if (res.Status == StatusOK || res.Status == StatusSkip) && res.Hint != "" {
				t.Errorf("%s %s has a hint %q", tc.id, res.Status, res.Hint)
			}
		})
	}
}

// @created-by T011
func TestChecksHandshakeNotCalledWhenEntryNotOK(t *testing.T) {
	f := newFake()
	rep := runChecks(t, f, Options{Exists: func(string) bool { return false }})
	if res := find(t, rep, agentID+"mcp_entry"); res.Status != StatusFail {
		t.Fatalf("entry = %s, want FAIL", res.Status)
	}
	if f.handshakeCalls != 0 {
		t.Errorf("handshake calls = %d, want 0", f.handshakeCalls)
	}
}

// @created-by T011
func TestChecksHookTextOnlyForKnownMessage(t *testing.T) {
	f := newFake()
	f.hookExit, f.hookOut = 1, "memortex: unknown project"
	rep := runChecks(t, f, Options{})
	if rep.ExitCode != 0 {
		t.Errorf("exit code = %d, want 0 for an unknown project", rep.ExitCode)
	}
	if f.hookCalls != 1 {
		t.Errorf("hook calls = %d, want 1", f.hookCalls)
	}
}

// @created-by T011
func TestChecksDaemonDown(t *testing.T) {
	f := newFake()
	f.status = errors.New("connection refused")
	rep := runChecks(t, f, Options{})

	for _, id := range []string{"write_probe", "collector"} {
		res := find(t, rep, id)
		if res.Status != StatusFail {
			t.Errorf("%s = %s, want FAIL", id, res.Status)
		}
		if !strings.Contains(strings.ToLower(res.Hint), "start the daemon") {
			t.Errorf("%s hint = %q, want it to say \"start the daemon\"", id, res.Hint)
		}
	}
	if f.probeCalls != 0 {
		t.Errorf("probe calls = %d, want 0 when the daemon is down", f.probeCalls)
	}
	if f.lastCalls != 0 {
		t.Errorf("last session calls = %d, want 0 when the daemon is down", f.lastCalls)
	}
	// Checks with no daemon need still run.
	if res := find(t, rep, "database"); res.Status != StatusOK {
		t.Errorf("database = %s, want OK", res.Status)
	}
	if res := find(t, rep, agentID+"retention"); res.Status != StatusOK {
		t.Errorf("retention = %s, want OK", res.Status)
	}
	if rep.ExitCode != 1 {
		t.Errorf("exit code = %d, want 1", rep.ExitCode)
	}
}

// @created-by T011
func TestChecksNoAgent(t *testing.T) {
	f := newFake()
	f.agents = nil
	rep := runChecks(t, f, Options{})

	skips := 0
	for _, res := range rep.Results {
		if strings.HasPrefix(res.ID, "agent.") {
			skips++
			if res.Status != StatusSkip {
				t.Errorf("%s = %s, want SKIP", res.ID, res.Status)
			}
			if res.Hint != "" {
				t.Errorf("%s has a hint %q, want none for SKIP", res.ID, res.Hint)
			}
		}
	}
	if skips < 3 {
		t.Errorf("agent SKIP results = %d, want at least 3", skips)
	}
	for _, id := range []string{"agent.mcp_entry", "agent.hook", "agent.retention"} {
		if res := find(t, rep, id); res.Status != StatusSkip {
			t.Errorf("%s = %s, want SKIP", id, res.Status)
		}
	}
	if rep.Summary.Fail != 0 || rep.ExitCode != 0 {
		t.Errorf("fail = %d, exit = %d, want 0 and 0 with no agent", rep.Summary.Fail, rep.ExitCode)
	}
	if f.handshakeCalls != 0 || f.hookCalls != 0 {
		t.Errorf("handshake calls = %d, hook calls = %d, want 0 and 0", f.handshakeCalls, f.hookCalls)
	}
}

// @created-by T011
func TestChecksEveryWarnAndFailHasHint(t *testing.T) {
	f := newFake()
	f.status = errors.New("connection refused")
	f.schemaErr = errors.New("cannot open")
	f.agents[0].Hook = Hook{}
	f.retention = "cleanupPeriodDays is not set"
	rep := runChecks(t, f, Options{Exists: func(string) bool { return false }})

	problems := 0
	for _, res := range rep.Results {
		if res.Status != StatusWarn && res.Status != StatusFail {
			continue
		}
		problems++
		if strings.TrimSpace(res.Hint) == "" {
			t.Errorf("%s %s has no hint", res.ID, res.Status)
		}
		if strings.TrimSpace(res.Message) == "" {
			t.Errorf("%s %s has no message", res.ID, res.Status)
		}
	}
	if problems < 5 {
		t.Errorf("WARN and FAIL results = %d, want at least 5", problems)
	}
}

// @created-by T011
func TestChecksExitCode(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *fakeDeps)
		want   int
	}{
		{"a FAIL gives 1", func(f *fakeDeps) { f.probe = ProbeAnswer{FailedStep: "insert", Error: "denied"} }, 1},
		{"only WARN gives 0", func(f *fakeDeps) { f.retention = "not set"; f.agents[0].Hook = Hook{} }, 0},
		{"only SKIP gives 0", func(f *fakeDeps) { f.agents = nil }, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			tc.mutate(f)
			rep := runChecks(t, f, Options{})
			if len(rep.Results) < 8 {
				t.Fatalf("results = %d, want at least 8", len(rep.Results))
			}
			if rep.ExitCode != tc.want {
				t.Errorf("exit code = %d, want %d", rep.ExitCode, tc.want)
			}
		})
	}
}

// llmDeps builds the deps of a healthy installation with a counting LLM function.
//
// @created-by T024
func llmDeps(err error, calls *int) Deps {
	d := newFake().deps()
	d.LLM = func(context.Context) error {
		*calls++
		return err
	}
	return d
}

// Without --llm the check is SKIP and the provider is never called (SC-005).
//
// @created-by T024
func TestChecksLLMOffIsSkipAndNeverCalled(t *testing.T) {
	calls := 0
	d := llmDeps(nil, &calls)
	rep := Run(context.Background(), Checks(context.Background(), d, Options{Exists: func(string) bool { return true }}))
	res := find(t, rep, IDLLM)
	if res.Status != StatusSkip {
		t.Fatalf("llm = %s (%q), want SKIP", res.Status, res.Message)
	}
	if res.Message != "not checked; use --llm" {
		t.Errorf("message = %q, want %q", res.Message, "not checked; use --llm")
	}
	if calls != 0 {
		t.Errorf("LLM was called %d times without --llm, want 0", calls)
	}
}

// With --llm a failing provider gives FAIL with a hint, a passing one gives OK.
//
// @created-by T024
func TestChecksLLMOn(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want Status
	}{
		{name: "provider fails", err: errors.New("401 unauthorized"), want: StatusFail},
		{name: "provider answers", err: nil, want: StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			d := llmDeps(tc.err, &calls)
			rep := Run(context.Background(), Checks(context.Background(), d, Options{LLM: true, Exists: func(string) bool { return true }}))
			res := find(t, rep, IDLLM)
			if res.Status != tc.want {
				t.Fatalf("llm = %s (%q), want %s", res.Status, res.Message, tc.want)
			}
			if calls != 1 {
				t.Errorf("LLM was called %d times, want 1", calls)
			}
			if tc.want == StatusFail && strings.TrimSpace(res.Hint) == "" {
				t.Error("FAIL result has no hint")
			}
			if tc.want == StatusOK && res.Hint != "" {
				t.Errorf("OK result has a hint %q", res.Hint)
			}
		})
	}
}

// codexReport runs the checks with the given CodexInstructions state.
//
// @created-by T001
func codexReport(t *testing.T, state CodexInstructionsState) Report {
	t.Helper()
	d := newFake().deps()
	d.CodexInstructions = func(context.Context) CodexInstructionsState { return state }
	opts := Options{Exists: func(string) bool { return true }}
	return Run(t.Context(), Checks(t.Context(), d, opts))
}

// Each state gives its own fixed result; only WARN has a hint.
//
// @created-by T001
func TestChecksCodexInstructions(t *testing.T) {
	const unknown = "the provider is unknown; the check did not run"
	cases := []struct {
		name    string
		state   CodexInstructionsState
		want    Status
		message string
		hint    string
	}{
		{name: "not codex", state: CodexInstructionsNotCodex, want: StatusSkip, message: "the provider is not codex-cli"},
		{name: "no file", state: CodexInstructionsNoFile, want: StatusOK, message: "no global instruction file of Codex"},
		{
			name: "file found", state: CodexInstructionsFound, want: StatusWarn,
			message: "Codex loads the global instruction file in each card call; its text goes to OpenAI without masking",
			hint: "remove from the file the text that must not go to OpenAI or change the cards, " +
				"or select another provider; see the README, section `codex-cli`.",
		},
		{name: "provider unknown", state: CodexInstructionsUnknown, want: StatusSkip, message: unknown},
		{name: "state out of range", state: CodexInstructionsState(99), want: StatusSkip, message: unknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := codexReport(t, tc.state)
			res := find(t, rep, IDCodexInstructions)
			if res.Status != tc.want || res.Message != tc.message || res.Hint != tc.hint {
				t.Errorf("result = %s %q, hint %q; want %s %q, hint %q",
					res.Status, res.Message, res.Hint, tc.want, tc.message, tc.hint)
			}
			if rep.ExitCode != 0 {
				t.Errorf("exit code = %d, want 0", rep.ExitCode)
			}
		})
	}
}

// Without the function the check is SKIP.
//
// @created-by T001
func TestChecksCodexInstructionsNilFunction(t *testing.T) {
	res := find(t, runChecks(t, newFake(), Options{}), IDCodexInstructions)
	if res.Status != StatusSkip || res.Message != "the check is not available" || res.Hint != "" {
		t.Errorf("result = %s %q, hint %q; want SKIP", res.Status, res.Message, res.Hint)
	}
}

// The check is the last one, and it runs without Options.LLM.
//
// @created-by T001
func TestChecksCodexInstructionsIsLastAndNeedsNoLLM(t *testing.T) {
	d := newFake().deps()
	calls, llmCalls := 0, 0
	d.CodexInstructions = func(context.Context) CodexInstructionsState {
		calls++
		return CodexInstructionsFound
	}
	d.LLM = func(context.Context) error {
		llmCalls++
		return nil
	}
	rep := Run(t.Context(), Checks(t.Context(), d, Options{Exists: func(string) bool { return true }}))

	n := len(rep.Results)
	if n < 2 || rep.Results[n-2].ID != IDLLM || rep.Results[n-1].ID != "codex_instructions" {
		t.Fatalf("last results are not llm and codex_instructions: %+v", rep.Results)
	}
	if last := rep.Results[n-1]; last.Name != "codex instructions" || last.Status != StatusWarn {
		t.Errorf("last result = %q %s, want \"codex instructions\" WARN", last.Name, last.Status)
	}
	if calls != 1 || llmCalls != 0 {
		t.Errorf("calls = %d, LLM calls = %d, want 1 and 0", calls, llmCalls)
	}
}
