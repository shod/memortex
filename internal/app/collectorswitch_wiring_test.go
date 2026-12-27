package app

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/collector/codex"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
)

// switchProblemMsg and switchOffMsg are the log messages of the collector switches.
const (
	switchProblemMsg = "collectors config problem; the unknown key is ignored"
	switchOffMsg     = "agent collectors off in the config"
)

// TestRunCreatesNoDefaultSourceForOffKind goes through config file and daemon on a fresh
// database: the daemon creates the default source row only for a kind that is on. It fails when
// run.go calls ensureClaudeCodeSource or ensureCodexSource without a look at the switch.
//
// @created-by T010
// @spec FR-007
func TestRunCreatesNoDefaultSourceForOffKind(t *testing.T) {
	for _, tc := range []struct {
		name       string
		collectors string
		want       []string
	}{
		{"claude_code off", "claude_code = false", []string{codexKind}},
		{"codex off", "codex = false", []string{claudeCodeKind}},
		{"both off", "claude_code = false\ncodex = false", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSwitchEnv(t)
			e.writeConfig(t, tc.collectors, false)
			r := e.start(t, answerProvider{text: "{}"})
			if code := r.stop(t); code != ExitOK {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
			}

			rows := switchSourceRows(t, e.cfg.DataDir)
			var got []string
			for _, kind := range []string{claudeCodeKind, codexKind} { // other kinds have their own rows
				if _, ok := rows[kind]; ok {
					got = append(got, kind)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("source kinds = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRunStartsNoRunForExistingSourceOfOffKind goes through config file and daemon with
// enabled source rows of both kinds already in the database: only the kind that is on gets
// sync runs and items. It fails when run.go does not pass scheduler.WithOffKinds.
//
// @created-by T010
// @spec FR-002
// @spec FR-012
func TestRunStartsNoRunForExistingSourceOfOffKind(t *testing.T) {
	for _, tc := range []struct {
		name, collectors, offKind, offSession, onKind, onSession string
	}{
		{"claude_code off", "claude_code = false", claudeCodeKind, switchClaudeSession, codexKind, codexWiringSession},
		{"codex off", "codex = false", codexKind, codexWiringSession, claudeCodeKind, switchClaudeSession},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSwitchEnv(t)
			seedSwitchSources(t, e.base.DataDir,
				store.Source{Kind: claudeCodeKind, Name: claudeCodeName, Enabled: true, ConfigJSON: claudecode.DefaultConfigJSON(runtime.GOOS)},
				store.Source{Kind: codexKind, Name: codexName, Enabled: true, ConfigJSON: codex.DefaultConfigJSON},
			)
			e.writeConfig(t, tc.collectors, false)
			r := e.start(t, answerProvider{text: "{}"})
			r.syncUntil(t, "the sync of the kind that is on", func() bool {
				return switchItemExists(t, e.cfg.DataDir, tc.onKind, tc.onSession)
			})
			if code := r.stop(t); code != ExitOK {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
			}

			rows := switchSourceRows(t, e.cfg.DataDir)
			runs := switchLastRuns(t, e.cfg.DataDir)
			if _, ok := runs[rows[tc.onKind].ID]; !ok {
				t.Errorf("the %s source has no sync run", tc.onKind)
			}
			if run, ok := runs[rows[tc.offKind].ID]; ok {
				t.Errorf("the off %s source has a sync run: %+v", tc.offKind, run)
			}
			if switchItemExists(t, e.cfg.DataDir, tc.offKind, tc.offSession) {
				t.Errorf("the off %s source stored its session", tc.offKind)
			}
			if !rows[tc.offKind].Enabled {
				t.Errorf("the switch changed the enabled flag of the %s source", tc.offKind)
			}
		})
	}
}

// TestStartWatchersSkipsOffKinds checks that startClaudeCodeWatchers starts no watcher and
// builds no collector for a source of an off kind. The scheduler would also drop the trigger
// of such a watcher, so only this test sees a missing skip.
//
// @created-by T010
// @spec FR-002
func TestStartWatchersSkipsOffKinds(t *testing.T) {
	for _, tc := range []struct {
		name string
		off  config.Collectors
		kind string
	}{
		{"claude_code off", config.Collectors{ClaudeCodeOff: true}, claudeCodeKind},
		{"codex off", config.Collectors{CodexOff: true}, codexKind},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, cfg := openCollectorsStore(t)
			cfg.Collectors = tc.off
			ctx := t.Context()
			roots := map[string]string{}
			ids := map[string]int64{}
			for _, kind := range []string{claudeCodeKind, codexKind} {
				roots[kind] = filepath.Join(t.TempDir(), kind)
				if err := os.MkdirAll(roots[kind], 0o700); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				id, err := st.UpsertSource(ctx, store.Source{
					Kind: kind, Name: kind, Enabled: true,
					ConfigJSON: `{"roots":[` + jsonString(roots[kind]) + `]}`,
				})
				if err != nil {
					t.Fatalf("upsert: %v", err)
				}
				ids[kind] = id
			}
			reg := scheduler.NewRegistry()
			set := registerCollectors(reg, st, cfg, slog.New(slog.DiscardHandler))
			watched := make(chan string, 16)
			stop := startClaudeCodeWatchers(ctx, st, scheduler.New(st, reg), set, slog.New(slog.DiscardHandler),
				claudecode.WithWatchHook(func(dir string) { watched <- dir }))

			select {
			case <-watched:
			case <-time.After(perfslack.Scale(10 * time.Second)):
				t.Error("the kind that is on has no watcher")
			}
			stop() // waits until every watcher returned
			close(watched)
			for dir := range watched {
				if strings.Contains(dir, tc.kind) {
					t.Errorf("a folder of the off kind is watched")
				}
			}

			set.mu.Lock()
			_, ccBuilt := set.byID[ids[claudeCodeKind]]
			set.mu.Unlock()
			set.codex.mu.Lock()
			_, codexBuilt := set.codex.byID[ids[codexKind]]
			set.codex.mu.Unlock()
			if want := tc.kind != claudeCodeKind; ccBuilt != want {
				t.Errorf("claude_code collector built = %v, want %v", ccBuilt, want)
			}
			if want := tc.kind != codexKind; codexBuilt != want {
				t.Errorf("codex collector built = %v, want %v", codexBuilt, want)
			}
		})
	}
}

// TestRunLogsCollectorSwitches goes through config file, daemon and log file: one warning for
// each unknown key and one info record with the off kinds.
//
// @created-by T010
// @spec FR-010
func TestRunLogsCollectorSwitches(t *testing.T) {
	e := newSwitchEnv(t)
	e.writeConfig(t, "codex = false\ncursor = false\ngemini = false\naider = true", false)
	r := e.start(t, answerProvider{text: "{}"})
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
	records := switchLogRecords(t, e.cfg.DataDir)

	warnings := recordsWithMsg(records, switchProblemMsg)
	if len(warnings) != 2 {
		t.Fatalf("collector warnings = %d, want 2: %v", len(warnings), warnings)
	}
	for i, name := range []string{"aider", "gemini"} {
		problem, _ := warnings[i]["problem"].(string)
		if warnings[i]["level"] != "WARN" {
			t.Errorf("level = %v, want WARN", warnings[i]["level"])
		}
		if !strings.Contains(problem, "collectors."+name+": unknown key") || !strings.Contains(problem, "config.toml:") {
			t.Errorf("problem = %q, want the key %q and the file position", problem, name)
		}
	}

	infos := recordsWithMsg(records, switchOffMsg)
	if len(infos) != 1 {
		t.Fatalf("off records = %d, want 1: %v", len(infos), infos)
	}
	if infos[0]["level"] != "INFO" || infos[0]["kinds"] != "codex, cursor" {
		t.Errorf("off record = %v, want INFO with kinds %q", infos[0], "codex, cursor")
	}
}

// TestRunLogsNothingWithoutSwitches checks that a start with no [collectors] table writes no
// collector record.
//
// @created-by T010
// @spec FR-010
func TestRunLogsNothingWithoutSwitches(t *testing.T) {
	e := newSwitchEnv(t)
	e.writeConfig(t, "", false)
	r := e.start(t, answerProvider{text: "{}"})
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
	records := switchLogRecords(t, e.cfg.DataDir)
	for _, msg := range []string{switchProblemMsg, switchOffMsg} {
		if got := recordsWithMsg(records, msg); len(got) != 0 {
			t.Errorf("records %q = %v, want none", msg, got)
		}
	}
}

// TestRunMasksUnknownCollectorKey goes through config file, daemon and log file with unknown
// keys that look like a pasted secret, that are very long or that hold a control character. It
// fails when the log holds the raw name.
//
// @created-by T010
// @spec FR-010
func TestRunMasksUnknownCollectorKey(t *testing.T) {
	// Built at run time, so the repository holds no text that looks like a credential.
	token := "ghp_" + strings.Repeat("a1B2c3D4e", 4)
	random := "Zx9Qm2Lp7Rt4" + "Vw8Yb3Nc6Hd1" + "Fg5Js0Ka7q"
	long := strings.Repeat("k", 300)

	e := newSwitchEnv(t)
	e.writeConfig(t, token+" = true\n"+random+" = true\n"+long+" = true\n"+`"bad\u001bkey" = true`, false)
	if len(e.cfg.CollectorProblems) != 4 {
		t.Fatalf("CollectorProblems = %d, want 4", len(e.cfg.CollectorProblems))
	}
	r := e.start(t, answerProvider{text: "{}"})
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}

	raw, err := os.ReadFile(config.LogPath(e.cfg.DataDir))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	for what, text := range map[string]string{
		"token": token, "random text": random, "long name": strings.Repeat("k", collectorKeyMax+1),
	} {
		if bytes.Contains(raw, []byte(text)) || strings.Contains(r.stderr.String(), text) {
			t.Errorf("the output holds the raw %s", what)
		}
	}
	warnings := recordsWithMsg(switchLogRecords(t, e.cfg.DataDir), switchProblemMsg)
	if len(warnings) != 4 {
		t.Fatalf("collector warnings = %d, want 4", len(warnings))
	}
	for _, w := range warnings {
		problem, _ := w["problem"].(string)
		if strings.ContainsFunc(problem, unicode.IsControl) {
			t.Errorf("problem holds a control character: %q", problem)
		}
		if !strings.Contains(problem, "unknown key") {
			t.Errorf("problem = %q, want the fixed reason", problem)
		}
	}
}

// TestCollectorProblemTextFailsClosed checks that a problem with a message of another form
// gives a fixed text, so no unchecked user text reaches the log.
//
// @created-by T010
// @spec FR-010
func TestCollectorProblemTextFailsClosed(t *testing.T) {
	got := collectorProblemText(&config.Error{Path: "config.toml", Line: 2, Column: 1, Msg: "other text raw-user-text"})
	if want := "config error: config.toml:2:1: collectors: unknown key"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

// switchLogRecords reads the daemon log file as JSON records.
//
// @created-by T010
func switchLogRecords(t *testing.T, dataDir string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(config.LogPath(dataDir))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	var out []map[string]any
	for line := range strings.Lines(string(data)) {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line is not JSON: %v", err)
		}
		out = append(out, m)
	}
	return out
}

// recordsWithMsg returns the records with the message msg, in log order.
//
// @created-by T010
func recordsWithMsg(records []map[string]any, msg string) []map[string]any {
	var out []map[string]any
	for _, r := range records {
		if r["msg"] == msg {
			out = append(out, r)
		}
	}
	return out
}
