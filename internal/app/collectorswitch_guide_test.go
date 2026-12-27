package app

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
)

// The tests of this file prove statements of the collector switches in section 11 of
// docs/setup.md and in quickstart.md of feature 042 that no other test proves.

// TestGuideBadCollectorValueStopsTheStart runs "memortex run" with a value that is not true or
// false: the command ends with the config error, which names the file, the line, the column and
// the key and shows no value, and the daemon creates no store.
//
// @created-by T028
// @spec FR-010
func TestGuideBadCollectorValueStopsTheStart(t *testing.T) {
	e := newSwitchEnv(t)
	const value = "maybe-later"
	// api_port = 0: if the start does not stop, the daemon opens no port.
	body := "api_port = 0\n[collectors]\ncodex = \"" + value + "\"\n"
	if err := os.WriteFile(e.base.ConfigPath, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	dataDir := e.base.DataDir + "-bad" // a folder that does not exist yet

	var out, errOut bytes.Buffer
	// If the start does not stop, the daemon must not find the real claude program.
	missing := filepath.Join(t.TempDir(), "no-claude")
	getenv := func(key string) string {
		if key == claudeCommandEnv {
			return missing
		}
		return ""
	}
	done := make(chan int, 1)
	go func() {
		done <- Main([]string{"run", "--config", e.base.ConfigPath, "--data-dir", dataDir},
			&out, &errOut, getenv)
	}()
	select {
	case code := <-done:
		if code != ExitConfig {
			t.Errorf("exit code = %d, want %d\nstderr: %s", code, ExitConfig, errOut.String())
		}
	case <-time.After(perfslack.Scale(10 * time.Second)):
		t.Fatal("the daemon started with a bad collector value")
	}
	for _, part := range []string{e.base.ConfigPath + ":3:1", "collectors.codex: must be true or false"} {
		if !strings.Contains(errOut.String(), part) {
			t.Errorf("stderr lacks %q:\n%s", part, errOut.String())
		}
	}
	if strings.Contains(out.String()+errOut.String(), value) {
		t.Errorf("the output holds the bad value:\n%s%s", out.String(), errOut.String())
	}
	if _, err := os.Stat(config.StorePath(dataDir)); !os.IsNotExist(err) {
		t.Errorf("store stat error = %v, want not exist", err)
	}
}

// TestGuideSwitchesAreReadOnlyAtStart changes the config file while the daemon runs: the daemon
// keeps the collector on in GET /sources, GET /status, POST /sync and in its collection, while
// "memortex status", which reads the file, already shows it as off.
//
// @created-by T028
// @spec FR-001, FR-009
func TestGuideSwitchesAreReadOnlyAtStart(t *testing.T) {
	e := newSwitchEnv(t)
	ctx := t.Context()
	e.writeConfig(t, "", true)
	r := e.start(t, &us1Recorder{})
	r.syncUntil(t, "the sync of both agent sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})

	// The file changes, the daemon is not restarted. The other lines, the port included, stay.
	body, err := os.ReadFile(e.cfg.ConfigPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	body = append(body, "\n[collectors]\ncodex = false\n"...)
	if err := os.WriteFile(e.cfg.ConfigPath, body, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	// The daemon still collects Codex.
	us1AddCodexSession(t, e)
	r.syncUntil(t, "the sync of the added Codex session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, codexKind, us1AddedCodexSession)
	})
	client := us1Client(t, e)
	answer, err := client.Sync(ctx, codexName)
	if err != nil {
		t.Fatalf("sync of the codex source: %v", err)
	}
	if len(answer.Off) != 0 || !slices.Contains(slices.Concat(answer.Started, answer.Busy), codexName) {
		t.Errorf("sync answer before the restart = %+v, want %s started or busy and no off source", answer, codexName)
	}
	list, err := client.Sources(ctx)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if len(list.CollectorsOff) != 0 {
		t.Errorf("GET /sources collectors_off before the restart = %+v, want none", list.CollectorsOff)
	}
	for _, s := range list.Sources {
		if s.DisabledByConfig {
			t.Errorf("GET /sources marks a source before the restart: %+v", s)
		}
	}
	status, err := client.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(status.CollectorsOff) != 0 {
		t.Errorf("GET /status collectors_off before the restart = %+v, want none", status.CollectorsOff)
	}

	// The status command reads the config file.
	text := us3Status(t, e, ExitOK)
	if line := guideSourceLine(text, codexKind); !strings.Contains(line, "disabled (config)") {
		t.Errorf("status line of codex = %q, want disabled (config):\n%s", line, text)
	}
	us2Stop(t, r, "the run")
}

// TestGuideQuickstartManualCheck is the manual check of quickstart.md: a daemon with
// api_port = 0 and claude_code = false on a data folder with no source. "memortex status" of the
// running daemon shows claude_code as off with no source, and the log names Claude Code only in
// the record of the off collectors.
//
// @created-by T028
// @spec FR-002, FR-007, FR-009
func TestGuideQuickstartManualCheck(t *testing.T) {
	e := newSwitchEnv(t)
	e.writeConfig(t, "claude_code = false", false)
	r := e.start(t, &us1Recorder{})
	// The Codex session proves that the daemon did real passes.
	r.syncUntil(t, "the sync of the Codex session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})

	text := us3Status(t, e, ExitOK)
	const want = "  -                    claude_code  disabled (config) no source yet\n"
	if !strings.Contains(text, want) {
		t.Errorf("status lacks the line %q:\n%s", want, text)
	}
	us2Stop(t, r, "the run")

	if got := switchKindCounts(t, e.cfg.DataDir, claudeCodeKind); got != (switchCounts{}) {
		t.Errorf("claude_code rows = %+v, want no source, item, segment or sync run", got)
	}
	var named []string
	for _, rec := range switchLogRecords(t, e.cfg.DataDir) {
		for key, value := range rec {
			if s, ok := value.(string); ok && strings.Contains(s, claudeCodeKind) {
				msg, _ := rec["msg"].(string)
				named = append(named, msg+" ["+key+"]")
			}
		}
	}
	if want := []string{switchOffMsg + " [kinds]"}; !slices.Equal(named, want) {
		t.Errorf("log records that name %s = %q, want %q", claudeCodeKind, named, want)
	}
}

// TestGuideOffCodexStillMakesClaudeCodeCards is the second scenario check of quickstart.md: with
// Codex off and waiting segments of both agents, the Claude Code segments become cards, and
// Codex gets no card and no provider call.
//
// @created-by T028
// @spec FR-004, SC-002
func TestGuideOffCodexStillMakesClaudeCodeCards(t *testing.T) {
	e := newSwitchEnv(t)
	us2Collect(t, e, "", "the sync of both agent sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	waiting := us2SegmentIDs(t, e.cfg.DataDir, codexKind, "pending")
	if len(waiting) == 0 {
		t.Fatal("codex has no waiting segment")
	}

	e.writeConfig(t, "codex = false", false)
	provider := newUS2Carder(t)
	r := e.start(t, provider)
	r.syncUntil(t, "the cards of the waiting Claude Code segments", func() bool {
		return us1ItemDone(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession)
	})
	us2Stop(t, r, "the run with codex off")

	if n := guideCardCount(t, e.cfg.DataDir, claudeCodeKind); n == 0 {
		t.Error("no Claude Code card was made while codex is off")
	}
	if n := guideCardCount(t, e.cfg.DataDir, codexKind); n != 0 {
		t.Errorf("codex cards = %d, want 0", n)
	}
	if n := provider.calls(us1CodexText); n != 0 {
		t.Errorf("provider calls for codex segments = %d, want 0", n)
	}
	if got := us2SegmentIDs(t, e.cfg.DataDir, codexKind, "pending"); !slices.Equal(got, waiting) {
		t.Errorf("waiting codex segments = %v, want %v", got, waiting)
	}
}

// guideSourceLine returns the first line of the status text that has the kind as its second
// field, "" when there is none.
//
// @created-by T028
func guideSourceLine(text, kind string) string {
	for line := range strings.Lines(text) {
		if f := strings.Fields(line); len(f) > 1 && f[1] == kind {
			return line
		}
	}
	return ""
}

// guideCardCount returns the number of stored cards of the sources of the kind.
//
// @created-by T028
func guideCardCount(t *testing.T, dataDir, kind string) int {
	t.Helper()
	var n int
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		return db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM cards c JOIN items i ON i.id = c.item_id
			JOIN sources s ON s.id = i.source_id WHERE s.kind = ?`, kind).Scan(&n)
	})
	return n
}
