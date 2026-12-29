package app

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// seedConfigKeySegment writes one closed Claude Code session below home, with
// enough turns and text for a card under the default limits, and collects it
// into one pending segment, so the first carder pass of the daemon finds it. It
// writes no setting: the database keeps the provider of the first migration.
//
// @created-by T002
func seedConfigKeySegment(t *testing.T, cfg config.Config, home string) {
	t.Helper()
	root := filepath.Join(home, ".claude", "projects")
	folder := filepath.Join(root, "C--Projects-demo")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const name = "sess-config-key"
	var session strings.Builder
	parent := "null"
	for i, turn := range []struct{ kind, message string }{
		{"user", `{"role":"user","content":` + jsonString("The demo app fails on an empty config file. "+strings.Repeat("Read the parser and fix the default values. ", 10)) + `}`},
		{"assistant", `{"role":"assistant","type":"message","id":"` + name + `-m1","content":[{"type":"text","text":"The config parser now returns the default settings."}]}`},
		{"user", `{"role":"user","content":` + jsonString("Add a test for the empty file. "+strings.Repeat("Check each default value in the test. ", 10)) + `}`},
		{"assistant", `{"role":"assistant","type":"message","id":"` + name + `-m2","content":[{"type":"text","text":"The test covers the empty config file."}]}`},
	} {
		uuid := name + "-u" + string(rune('1'+i))
		session.WriteString(`{"cwd":"C:\\Projects\\demo","isSidechain":false,"sessionId":"` + name + `","userType":"external",` +
			`"type":"` + turn.kind + `","uuid":"` + uuid + `","parentUuid":` + parent +
			`,"timestamp":"2026-11-05T10:00:0` + string(rune('0'+i)) + `.000Z","message":` + turn.message + "}\n")
		parent = `"` + uuid + `"`
	}
	if err := os.WriteFile(filepath.Join(folder, name+".jsonl"), []byte(session.String()), 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}

	withStore(t, cfg, func(st *store.Store) {
		srcJSON := `{"roots":[` + jsonString(root) + `]}`
		id, err := st.UpsertSource(t.Context(), store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
		if err != nil {
			t.Fatalf("upsert source: %v", err)
		}
		job, err := claudeCodeFactory(st, cfg, slog.New(slog.DiscardHandler))(store.Source{ID: id, Kind: "claude_code", ConfigJSON: srcJSON})
		if err != nil {
			t.Fatalf("factory: %v", err)
		}
		if _, err := job.Run(t.Context(), scheduler.TriggerManual); err != nil {
			t.Fatalf("first sync: %v", err)
		}
	})
}

// startAndStopDaemon runs the run command until the daemon logs "ready" and
// then stops it.
//
// @created-by T002
func startAndStopDaemon(t *testing.T, cfg config.Config) {
	t.Helper()
	// The run command sets the process-wide memory limit; put the old one back.
	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })

	readyCount := func() int {
		raw, err := os.ReadFile(config.LogPath(cfg.DataDir))
		if err != nil {
			return 0
		}
		return strings.Count(string(raw), `"msg":"ready"`)
	}
	before := readyCount()

	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runCommand(runCtx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)
	}()

	wait := perfslack.Scale(30 * time.Second)
	deadline := time.Now().Add(wait)
	for readyCount() == before {
		select {
		case code := <-done:
			t.Fatalf("daemon ended with %d before ready\nstderr: %s", code, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			stopDaemon(t, cancel, done, &stderr)
			t.Fatalf("daemon not ready within %v\nstderr: %s", wait, stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopDaemon(t, cancel, done, &stderr)
}

// withStore runs fn on a read-write store of the stopped daemon.
//
// @created-by T002
func withStore(t *testing.T, cfg config.Config, fn func(st *store.Store)) {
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
	fn(st)
}

// assertProviderSettings checks the provider setting and the marker; an empty
// marker means that the marker must not exist.
//
// @created-by T002
func assertProviderSettings(t *testing.T, cfg config.Config, provider, marker string) {
	t.Helper()
	withStore(t, cfg, func(st *store.Store) {
		got, _, err := st.GetSetting(t.Context(), providerSettingKey)
		if err != nil {
			t.Fatalf("get provider: %v", err)
		}
		if got != provider {
			t.Errorf("%s = %q, want %q", providerSettingKey, got, provider)
		}
		got, found, err := st.GetSetting(t.Context(), providerMarkerKey)
		if err != nil {
			t.Fatalf("get marker: %v", err)
		}
		if got != marker || found != (marker != "") {
			t.Errorf("%s = %q (found %v), want %q", providerMarkerKey, got, found, marker)
		}
	})
}

// TestLLMProviderConfigFirstCardUsesConfigKey goes through the real path (run
// command, carder, store, status): only the config key selects codex-cli, and
// the first card already uses it.
//
// @created-by T002
func TestLLMProviderConfigFirstCardUsesConfigKey(t *testing.T) {
	cfg, home, record := newCodexDaemon(t, "ok.jsonl")
	// A claude command that works: a wrong order of the start would use it.
	_, claudeRecord := recordFakeClaude(t)
	cfg.LLMProvider = "codex-cli"
	seedConfigKeySegment(t, cfg, home)

	runUntilCard(t, cfg)

	assertClaudeNotStarted(t, claudeRecord)

	if _, err := os.Stat(filepath.Join(record, "args.json")); err != nil {
		t.Errorf("the codex command was not started: %v", err)
	}
	var calls, other int
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls WHERE provider = 'codex-cli'`, &calls)
	queryCodexRow(t, cfg, `SELECT COUNT(*) FROM llm_calls WHERE provider <> 'codex-cli'`, &other)
	if calls == 0 || other != 0 {
		t.Errorf("llm_calls rows: codex-cli = %d, other = %d, want at least 1 and 0", calls, other)
	}

	var out, errOut bytes.Buffer
	env := cmdEnv{Config: cfg, Stdout: &out, Stderr: &errOut, Getenv: os.Getenv, Autostart: &recordingAutostart{}}
	if code := statusCommand(t.Context(), env, nil); code != ExitNotRunning {
		t.Fatalf("status exit code = %d, want %d; stderr: %s", code, ExitNotRunning, errOut.String())
	}
	var provider string
	for line := range strings.SplitSeq(out.String(), "\n") {
		if key, value, found := strings.Cut(line, ":"); found && key == "provider" {
			provider = strings.TrimSpace(value)
		}
	}
	if provider != "codex-cli / codex-default" {
		t.Errorf("status line provider = %q, want codex-cli / codex-default\n%s", provider, out.String())
	}
	assertProviderSettings(t, cfg, "codex-cli", "codex-cli")
}

// TestLLMProviderConfigKeepsLaterChoiceUntilKeyChanges checks the marker rule
// over restarts: a later stored choice stays, a new config value is applied.
//
// @created-by T002
func TestLLMProviderConfigKeepsLaterChoiceUntilKeyChanges(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
	cfg.LLMProvider = "codex-cli"

	startAndStopDaemon(t, cfg)
	assertProviderSettings(t, cfg, "codex-cli", "codex-cli")

	withStore(t, cfg, func(st *store.Store) {
		if err := st.SetSetting(t.Context(), providerSettingKey, "anthropic-api"); err != nil {
			t.Fatalf("set provider: %v", err)
		}
	})
	startAndStopDaemon(t, cfg)
	assertProviderSettings(t, cfg, "anthropic-api", "codex-cli")

	cfg.LLMProvider = "claude-cli"
	startAndStopDaemon(t, cfg)
	assertProviderSettings(t, cfg, "claude-cli", "claude-cli")
}

// TestLLMProviderConfigWithoutKeyWritesNothing checks that without the config
// key the seeded provider stays and no marker appears.
//
// @created-by T002
func TestLLMProviderConfigWithoutKeyWritesNothing(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")

	startAndStopDaemon(t, cfg)

	assertProviderSettings(t, cfg, "claude-cli", "")

	// An old marker is cleared; the provider stays.
	withStore(t, cfg, func(st *store.Store) {
		if err := st.SetSettings(t.Context(), map[string]string{
			providerSettingKey: "anthropic-api", providerMarkerKey: "codex-cli",
		}); err != nil {
			t.Fatalf("set settings: %v", err)
		}
	})
	startAndStopDaemon(t, cfg)
	withStore(t, cfg, func(st *store.Store) {
		for key, want := range map[string]string{providerSettingKey: "anthropic-api", providerMarkerKey: ""} {
			got, _, err := st.GetSetting(t.Context(), key)
			if err != nil || got != want {
				t.Errorf("%s = %q (err %v), want %q", key, got, err, want)
			}
		}
	})
}

// TestLLMProviderConfigWriteErrorStopsStart checks that the daemon does not run
// with another provider than the config names when the write fails.
//
// @created-by T002
func TestLLMProviderConfigWriteErrorStopsStart(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
	cfg.LLMProvider = "codex-cli"
	withStore(t, cfg, func(*store.Store) {})
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	_, err = db.ExecContext(t.Context(), `CREATE TRIGGER block_marker BEFORE INSERT ON settings
		WHEN NEW.key = 'llm.provider_from_config' BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
	if closeErr := db.Close(); err != nil || closeErr != nil {
		t.Fatalf("create trigger: %v, close: %v", err, closeErr)
	}

	limit := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(limit) })
	// A daemon that ignores the error keeps running until this deadline.
	ctx, cancel := context.WithTimeout(t.Context(), perfslack.Scale(30*time.Second))
	defer cancel()
	var stderr bytes.Buffer

	code := runCommand(ctx, cmdEnv{Config: cfg, Stderr: &stderr, Getenv: os.Getenv}, nil)

	if code != ExitFailure || !strings.Contains(stderr.String(), "[llm] provider") {
		t.Errorf("exit code = %d, stderr = %q, want a failure that names [llm] provider", code, stderr.String())
	}
	// The transaction rolls back both keys.
	assertProviderSettings(t, cfg, "claude-cli", "")
}

// TestLLMProviderConfigAppliedBeforeConsumersStart reads the provider at two
// start-up steps before an LLM consumer runs: the start hook of a module and the
// step before the runners start.
//
// @created-by T002
func TestLLMProviderConfigAppliedBeforeConsumersStart(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
	cfg.LLMProvider = "codex-cli"
	seen := make(chan string, 2)
	readProvider := func() {
		st, err := store.Open(context.Background(), config.StorePath(cfg.DataDir), store.ReadOnly)
		if err != nil {
			seen <- "open failed: " + err.Error()
			return
		}
		defer func() { _ = st.Close() }()
		got, _, err := st.GetSetting(context.Background(), providerSettingKey)
		if err != nil {
			got = "read failed: " + err.Error()
		}
		seen <- got
	}
	host := moduleHost(t, testModule{name: "probe", reg: func(r *ext.Registry) error {
		r.OnStart(func(context.Context, ext.Daemon) error {
			readProvider()
			return nil
		})
		return nil
	}})
	var stderr bytes.Buffer

	code := runModuleDaemon(t, cfg, host, &stderr, &runHooks{beforeStart: readProvider})

	if code != -1 {
		t.Fatalf("daemon ended with %d\nstderr: %s", code, stderr.String())
	}
	for _, step := range []string{"module start hook", "before the runners start"} {
		select {
		case got := <-seen:
			if got != "codex-cli" {
				t.Errorf("%s: %s = %q, want codex-cli", step, providerSettingKey, got)
			}
		default:
			t.Fatalf("%s did not run", step)
		}
	}
}

// TestLLMProviderConfigRemovedKeyIsAppliedAgain checks that a start without the
// key clears the marker and keeps the provider, so the same key that the user
// adds again is applied again.
//
// @created-by T002
func TestLLMProviderConfigRemovedKeyIsAppliedAgain(t *testing.T) {
	cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
	cfg.LLMProvider = "codex-cli"
	startAndStopDaemon(t, cfg)
	assertProviderSettings(t, cfg, "codex-cli", "codex-cli")

	cfg.LLMProvider = ""
	startAndStopDaemon(t, cfg)
	withStore(t, cfg, func(st *store.Store) {
		for key, want := range map[string]string{providerSettingKey: "codex-cli", providerMarkerKey: ""} {
			got, _, err := st.GetSetting(t.Context(), key)
			if err != nil || got != want {
				t.Errorf("without the key: %s = %q (err %v), want %q", key, got, err, want)
			}
		}
		if err := st.SetSetting(t.Context(), providerSettingKey, "anthropic-api"); err != nil {
			t.Fatalf("set provider: %v", err)
		}
	})

	cfg.LLMProvider = "codex-cli"
	startAndStopDaemon(t, cfg)

	assertProviderSettings(t, cfg, "codex-cli", "codex-cli")
}

// TestLLMProviderConfigReplacesBadStoredProvider checks that with an applied
// config key a missing or not allowed stored provider gets the config value.
//
// @created-by T002
func TestLLMProviderConfigReplacesBadStoredProvider(t *testing.T) {
	for name, query := range map[string]string{
		"missing":     `DELETE FROM settings WHERE key = 'llm.provider'`,
		"not allowed": `UPDATE settings SET value = 'openai' WHERE key = 'llm.provider'`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _, _ := newCodexDaemon(t, "ok.jsonl")
			cfg.LLMProvider = "codex-cli"
			startAndStopDaemon(t, cfg)
			db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
			if err != nil {
				t.Fatalf("open database: %v", err)
			}
			_, err = db.ExecContext(t.Context(), query)
			if closeErr := db.Close(); err != nil || closeErr != nil {
				t.Fatalf("change the provider row: %v, close: %v", err, closeErr)
			}

			// Doctor tests the provider of the next start and writes nothing.
			res := runLLMCheck(t, cmdEnv{Config: cfg, Getenv: os.Getenv}, nil, true)
			if res.Status != doctor.StatusOK {
				t.Errorf("result = %v %q, want ok", res.Status, res.Message)
			}
			startAndStopDaemon(t, cfg)

			assertProviderSettings(t, cfg, "codex-cli", "codex-cli")
		})
	}
}

// TestLLMProviderConfigAcceptsEachSettingValue fails when the setting
// llm.provider gets a value that the config key does not accept.
//
// @created-by T001
func TestLLMProviderConfigAcceptsEachSettingValue(t *testing.T) {
	var values []string
	for _, spec := range api.SettingSpecs() {
		if spec.Key == providerSettingKey {
			values = spec.Values
		}
	}
	if len(values) == 0 {
		t.Fatalf("the settings registry has no values for %s", providerSettingKey)
	}
	for _, v := range values {
		path := filepath.Join(shortTempDir(t), "config.toml")
		if err := os.WriteFile(path, []byte("[llm]\nprovider = '"+v+"'\n"), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		file, err := config.Load(path)
		if err != nil || file.LLMProvider != v {
			t.Errorf("config value %q: got %q, error %v", v, file.LLMProvider, err)
		}
	}
}
