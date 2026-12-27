package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// Texts of the problems that the test stores for the Codex source before Codex goes off. No
// view may show them while the collector is off.
const (
	us3WarningText = "us3 old format warning"
	us3RunError    = "us3 root is missing"
)

// Queries of the full stored rows of the Codex source that a daemon pass could change.
const (
	us3WarningQuery = `SELECT json_array(w.id, w.source_id, w.kind, w.message, w.raised_at)
		FROM source_warnings w JOIN sources s ON s.id = w.source_id WHERE s.kind = 'codex' ORDER BY w.id`
	us3RunQuery = `SELECT json_array(r.id, r.source_id, r."trigger", r.started_at, r.finished_at, r.status,
		r.items_seen, r.items_new, r.items_updated, r.cards_created, r.error)
		FROM sync_runs r JOIN sources s ON s.id = r.source_id WHERE s.kind = 'codex' ORDER BY r.id`
	us3FileQuery = `SELECT json_array(f.id, f.path, f.size_bytes, f.mtime, f.byte_offset, f.state)
		FROM source_files f JOIN sources s ON s.id = f.source_id WHERE s.kind = 'codex' ORDER BY f.id`
)

// us3Problem is what the test stored for the Codex source.
type us3Problem struct {
	// finished is the end time of the failed last run.
	finished time.Time
	// backfill is the unfinished backfill of the source.
	backfill BackfillStatus
}

// TestUS3OffCodexIsShownAsDisabled is scenarios 1 and 2 of User Story 3, through config file,
// daemon, store, the status command and the API.
//
// Run 1 collects the Codex session and makes cards; a later session is collected with a provider
// that is not ready, so its segments wait. Then the source gets an old format warning, a failed
// last run and an unfinished backfill, and the status command with Codex on shows all three. Run
// 2 has codex = false and no Codex folder: the status command (text and JSON), GET /status and
// GET /sources show the source as disabled by the config with its stored counts and without the
// problems. The stored rows of the problems stay, and no new warning row appears.
//
// @created-by T026
// @spec FR-009
func TestUS3OffCodexIsShownAsDisabled(t *testing.T) {
	e := newSwitchEnv(t)
	ctx := t.Context()

	// Run 1: no table, so Codex is on.
	us2Collect(t, e, "", "the sync of the first sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	r := e.start(t, newUS2Carder(t))
	r.syncUntil(t, "the cards of the first sessions", func() bool {
		return us1ItemDone(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			us1ItemDone(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	us2Stop(t, r, "run 1")
	us1AddCodexSession(t, e)
	us2Collect(t, e, "", "the sync of the added Codex session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, codexKind, us1AddedCodexSession) &&
			len(us2SegmentIDs(t, e.cfg.DataDir, codexKind, "pending")) > 0
	})

	problem := us3SeedProblem(t, e)
	row := switchSourceRows(t, e.cfg.DataDir)[codexKind]
	want := us3Counts(t, e.cfg.DataDir)
	if want.Sources != 1 || want.Sessions != 2 || want.Segments < 2 || want.Cards == 0 || want.Waiting == 0 {
		t.Fatalf("stored codex counts = %+v, want one source, two sessions, segments, cards and waiting segments", want)
	}

	// Control: with Codex on, the status command shows the problems. So their absence below is
	// the effect of the switch.
	backfillLine := fmt.Sprintf("  backfill: %d of %d sessions processed", problem.backfill.Processed, problem.backfill.Total)
	before := us3Status(t, e, ExitNotRunning)
	for _, part := range []string{backfillLine, "  warning format: " + us3WarningText, "(failed)"} {
		if !strings.Contains(before, part) {
			t.Fatalf("status with codex on lacks %q:\n%s", part, before)
		}
	}
	warningRows := us2Dump(t, e.cfg.DataDir, us3WarningQuery)
	runRows := us2Dump(t, e.cfg.DataDir, us3RunQuery)
	fileRows := us2Dump(t, e.cfg.DataDir, us3FileQuery)
	if len(warningRows) != 1 || len(runRows) < 2 || len(fileRows) < 2 {
		t.Fatalf("codex rows before run 2: warnings %q, runs %q, files %q", warningRows, runRows, fileRows)
	}

	// Run 2: Codex is off and its folder is missing.
	codexHome := filepath.Join(e.home, ".codex")
	if err := os.RemoveAll(codexHome); err != nil {
		t.Fatalf("remove the Codex folder: %v", err)
	}
	e.writeConfig(t, "codex = false", true)
	r = e.start(t, &us1Recorder{})
	// New Claude Code work proves that the daemon did real passes. The sync of all sources also
	// asks for the off source.
	us1AddClaudeSession(t, e)
	r.syncUntil(t, "the sync of the added Claude Code session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, us1AddedClaudeSession)
	})
	client := us1Client(t, e)
	answer, err := client.Sync(ctx, "")
	if err != nil {
		t.Fatalf("sync of all sources: %v", err)
	}
	if !slices.Equal(answer.Off, []string{codexName}) {
		t.Errorf("off of a sync of all = %q, want %s", answer.Off, codexName)
	}

	// Scenario 1 and 2: the status command, text form.
	text := us3Status(t, e, ExitOK)
	block := fmt.Sprintf("\n  %-20s %-12s disabled (config) every %ds, last sync %s (-)\n"+
		"  stored: %d sessions, %d segments, %d cards, %d waiting\n",
		codexName, codexKind, row.SyncIntervalS, problem.finished.Format(time.RFC3339),
		want.Sessions, want.Segments, want.Cards, want.Waiting)
	if !strings.Contains(text, block) {
		t.Errorf("status text lacks the block %q:\n%s", block, text)
	}
	// "stalled" is searched in the sources section only: "not installed" of autostart holds it.
	sources := sourcesBlock(t, text)
	for _, part := range []string{backfillLine, us3WarningText, us3RunError, "(failed)", "stalled"} {
		if strings.Contains(sources, part) {
			t.Errorf("status text with codex off holds %q:\n%s", part, text)
		}
	}

	// The status command, JSON form.
	us3CheckStatusJSON(t, us3Status(t, e, ExitOK, "--json"), problem, want)

	// GET /status.
	status, err := client.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !slices.Equal(status.CollectorsOff, []apiproto.CollectorOff{want}) {
		t.Errorf("GET /status collectors_off = %+v, want %+v", status.CollectorsOff, want)
	}
	for _, w := range status.Warnings {
		if w.Source == codexName || w.Message == us3WarningText {
			t.Errorf("GET /status holds a warning of the off source: %+v", w)
		}
	}

	// GET /sources.
	list, err := client.Sources(ctx)
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	if !slices.Equal(list.CollectorsOff, []apiproto.CollectorOff{want}) {
		t.Errorf("GET /sources collectors_off = %+v, want %+v", list.CollectorsOff, want)
	}
	i := slices.IndexFunc(list.Sources, func(s apiproto.Source) bool { return s.Kind == codexKind })
	if i < 0 {
		t.Fatalf("no codex source in %+v", list.Sources)
	}
	src := list.Sources[i]
	if !src.DisabledByConfig || !src.Enabled || len(src.Warnings) != 0 {
		t.Errorf("GET /sources codex = %+v, want disabled_by_config, the stored enabled value and no warning", src)
	}
	if last := src.LastSync; last == nil || last.Status != "" || last.Error != "" ||
		last.FinishedAt == nil || !last.FinishedAt.Equal(problem.finished) {
		t.Errorf("GET /sources codex last_sync = %+v, want the finish time %v with no status and no error", last, problem.finished)
	}
	us2Stop(t, r, "run 2")

	// The stored rows stay as they were, and no new warning row appeared.
	for _, check := range []struct {
		name, query string
		before      []string
	}{
		{"source_warnings", us3WarningQuery, warningRows},
		{"sync_runs", us3RunQuery, runRows},
		{"source_files", us3FileQuery, fileRows},
	} {
		if after := us2Dump(t, e.cfg.DataDir, check.query); !slices.Equal(after, check.before) {
			t.Errorf("codex %s rows changed while codex is off:\ngot  %s\nwant %s", check.name, after, check.before)
		}
	}
	if got := us3Counts(t, e.cfg.DataDir); got != want {
		t.Errorf("stored codex counts after run 2 = %+v, want %+v", got, want)
	}
	if _, err := os.Stat(codexHome); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the missing Codex folder: stat error = %v, want not exist", err)
	}
}

// us3SeedProblem gives the stored Codex source an old format warning, a failed last run and a
// discovered file that is not processed, so its backfill is not finished.
//
// @created-by T026
func us3SeedProblem(t *testing.T, e *switchEnv) us3Problem {
	t.Helper()
	id := switchSourceRows(t, e.cfg.DataDir)[codexKind].ID
	// The end time is later than the end of each real run, so this run is the last one.
	p := us3Problem{finished: time.Now().UTC().Add(time.Minute).Truncate(time.Second)}
	withSwitchStore(t, e.cfg.DataDir, store.ReadWrite, func(st *store.Store) {
		ctx := t.Context()
		if err := st.RaiseWarning(ctx, store.SourceWarning{
			SourceID: id, Kind: "format", Message: us3WarningText, RaisedAt: time.Now().Add(-48 * time.Hour),
		}); err != nil {
			t.Fatalf("raise warning: %v", err)
		}
		runID, err := st.StartSyncRun(ctx, id, "manual")
		if err != nil {
			t.Fatalf("start sync run: %v", err)
		}
		if err := st.FinishSyncRun(ctx, store.SyncRun{ID: runID, FinishedAt: &p.finished, Status: "failed", Error: us3RunError}); err != nil {
			t.Fatalf("finish sync run: %v", err)
		}
		unread := filepath.Join(e.home, ".codex", "sessions", "us3-unread.jsonl")
		if _, err := st.UpsertSourceFile(ctx, store.SourceFile{SourceID: id, Path: unread}); err != nil {
			t.Fatalf("seed source file: %v", err)
		}
		progress, err := st.BackfillProgress(ctx)
		if err != nil {
			t.Fatalf("backfill progress: %v", err)
		}
		got := progress[id]
		p.backfill = BackfillStatus{Processed: got.Processed, Total: got.Total}
	})
	if p.backfill.Processed >= p.backfill.Total {
		t.Fatalf("backfill = %+v, want an unfinished one", p.backfill)
	}
	return p
}

// us3Counts counts the stored data of the Codex sources with its own queries, so the expected
// values do not come from the code under test.
//
// @created-by T026
func us3Counts(t *testing.T, dataDir string) apiproto.CollectorOff {
	t.Helper()
	kind := switchKindCounts(t, dataDir, codexKind)
	c := apiproto.CollectorOff{Kind: codexKind, Sources: kind.sources, Sessions: kind.items, Segments: kind.segments}
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		return db.QueryRowContext(t.Context(), `SELECT
			(SELECT COUNT(*) FROM cards c JOIN items i ON i.id = c.item_id
				JOIN sources s ON s.id = i.source_id WHERE s.kind = ?1),
			(SELECT COUNT(*) FROM segments g JOIN items i ON i.id = g.item_id JOIN sources s ON s.id = i.source_id
				WHERE s.kind = ?1 AND (g.status = 'pending' OR (g.status = 'failed' AND g.next_attempt_at IS NOT NULL)))`,
			codexKind).Scan(&c.Cards, &c.Waiting)
	})
	return c
}

// us3Status runs "memortex status" as the user does, through Main with the config file and the
// data folder of the environment. It checks the exit code and returns stdout.
//
// @created-by T026
func us3Status(t *testing.T, e *switchEnv, wantCode int, args ...string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	argv := append([]string{"--config", e.cfg.ConfigPath, "--data-dir", e.cfg.DataDir, "status"}, args...)
	if code := Main(argv, &out, &errOut, func(string) string { return "" }); code != wantCode {
		t.Fatalf("status exit code = %d, want %d\nstdout: %s\nstderr: %s", code, wantCode, out.String(), errOut.String())
	}
	return out.String()
}

// us3CheckStatusJSON checks the JSON form of the status command for the off Codex source: it is
// marked, it keeps the last sync time, it has no last status, no backfill and no warning, and
// the counts are in collectors_off.
//
// @created-by T026
func us3CheckStatusJSON(t *testing.T, out string, problem us3Problem, want apiproto.CollectorOff) {
	t.Helper()
	var report struct {
		Sources       []map[string]any        `json:"sources"`
		CollectorsOff []apiproto.CollectorOff `json:"collectors_off"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("parse status JSON: %v\n%s", err, out)
	}
	if !slices.Equal(report.CollectorsOff, []apiproto.CollectorOff{want}) {
		t.Errorf("status JSON collectors_off = %+v, want %+v", report.CollectorsOff, want)
	}
	i := slices.IndexFunc(report.Sources, func(s map[string]any) bool { return s["kind"] == codexKind })
	if i < 0 {
		t.Fatalf("no codex source in the status JSON:\n%s", out)
	}
	src := report.Sources[i]
	if src["disabled_by_config"] != true || src["enabled"] != true {
		t.Errorf("status JSON codex = %v, want disabled_by_config and the stored enabled value", src)
	}
	if got := src["last_sync_at"]; got != problem.finished.Format(time.RFC3339) {
		t.Errorf("status JSON codex last_sync_at = %v, want %s", got, problem.finished.Format(time.RFC3339))
	}
	for _, key := range []string{"last_status", "backfill"} {
		if v, ok := src[key]; ok {
			t.Errorf("status JSON codex holds %s = %v, want no such key", key, v)
		}
	}
	if warnings, ok := src["warnings"].([]any); !ok || len(warnings) != 0 {
		t.Errorf("status JSON codex warnings = %#v, want an empty list", src["warnings"])
	}
	for _, part := range []string{us3WarningText, us3RunError} {
		if strings.Contains(out, part) {
			t.Errorf("status JSON holds %q:\n%s", part, out)
		}
	}
}
