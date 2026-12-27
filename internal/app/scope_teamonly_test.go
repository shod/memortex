package app

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// teamOnlyPurgeMessage is the fixed text of the log record that the purge writes for each deleted
// source (FR-024). The source is a separate attribute, so the message never holds collected text.
const teamOnlyPurgeMessage = "scope purge: personal source deleted"

// teamOnlyStartMessage is the start error of the daemon in team-only mode (FR-023).
const teamOnlyStartMessage = "team-only mode needs a database with team items only; set a new data folder (--data-dir)"

// newTeamOnlyEnv returns a fail-closed env (one team and one personal session with a card each)
// whose scope runner works in team-only mode. The first cycle of the env ran in normal mode, so
// the team scope is stored and the personal data is still there.
func newTeamOnlyEnv(t *testing.T) *failClosedEnv {
	t.Helper()
	e := newFailClosedEnv(t)
	e.runner.teamOnly = true
	return e
}

// cardExists reports whether the card of the session is stored.
func (e *failClosedEnv) cardExists(t *testing.T, session string) bool {
	t.Helper()
	_, err := e.st.GetCard(e.ctx, e.cards[session])
	return err == nil
}

// itemExists reports whether the item of the session is stored.
func (e *failClosedEnv) itemExists(t *testing.T, session string) bool {
	t.Helper()
	_, err := e.st.GetItemByExternalID(e.ctx, e.srcID, session)
	return err == nil
}

// teamOnlyDeletionRows counts the scope_deletions rows of the data folder.
func teamOnlyDeletionRows(t *testing.T, dataDir string) int {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM scope_deletions`).Scan(&n); err != nil {
		t.Fatalf("count scope_deletions: %v", err)
	}
	return n
}

// TestTeamOnlyInvalidAllowlistWritesNoScope checks that in team-only mode a recompute with an
// invalid or a missing allowlist writes no scope and deletes nothing: the team repository keeps
// its team scope, and every item and card stays (FR-025).
//
// @created-by T026
// @spec FR-025
func TestTeamOnlyInvalidAllowlistWritesNoScope(t *testing.T) {
	for _, fixture := range []string{"bad-yaml", "unknown-key", "bad-version", ""} {
		name := fixture
		if name == "" {
			name = "missing"
		}
		t.Run(name, func(t *testing.T) {
			e := newTeamOnlyEnv(t)
			e.setBundle(t, fixture)
			e.logBuf.Reset()
			e.cycle()

			e.assertTeamBack(t)
			for _, session := range []string{"sessteam", "sesspersonal"} {
				if !e.itemExists(t, session) {
					t.Errorf("item of %s was deleted on a broken allowlist (FR-025)", session)
				}
				if !e.cardExists(t, session) {
					t.Errorf("card of %s was deleted on a broken allowlist (FR-025)", session)
				}
			}
			if n := teamOnlyDeletionRows(t, e.dataDir); n != 0 {
				t.Errorf("scope_deletions rows = %d, want 0", n)
			}
		})
	}
}

// TestTeamOnlyValidAllowlistPurgesPersonal checks that in team-only mode one recompute with a
// valid allowlist deletes the personal item and card, keeps the team ones, writes one
// scope_deletions row and logs the deletion with a fixed message (FR-024).
//
// @created-by T026
// @spec FR-024
func TestTeamOnlyValidAllowlistPurgesPersonal(t *testing.T) {
	e := newTeamOnlyEnv(t)
	e.logBuf.Reset()
	e.cycle()

	if e.itemExists(t, "sesspersonal") || e.cardExists(t, "sesspersonal") {
		t.Errorf("the personal item or card is still stored after one team-only recompute")
	}
	if !e.itemExists(t, "sessteam") || !e.cardExists(t, "sessteam") {
		t.Errorf("the team item or card was deleted")
	}
	if n := teamOnlyDeletionRows(t, e.dataDir); n != 1 {
		t.Errorf("scope_deletions rows = %d, want 1", n)
	}
	assertPurgeLog(t, e.logBuf, e.personalRoot)

	// A second recompute finds nothing: no new row, no new log record.
	e.logBuf.Reset()
	e.cycle()
	if n := teamOnlyDeletionRows(t, e.dataDir); n != 1 {
		t.Errorf("scope_deletions rows after the second recompute = %d, want 1", n)
	}
	if strings.Contains(e.logBuf.String(), teamOnlyPurgeMessage) {
		t.Errorf("the second recompute logged a deletion again:\n%s", e.logBuf.String())
	}
}

// TestTeamOnlySourceStopsMatching checks that a team source that stops matching a valid
// allowlist is purged within one recompute (FR-024). The allowlist stays valid but no longer
// lists the repository.
//
// @created-by T026
// @spec FR-024
func TestTeamOnlySourceStopsMatching(t *testing.T) {
	e := newTeamOnlyEnv(t)
	e.cycle() // the personal data goes; the team data stays
	if !e.itemExists(t, "sessteam") || !e.cardExists(t, "sessteam") {
		t.Fatal("the team item or card is missing before the rule is removed")
	}

	e.setBundle(t, "empty-lists") // valid, with no repository and no folder
	e.logBuf.Reset()
	e.cycle()

	if e.itemExists(t, "sessteam") || e.cardExists(t, "sessteam") {
		t.Errorf("the item or card of a source that stopped matching is still stored")
	}
	if n := teamOnlyDeletionRows(t, e.dataDir); n != 2 {
		t.Errorf("scope_deletions rows = %d, want 2 (the personal source, then the former team source)", n)
	}
	assertPurgeLog(t, e.logBuf, e.teamRoot)
}

// assertPurgeLog checks that the log has the fixed purge message and that the raw root path of
// the purged repository is nowhere in the log.
func assertPurgeLog(t *testing.T, buf *bytes.Buffer, rawRoot string) {
	t.Helper()
	logText := buf.String()
	if !strings.Contains(logText, teamOnlyPurgeMessage) {
		t.Errorf("the log has no record with the message %q:\n%s", teamOnlyPurgeMessage, logText)
	}
	if strings.Contains(logText, rawRoot) {
		t.Errorf("the log holds the raw path %q of a purged source:\n%s", rawRoot, logText)
	}
}

// TestTeamOnlyStartRefusesPersonalRows checks that the daemon in team-only mode exits with code 2
// and the fixed message when its database holds a personal row, and starts nothing (FR-023).
//
// @created-by T026
// @spec FR-023
func TestTeamOnlyStartRefusesPersonalRows(t *testing.T) {
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")
	e := newFailClosedEnv(t) // the database holds a personal item, segments and a card
	if err := e.st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	cfg := config.Config{DataDir: e.dataDir, LogLevel: "info", InstanceMode: "team-only"}
	code, stderr := runDaemonUntilExit(t, cfg)
	if code != ExitUsage {
		t.Errorf("exit code = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, teamOnlyStartMessage) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, teamOnlyStartMessage)
	}
}

// runDaemonUntilExit runs the daemon and returns its exit code and stderr. A daemon that gets
// ready is stopped and reported as exit code -1, so a missing start check fails fast.
func runDaemonUntilExit(t *testing.T, cfg config.Config) (code int, stderrText string) {
	t.Helper()
	ready := make(chan struct{}, 1)
	hooks := &runHooks{afterReady: func(*slog.Logger) { ready <- struct{}{} }}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, cfg, &stderr, hooks) }()

	select {
	case code = <-done:
	case <-ready:
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop within 10s")
		}
		code = -1
	case <-time.After(15 * time.Second):
		cancel()
		t.Fatal("daemon neither exited nor got ready within 15s")
	}
	return code, stderr.String()
}
