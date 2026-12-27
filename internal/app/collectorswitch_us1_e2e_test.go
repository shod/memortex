package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, for the counts per source kind

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Texts of the session fixtures. A provider input that holds one of them comes from a segment
// of that agent.
const (
	us1ClaudeText = "The parser crashes on an empty line"
	us1CodexText  = "Show me the project layout"
)

// Ids of the sessions that a test adds after the first ones.
const (
	us1AddedClaudeSession = "sess-added"
	us1AddedCodexSession  = "00000000-0000-4000-8000-0000000000a1"
)

// us1Recorder is a ready fake carder provider that keeps every input and answers "skip", so no
// card exists and no other LLM work follows.
//
// @created-by T015
type us1Recorder struct {
	mu     sync.Mutex
	inputs []string
}

// Name returns the fake name.
func (*us1Recorder) Name() string { return "fake" }

// Ready always reports a ready provider.
func (*us1Recorder) Ready(context.Context) error { return nil }

// Call keeps the input and returns an answer with no card.
func (p *us1Recorder) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inputs = append(p.inputs, req.Input)
	return carder.Response{Text: `{"skip":true,"skip_reason":"nothing to keep","cards":[]}`, Model: req.Model}, nil
}

// calls returns the number of inputs that hold text.
func (p *us1Recorder) calls(text string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, in := range p.inputs {
		if strings.Contains(in, text) {
			n++
		}
	}
	return n
}

// us1NotReady is a provider that is never ready, so every pending segment stays in the queue.
//
// @created-by T015
type us1NotReady struct{}

// Name returns the fake name.
func (us1NotReady) Name() string { return "fake" }

// Ready always reports a provider that is not ready.
func (us1NotReady) Ready(context.Context) error { return carder.ErrNotReady }

// Call fails: the carder must not call a provider that is not ready.
func (us1NotReady) Call(context.Context, carder.Request) (carder.Response, error) {
	return carder.Response{}, errors.New("call of a provider that is not ready")
}

// TestUS1OffClaudeCodeReadsNothing is scenario 1 and SC-001 on a fresh database: with
// claude_code = false the daemon creates no claude_code source, item, segment or sync run,
// also for a session file that appears while it runs, and a Markdown source syncs.
//
// @created-by T015
// @spec FR-002, FR-003, FR-007, SC-001
func TestUS1OffClaudeCodeReadsNothing(t *testing.T) {
	e := newSwitchEnv(t)
	notes, markdownTable := us1Markdown(t, e)
	e.writeConfig(t, "claude_code = false\n\n"+markdownTable, true)
	r := e.start(t, &us1Recorder{})

	r.syncUntil(t, "the sync of the Markdown note and the Codex session", func() bool {
		return switchKindCounts(t, e.cfg.DataDir, markdownKind).items == 1 &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	// New session files of the off agent appear while the daemon runs. The second note
	// proves that a later pass of the daemon happened.
	us1AddClaudeSession(t, e)
	us1WriteNote(t, notes, "second.md", "Second note")
	r.syncUntil(t, "the sync of the second note", func() bool {
		return switchKindCounts(t, e.cfg.DataDir, markdownKind).items == 2
	})

	list, err := us1Client(t, e).Sources(t.Context())
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}
	var kinds []string // the daemon also has sources that are no collector of this test
	for _, s := range list.Sources {
		kinds = append(kinds, s.Kind)
	}
	if slices.Contains(kinds, claudeCodeKind) || !slices.Contains(kinds, codexKind) || !slices.Contains(kinds, markdownKind) {
		t.Errorf("source kinds of GET /sources = %v, want %s and %s and no %s", kinds, codexKind, markdownKind, claudeCodeKind)
	}
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}

	if got := switchKindCounts(t, e.cfg.DataDir, claudeCodeKind); got != (switchCounts{}) {
		t.Errorf("claude_code rows = %+v, want none", got)
	}
	for _, kind := range []string{markdownKind, codexKind} {
		if got := switchKindCounts(t, e.cfg.DataDir, kind); got.sources != 1 || got.items == 0 || got.segments == 0 || got.runs == 0 {
			t.Errorf("%s rows = %+v, want a source with items, segments and sync runs", kind, got)
		}
	}
}

// TestUS1OffCodexLetsWaitingSegmentsWait is scenarios 2, 4 and 5 and SC-002. Run 1 collects
// both agents and makes no card, so segments wait. Run 2 has codex = false: new Claude Code
// work is collected and carded, nothing of Codex is read or sent to the provider, and
// POST /sync names the off source. Run 3 turns Codex on: the waiting segments go to the
// provider and the added session is collected, which also proves that run 2 had real work to
// leave.
//
// @created-by T015
// @spec FR-002, FR-003, FR-004, FR-008, SC-001, SC-002
func TestUS1OffCodexLetsWaitingSegmentsWait(t *testing.T) {
	e := newSwitchEnv(t)
	ctx := t.Context()

	// Run 1: no table, so both agents are on.
	e.writeConfig(t, "", false)
	r := e.start(t, us1NotReady{})
	r.syncUntil(t, "the sync of both agent sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code of run 1 = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
	waiting := switchSegmentRows(t, e.cfg.DataDir, codexKind)
	if len(waiting) == 0 || slices.ContainsFunc(waiting, func(s switchSegment) bool { return s.status != "pending" }) {
		t.Fatalf("codex segments after run 1 = %+v, want pending segments", waiting)
	}
	// The queue takes the newest segment first. The Codex segments are the newest, so a
	// carder that does not skip them takes them before the Claude Code segments.
	claudeNewest := switchNewestPending(t, e.cfg.DataDir, claudeCodeKind)
	codexNewest := switchNewestPending(t, e.cfg.DataDir, codexKind)
	if claudeNewest == "" || codexNewest <= claudeNewest {
		t.Fatalf("newest pending segment: codex %q, claude_code %q; want the codex one newer", codexNewest, claudeNewest)
	}
	before := switchKindCounts(t, e.cfg.DataDir, codexKind)

	// Run 2: Codex is off. Both agents have a new session file.
	us1AddClaudeSession(t, e)
	us1AddCodexSession(t, e)
	e.writeConfig(t, "codex = false", true)
	off := &us1Recorder{}
	r = e.start(t, off)
	r.syncUntil(t, "the new Claude Code session and the cards of the waiting Claude Code segments", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, us1AddedClaudeSession) &&
			off.calls(us1ClaudeText) > 0 &&
			us1ItemDone(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession)
	})
	client := us1Client(t, e)
	all, err := client.Sync(ctx, "")
	if err != nil {
		t.Fatalf("sync of all sources: %v", err)
	}
	if want := []string{codexName}; !slices.Equal(all.Off, want) {
		t.Errorf("off of a sync of all = %q, want %q", all.Off, want)
	}
	if got := slices.Concat(all.Started, all.Busy); !slices.Contains(got, claudeCodeName) || slices.Contains(got, codexName) {
		t.Errorf("started and busy of a sync of all = %q, want %s and no %s", got, claudeCodeName, codexName)
	}
	one, err := client.Sync(ctx, codexName)
	if err != nil {
		t.Fatalf("sync of the off source: %v", err)
	}
	if len(one.Started) != 0 || len(one.Busy) != 0 || !slices.Equal(one.Off, []string{codexName}) {
		t.Errorf("answer for the off source = %+v, want only off [%s]", one, codexName)
	}
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code of run 2 = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}

	if n := off.calls(us1CodexText); n != 0 {
		t.Errorf("provider calls for codex segments while codex is off = %d, want 0", n)
	}
	if after := switchKindCounts(t, e.cfg.DataDir, codexKind); after != before {
		t.Errorf("codex rows changed while codex is off: got %+v, want %+v", after, before)
	}
	if after := switchSegmentRows(t, e.cfg.DataDir, codexKind); !slices.Equal(after, waiting) {
		t.Errorf("waiting codex segments changed: got %+v, want %+v", after, waiting)
	}

	// Run 3: Codex is on again.
	e.writeConfig(t, "codex = true", false)
	on := &us1Recorder{}
	r = e.start(t, on)
	r.syncUntil(t, "the waiting Codex segments and the added Codex session", func() bool {
		return on.calls(us1CodexText) > 0 &&
			switchItemExists(t, e.cfg.DataDir, codexKind, us1AddedCodexSession)
	})
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code of run 3 = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
}

// TestUS1AllCollectorsOffDaemonServes starts the daemon with all three switches off over new
// session files: it serves the API, syncs the Markdown source and creates nothing for an
// agent.
//
// @created-by T015
// @spec FR-002, FR-003, FR-007, SC-001
func TestUS1AllCollectorsOffDaemonServes(t *testing.T) {
	e := newSwitchEnv(t)
	_, markdownTable := us1Markdown(t, e)
	e.writeConfig(t, "claude_code = false\ncodex = false\ncursor = false\n\n"+markdownTable, true)
	provider := &us1Recorder{}
	r := e.start(t, provider)
	r.syncUntil(t, "the sync of the Markdown note", func() bool {
		return switchKindCounts(t, e.cfg.DataDir, markdownKind).items == 1
	})

	ctx := t.Context()
	client := us1Client(t, e)
	status, err := client.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.State != "running" {
		t.Errorf("state = %q, want running", status.State)
	}
	if _, err := client.Search(ctx, apiproto.SearchParams{Query: "note"}); err != nil {
		t.Errorf("Search: %v", err)
	}
	answer, err := client.Sync(ctx, "")
	if err != nil {
		t.Fatalf("sync of all sources: %v", err)
	}
	// There is no agent source row, so no source is off.
	got := slices.Concat(answer.Started, answer.Busy)
	if !slices.Contains(got, us1MarkdownSource) || slices.Contains(got, claudeCodeName) ||
		slices.Contains(got, codexName) || len(answer.Off) != 0 {
		t.Errorf("sync answer = %+v, want %s, no agent source and no off source", answer, us1MarkdownSource)
	}
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}

	for _, kind := range []string{claudeCodeKind, codexKind} {
		if got := switchKindCounts(t, e.cfg.DataDir, kind); got != (switchCounts{}) {
			t.Errorf("%s rows = %+v, want none", kind, got)
		}
	}
	if n := provider.calls(us1ClaudeText) + provider.calls(us1CodexText); n != 0 {
		t.Errorf("provider calls for agent sessions = %d, want 0", n)
	}
}

// TestUS1UnknownKeyWarnsOnce starts the daemon with an unknown key in the [collectors] table:
// it starts, collects both agents, and its log holds exactly one warning, which names the key.
//
// @created-by T015
// @spec FR-001, FR-010
func TestUS1UnknownKeyWarnsOnce(t *testing.T) {
	e := newSwitchEnv(t)
	e.writeConfig(t, "gemini = false", true)
	r := e.start(t, &us1Recorder{})
	r.syncUntil(t, "the sync of both agent sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	// A later pass must not repeat the warning.
	us1AddClaudeSession(t, e)
	r.syncUntil(t, "the sync of the added session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, us1AddedClaudeSession)
	})
	if _, err := us1Client(t, e).Status(t.Context()); err != nil {
		t.Fatalf("Status: %v", err)
	}
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}

	var warnings []string
	for _, rec := range switchLogRecords(t, e.cfg.DataDir) {
		problem, _ := rec["problem"].(string)
		msg, _ := rec["msg"].(string)
		if rec["level"] == "WARN" && strings.Contains(msg+" "+problem, "gemini") {
			warnings = append(warnings, problem)
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "collectors.gemini: unknown key") {
		t.Errorf("warnings that name the unknown key = %q, want exactly one for collectors.gemini", warnings)
	}
}

// The Markdown source of the US1 tests: the name in the config file and the name of its
// source row.
const (
	us1MarkdownName   = "notes"
	us1MarkdownSource = "markdown:" + us1MarkdownName
)

// us1Markdown writes one note into a folder under the test home and returns the folder and the
// [[markdown.sources]] table for it. The table goes after the lines of the [collectors] table.
//
// @created-by T015
func us1Markdown(t *testing.T, e *switchEnv) (dir, table string) {
	t.Helper()
	dir = filepath.Join(e.home, us1MarkdownName)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	us1WriteNote(t, dir, "first.md", "First note")
	return dir, "[[markdown.sources]]\nname = " + strconv.Quote(us1MarkdownName) + "\npath = " + strconv.Quote(dir)
}

// us1WriteNote writes one Markdown note with a short text.
//
// @created-by T015
func us1WriteNote(t *testing.T, dir, file, title string) {
	t.Helper()
	body := "# " + title + "\n\nThe team keeps the queue order in one place. " + title + " explains the reason.\n"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
		t.Fatalf("write note: %v", err)
	}
}

// us1AddClaudeSession writes a second Claude Code session file into a new project folder.
//
// @created-by T015
func us1AddClaudeSession(t *testing.T, e *switchEnv) {
	t.Helper()
	us1CopySession(t,
		filepath.Join("..", "collector", "claudecode", "testdata", "dialog_bugfix.jsonl"),
		filepath.Join(e.home, ".claude", "projects", "C--Projects-other", us1AddedClaudeSession+".jsonl"),
		switchClaudeSession, us1AddedClaudeSession)
}

// us1AddCodexSession writes a second Codex session file.
//
// @created-by T015
func us1AddCodexSession(t *testing.T, e *switchEnv) {
	t.Helper()
	us1CopySession(t,
		filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"),
		filepath.Join(e.home, ".codex", "sessions", "2026", "11", "28", "rollout-2026-11-28T09-00-00-"+us1AddedCodexSession+".jsonl"),
		codexWiringSession, us1AddedCodexSession)
}

// us1CopySession copies the session fixture to path with a new session id.
//
// @created-by T015
func us1CopySession(t *testing.T, fixture, path, oldID, newID string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(fixture))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !strings.Contains(string(data), oldID) {
		t.Fatalf("fixture %s does not hold the session id %s", fixture, oldID)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(string(data), oldID, newID)), 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
}

// us1Client returns a client of the API of the running daemon.
//
// @created-by T015
func us1Client(t *testing.T, e *switchEnv) *apiclient.Client {
	t.Helper()
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{
		ConfigPath: e.cfg.ConfigPath, DataDir: e.cfg.DataDir,
		Getenv: func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	return apiclient.New(ep)
}

// us1ItemDone tells whether the item has segments and none of them waits for the carder.
//
// @created-by T015
func us1ItemDone(t *testing.T, dataDir, kind, externalID string) bool {
	t.Helper()
	src, ok := switchSourceRows(t, dataDir)[kind]
	if !ok {
		return false
	}
	done := false
	withSwitchStore(t, dataDir, store.ReadOnly, func(st *store.Store) {
		item, err := st.GetItemByExternalID(t.Context(), src.ID, externalID)
		if err != nil {
			t.Fatalf("get item: %v", err)
		}
		segs, err := st.ListSegmentsByItem(t.Context(), item.ID)
		if err != nil {
			t.Fatalf("list segments: %v", err)
		}
		done = len(segs) > 0 && !slices.ContainsFunc(segs, func(s store.Segment) bool {
			return s.Status == "pending" || s.Status == "processing"
		})
	})
	return done
}

// switchCounts holds the number of rows that belong to the sources of one kind.
//
// @created-by T015
type switchCounts struct{ sources, items, segments, runs int }

// switchKindCounts counts the rows of the sources of the kind.
//
// @created-by T015
func switchKindCounts(t *testing.T, dataDir, kind string) switchCounts {
	t.Helper()
	var c switchCounts
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		return db.QueryRowContext(t.Context(), `SELECT
			(SELECT COUNT(*) FROM sources WHERE kind = ?1),
			(SELECT COUNT(*) FROM items i JOIN sources s ON s.id = i.source_id WHERE s.kind = ?1),
			(SELECT COUNT(*) FROM segments g JOIN items i ON i.id = g.item_id
				JOIN sources s ON s.id = i.source_id WHERE s.kind = ?1),
			(SELECT COUNT(*) FROM sync_runs r JOIN sources s ON s.id = r.source_id WHERE s.kind = ?1)`,
			kind).Scan(&c.sources, &c.items, &c.segments, &c.runs)
	})
	return c
}

// switchSegment holds the queue fields of one stored segment.
//
// @created-by T015
type switchSegment struct {
	id, seq, attempts      int64
	status                 string
	batchID, nextAttemptAt sql.NullString
}

// switchSegmentRows returns the queue fields of the segments of the kind, ordered by id.
//
// @created-by T015
func switchSegmentRows(t *testing.T, dataDir, kind string) []switchSegment {
	t.Helper()
	var out []switchSegment
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		rows, err := db.QueryContext(t.Context(), `SELECT g.id, g.seq, g.attempts, g.status, g.batch_id, g.next_attempt_at
			FROM segments g JOIN items i ON i.id = g.item_id JOIN sources s ON s.id = i.source_id
			WHERE s.kind = ? ORDER BY g.id`, kind)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var g switchSegment
			if err := rows.Scan(&g.id, &g.seq, &g.attempts, &g.status, &g.batchID, &g.nextAttemptAt); err != nil {
				return err
			}
			out = append(out, g)
		}
		return rows.Err()
	})
	return out
}

// switchNewestPending returns the latest end time of the pending segments of the kind, "" when
// there is none.
//
// @created-by T015
func switchNewestPending(t *testing.T, dataDir, kind string) string {
	t.Helper()
	var newest string
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		return db.QueryRowContext(t.Context(), `SELECT COALESCE(MAX(g.ended_at), '')
			FROM segments g JOIN items i ON i.id = g.item_id JOIN sources s ON s.id = i.source_id
			WHERE s.kind = ? AND g.status = 'pending'`, kind).Scan(&newest)
	})
	return newest
}

// withSwitchDB opens a plain SQL connection to the store of dataDir and calls f. Each error
// fails the test, so a negative check cannot pass because a query did not run. The busy
// timeout lets the call wait for a write of a running daemon.
//
// @created-by T015
func withSwitchDB(t *testing.T, dataDir string, f func(*sql.DB) error) {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close sqlite: %v", err)
		}
	}()
	if err := f(db); err != nil {
		t.Fatalf("query the store: %v", err)
	}
}
