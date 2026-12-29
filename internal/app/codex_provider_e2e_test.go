package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, to read the llm_calls row

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
)

// @created-by T008
// @spec FR-001, FR-003

// codexSegmentMarker is a plain text of the seeded segment. It must reach the
// stdin of the codex command, so the check for the secret is not vacuous.
const codexSegmentMarker = "remember the blue heron"

// buildFakeCodex builds the fake codex command of the codexcli tests into a
// short temp folder.
//
// @created-by T008
func buildFakeCodex(t *testing.T) string {
	t.Helper()
	name := "fakecodex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(shortTempDir(t), name)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", path, "./testdata/fakecodex")
	cmd.Dir = filepath.Join("..", "carder", "codexcli")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake codex: %v\n%s", err, out)
	}

	return path
}

// shortTempDir makes a temp folder with a short name: a long t.TempDir() name
// looks like a secret in redact.
//
// @created-by T008
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}

// seedCodexSegment syncs one Claude Code session of one turn for each of texts,
// with the text as the user message, into one pending segment each. It also
// selects codex-cli and sets the prices of the cost estimate.
//
// @created-by T008
// @modified-by T011
func seedCodexSegment(t *testing.T, cfg config.Config, home string, texts ...string) {
	t.Helper()
	ctx := t.Context()
	root := filepath.Join(home, ".claude", "projects")
	folder := filepath.Join(root, "C--Projects-demo")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for i, text := range texts {
		name := "sess-codex-" + strconv.Itoa(i+1)
		head := `{"cwd":"C:\\Projects\\demo","isSidechain":false,"sessionId":"` + name + `","userType":"external",`
		session := head + `"type":"user","uuid":"` + name + `-u1","parentUuid":null,"timestamp":"2026-11-05T10:00:00.000Z",` +
			`"message":{"role":"user","content":` + jsonString(text) + `}}` + "\n" +
			head + `"type":"assistant","uuid":"` + name + `-u2","parentUuid":"` + name + `-u1","timestamp":"2026-11-05T10:00:05.000Z",` +
			`"message":{"role":"assistant","type":"message","id":"` + name + `-msg",` +
			`"content":[{"type":"text","text":"The config parser now returns the default settings."}]}}` + "\n"
		if err := os.WriteFile(filepath.Join(folder, name+".jsonl"), []byte(session), 0o600); err != nil {
			t.Fatalf("write session: %v", err)
		}
	}

	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	}()
	for k, v := range map[string]string{
		"cc.min_user_turns": "1", "cc.min_chars": "1",
		"llm.provider":               "codex-cli",
		"llm.price_in_usd_per_mtok":  "2",
		"llm.price_out_usd_per_mtok": "10",
	} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	srcJSON := `{"roots":[` + jsonString(root) + `]}`
	id, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, slog.New(slog.DiscardHandler))(store.Source{ID: id, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	status, err := st.CarderStatus(ctx, "2000-01-01")
	if err != nil {
		t.Fatalf("read carder status: %v", err)
	}
	if status.Queue.Pending != len(texts) {
		t.Fatalf("pending segments = %d, want %d", status.Queue.Pending, len(texts))
	}
}

// runUntilCard runs the run command, which reads the test variables from the
// environment, until the first card is stored, and then stops it. It fails when
// the carder cannot make the card.
//
// @created-by T008
func runUntilCard(t *testing.T, cfg config.Config) {
	t.Helper()
	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()

	wait := perfslack.Scale(30 * time.Second)
	deadline := time.Now().Add(wait)
	for {
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before the first card\nstderr: %s", code, stderr.String())
		default:
		}
		if cards, ok := readCards(cfg.DataDir); ok && len(cards) > 0 {
			break
		}
		s, ok := readStatus(cfg.DataDir)
		if ok && (s.State.State == "not_ready" || s.State.State == "stopped" || s.Queue.Failed > 0) {
			stopDaemon(t, cancel, done, &stderr)
			t.Fatalf("no card from codex-cli: carder state %q, provider %q, reason %q, failed segments %d",
				s.State.State, s.State.Provider, s.State.Reason, s.Queue.Failed)
		}
		if time.Now().After(deadline) {
			stopDaemon(t, cancel, done, &stderr)
			t.Fatalf("no card within %v\nstderr: %s", wait, stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopDaemon(t, cancel, done, &stderr)
}

// readCards reads the cards of dataDir through a read-only store.
//
// @created-by T008
func readCards(dataDir string) ([]store.Card, bool) {
	st, err := store.Open(context.Background(), config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		return nil, false
	}
	defer func() { _ = st.Close() }()
	cards, err := st.ListCards(context.Background(), store.CardFilter{})
	if err != nil {
		return nil, false
	}

	return cards, true
}

// newCodexDaemon sets the environment of a daemon whose codex command is the
// fake one, which prints the fixture of the codexcli tests. It returns the
// config, the home folder and the record folder of the fake command.
//
// @created-by T011
func newCodexDaemon(t *testing.T, fixture string) (cfg config.Config, home, record string) {
	t.Helper()
	events, err := filepath.Abs(filepath.Join("..", "carder", "codexcli", "testdata", fixture))
	if err != nil {
		t.Fatalf("fixture path: %v", err)
	}
	record = shortTempDir(t)
	t.Setenv("FAKECODEX_OUT", events)
	t.Setenv("FAKECODEX_RECORD", record)
	t.Setenv("FAKECODEX_STDERR", "")
	t.Setenv("FAKECODEX_SLEEP", "")
	t.Setenv("FAKECODEX_EXIT", "")
	t.Setenv("FAKECODEX_REPEAT", "")
	t.Setenv("MEMORTEX_TEST_CODEX_COMMAND", buildFakeCodex(t))
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")
	t.Setenv("MEMORTEX_TEST_TICK", "20ms")
	// A wrong provider choice must not start a real API call.
	t.Setenv("ANTHROPIC_API_KEY", "")

	// The daemon adds default sources; keep them away from the real home folder.
	home = shortTempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))

	return config.Config{DataDir: shortTempDir(t), LogLevel: "info"}, home, record
}

// runUntilCarderState runs the run command until the carder state is want,
// then stops it. It returns the status with that state and the stderr of the
// daemon. It fails when the daemon ends or the deadline passes first.
//
// @created-by T011
func runUntilCarderState(t *testing.T, cfg config.Config, want string) (store.CarderStatus, string) {
	t.Helper()
	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()

	var last store.CarderStatus
	wait := perfslack.Scale(30 * time.Second)
	deadline := time.Now().Add(wait)
	for {
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before the state %s\nstderr: %s", code, want, stderr.String())
		default:
		}
		if s, ok := readStatus(cfg.DataDir); ok {
			last = s
			if s.State.State == want {
				break
			}
		}
		if time.Now().After(deadline) {
			stopDaemon(t, cancel, done, &stderr)
			t.Fatalf("no carder state %s within %v: state %q, reason %q, failed segments %d\nstderr: %s",
				want, wait, last.State.State, last.State.Reason, last.Queue.Failed, stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopDaemon(t, cancel, done, &stderr)

	return last, stderr.String()
}

// queryCodexRow reads one row of the stopped daemon's database into dest.
//
// @created-by T011
func queryCodexRow(t *testing.T, cfg config.Config, query string, dest ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.QueryRowContext(t.Context(), query).Scan(dest...); err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
}

// TestCodexProviderEndToEnd goes through the real path (settings, run command,
// carder, store) with llm.provider = codex-cli and a fake codex command: one
// segment gives one card and one llm_calls row with an estimated cost, and the
// secret of the segment does not reach the command.
//
// @created-by T008
// @spec FR-001, FR-003
func TestCodexProviderEndToEnd(t *testing.T) {
	cfg, home, record := newCodexDaemon(t, "ok.jsonl")
	// The secret is built at run time so that the secrets scanner does not
	// flag this file.
	secret := "ghp_" + strings.Repeat("a1B2c3D4e5F6", 3)
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker+" "+secret)

	runUntilCard(t, cfg)

	cards, ok := readCards(cfg.DataDir)
	if !ok || len(cards) != 1 {
		t.Fatalf("cards = %d (read ok = %v), want 1", len(cards), ok)
	}

	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var calls int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM llm_calls`).Scan(&calls); err != nil {
		t.Fatalf("count llm_calls: %v", err)
	}
	if calls != 1 {
		t.Fatalf("llm_calls rows = %d, want 1", calls)
	}
	var (
		provider, model    string
		tokensIn, tokenOut int
		cost               float64
		reported           bool
	)
	if err := db.QueryRowContext(t.Context(),
		`SELECT provider, model, tokens_in, tokens_out, cost_usd, cost_reported FROM llm_calls`,
	).Scan(&provider, &model, &tokensIn, &tokenOut, &cost, &reported); err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	if provider != "codex-cli" || model != "codex-default" {
		t.Errorf("provider / model = %q / %q, want codex-cli / codex-default", provider, model)
	}
	if tokensIn <= 0 || tokenOut <= 0 {
		t.Errorf("tokens in / out = %d / %d, want both above 0", tokensIn, tokenOut)
	}
	if reported {
		t.Error("cost_reported = true, want false: codex reports no cost")
	}
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	want := carder.CallCost(carder.Response{TokensIn: tokensIn, TokensOut: tokenOut}, carder.ReadSettings(t.Context(), st))
	// The store keeps the cost in whole millionths of a dollar.
	if want <= 0 || math.Abs(cost-want) > 1e-6 {
		t.Errorf("cost_usd = %v, want the estimate %v from the price settings", cost, want)
	}

	stdin, err := os.ReadFile(filepath.Join(record, "stdin.txt"))
	if err != nil {
		t.Fatalf("read recorded stdin: %v", err)
	}
	if !strings.Contains(string(stdin), codexSegmentMarker) {
		t.Error("stdin of the codex command does not hold the text of the segment")
	}
	if strings.Contains(string(stdin), secret) {
		t.Error("stdin of the codex command holds the secret of the segment")
	}
}

// TestCodexProviderLimitPausesQueue goes through the real path with a codex
// command that reports a usage limit: the carder pauses for about one hour, the
// segment stays pending without a failed attempt, and the text of the command
// is not stored or logged.
//
// @created-by T011
// @spec FR-006
func TestCodexProviderLimitPausesQueue(t *testing.T) {
	cfg, home, _ := newCodexDaemon(t, "limit.jsonl")
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker)

	before := time.Now()
	status, stderr := runUntilCarderState(t, cfg, "paused_limit")
	after := time.Now()

	if status.State.Provider != "codex-cli" {
		t.Errorf("provider = %q, want codex-cli", status.State.Provider)
	}
	if status.State.Model != "codex-default" {
		t.Errorf("state model = %q, want codex-default", status.State.Model)
	}
	var callModel string
	queryCodexRow(t, cfg, `SELECT model FROM llm_calls`, &callModel)
	if callModel != "codex-default" {
		t.Errorf("llm_calls.model = %q, want codex-default", callModel)
	}
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	report, err := buildCarderReport(t.Context(), st)
	if err != nil || report.Model != "codex-default" {
		t.Errorf("status report model = %q (err %v), want codex-default", report.Model, err)
	}
	if status.State.Reason != "provider usage limit" {
		t.Errorf("reason = %q, want %q", status.State.Reason, "provider usage limit")
	}
	// The store may cut the fraction of a second, hence the margin.
	lo, hi := before.Add(time.Hour-time.Minute), after.Add(time.Hour+time.Minute)
	if at := status.State.ResumeAt; at == nil || at.Before(lo) || at.After(hi) {
		t.Errorf("resume_at = %v, want about one hour from now", at)
	}
	if status.Queue.Pending != 1 || status.Queue.Processing != 0 || status.Queue.Failed != 0 {
		t.Errorf("queue = %+v, want one pending segment only", status.Queue)
	}
	var (
		segment, lastError string
		attempts           int
	)
	queryCodexRow(t, cfg, `SELECT status, attempts, COALESCE(last_error, '') FROM segments`,
		&segment, &attempts, &lastError)
	if segment != "pending" || attempts != 0 || lastError != "" {
		t.Errorf("segment = %q, attempts %d, last error %q, want pending without an attempt", segment, attempts, lastError)
	}
	if cards, ok := readCards(cfg.DataDir); !ok || len(cards) != 0 {
		t.Errorf("cards = %d (read ok = %v), want 0", len(cards), ok)
	}

	var (
		calls, tokens             int
		provider, outcome, errMsg string
	)
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls`, &calls)
	if calls != 1 {
		t.Fatalf("llm_calls rows = %d, want 1", calls)
	}
	queryCodexRow(t, cfg, `SELECT provider, outcome, COALESCE(error, ''), tokens_in + tokens_out FROM llm_calls`,
		&provider, &outcome, &errMsg, &tokens)
	if provider != "codex-cli" || outcome != "limit" || tokens != 0 {
		t.Errorf("llm_calls = %q / %q / %d tokens, want codex-cli / limit / 0", provider, outcome, tokens)
	}
	if !strings.HasPrefix(errMsg, "usage limit reached") {
		t.Errorf("llm_calls error = %q, want the fixed limit text", errMsg)
	}

	log, err := os.ReadFile(config.LogPath(cfg.DataDir))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	for name, got := range map[string]string{
		"state reason": status.State.Reason, "llm_calls.error": errMsg, "log": string(log), "stderr": stderr,
	} {
		for _, raw := range []string{"hit your usage limit", "Try again in 3 hours", codexSegmentMarker} {
			if strings.Contains(got, raw) {
				t.Errorf("%s holds %q", name, raw)
			}
		}
	}
}

// noonZone sets a local zone where it is noon now, so the budget day does not
// end during the test.
//
// @created-by T020
func noonZone(t *testing.T) {
	t.Helper()
	old := time.Local
	time.Local = time.FixedZone("noon", (12-time.Now().UTC().Hour())*60*60)
	t.Cleanup(func() { time.Local = old })
}

// TestCodexProviderDailyLimits goes through the real path with a daily limit of
// one card and two segments: one card is made, the carder pauses until the next
// local midnight and the second segment waits.
//
// @created-by T011
// @spec FR-003
func TestCodexProviderDailyLimits(t *testing.T) {
	noonZone(t)
	cfg, home, _ := newCodexDaemon(t, "ok.jsonl")
	seedCodexSegment(t, cfg, home,
		"The demo app fails on an empty config file, "+codexSegmentMarker,
		"The demo app ignores the port of the config file.")
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.SetSetting(t.Context(), queue.KeyDailyCards, "1"); err != nil {
		t.Fatalf("set %s: %v", queue.KeyDailyCards, err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	status, _ := runUntilCarderState(t, cfg, "paused_budget")

	if status.State.Provider != "codex-cli" {
		t.Errorf("provider = %q, want codex-cli", status.State.Provider)
	}
	if status.State.Reason != "daily card limit reached (1)" {
		t.Errorf("reason = %q, want the daily card limit", status.State.Reason)
	}
	if want := queue.NextMidnight(time.Now(), time.Local); status.State.ResumeAt == nil || !status.State.ResumeAt.Equal(want) {
		t.Errorf("resume_at = %v, want the next local midnight %v", status.State.ResumeAt, want)
	}
	if status.Queue.Pending != 1 || status.Queue.Processing != 0 || status.Queue.Failed != 0 {
		t.Errorf("queue = %+v, want one pending segment only", status.Queue)
	}
	if cards, ok := readCards(cfg.DataDir); !ok || len(cards) != 1 {
		t.Errorf("cards = %d (read ok = %v), want 1", len(cards), ok)
	}
	// One row for each call of the codex command.
	var calls int
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls`, &calls)
	if calls != 1 {
		t.Errorf("llm_calls rows = %d, want 1", calls)
	}
}

// TestCodexProviderNotReady goes through the real path with llm.provider =
// codex-cli and a missing command: the status command shows not_ready with the
// reason and the provider, the segment waits without an attempt and no card or
// call is recorded.
//
// @created-by T013
// @spec FR-012
func TestCodexProviderNotReady(t *testing.T) {
	cfg, home, record := newCodexDaemon(t, "ok.jsonl")
	t.Setenv(codexCommandEnv, "brain-test-no-such-codex-command")
	withAPI(t, &cfg)
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker)

	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()
	waitNotReady(t, cfg.DataDir, done, &stderr, cancel)

	var out, errOut bytes.Buffer
	env := cmdEnv{Config: cfg, Stdout: &out, Stderr: &errOut, Getenv: os.Getenv, Autostart: &recordingAutostart{}}
	if code := statusCommand(t.Context(), env, nil); code != ExitOK {
		t.Errorf("status exit code = %d, want %d; stderr: %s", code, ExitOK, errOut.String())
	}
	// Wake the carder two times: each new model in the state shows one more
	// pass. The segment must stay as it is and the error must not repeat.
	api := dialDaemon(t, cfg)
	for _, model := range []string{"demo-model-1", "demo-model-2"} {
		patchSettings(t, api, `{"llm.model": "`+model+`"}`)
		pollUntil(t, 10*time.Second, "a carder pass with "+model, func() (bool, string) {
			s, ok := readStatus(cfg.DataDir)
			return ok && s.State.State == "not_ready" && s.State.Model == model, s.State.State + " " + s.State.Model
		})
	}
	stopDaemon(t, cancel, done, &stderr)

	lines := map[string]string{}
	for line := range strings.SplitSeq(out.String(), "\n") {
		if key, value, found := strings.Cut(line, ":"); found {
			lines[key] = strings.TrimSpace(value)
		}
	}
	for key, want := range map[string]string{
		"carder":   "not_ready — codex command not found",
		"provider": "codex-cli / codex-default",
	} {
		if lines[key] != want {
			t.Errorf("status line %s = %q, want %q\n%s", key, lines[key], want, out.String())
		}
	}

	var (
		segment, lastError string
		attempts, calls    int
	)
	queryCodexRow(t, cfg, `SELECT status, attempts, COALESCE(last_error, '') FROM segments`,
		&segment, &attempts, &lastError)
	if segment != "pending" || attempts != 0 || lastError != "" {
		t.Errorf("segment = %q, attempts %d, last error %q, want pending without an attempt", segment, attempts, lastError)
	}
	if s, ok := readStatus(cfg.DataDir); !ok || s.Queue.Pending != 1 || s.Queue.Processing != 0 || s.Queue.Failed != 0 {
		t.Errorf("queue = %+v (read ok = %v), want one pending segment only", s.Queue, ok)
	}
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls`, &calls)
	if calls != 0 {
		t.Errorf("llm_calls rows = %d, want 0", calls)
	}
	if cards, ok := readCards(cfg.DataDir); !ok || len(cards) != 0 {
		t.Errorf("cards = %d (read ok = %v), want 0", len(cards), ok)
	}
	if got, log := errorRecords(t, cfg.DataDir); got != 1 {
		t.Errorf("error log records = %d, want 1\n%s", got, log)
	}
	if _, err := os.Stat(filepath.Join(record, "args.json")); err == nil {
		t.Error("the codex command was called")
	}
}

// withAPI turns on the local API of the test daemon on a free port.
func withAPI(t *testing.T, cfg *config.Config) {
	t.Helper()
	cfg.ConfigPath = filepath.Join(shortTempDir(t), "config.toml")
	cfg.ShutdownTimeout = 5 * time.Second
	cfg.APIPort = loopbackPort(t)
}

// dialDaemon waits for the API of the test daemon and returns a client of it.
func dialDaemon(t *testing.T, cfg config.Config) *pauseDaemon {
	t.Helper()
	var ep apiclient.Endpoint
	pollUntil(t, 10*time.Second, "the API of the daemon", func() (bool, string) {
		var err error
		ep, err = apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
		if err != nil {
			return false, err.Error()
		}
		_, err = apiclient.New(ep, apiclient.WithTimeout(3*time.Second)).Status(t.Context())
		return err == nil, "status: " + ep.Addr
	})
	return &pauseDaemon{ep: ep}
}

// patchSettings sends PATCH /settings and fails on another answer than 200.
func patchSettings(t *testing.T, api *pauseDaemon, body string) {
	t.Helper()
	if code, data := api.call(t, http.MethodPatch, "/settings", body); code != http.StatusOK {
		t.Fatalf("PATCH /settings = %d %s, want 200", code, data)
	}
}

// TestCodexProviderNotSignedIn goes through the real path with a codex command
// that reports a missing login: the status command shows not_ready with the
// sign-in text, the segment waits without an attempt and nothing fails. After
// the login, the next pass makes the card.
//
// @spec FR-012
func TestCodexProviderNotSignedIn(t *testing.T) {
	cfg, home, _ := newCodexDaemon(t, "auth.jsonl")
	signedIn, err := filepath.Abs(filepath.Join("..", "carder", "codexcli", "testdata", "ok.jsonl"))
	if err != nil {
		t.Fatalf("fixture path: %v", err)
	}
	withAPI(t, &cfg)
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker)

	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()
	waitNotReady(t, cfg.DataDir, done, &stderr, cancel)

	// A second pass while signed out: no new error record.
	api := dialDaemon(t, cfg)
	patchSettings(t, api, `{"llm.model": "demo-model"}`)
	pollUntil(t, 10*time.Second, "a second signed-out pass", func() (bool, string) {
		s, ok := readStatus(cfg.DataDir)
		return ok && s.State.State == "not_ready" && s.State.Model == "demo-model", s.State.State + " " + s.State.Model
	})

	var out, errOut bytes.Buffer
	env := cmdEnv{Config: cfg, Stdout: &out, Stderr: &errOut, Getenv: os.Getenv, Autostart: &recordingAutostart{}}
	if code := statusCommand(t.Context(), env, nil); code != ExitOK {
		t.Errorf("status exit code = %d, want %d; stderr: %s", code, ExitOK, errOut.String())
	}
	lines := map[string]string{}
	for line := range strings.SplitSeq(out.String(), "\n") {
		if key, value, found := strings.Cut(line, ":"); found {
			lines[key] = strings.TrimSpace(value)
		}
	}
	for key, want := range map[string]string{
		"carder":   "not_ready — sign in to Codex: run codex login",
		"provider": "codex-cli / demo-model",
	} {
		if lines[key] != want {
			t.Errorf("status line %s = %q, want %q\n%s", key, lines[key], want, out.String())
		}
	}
	var (
		segment, lastError, outcomes string
		attempts                     int
	)
	queryCodexRow(t, cfg, `SELECT status, attempts, COALESCE(last_error, '') FROM segments`,
		&segment, &attempts, &lastError)
	if segment != "pending" || attempts != 0 || lastError != "" {
		t.Errorf("segment = %q, attempts %d, last error %q, want pending without an attempt", segment, attempts, lastError)
	}
	if s, ok := readStatus(cfg.DataDir); !ok || s.Queue.Pending != 1 || s.Queue.Failed != 0 {
		t.Errorf("queue = %+v (read ok = %v), want one pending segment and nothing failed", s.Queue, ok)
	}
	// Each signed-out call is recorded, without cost.
	queryCodexRow(t, cfg, `SELECT group_concat(outcome || ':' || cost_usd) FROM llm_calls`, &outcomes)
	if outcomes != "error:0.0,error:0.0" {
		t.Errorf("llm_calls = %q, want two error rows without cost", outcomes)
	}

	t.Setenv("FAKECODEX_OUT", signedIn)
	patchSettings(t, api, `{"llm.provider": "codex-cli"}`)
	pollUntil(t, 30*time.Second, "a card after the login", func() (bool, string) {
		cards, _ := readCards(cfg.DataDir)
		s, _ := readStatus(cfg.DataDir)
		return len(cards) == 1, "state " + s.State.State + ", reason " + s.State.Reason
	})
	stopDaemon(t, cancel, done, &stderr)
	if got, log := errorRecords(t, cfg.DataDir); got != 1 {
		t.Errorf("error log records = %d, want 1\n%s", got, log)
	}
}

// TestCodexProviderAppliesWithoutRestart starts one daemon with claude-cli and a
// missing Claude command, changes llm.provider to codex-cli through PATCH
// /settings and waits for the card: the next carder run uses codex-cli.
//
// @created-by T013
// @spec FR-010
func TestCodexProviderAppliesWithoutRestart(t *testing.T) {
	cfg, home, record := newCodexDaemon(t, "ok.jsonl")
	withAPI(t, &cfg)
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker)
	selectProvider(t, cfg, "claude-cli")

	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()

	before := waitNotReady(t, cfg.DataDir, done, &stderr, cancel)
	if before.State.Provider != "claude-cli" || before.State.Reason != "claude command not found" {
		t.Fatalf("state = %q / %q, want claude-cli / claude command not found", before.State.Provider, before.State.Reason)
	}
	if _, err := os.Stat(filepath.Join(record, "args.json")); err == nil {
		t.Fatal("the codex command was called before the change")
	}

	patchSettings(t, dialDaemon(t, cfg), `{"llm.provider": "codex-cli"}`)
	// An idle carder looks again only after one minute. The deadline is shorter,
	// so the card shows that the settings write wakes the carder.
	pollUntil(t, 30*time.Second, "a card from codex-cli and a new carder state", func() (bool, string) {
		cards, _ := readCards(cfg.DataDir)
		s, ok := readStatus(cfg.DataDir)
		ready := ok && len(cards) == 1 && s.State.Provider == "codex-cli" && s.State.State != "not_ready"
		return ready, "cards " + strconv.Itoa(len(cards)) + ", state " + s.State.State +
			", provider " + s.State.Provider + ", reason " + s.State.Reason
	})
	select {
	case code := <-done:
		t.Fatalf("daemon ended with %d, want one run without a restart\nstderr: %s", code, stderr.String())
	default:
	}
	stopDaemon(t, cancel, done, &stderr)

	s, ok := readStatus(cfg.DataDir)
	if !ok || strings.Contains(s.State.Reason, "claude") {
		t.Errorf("reason = %q (read ok = %v), want no Claude reason", s.State.Reason, ok)
	}
	var provider string
	queryCodexRow(t, cfg, `SELECT group_concat(provider) FROM llm_calls`, &provider)
	if provider != "codex-cli" {
		t.Errorf("llm_calls providers = %q, want one codex-cli row", provider)
	}
	if _, err := os.Stat(filepath.Join(record, "args.json")); err != nil {
		t.Errorf("the fake codex command was not called: %v", err)
	}
}

// TestCodexProviderSwitchClearsOtherProviderLimit starts one daemon whose codex
// command reports a usage limit, then changes llm.provider to claude-cli with a
// working fake command: the card is made at once, not after the limit of codex.
//
// @spec 043-codex-cli-provider/FR-010
func TestCodexProviderSwitchClearsOtherProviderLimit(t *testing.T) {
	cfg, home, _ := newCodexDaemon(t, "limit.jsonl")
	withAPI(t, &cfg)
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker)
	useFakeClaude(t)

	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()

	pollUntil(t, 30*time.Second, "the limit pause of codex-cli", func() (bool, string) {
		s, ok := readStatus(cfg.DataDir)
		return ok && s.State.State == "paused_limit" && s.State.Provider == "codex-cli", "state " + s.State.State
	})

	patchSettings(t, dialDaemon(t, cfg), `{"llm.provider": "claude-cli"}`)
	// The limit of codex lasts hours. The deadline is much shorter.
	pollUntil(t, 30*time.Second, "a card from claude-cli", func() (bool, string) {
		cards, _ := readCards(cfg.DataDir)
		s, ok := readStatus(cfg.DataDir)
		ready := ok && len(cards) == 1 && s.State.Provider == "claude-cli" && s.State.State == "idle"
		return ready, "cards " + strconv.Itoa(len(cards)) + ", state " + s.State.State +
			", provider " + s.State.Provider + ", reason " + s.State.Reason
	})

	var out, errOut bytes.Buffer
	env := cmdEnv{Config: cfg, Stdout: &out, Stderr: &errOut, Getenv: os.Getenv, Autostart: &recordingAutostart{}}
	if code := statusCommand(t.Context(), env, nil); code != ExitOK {
		t.Errorf("status exit code = %d, want %d; stderr: %s", code, ExitOK, errOut.String())
	}
	if strings.Contains(out.String(), "limit)") || strings.Contains(out.String(), "usage limit") {
		t.Errorf("status still shows the limit:\n%s", out.String())
	}
	stopDaemon(t, cancel, done, &stderr)

	var calls string
	queryCodexRow(t, cfg, `SELECT group_concat(provider || ':' || outcome) FROM (SELECT * FROM llm_calls ORDER BY id)`, &calls)
	if want := "codex-cli:limit,claude-cli:cards"; calls != want {
		t.Errorf("llm_calls = %q, want %q", calls, want)
	}
}

// useFakeClaude points the claude-cli provider of a test daemon at the fake
// command, which answers with the example card.
func useFakeClaude(t *testing.T) {
	t.Helper()
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	result, err := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "result": "",
		"structured_output": json.RawMessage(answer), "total_cost_usd": 0.0123,
		"usage": map[string]any{"input_tokens": 120, "output_tokens": 45},
	})
	if err != nil {
		t.Fatalf("marshal claude output: %v", err)
	}
	outFile := filepath.Join(shortTempDir(t), "claude-out.json")
	if err := os.WriteFile(outFile, result, 0o600); err != nil {
		t.Fatalf("write claude output: %v", err)
	}
	t.Setenv("FAKECLAUDE_OUT", outFile)
	t.Setenv("FAKECLAUDE_RECORD", "")
	t.Setenv("FAKECLAUDE_SLEEP", "")
	t.Setenv("FAKECLAUDE_EXIT", "")
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", fakeClaude(t))
}

// writeCodexRollout writes the codex_dialog fixture as the session file of id in
// the Codex sessions folder of home, with cwd as the working folder of the
// session and marker as the first user message.
//
// @created-by T015
func writeCodexRollout(t *testing.T, home, id, cwd, marker string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	// escaped is s as it stands inside a JSON string.
	escaped := func(s string) string { return strings.Trim(jsonString(s), `"`) }
	session := strings.NewReplacer(
		codexWiringSession, id,
		escaped(`C:\Projects\demo-app`), escaped(cwd),
		"Show me the project layout.", escaped(marker),
	).Replace(string(data))
	dayDir := filepath.Join(home, ".codex", "sessions", "2026", "11", "27")
	if err := os.MkdirAll(dayDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	name := "rollout-2026-11-27T09-00-00-" + id + ".jsonl"
	if err := os.WriteFile(filepath.Join(dayDir, name), []byte(session), 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
}

// codexItemCounts holds the row counts of one Codex session in the database.
//
// @created-by T015
type codexItemCounts struct {
	segments, open, waiting, notExcluded, cards, projects int
}

// readCodexItemCounts counts the rows of the session id. It returns false while
// the database cannot be read.
//
// @created-by T015
func readCodexItemCounts(ctx context.Context, dataDir, id string) (c codexItemCounts, ok bool) {
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		return c, false
	}
	defer func() { _ = db.Close() }()
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(s.id),
			COUNT(*) FILTER (WHERE s.status = 'open'),
			COUNT(*) FILTER (WHERE s.status IN ('pending', 'processing')),
			COUNT(*) FILTER (WHERE s.status <> 'skipped' OR s.skip_reason IS NOT 'excluded'),
			(SELECT COUNT(*) FROM cards c JOIN items ci ON ci.id = c.item_id WHERE ci.external_id = i.external_id),
			COUNT(i.project_id)
		FROM items i JOIN segments s ON s.item_id = i.id
		WHERE i.external_id = ?
		GROUP BY i.id`, id,
	).Scan(&c.segments, &c.open, &c.waiting, &c.notExcluded, &c.cards, &c.projects)

	return c, err == nil
}

// samePath tells whether a and b name the same folder. It resolves symlinks and
// short names when the folder exists, and ignores the letter case on Windows.
//
// @created-by T015
func samePath(a, b string) bool {
	norm := func(p string) string {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		if runtime.GOOS == "windows" {
			p = strings.ToLower(p)
		}

		return filepath.Clean(p)
	}

	return norm(a) == norm(b)
}

// runDaemonUntil runs the run command until cond is true, and then stops it.
// It fails when the daemon ends or the deadline passes first.
//
// @created-by T015
func runDaemonUntil(t *testing.T, cfg config.Config, what string, cond func() bool) {
	t.Helper()
	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()

	limitTime := perfslack.Scale(30 * time.Second)
	deadline := time.Now().Add(limitTime)
	for !cond() {
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before: %s\nstderr: %s", code, what, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			stopDaemon(t, cancel, done, &stderr)
			t.Fatalf("not within %v: %s\nstderr: %s", limitTime, what, stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopDaemon(t, cancel, done, &stderr)
}

// TestCodexProviderCallsAreNotCollected goes through the real daemon path with
// llm.provider = codex-cli and the Codex collector on. A session whose working
// folder is the LLM working folder gives no segment for the queue and no card,
// while a control session with another folder gives a card. The card call runs
// in the LLM working folder, so the skip rule covers the sessions of the
// provider.
//
// @created-by T015
// @spec FR-008, FR-009
func TestCodexProviderCallsAreNotCollected(t *testing.T) {
	const controlID = "00000000-0000-4000-8000-000000000101"
	cfg, home, record := newCodexDaemon(t, "ok.jsonl")
	workDir := config.LLMWorkDir(cfg.DataDir)

	writeCodexRollout(t, home, controlID, `C:\Projects\demo-app`, codexSegmentMarker)
	daemonCwds := map[string]string{"00000000-0000-4000-8000-000000000102": workDir}
	if runtime.GOOS == "windows" {
		// The same folder in another form: forward slashes and upper case.
		daemonCwds["00000000-0000-4000-8000-000000000103"] = strings.ToUpper(filepath.ToSlash(workDir))
	}
	const daemonMarker = "count the green lanterns"
	for id, cwd := range daemonCwds {
		writeCodexRollout(t, home, id, cwd, daemonMarker)
	}

	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1", "llm.provider": "codex-cli"} {
		if err := st.SetSetting(t.Context(), k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	// allSessions is true when each session is in the database and done passes
	// for its counts.
	allSessions := func(done func(codexItemCounts) bool) bool {
		ids := []string{controlID}
		for id := range daemonCwds {
			ids = append(ids, id)
		}
		for _, id := range ids {
			c, ok := readCodexItemCounts(t.Context(), cfg.DataDir, id)
			if !ok || !done(c) {
				return false
			}
		}

		return true
	}
	// The first run collects the sessions. A collected segment does not wake an
	// idle carder, so the second run starts with a filled queue.
	runDaemonUntil(t, cfg, "the sessions are collected", func() bool {
		return allSessions(func(c codexItemCounts) bool { return c.open == 0 })
	})
	runDaemonUntil(t, cfg, "the control card is stored and the queue is empty", func() bool {
		control, ok := readCodexItemCounts(t.Context(), cfg.DataDir, controlID)

		return ok && control.cards > 0 && allSessions(func(c codexItemCounts) bool { return c.waiting == 0 })
	})

	for id, cwd := range daemonCwds {
		c, ok := readCodexItemCounts(t.Context(), cfg.DataDir, id)
		if !ok || c.segments == 0 {
			t.Fatalf("session with cwd %q: segments = %d (read ok = %v), want it read by the collector", cwd, c.segments, ok)
		}
		if c.notExcluded != 0 || c.cards != 0 || c.projects != 0 {
			t.Errorf("session with cwd %q: segments not excluded = %d, cards = %d, with project = %d, want 0 for each",
				cwd, c.notExcluded, c.cards, c.projects)
		}
	}

	// Each call of the command, not only the last one.
	stdin, err := os.ReadFile(filepath.Join(record, "stdin-all.txt"))
	if err != nil {
		t.Fatalf("read recorded stdin: %v", err)
	}
	if !strings.Contains(string(stdin), codexSegmentMarker) {
		t.Error("stdin of the codex command does not hold the text of the control session")
	}
	if strings.Contains(string(stdin), daemonMarker) {
		t.Error("stdin of the codex command holds the text of a skipped session")
	}
	cwd, err := os.ReadFile(filepath.Join(record, "cwd.txt"))
	if err != nil {
		t.Fatalf("read recorded cwd: %v", err)
	}
	if !samePath(string(cwd), workDir) {
		t.Errorf("work folder of the codex command = %q, want %q", cwd, workDir)
	}
}
