package app

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// recordFakeClaude points the daemon at a fake claude command that records each
// start. It returns the record folder, which stays empty while nothing starts
// the command.
//
// @created-by T020
func recordFakeClaude(t *testing.T) (command, record string) {
	t.Helper()
	command, record = fakeClaude(t), shortTempDir(t)
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", command)
	t.Setenv("FAKECLAUDE_RECORD", record)
	t.Setenv("FAKECLAUDE_OUT", "")
	t.Setenv("FAKECLAUDE_SLEEP", "")
	t.Setenv("FAKECLAUDE_EXIT", "")

	return command, record
}

func assertClaudeNotStarted(t *testing.T, record string) {
	t.Helper()
	entries, err := os.ReadDir(record)
	if err != nil {
		t.Fatalf("read the claude record folder: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("the claude command was started with llm.provider = codex-cli (%d record files)", len(entries))
	}
}

// TestCodexProviderCardSendsNothingToAnthropic goes through the real path with a
// claude command that works: with codex-cli selected, the daemon makes the card
// without a start of claude and without an anthropic-api call.
//
// @created-by T020
// @spec FR-001
func TestCodexProviderCardSendsNothingToAnthropic(t *testing.T) {
	cfg, home, _ := newCodexDaemon(t, "ok.jsonl")
	_, claudeRecord := recordFakeClaude(t)
	seedCodexSegment(t, cfg, home, "The demo app fails on an empty config file, "+codexSegmentMarker)

	runUntilCard(t, cfg)

	assertClaudeNotStarted(t, claudeRecord)
	var other int
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls WHERE provider <> 'codex-cli'`, &other)
	if other != 0 {
		t.Errorf("llm_calls rows of another provider = %d, want 0", other)
	}
}

// TestCodexProviderContradictionCheck checks that the contradiction pass with the
// real providers sends the text of the cards to codex and does not start claude.
//
// @created-by T020
// @spec FR-001
func TestCodexProviderContradictionCheck(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "verdict.jsonl")
	claude, claudeRecord := recordFakeClaude(t)
	st := storetest.New(t)
	cards := seedCacheCards(t, st)
	if err := st.SetSetting(t.Context(), "llm.provider", "codex-cli"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps := providerDeps(cfg, claude, os.Getenv(codexCommandEnv), logger)
	r := buildContradictRunner(st, nil, &deps, newFakeExportClock(), nil, logger)

	res, err := r.tick(t.Context(), contradictTickLimit)
	if err != nil {
		t.Fatalf("tick: %v", err)
	}
	if res.Scanned != len(cards) || res.Failed != 0 {
		t.Errorf("tick = %+v, want %d scanned cards and no failure", res, len(cards))
	}
	links, err := st.ListCardLinks(t.Context(), cards[1].ID)
	if err != nil {
		t.Fatalf("list links: %v", err)
	}
	if !slices.ContainsFunc(links, func(l store.CardLink) bool {
		return l.SrcCardID == cards[1].ID && l.DstCardID == cards[0].ID && l.Relation == "supersedes"
	}) {
		t.Errorf("links = %+v, want the supersedes verdict of codex", links)
	}

	stdin, err := os.ReadFile(filepath.Join(record, "stdin.txt"))
	if err != nil {
		t.Fatalf("the codex command was not started: %v", err)
	}
	if !strings.Contains(string(stdin), "Move the cache to Redis") {
		t.Errorf("codex stdin does not hold the card text: %q", stdin)
	}
	assertClaudeNotStarted(t, claudeRecord)
}

// seedCacheCards stores two cards that are candidates for a contradiction: the
// older one first.
//
// @created-by T020
func seedCacheCards(t *testing.T, st *store.Store) []store.Card {
	t.Helper()
	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

	return storetest.SeedCards(t, st, []store.Card{
		{
			Namespace: "personal", Type: "decision", Title: "Keep the cache in memory", Summary: "The cache stays in memory.",
			Keywords: "cache", AtomsJSON: "[]", Importance: 2, OccurredAt: base.Add(-time.Hour),
		},
		{
			Namespace: "personal", Type: "note", Title: "Move the cache to Redis", Summary: "The cache moves to Redis.",
			Keywords: "cache", AtomsJSON: "[]", Importance: 2, OccurredAt: base,
		},
	}, "shop", "shop")
}

// TestCodexProviderDaemonContradictionCheck goes through the daemon path with the
// real providers: the contradiction pass that the daemon wires sends the text of
// the cards to codex and does not start claude.
//
// @created-by T020
// @spec FR-001
func TestCodexProviderDaemonContradictionCheck(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "verdict.jsonl")
	claude, claudeRecord := recordFakeClaude(t)
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	seedCacheCards(t, st)
	if err := st.SetSetting(t.Context(), "llm.provider", "codex-cli"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	hooks := &runHooks{
		tick: 20 * time.Millisecond, contradictClock: fastClock{},
		claudeCommand: claude, codexCommand: os.Getenv(codexCommandEnv),
	}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	wait := perfslack.Scale(30 * time.Second)
	deadline := time.Now().Add(wait)
	for {
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before the contradiction call\nstderr: %s", code, stderr.String())
		default:
		}
		stdin, err := os.ReadFile(filepath.Join(record, "stdin-all.txt"))
		if err == nil && strings.Contains(string(stdin), "Move the cache to Redis") {
			break
		}
		if time.Now().After(deadline) {
			stopDaemon(t, cancel, done, &stderr)
			assertClaudeNotStarted(t, claudeRecord)
			t.Fatalf("codex got no card text within %v\nstderr: %s", wait, stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopDaemon(t, cancel, done, &stderr)

	assertClaudeNotStarted(t, claudeRecord)
}

// TestCodexProviderDailyMoneyLimit goes through the real path with a daily money
// limit below the estimated cost of one codex call: one card is made, then the
// carder pauses and the second segment waits.
//
// @created-by T020
// @spec FR-003
func TestCodexProviderDailyMoneyLimit(t *testing.T) {
	noonZone(t)
	cfg, home, _ := newCodexDaemon(t, "ok.jsonl")
	seedCodexSegment(t, cfg, home,
		"The demo app fails on an empty config file, "+codexSegmentMarker,
		"The demo app ignores the port of the config file.")
	setDailyMoneyLimit(t, cfg, "0.01")

	status, _ := runUntilCarderState(t, cfg, "paused_budget")

	if status.State.Provider != "codex-cli" {
		t.Errorf("provider = %q, want codex-cli", status.State.Provider)
	}
	if status.State.Reason != "daily cost limit reached ($0.01)" {
		t.Errorf("reason = %q, want the daily cost limit", status.State.Reason)
	}
	if status.Queue.Pending != 1 || status.Queue.Failed != 0 {
		t.Errorf("queue = %+v, want one pending segment", status.Queue)
	}
	if cards, ok := readCards(cfg.DataDir); !ok || len(cards) != 1 {
		t.Errorf("cards = %d (read ok = %v), want 1", len(cards), ok)
	}
	var calls int
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls`, &calls)
	if calls != 1 {
		t.Errorf("llm_calls rows = %d, want 1", calls)
	}
}

func setDailyMoneyLimit(t *testing.T, cfg config.Config, usd string) {
	t.Helper()
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	}()
	if err := st.SetSetting(t.Context(), queue.KeyDailyUSD, usd); err != nil {
		t.Fatalf("set %s: %v", queue.KeyDailyUSD, err)
	}
}

// TestDoctorLLMBeforeFirstStartTestsDefaultProvider checks that without a
// database and without the config key `doctor --llm` tests the default
// provider, claude-cli, and creates no database.
//
// @created-by T020
// @modified-by T003
// @spec FR-013
func TestDoctorLLMBeforeFirstStartTestsDefaultProvider(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "ok.jsonl")

	res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

	if res.Status != doctor.StatusFail || !strings.Contains(res.Message, "provider claude-cli is not ready") {
		t.Errorf("result = %v %q, want a claude-cli failure", res.Status, res.Message)
	}
	assertCodexNotStarted(t, record)
	if _, err := os.Stat(config.StorePath(cfg.DataDir)); !os.IsNotExist(err) {
		t.Errorf("doctor created the database (stat error %v)", err)
	}
}

// TestDoctorLLMBeforeFirstStartUsesDefaultModel checks that without a database
// the request names the model that the first daemon start stores.
//
// @created-by T003
func TestDoctorLLMBeforeFirstStartUsesDefaultModel(t *testing.T) {
	cfg := config.Config{DataDir: shortTempDir(t)}
	f := &fakeDoctorProvider{}
	// A broken read also gives haiku, but it logs a warning.
	warnings := captureDefaultLog(t)

	res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv},
		func(config.Config) carder.Provider { return f }, true)

	if res.Status != doctor.StatusOK || f.req.Model != "haiku" {
		t.Errorf("result = %v %q, model = %q, want ok and haiku", res.Status, res.Message, f.req.Model)
	}
	if strings.Contains(warnings.String(), "carder setting") {
		t.Errorf("the settings were not read from a new database:\n%s", warnings.String())
	}
}

// captureDefaultLog sends the default logger to a buffer until the test ends.
//
// @created-by T003
func captureDefaultLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	old, out, flags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(old)
		log.SetOutput(out)
		log.SetFlags(flags)
	})
	buf := &bytes.Buffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))

	return buf
}

// TestDoctorLLMBeforeFirstStartUsesConfigKey checks that without a database
// the config key selects the tested provider.
//
// @created-by T003
func TestDoctorLLMBeforeFirstStartUsesConfigKey(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "ok.jsonl")
	cfg.LLMProvider = "codex-cli"

	res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

	if res.Status != doctor.StatusOK {
		t.Errorf("result = %v %q, want ok", res.Status, res.Message)
	}
	if _, err := os.Stat(filepath.Join(record, "args.json")); err != nil {
		t.Errorf("the codex command was not started: %v", err)
	}
	if _, err := os.Stat(config.StorePath(cfg.DataDir)); !os.IsNotExist(err) {
		t.Errorf("doctor created the database (stat error %v)", err)
	}
}

// TestDoctorLLMPendingConfigKeyWinsOverStoredProvider checks that a config
// value that the next start applies is the tested provider, and that doctor
// writes nothing.
//
// @created-by T003
func TestDoctorLLMPendingConfigKeyWinsOverStoredProvider(t *testing.T) {
	for name, marker := range map[string]string{"no marker": "", "another marker": "anthropic-api"} {
		t.Run(name, func(t *testing.T) {
			cfg, _, record := newCodexDaemon(t, "ok.jsonl")
			cfg.LLMProvider = "codex-cli"
			withStore(t, cfg, func(st *store.Store) {
				if marker == "" {
					return
				}
				if err := st.SetSetting(t.Context(), providerMarkerKey, marker); err != nil {
					t.Fatalf("set marker: %v", err)
				}
			})

			res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

			if res.Status != doctor.StatusOK {
				t.Errorf("result = %v %q, want ok", res.Status, res.Message)
			}
			if _, err := os.Stat(filepath.Join(record, "args.json")); err != nil {
				t.Errorf("the codex command was not started: %v", err)
			}
			assertProviderSettings(t, cfg, "claude-cli", marker)
		})
	}
}

// TestDoctorLLMAppliedConfigKeyKeepsStoredProvider checks that after the
// daemon applied the config value, a later stored choice is the tested one.
//
// @created-by T003
func TestDoctorLLMAppliedConfigKeyKeepsStoredProvider(t *testing.T) {
	cfg, _, record := newCodexDaemon(t, "ok.jsonl")
	cfg.LLMProvider = "codex-cli"
	withStore(t, cfg, func(st *store.Store) {
		if err := st.SetSetting(t.Context(), providerMarkerKey, "codex-cli"); err != nil {
			t.Fatalf("set marker: %v", err)
		}
	})

	res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

	if res.Status != doctor.StatusFail || !strings.Contains(res.Message, "provider claude-cli is not ready") {
		t.Errorf("result = %v %q, want a claude-cli failure", res.Status, res.Message)
	}
	assertCodexNotStarted(t, record)
}

// TestDoctorLLMUnreadableDatabaseTestsNoProvider checks that a database file
// that cannot be read fails the check, and that no provider command starts.
//
// @created-by T003
func TestDoctorLLMUnreadableDatabaseTestsNoProvider(t *testing.T) {
	for _, key := range []string{"", "codex-cli"} {
		t.Run("config key "+key, func(t *testing.T) {
			cfg, _, record := newCodexDaemon(t, "ok.jsonl")
			_, claudeRecord := recordFakeClaude(t)
			cfg.LLMProvider = key
			content := []byte(strings.Repeat("this is not a database ", 100))
			if err := os.WriteFile(config.StorePath(cfg.DataDir), content, 0o600); err != nil {
				t.Fatalf("write database file: %v", err)
			}

			res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

			assertLLMCheckNotRun(t, res, "cannot read the settings database; the llm check did not run",
				errDoctorSettings.Hint)
			assertCodexNotStarted(t, record)
			entries, err := os.ReadDir(claudeRecord)
			if err != nil || len(entries) != 0 {
				t.Errorf("the claude command was started (%d record files, err %v)", len(entries), err)
			}
			got, err := os.ReadFile(config.StorePath(cfg.DataDir))
			if err != nil || !bytes.Equal(got, content) {
				t.Errorf("doctor changed the database file (read error %v)", err)
			}
		})
	}
}

// assertLLMCheckNotRun checks a failure that stopped the check before a
// provider call: the fixed text and hint, without the words of a failed call.
//
// @created-by T003
func assertLLMCheckNotRun(t *testing.T, res doctor.Result, message, hint string) {
	t.Helper()
	if res.Status != doctor.StatusFail || res.Message != message || res.Hint != hint {
		t.Errorf("result = %v %q (hint %q), want fail %q (hint %q)", res.Status, res.Message, res.Hint, message, hint)
	}
	if strings.Contains(res.Hint, "credentials") {
		t.Errorf("hint = %q, want no hint about credentials", res.Hint)
	}
}

// TestDoctorLLMOtherSchemaVersionTestsNoProvider checks that a database of an
// older or a newer schema version fails the check with the next step, that no
// provider command starts and that the file does not change.
//
// @created-by T003
func TestDoctorLLMOtherSchemaVersionTestsNoProvider(t *testing.T) {
	for name, pragma := range map[string]string{
		"older": `PRAGMA user_version = 1`,
		"newer": `PRAGMA user_version = 9999`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _, record := newCodexDaemon(t, "ok.jsonl")
			_, claudeRecord := recordFakeClaude(t)
			cfg.LLMProvider = "codex-cli"
			withStore(t, cfg, func(*store.Store) {})
			db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
			if err != nil {
				t.Fatalf("open database: %v", err)
			}
			_, err = db.ExecContext(t.Context(), pragma)
			if closeErr := db.Close(); err != nil || closeErr != nil {
				t.Fatalf("set user_version: %v, close: %v", err, closeErr)
			}
			content, err := os.ReadFile(config.StorePath(cfg.DataDir))
			if err != nil {
				t.Fatalf("read database: %v", err)
			}

			res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)

			assertLLMCheckNotRun(t, res, "the database has another schema version; the llm check did not run",
				errDoctorSchema.Hint)
			if !strings.Contains(res.Hint, "start the daemon one time with this program") {
				t.Errorf("hint = %q, want the next step", res.Hint)
			}
			assertCodexNotStarted(t, record)
			assertClaudeNotStarted(t, claudeRecord)
			got, err := os.ReadFile(config.StorePath(cfg.DataDir))
			if err != nil || !bytes.Equal(got, content) {
				t.Errorf("doctor changed the database file (read error %v)", err)
			}
		})
	}
}

// assertCodexNotStarted fails when the fake codex command recorded a start.
//
// @created-by T003
func assertCodexNotStarted(t *testing.T, record string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(record, "args.json")); !os.IsNotExist(err) {
		t.Errorf("the codex command was started (stat error %v)", err)
	}
}
