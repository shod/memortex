package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// stubDoctor replaces the Deps factory and the report builder for one test.
// It records the llm argument. Tests that use it must not run in parallel.
func stubDoctor(t *testing.T, rep doctor.Report, gotLLM *bool) {
	t.Helper()
	oldDeps, oldBuild := doctorDepsFactory, doctorBuildReport
	doctorDepsFactory = func(cmdEnv) doctor.Deps { return doctor.Deps{} }
	doctorBuildReport = func(_ context.Context, _ doctor.Deps, llm bool) doctor.Report {
		if gotLLM != nil {
			*gotLLM = llm
		}
		return rep
	}
	t.Cleanup(func() { doctorDepsFactory, doctorBuildReport = oldDeps, oldBuild })
}

// runDoctorCmd runs doctorCommand with the contract flags, without the
// dispatcher, so the exit code comes from the command and not from the config.
func runDoctorCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	registerDoctorFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Flags: fs}
	code = doctorCommand(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}

// doctorMainEnv gives the config resolver a home so that it reaches the config file.
func doctorMainEnv(k string) string {
	switch k {
	case "APPDATA", "LOCALAPPDATA", "HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
		return os.TempDir()
	}
	return ""
}

func failReport() doctor.Report {
	return doctor.Report{
		Version: "0.2.0",
		Results: []doctor.Result{
			{ID: "daemon", Name: "daemon", Status: doctor.StatusOK, Message: "running"},
			{ID: "write_probe", Name: "write probe", Status: doctor.StatusFail, Message: "refused", Hint: "restart the daemon"},
		},
		Summary:  doctor.Summary{OK: 1, Fail: 1},
		ExitCode: 1,
	}
}

// TestDoctorUnknownFlagIsUsageError checks exit code 2 on an unknown flag.
//
// @created-by T010
// @spec FR-001
func TestDoctorUnknownFlagIsUsageError(t *testing.T) {
	stubDoctor(t, doctor.Report{}, nil)
	var out, errOut bytes.Buffer
	code := Main([]string{"doctor", "--nope"}, &out, &errOut, doctorMainEnv)
	stderr := errOut.String()
	if code != ExitUsage {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitUsage, stderr)
	}
}

// TestDoctorIsListedInHelp checks that the command is registered.
//
// @created-by T010
// @spec FR-001
func TestDoctorIsListedInHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Main([]string{"--help"}, &out, &errOut, doctorMainEnv); code != ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(out.String(), "doctor") {
		t.Fatalf("help does not list doctor:\n%s", out.String())
	}
}

// TestDoctorConfigFailureExitsThree checks that a bad config gives exit code 3.
//
// @created-by T010
// @spec FR-001
func TestDoctorConfigFailureExitsThree(t *testing.T) {
	stubDoctor(t, doctor.Report{}, nil)
	var out, errOut bytes.Buffer
	code := Main([]string{"--config", badConfig(t), "doctor"}, &out, &errOut, doctorMainEnv)
	if code != ExitConfig {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitConfig, errOut.String())
	}
}

// TestDoctorExitCodeOneOnFail checks that a report with a FAIL gives exit code 1.
// RED until T018.
//
// @created-by T010
// @spec FR-001
func TestDoctorExitCodeOneOnFail(t *testing.T) {
	stubDoctor(t, failReport(), nil)
	code, _, stderr := runDoctorCmd(t)
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitFailure, stderr)
	}
}

// TestDoctorExitCodeZeroWithoutFail checks that a report with no FAIL gives exit code 0.
// RED until T018: the text output must also be printed.
//
// @created-by T010
// @spec FR-001
func TestDoctorExitCodeZeroWithoutFail(t *testing.T) {
	rep := doctor.Report{
		Results: []doctor.Result{
			{ID: "daemon", Name: "daemon", Status: doctor.StatusOK, Message: "running"},
			{ID: "collector", Name: "collector", Status: doctor.StatusWarn, Message: "no session", Hint: "start a session"},
		},
		Summary: doctor.Summary{OK: 1, Warn: 1},
	}
	stubDoctor(t, rep, nil)
	code, stdout, stderr := runDoctorCmd(t)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
	if !strings.Contains(stdout, "OK    daemon") {
		t.Fatalf("stdout has no check line:\n%s", stdout)
	}
}

// TestDoctorTextOutput checks that the text report starts with the check lines
// and ends with the summary line. RED until T018.
//
// @created-by T010
// @spec FR-001
func TestDoctorTextOutput(t *testing.T) {
	stubDoctor(t, failReport(), nil)
	_, stdout, _ := runDoctorCmd(t)
	if !strings.HasPrefix(stdout, "OK    daemon") {
		t.Fatalf("stdout must start with the first check line:\n%s", stdout)
	}
	if !strings.Contains(stdout, "FAIL  write probe") || !strings.Contains(stdout, "Fix: restart the daemon") {
		t.Fatalf("stdout misses the FAIL line or its hint:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Result: 1 ok, 0 warn, 1 fail, 0 skipped") {
		t.Fatalf("stdout misses the summary line:\n%s", stdout)
	}
}

// TestDoctorJSONOutput checks the --json document and the --llm switch.
// RED until T018.
//
// @created-by T010
// @spec FR-001
func TestDoctorJSONOutput(t *testing.T) {
	var gotLLM bool
	stubDoctor(t, failReport(), &gotLLM)
	code, stdout, stderr := runDoctorCmd(t, "--json", "--llm")
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitFailure, stderr)
	}
	if !gotLLM {
		t.Fatal("--llm did not reach the report builder")
	}
	var got doctor.Report
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if got.ExitCode != 1 || len(got.Results) != 2 || got.Summary.Fail != 1 {
		t.Fatalf("unexpected JSON report: %+v", got)
	}
}

// fakeDoctorProvider counts the calls of the LLM check and keeps the request.
//
// @created-by T025
type fakeDoctorProvider struct {
	ready, calls int
	req          carder.Request
}

func (f *fakeDoctorProvider) Name() string { return "fake" }

func (f *fakeDoctorProvider) Ready(context.Context) error {
	f.ready++
	return nil
}

func (f *fakeDoctorProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	f.calls++
	f.req = req
	return carder.Response{Text: "ok"}, nil
}

// runDoctorLLMCheck builds the real doctor Deps with the fake provider and runs
// only the llm check, with or without --llm.
//
// @modified-by T013
func runDoctorLLMCheck(t *testing.T, p carder.Provider, llm bool) doctor.Result {
	t.Helper()
	return runLLMCheck(t, cmdEnv{Getenv: func(string) string { return "" }},
		func(config.Config) carder.Provider { return p }, llm)
}

// runLLMCheck builds the real doctor Deps of env and runs only the llm check.
// A nil provider keeps the provider of the settings.
//
// @created-by T013
func runLLMCheck(t *testing.T, env cmdEnv, provider func(config.Config) carder.Provider, llm bool) doctor.Result {
	t.Helper()
	deps := buildDoctorDeps(env, doctorOutside{
		now: time.Now, shell: runShellCommand, cmd: execCommand, provider: provider,
	})
	// The other checks need a daemon; give them empty answers.
	deps.Agents = func(context.Context) []doctor.Agent { return nil }
	for _, c := range doctor.Checks(context.Background(), deps, doctor.Options{LLM: llm}) {
		if c.ID == doctor.IDLLM {
			return c.Run(context.Background())
		}
	}
	t.Fatal("no llm check in the list")
	return doctor.Result{}
}

// TestDoctorLLMOffMakesNoProviderCall checks that without --llm the provider is
// never touched.
//
// @created-by T025
// @spec FR-001
func TestDoctorLLMOffMakesNoProviderCall(t *testing.T) {
	f := &fakeDoctorProvider{}
	res := runDoctorLLMCheck(t, f, false)
	if f.ready != 0 || f.calls != 0 {
		t.Fatalf("provider used without --llm: Ready=%d Call=%d", f.ready, f.calls)
	}
	if res.Status != doctor.StatusSkip {
		t.Fatalf("status = %v, want skip", res.Status)
	}
}

// TestDoctorLLMCheckUsesLLMLimit checks that the llm check gets the long LLM
// limit, so the check engine does not stop the provider call before its own
// time limit ends.
//
// @created-by fix-029-review
// @spec FR-001
func TestDoctorLLMCheckUsesLLMLimit(t *testing.T) {
	for _, c := range doctor.Checks(context.Background(), doctor.Deps{}, doctor.Options{LLM: true}) {
		if c.ID == doctor.IDLLM {
			if c.Limit != doctor.LLMLimit || doctorLLMTimeout >= c.Limit {
				t.Fatalf("check limit %v, call limit %v; want %v and a smaller call limit",
					c.Limit, doctorLLMTimeout, doctor.LLMLimit)
			}
			return
		}
	}
	t.Fatal("no llm check in the list")
}

// TestDoctorLLMOnCallsReadyOnceAndCallOnce checks that --llm calls Ready once and
// then Call once with a tiny request. RED until T026.
//
// @created-by T025
// @spec FR-001
func TestDoctorLLMOnCallsReadyOnceAndCallOnce(t *testing.T) {
	f := &fakeDoctorProvider{}
	res := runDoctorLLMCheck(t, f, true)
	if f.ready != 1 || f.calls != 1 {
		t.Fatalf("Ready=%d Call=%d, want 1 and 1", f.ready, f.calls)
	}
	if len(f.req.Input) == 0 || len(f.req.Input) > 200 {
		t.Fatalf("the prompt must be tiny, got %d bytes", len(f.req.Input))
	}
	if f.req.Timeout <= 0 || f.req.Timeout >= doctor.LLMLimit {
		t.Fatalf("the call time limit %v must end before the check limit %v", f.req.Timeout, doctor.LLMLimit)
	}
	// The anthropic-api provider rejects a request without a JSON object schema.
	var schema map[string]any
	if err := json.Unmarshal(f.req.Schema, &schema); err != nil || schema["type"] != "object" {
		t.Fatalf("the request needs a JSON object schema, got %q (err %v)", f.req.Schema, err)
	}
	if res.Status != doctor.StatusOK {
		t.Fatalf("status = %v, want ok; message: %s", res.Status, res.Message)
	}
}

// TestDoctorLLMBuildsCodexProvider checks that the --llm check can build the
// codex-cli provider from the setting. TestMain points codexCommand at a missing
// command, so no call is made.
//
// @created-by T010
// @spec FR-001
func TestDoctorLLMBuildsCodexProvider(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	selectCodexProvider(t, cfg)

	err := doctorLLM(t.Context(), cmdEnv{Config: cfg}, doctorOutside{})
	if err == nil || !strings.Contains(err.Error(), "provider codex-cli is not ready") ||
		!strings.Contains(err.Error(), "codex command not found") {
		t.Fatalf("doctorLLM() = %v, want codex-cli not ready: codex command not found", err)
	}
}

// selectCodexProvider stores llm.provider = codex-cli in the database of cfg.
//
// @created-by T011
// @modified-by T013
func selectCodexProvider(t *testing.T, cfg config.Config) {
	t.Helper()
	selectProvider(t, cfg, "codex-cli")
}

// selectProvider stores llm.provider = name in the database of cfg.
//
// @created-by T013
func selectProvider(t *testing.T, cfg config.Config, name string) {
	t.Helper()
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.SetSetting(t.Context(), "llm.provider", name); err != nil {
		t.Fatalf("set llm.provider: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
}

// TestDoctorLLMUsesTestCommand checks that the --llm check runs the command of
// MEMORTEX_TEST_CODEX_COMMAND, as the daemon does.
//
// @created-by T011
// @spec FR-001
func TestDoctorLLMUsesTestCommand(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "ok.jsonl")
	selectCodexProvider(t, cfg)

	if err := doctorLLM(t.Context(), cmdEnv{Config: cfg, Getenv: os.Getenv}, doctorOutside{}); err != nil {
		t.Fatalf("doctorLLM() = %v, want success with the fake command", err)
	}
	if _, err := os.Stat(filepath.Join(record, "args.json")); err != nil {
		t.Fatalf("the fake command was not called: %v", err)
	}
}

// TestDoctorLLMCodexAuthError checks that a login error of the codex command
// gives the fixed sign-in text in the report, without the text of the doctor
// request or of the event of the command.
//
// @created-by T013
// @spec FR-013, FR-014
func TestDoctorLLMCodexAuthError(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "auth.jsonl")
	selectCodexProvider(t, cfg)
	// The event quotes the doctor input, so the check below can find a leak.
	events := filepath.Join(shortTempDir(t), "auth-echo.jsonl")
	line := `{"type":"error","message":` + jsonString("Not logged in. Run codex login. "+doctorLLMPrompt) + "}\n"
	if err := os.WriteFile(events, []byte(line), 0o600); err != nil {
		t.Fatalf("write events: %v", err)
	}
	t.Setenv("FAKECODEX_OUT", events)

	res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

	if res.Status != doctor.StatusFail {
		t.Fatalf("status = %v, want fail; message: %s", res.Status, res.Message)
	}
	if !strings.Contains(res.Message, "provider codex-cli") || !strings.Contains(res.Message, "sign in to Codex") {
		t.Errorf("message = %q, want codex-cli: sign in to Codex", res.Message)
	}
	stdin, err := os.ReadFile(filepath.Join(record, "stdin.txt"))
	if err != nil || !strings.Contains(string(stdin), doctorLLMPrompt) {
		t.Fatalf("the fake command did not get the doctor input (err %v)", err)
	}
	for _, raw := range []string{doctorLLMPrompt, "Reply with", `"answer"`, "Not logged in", "Run codex login."} {
		if strings.Contains(res.Message+res.Hint, raw) {
			t.Errorf("report holds %q: %q", raw, res.Message)
		}
	}
}

// TestDoctorLLMCodexCommandMissing checks the report without a codex command.
//
// @spec FR-012, FR-013
func TestDoctorLLMCodexCommandMissing(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
	t.Setenv(codexCommandEnv, "brain-test-no-such-codex-command")
	selectCodexProvider(t, cfg)

	res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

	want := "the LLM provider call failed: provider codex-cli is not ready: provider not ready: codex command not found"
	if res.Status != doctor.StatusFail || res.Message != want {
		t.Errorf("result = %v %q, want fail %q", res.Status, res.Message, want)
	}
	if res.Hint == "" {
		t.Error("no hint")
	}
}

// TestDoctorLLMCodexOK checks the report of a working codex command.
//
// @spec FR-013
func TestDoctorLLMCodexOK(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
	selectCodexProvider(t, cfg)

	if res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true); res.Status != doctor.StatusOK {
		t.Errorf("result = %v %q, want ok", res.Status, res.Message)
	}
}

// TestEmbeddedCodexProviderNotReady checks that an embedded daemon with
// llm.provider = codex-cli never uses the real codex command. codexCommand
// points at a working fake here, so only the missing command of StartEmbedded
// gives the state not_ready.
//
// @created-by T011
// @spec FR-001
func TestEmbeddedCodexProviderNotReady(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "ok.jsonl")
	old := codexCommand
	codexCommand = os.Getenv(codexCommandEnv)
	t.Cleanup(func() { codexCommand = old })
	selectCodexProvider(t, cfg)

	configPath := filepath.Join(shortTempDir(t), "config.toml")
	if err := os.WriteFile(configPath, []byte("api_port = 0\nshutdown_timeout = \"5s\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	emb, err := StartEmbedded(t.Context(), EmbeddedOptions{ConfigPath: configPath, DataDir: cfg.DataDir})
	if err != nil {
		t.Fatalf("StartEmbedded: %v", err)
	}
	defer emb.Stop()

	var last store.CarderStatus
	deadline := time.Now().Add(10 * time.Second)
	for last.State.State != "not_ready" {
		if time.Now().After(deadline) {
			t.Fatalf("no state not_ready: state %q, reason %q", last.State.State, last.State.Reason)
		}
		time.Sleep(20 * time.Millisecond)
		if s, ok := readStatus(cfg.DataDir); ok {
			last = s
		}
	}
	if last.State.Provider != "codex-cli" || last.State.Reason != "codex command not found" {
		t.Errorf("state = %q / %q, want codex-cli / codex command not found", last.State.Provider, last.State.Reason)
	}
	if _, err := os.Stat(filepath.Join(record, "args.json")); err == nil {
		t.Error("the codex command was called")
	}
}

// TestEmbeddedEnvHidesRealCodex checks that an embedded daemon and its CLI calls
// never get the real codex command.
//
// @created-by T010
func TestEmbeddedEnvHidesRealCodex(t *testing.T) {
	if got := embeddedEnv("claude-x")(codexCommandEnv); got != missingCodexCommand {
		t.Fatalf("codex command = %q, want %q", got, missingCodexCommand)
	}
}
