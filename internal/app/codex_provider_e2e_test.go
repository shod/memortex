package app

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"math"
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
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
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

	deadline := time.Now().Add(30 * time.Second)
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
			t.Fatalf("no card within 30s\nstderr: %s", stderr.String())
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
	deadline := time.Now().Add(30 * time.Second)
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
			t.Fatalf("no carder state %s within 30s: state %q, reason %q, failed segments %d\nstderr: %s",
				want, last.State.State, last.State.Reason, last.Queue.Failed, stderr.String())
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

// TestCodexProviderDailyLimits goes through the real path with a daily limit of
// one card and two segments: one card is made, the carder pauses until the next
// local midnight and the second segment waits.
//
// @created-by T011
// @spec FR-003
func TestCodexProviderDailyLimits(t *testing.T) {
	// A zone where it is noon now, so the budget day does not end during the test.
	old := time.Local
	time.Local = time.FixedZone("noon", (12-time.Now().UTC().Hour())*60*60)
	t.Cleanup(func() { time.Local = old })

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
