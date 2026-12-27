package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/collector/codex"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// Texts of the resume fixtures. The first text of a pair is in the first file, the second one
// only in the appended file.
const (
	us2ClaudeFirstTurn = "Add the status command"
	us2ClaudeNextTurn  = "Now add a test for status"
	us2CodexFirstTurn  = "Start the work."
	us2CodexNextTurn   = "Continue the work."
)

// Session ids and texts of the session files that appear while the collectors are off.
const (
	us2ClaudeResumeSession = "sess-resume"
	us2ClaudeNewText       = "The exporter loses the last row of a table"
	us2CodexNewText        = "List the open review notes"
)

// us2NoteText is in each Markdown note of us1WriteNote. The provider makes no card for a note.
const us2NoteText = "The team keeps the queue order in one place."

// us2Carder is a ready fake carder provider. It keeps every input. For a session input it
// answers one card with a title that holds a word of its own, so a test can search for exactly
// this card. For a Markdown note it answers "skip".
//
// @created-by T016
type us2Carder struct {
	us1Recorder
	example map[string]any

	numberMu sync.Mutex
	number   int
}

// newUS2Carder builds the provider from the example answer of the carder.
//
// @created-by T016
func newUS2Carder(t *testing.T) *us2Carder {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	p := &us2Carder{}
	if err := json.Unmarshal(data, &p.example); err != nil {
		t.Fatalf("parse answer: %v", err)
	}
	return p
}

// Call keeps the input and returns the answer.
func (p *us2Carder) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	skip, err := p.us1Recorder.Call(ctx, req)
	if err != nil || strings.Contains(req.Input, us2NoteText) {
		return skip, err
	}
	p.numberMu.Lock()
	defer p.numberMu.Unlock()
	p.number++
	cards, ok := p.example["cards"].([]any)
	if !ok || len(cards) == 0 {
		return carder.Response{}, fmt.Errorf("the example answer has no card")
	}
	card, ok := cards[0].(map[string]any)
	if !ok {
		return carder.Response{}, fmt.Errorf("the example card is no object")
	}
	card["title"] = "TripBOT switch note " + us2Word(p.number)
	data, err := json.Marshal(p.example)
	if err != nil {
		return carder.Response{}, err
	}
	return carder.Response{Text: string(data), Model: req.Model}, nil
}

// us2Word returns the search word of the card with the number.
func us2Word(number int) string { return "swcard" + strconv.Itoa(number) }

// TestUS2DataStaysAndCollectionContinues is scenarios 1 to 3 of User Story 2 with SC-003,
// SC-004 and FR-012, through config file, daemon, store, API, MCP and export.
//
// Run 1 collects the fixtures and makes cards; its last start collects the resume sessions
// with a provider that is not ready, so their segments wait. Run 2 has both agents off while
// new and changed session files exist, and then with the session files deleted: no stored row
// changes, and search, the MCP search tool and the Obsidian export return the cards. Run 3 has
// both agents on again: only the new data is added, and the waiting segments go to the
// provider. Run 4 has both switches on and a disabled codex source row, which stays off.
//
// A new segment does not wake an idle carder, which then waits a long time. So a test step that
// needs a provider call first stores the segment with a provider that is not ready, and the next
// start takes it in its first pass.
//
// @created-by T016
// @spec FR-005, FR-006, FR-012, SC-003, SC-004
func TestUS2DataStaysAndCollectionContinues(t *testing.T) {
	e := newSwitchEnv(t)
	files := newUS2Files(e)
	notes, markdownTable := us1Markdown(t, e)
	const (
		bothOff = "claude_code = false\ncodex = false"
		bothOn  = "claude_code = true\ncodex = true"
	)
	provider := newUS2Carder(t)

	// Run 1: both agents are on. The first sessions are collected and then become cards.
	us2Collect(t, e, markdownTable, "the sync of the first sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	r := e.start(t, provider)
	r.syncUntil(t, "the cards of the first sessions", func() bool {
		return us1ItemDone(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession) &&
			us1ItemDone(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	us2Stop(t, r, "run 1")

	// Last start of run 1: the resume sessions are collected, and their segments wait. A note
	// waits too; it is the work of the carder in run 2.
	seedSwitchSession(t, files.claudeResume, us2ClaudeFixture("resume.jsonl"))
	seedSwitchSession(t, files.codexResume, us2CodexFixture("codex_resume.jsonl"))
	us2WriteOldNote(t, notes, "second.md", "Second note")
	us2Collect(t, e, markdownTable, "the sync of the resume sessions", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, us2ClaudeResumeSession) &&
			switchItemExists(t, e.cfg.DataDir, codexKind, codexResumeSession) &&
			switchKindCounts(t, e.cfg.DataDir, markdownKind).items == 2
	})
	us2SeedWarnings(t, e.cfg.DataDir)

	before := us2Snapshot(t, e.cfg.DataDir)
	for _, kind := range []string{claudeCodeKind, codexKind} {
		counts := switchKindCounts(t, e.cfg.DataDir, kind)
		if counts.sources != 1 || counts.items != 2 || counts.segments < 2 || counts.runs == 0 {
			t.Fatalf("%s rows after run 1 = %+v, want one source, two items, segments and runs", kind, counts)
		}
		if pending := us2SegmentIDs(t, e.cfg.DataDir, kind, "pending"); len(pending) == 0 {
			t.Fatalf("%s has no waiting segment after run 1", kind)
		}
	}
	cards := us2AgentCards(t, e.cfg.DataDir)
	if len(cards) < 2 {
		t.Fatalf("agent cards after run 1 = %+v, want a card of each agent", cards)
	}
	waiting := slices.Concat(
		us2SegmentIDs(t, e.cfg.DataDir, claudeCodeKind, "pending"),
		us2SegmentIDs(t, e.cfg.DataDir, codexKind, "pending"))

	note := switchNewestPending(t, e.cfg.DataDir, markdownKind)
	for _, kind := range []string{claudeCodeKind, codexKind} {
		if newest := switchNewestPending(t, e.cfg.DataDir, kind); note == "" || note >= newest {
			t.Fatalf("pending segments: note %q, %s %q; want the note older", note, kind, newest)
		}
	}

	// Run 2: both agents are off. One session file of each agent changes, and a new one appears.
	vault := filepath.Join(e.home, "vault")
	offTables := bothOff + "\n\n" + markdownTable + "\n\n[export]\nobsidian_dir = " + strconv.Quote(vault)
	us2CopyFile(t, us2ClaudeFixture("resume_appended.jsonl"), files.claudeResume)
	us2CopyFile(t, us2CodexFixture("codex_resume_appended.jsonl"), files.codexResume)

	e.writeConfig(t, offTables, true)
	off := newUS2Carder(t)
	r = e.start(t, off)
	us2AddNewSessions(t, e, files)
	us2Heartbeat(t, e, r, off, "Second note", notes, "third.md", 3)
	us2CheckCardsReturned(t, e, cards, vault)
	us2Stop(t, r, "run 2")
	us2CheckUnchanged(t, "run 2 with changed and new files", before, us2Snapshot(t, e.cfg.DataDir))
	us2CheckNoAgentCall(t, "run 2", off)

	// Run 2 again, with the session files deleted. The test keeps a copy of the folders aside
	// and deletes the originals that the saved read positions point to.
	restore := us2DeleteSessions(t, files)
	if err := os.RemoveAll(vault); err != nil {
		t.Fatalf("remove the export folder: %v", err)
	}
	us2WriteOldNote(t, notes, "fourth.md", "Fourth note")
	us2Collect(t, e, offTables, "the sync of the fourth note", func() bool {
		return switchKindCounts(t, e.cfg.DataDir, markdownKind).items == 4
	})
	e.writeConfig(t, offTables, true)
	off = newUS2Carder(t)
	r = e.start(t, off)
	us2Heartbeat(t, e, r, off, "Fourth note", notes, "fifth.md", 5)
	us2CheckCardsReturned(t, e, cards, vault)
	us2Stop(t, r, "run 2 without session files")
	us2CheckUnchanged(t, "run 2 without session files", before, us2Snapshot(t, e.cfg.DataDir))
	us2CheckNoAgentCall(t, "run 2 without session files", off)
	restore()

	// Run 3: both agents are on again.
	oldSegments := us2Dump(t, e.cfg.DataDir, us2SegmentIdentityQuery)
	oldCards := us2Dump(t, e.cfg.DataDir, us2CardQuery)
	e.writeConfig(t, bothOn+"\n\n"+markdownTable, false)
	on := newUS2Carder(t)
	on.number = 100 // the words of the new cards differ from the words of the old cards
	r = e.start(t, on)
	// The waiting segments are in the queue at the start, so the carder takes them in its
	// first pass. The new data only has to be stored.
	r.syncUntil(t, "the cards of the waiting segments and the new data", func() bool {
		done := slices.Concat(
			us2SegmentIDs(t, e.cfg.DataDir, claudeCodeKind, "carded"),
			us2SegmentIDs(t, e.cfg.DataDir, codexKind, "carded"))
		for _, id := range waiting {
			if !slices.Contains(done, id) {
				return false
			}
		}
		for _, turn := range us2NewTurns() {
			if us2TurnSegments(t, e.cfg.DataDir, turn) == 0 {
				return false
			}
		}
		return true
	})
	us2Stop(t, r, "run 3")
	us2CheckOnlyNewData(t, e.cfg.DataDir, oldSegments, oldCards)
	for _, text := range []string{us2ClaudeFirstTurn, us2CodexFirstTurn} {
		if on.calls(text) == 0 {
			t.Errorf("the waiting segment with %q did not go to the provider in run 3", text)
		}
	}
	for _, text := range []string{us1ClaudeText, us1CodexText} {
		if n := on.calls(text); n != 0 {
			t.Errorf("provider calls in run 3 for the already carded session %q = %d, want 0", text, n)
		}
	}

	us2CheckDisabledRowStaysOff(t, e, notes, markdownTable, bothOn)
}

// TestUS2FreshDatabaseCreatesCodexSourceLater is the edge case "the switch is off for an agent
// that has no source yet": a run with codex = false on a fresh database creates no codex source
// row, and the next run with the switch on creates the default row and collects the sessions.
//
// @created-by T016
// @spec FR-006, FR-007
func TestUS2FreshDatabaseCreatesCodexSourceLater(t *testing.T) {
	e := newSwitchEnv(t)

	e.writeConfig(t, "codex = false", false)
	r := e.start(t, &us1Recorder{})
	r.syncUntil(t, "the sync of the Claude Code session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, switchClaudeSession)
	})
	us2Stop(t, r, "run 1")
	if got := switchKindCounts(t, e.cfg.DataDir, codexKind); got != (switchCounts{}) {
		t.Fatalf("codex rows with codex = false on a fresh database = %+v, want none", got)
	}

	e.writeConfig(t, "codex = true", false)
	r = e.start(t, &us1Recorder{})
	r.syncUntil(t, "the sync of the Codex session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, codexKind, codexWiringSession)
	})
	us2Stop(t, r, "run 2")
	row := switchSourceRows(t, e.cfg.DataDir)[codexKind]
	if row.Name != codexName || !row.Enabled || row.ConfigJSON != codex.DefaultConfigJSON {
		t.Errorf("codex source row = name %q, enabled %v, config %q; want the default row", row.Name, row.Enabled, row.ConfigJSON)
	}
	if got := switchKindCounts(t, e.cfg.DataDir, codexKind); got.sources != 1 || got.items != 1 || got.segments == 0 {
		t.Errorf("codex rows = %+v, want one source with the collected session", got)
	}
}

// us2Files holds the paths of the session files of the US2 test.
type us2Files struct {
	claudeRoot, codexRoot     string
	claudeResume, codexResume string
	claudeNew, codexNew       string
}

// newUS2Files returns the paths under the home folder of the environment.
//
// @created-by T016
func newUS2Files(e *switchEnv) us2Files {
	claudeRoot := filepath.Join(e.home, ".claude", "projects")
	codexRoot := filepath.Join(e.home, ".codex", "sessions")
	return us2Files{
		claudeRoot:   claudeRoot,
		codexRoot:    codexRoot,
		claudeResume: filepath.Join(claudeRoot, "C--Projects-demo", us2ClaudeResumeSession+".jsonl"),
		codexResume:  filepath.Join(codexRoot, "2026", "11", "27", "rollout-2026-11-27T09-00-00-"+codexResumeSession+".jsonl"),
		claudeNew:    filepath.Join(claudeRoot, "C--Projects-other", us1AddedClaudeSession+".jsonl"),
		codexNew:     filepath.Join(codexRoot, "2026", "11", "28", "rollout-2026-11-28T09-00-00-"+us1AddedCodexSession+".jsonl"),
	}
}

func us2ClaudeFixture(name string) string {
	return filepath.Join("..", "collector", "claudecode", "testdata", name)
}

func us2CodexFixture(name string) string {
	return filepath.Join("..", "collector", "codex", "testdata", name)
}

// us2CopyFile writes the fixture over the session file. The appended fixtures start with the
// bytes of the first fixtures, so this is an append for a collector.
//
// @created-by T016
func us2CopyFile(t *testing.T, fixture, path string) {
	t.Helper()
	old, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	data, err := os.ReadFile(filepath.Clean(fixture))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(data) <= len(old) || !strings.HasPrefix(string(data), string(old)) {
		t.Fatalf("fixture %s does not append to the session file", fixture)
	}
	if err := os.WriteFile(filepath.Clean(path), data, 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
}

// us2AddNewSessions writes one new session file of each agent. Each one has a new id and a new
// first request, so its segments differ from all stored ones.
//
// @created-by T016
func us2AddNewSessions(t *testing.T, e *switchEnv, files us2Files) {
	t.Helper()
	us1AddClaudeSession(t, e)
	us1AddCodexSession(t, e)
	us2Replace(t, files.claudeNew, us1ClaudeText, us2ClaudeNewText)
	us2Replace(t, files.codexNew, us1CodexText, us2CodexNewText)
}

// us2Replace replaces a text of a session file.
//
// @created-by T016
func us2Replace(t *testing.T, path, oldText, newText string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	if !strings.Contains(string(data), oldText) {
		t.Fatalf("session file does not hold the text %q", oldText)
	}
	if err := os.WriteFile(filepath.Clean(path), []byte(strings.ReplaceAll(string(data), oldText, newText)), 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
}

// us2DeleteSessions copies the two session roots aside and deletes them. The returned function
// puts the files back with their old modification times.
//
// @created-by T016
func us2DeleteSessions(t *testing.T, files us2Files) (restore func()) {
	t.Helper()
	type saved struct {
		data  []byte
		mtime time.Time
	}
	kept := map[string]saved{}
	for _, root := range []string{files.claudeRoot, files.codexRoot} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(filepath.Clean(path))
			if err != nil {
				return err
			}
			kept[path] = saved{data: data, mtime: info.ModTime()}
			return nil
		})
		if err != nil {
			t.Fatalf("copy the session folder: %v", err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatalf("delete the session folder: %v", err)
		}
	}
	if len(kept) != 6 {
		t.Fatalf("deleted session files = %d, want 6", len(kept))
	}
	return func() {
		t.Helper()
		for path, f := range kept {
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(filepath.Clean(path), f.data, 0o600); err != nil {
				t.Fatalf("restore session: %v", err)
			}
			if err := os.Chtimes(path, f.mtime, f.mtime); err != nil {
				t.Fatalf("restore the time of a session: %v", err)
			}
		}
	}
}

// us2Stop stops the daemon and fails the test on a wrong exit code.
//
// @created-by T016
func us2Stop(t *testing.T, r *switchRun, what string) {
	t.Helper()
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code of %s = %d, want %d\nstderr: %s", what, code, ExitOK, r.stderr.String())
	}
}

// us2Heartbeat proves that the scheduler and the carder do real work in this run, so an
// unchanged agent row is no result of an idle daemon. It writes a new Markdown note, waits until
// the daemon collected it, and waits until the carder made the call for the note that waited at
// the start. That note is older than each agent segment, and the queue takes the newest segment
// first: a carder that does not skip the agents sends their segments before the note.
//
// @created-by T016
func us2Heartbeat(t *testing.T, e *switchEnv, r *switchRun, p *us2Carder, waitingNote, notes, file string, items int) {
	t.Helper()
	us1WriteNote(t, notes, file, "Heartbeat note")
	r.syncUntil(t, "the sync of the note "+file+" and the carder call of the waiting note", func() bool {
		return switchKindCounts(t, e.cfg.DataDir, markdownKind).items == items && p.calls(waitingNote) > 0
	})
}

// us2WriteOldNote writes a note with an old modification time.
//
// @created-by T016
func us2WriteOldNote(t *testing.T, dir, file, title string) {
	t.Helper()
	us1WriteNote(t, dir, file, title)
	old := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, file), old, old); err != nil {
		t.Fatalf("set the time of the note: %v", err)
	}
}

// us2Collect runs the daemon with the tables and a provider that is not ready until done
// returns true, and stops it. The new segments stay in the queue.
//
// @created-by T016
func us2Collect(t *testing.T, e *switchEnv, tables, what string, done func() bool) {
	t.Helper()
	e.writeConfig(t, tables, false)
	r := e.start(t, us1NotReady{})
	r.syncUntil(t, what, done)
	us2Stop(t, r, what)
}

// us2CheckCardsReturned checks that the API search, the MCP search tool and the Obsidian export
// of the running daemon return each of the cards (SC-003).
//
// @created-by T016
func us2CheckCardsReturned(t *testing.T, e *switchEnv, cards []us2Card, vault string) {
	t.Helper()
	ctx := t.Context()
	client := us1Client(t, e)

	srv := newMCPServer(e.cfg)
	serverSide, clientSide := mcp.NewInMemoryTransports()
	srvCtx, stopSrv := context.WithCancel(ctx)
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		_ = srv.Run(srvCtx, serverSide)
	}()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil).Connect(ctx, clientSide, nil)
	if err != nil {
		stopSrv()
		t.Fatalf("connect: %v", err)
	}
	defer func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	}()

	for _, card := range cards {
		answer, err := client.Search(ctx, apiproto.SearchParams{Query: card.word, Limit: 50})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		if !slices.ContainsFunc(answer.Hits, func(h apiproto.SearchHit) bool { return h.Title == card.title }) {
			t.Errorf("search for %s does not return the card %q: %+v", card.word, card.title, answer.Hits)
		}
		text, isErr := callText(t, cs, "search", map[string]any{"query": card.word, "limit": 50})
		if isErr || !strings.Contains(text, card.title) {
			t.Errorf("MCP search for %s does not return the card %q (error %v): %s", card.word, card.title, isErr, text)
		}
	}

	deadline := time.Now().Add(perfslack.Scale(30 * time.Second))
	for _, card := range cards {
		for len(noteFiles(vault, card.title)) == 0 {
			if time.Now().After(deadline) {
				t.Fatalf("the Obsidian export has no note with the card %q", card.title)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// us2CheckNoAgentCall checks that the provider got no session text while the agents were off.
//
// @created-by T016
func us2CheckNoAgentCall(t *testing.T, what string, p *us2Carder) {
	t.Helper()
	for _, text := range []string{
		us1ClaudeText, us1CodexText, us2ClaudeFirstTurn, us2ClaudeNextTurn,
		us2CodexFirstTurn, us2CodexNextTurn, us2ClaudeNewText, us2CodexNewText,
	} {
		if n := p.calls(text); n != 0 {
			t.Errorf("%s: provider calls with the session text %q = %d, want 0", what, text, n)
		}
	}
}

// us2Card is one stored card of an agent.
type us2Card struct{ title, word string }

// us2AgentCards returns the cards of the agent sources.
//
// @created-by T016
func us2AgentCards(t *testing.T, dataDir string) []us2Card {
	t.Helper()
	var out []us2Card
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		rows, err := db.QueryContext(t.Context(), `SELECT c.title FROM cards c JOIN items i ON i.id = c.item_id
			JOIN sources s ON s.id = i.source_id WHERE s.kind IN ('claude_code', 'codex') ORDER BY c.id`)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var title string
			if err := rows.Scan(&title); err != nil {
				return err
			}
			fields := strings.Fields(title)
			if len(fields) == 0 {
				return fmt.Errorf("card with an empty title")
			}
			out = append(out, us2Card{title: title, word: fields[len(fields)-1]})
		}
		return rows.Err()
	})
	return out
}

// Queries of the rows that belong to the agent sources. Each returns one text per row.
const (
	us2SourceQuery = `SELECT json_array(id, kind, name, namespace, config_json, cursor, enabled, sync_interval_s,
		last_sync_at, last_error) FROM sources WHERE kind IN ('claude_code', 'codex') ORDER BY id`
	us2FileQuery = `SELECT json_array(f.id, f.path, f.size_bytes, f.mtime, f.byte_offset, f.open_offset,
		f.last_line_uuid, f.last_line_at, f.item_id, f.state) FROM source_files f JOIN sources s ON s.id = f.source_id
		WHERE s.kind IN ('claude_code', 'codex') ORDER BY f.id`
	us2ItemQuery = `SELECT json_array(i.id, i.source_id, i.external_id, i.title, i.occurred_at, i.updated_at)
		FROM items i JOIN sources s ON s.id = i.source_id WHERE s.kind IN ('claude_code', 'codex') ORDER BY i.id`
	us2SegmentQuery = `SELECT json_array(g.id, g.item_id, g.seq, g.content_hash, g.status, g.attempts, g.batch_id,
		g.next_attempt_at) FROM segments g JOIN items i ON i.id = g.item_id JOIN sources s ON s.id = i.source_id
		WHERE s.kind IN ('claude_code', 'codex') ORDER BY g.id`
	us2SegmentIdentityQuery = `SELECT json_array(g.id, g.item_id, g.seq, g.from_uuid, g.to_uuid, g.content_hash)
		FROM segments g JOIN items i ON i.id = g.item_id JOIN sources s ON s.id = i.source_id
		WHERE s.kind IN ('claude_code', 'codex') ORDER BY g.id`
	us2CardQuery = `SELECT json_array(c.id, c.item_id, c.segment_id, c.seq, c.title, c.updated_at)
		FROM cards c JOIN items i ON i.id = c.item_id JOIN sources s ON s.id = i.source_id
		WHERE s.kind IN ('claude_code', 'codex') ORDER BY c.id`
	us2RunQuery = `SELECT json_array(r.id, r.source_id) FROM sync_runs r JOIN sources s ON s.id = r.source_id
		WHERE s.kind IN ('claude_code', 'codex') ORDER BY r.id`
	us2WarningQuery = `SELECT json_array(w.id, w.source_id, w.kind, w.message, w.raised_at)
		FROM source_warnings w JOIN sources s ON s.id = w.source_id
		WHERE s.kind IN ('claude_code', 'codex') ORDER BY w.id`
)

// us2Dump returns the rows of a query that selects one text column.
//
// @created-by T016
func us2Dump(t *testing.T, dataDir, query string) []string {
	t.Helper()
	var out []string
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		rows, err := db.QueryContext(t.Context(), query)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var row string
			if err := rows.Scan(&row); err != nil {
				return err
			}
			out = append(out, row)
		}
		return rows.Err()
	})
	return out
}

// us2Table holds the rows of one table that belong to the agent sources.
type us2Table struct {
	name string
	rows []string
}

// us2Snapshot reads all stored rows of the agent sources.
//
// @created-by T016
func us2Snapshot(t *testing.T, dataDir string) []us2Table {
	t.Helper()
	var out []us2Table
	for _, q := range []struct{ name, query string }{
		{"sources", us2SourceQuery},
		{"source_files", us2FileQuery},
		{"items", us2ItemQuery},
		{"segments", us2SegmentQuery},
		{"cards", us2CardQuery},
		{"sync_runs", us2RunQuery},
		{"source_warnings", us2WarningQuery},
	} {
		out = append(out, us2Table{name: q.name, rows: us2Dump(t, dataDir, q.query)})
	}
	return out
}

// us2CheckUnchanged checks that each table holds the same rows as before. No table of the
// snapshot is empty, so an equal result is a real one.
//
// @created-by T016
func us2CheckUnchanged(t *testing.T, what string, before, after []us2Table) {
	t.Helper()
	for i, table := range before {
		if len(table.rows) == 0 {
			t.Errorf("%s: no %s row before the run, the check proves nothing", what, table.name)
		}
		if len(after[i].rows) != len(table.rows) {
			t.Errorf("%s: %s rows = %d, want %d", what, table.name, len(after[i].rows), len(table.rows))
		}
		if !slices.Equal(after[i].rows, table.rows) {
			t.Errorf("%s: %s rows changed:\ngot  %s\nwant %s", what, table.name, after[i].rows, table.rows)
		}
	}
}

// us2SeedWarnings stores one warning for each agent source, so the warning count is not zero.
//
// @created-by T016
func us2SeedWarnings(t *testing.T, dataDir string) {
	t.Helper()
	rows := switchSourceRows(t, dataDir)
	withSwitchStore(t, dataDir, store.ReadWrite, func(st *store.Store) {
		for _, kind := range []string{claudeCodeKind, codexKind} {
			if err := st.RaiseWarning(t.Context(), store.SourceWarning{
				SourceID: rows[kind].ID, Kind: "format", Message: "old format warning", RaisedAt: time.Now().Add(-time.Hour),
			}); err != nil {
				t.Fatalf("seed warning of %s: %v", kind, err)
			}
		}
	})
}

// us2SegmentIDs returns the ids of the segments of the kind with the status.
//
// @created-by T016
func us2SegmentIDs(t *testing.T, dataDir, kind, status string) []int64 {
	t.Helper()
	var ids []int64
	for _, s := range switchSegmentRows(t, dataDir, kind) {
		if s.status == status {
			ids = append(ids, s.id)
		}
	}
	return ids
}

// us2CheckOnlyNewData checks the rows after the agents are on again (SC-004): exactly one new
// item per agent, no duplicate item or segment, the old segments and cards keep their identity,
// and each turn of the changed and new files is stored in exactly one segment.
//
// @created-by T016
func us2CheckOnlyNewData(t *testing.T, dataDir string, oldSegments, oldCards []string) {
	t.Helper()
	for kind, want := range map[string][]string{
		claudeCodeKind: {switchClaudeSession, us1AddedClaudeSession, us2ClaudeResumeSession},
		codexKind:      {codexWiringSession, codexResumeSession, us1AddedCodexSession},
	} {
		got := us2Texts(t, dataDir, `SELECT i.external_id FROM items i JOIN sources s ON s.id = i.source_id
			WHERE s.kind = ?`, kind)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s items = %q, want %q", kind, got, want)
		}
		if n := switchKindCounts(t, dataDir, kind).sources; n != 1 {
			t.Errorf("%s sources = %d, want 1", kind, n)
		}
	}

	for _, turn := range slices.Concat(us2OldTurns(), us2NewTurns()) {
		if n := us2TurnSegments(t, dataDir, turn); n != 1 {
			t.Errorf("segments of %s %s with the turn %q = %d, want 1", turn.kind, turn.item, turn.text, n)
		}
	}

	duplicates := us2Texts(t, dataDir, `SELECT CAST(item_id AS TEXT) FROM segments
		GROUP BY item_id, content_hash HAVING COUNT(*) > 1`)
	if len(duplicates) != 0 {
		t.Errorf("items with a duplicate segment = %q, want none", duplicates)
	}
	for _, check := range []struct {
		name, query string
		old         []string
	}{
		{"segment", us2SegmentIdentityQuery, oldSegments},
		{"card", us2CardQuery, oldCards},
	} {
		now := us2Dump(t, dataDir, check.query)
		for _, row := range check.old {
			if !slices.Contains(now, row) {
				t.Errorf("old %s row is gone or changed: %s\nrows now: %s", check.name, row, now)
			}
		}
		if len(now) <= len(check.old) {
			t.Errorf("%s rows = %d, want more than the %d old ones", check.name, len(now), len(check.old))
		}
	}
}

// us2Turn is one user turn of a session file.
type us2Turn struct{ kind, item, text string }

// us2OldTurns returns the turns that were stored before the agents went off.
func us2OldTurns() []us2Turn {
	return []us2Turn{
		{claudeCodeKind, us2ClaudeResumeSession, us2ClaudeFirstTurn},
		{codexKind, codexResumeSession, us2CodexFirstTurn},
	}
}

// us2NewTurns returns the turns that were written while the agents were off.
func us2NewTurns() []us2Turn {
	return []us2Turn{
		{claudeCodeKind, us2ClaudeResumeSession, us2ClaudeNextTurn},
		{claudeCodeKind, us1AddedClaudeSession, us2ClaudeNewText},
		{codexKind, codexResumeSession, us2CodexNextTurn},
		{codexKind, us1AddedCodexSession, us2CodexNewText},
	}
}

// us2TurnSegments returns the number of segments of the item that hold the turn.
//
// @created-by T016
func us2TurnSegments(t *testing.T, dataDir string, turn us2Turn) int {
	t.Helper()
	n := 0
	for _, text := range us2Texts(t, dataDir, `SELECT g.text FROM segments g JOIN items i ON i.id = g.item_id
		JOIN sources s ON s.id = i.source_id WHERE s.kind = ? AND i.external_id = ?`, turn.kind, turn.item) {
		if strings.Contains(text, turn.text) {
			n++
		}
	}
	return n
}

// us2Texts returns the rows of a constant query that selects one text column.
//
// @created-by T016
func us2Texts(t *testing.T, dataDir, query string, args ...any) []string {
	t.Helper()
	var out []string
	withSwitchDB(t, dataDir, func(db *sql.DB) error {
		rows, err := db.QueryContext(t.Context(), query, args...)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	return out
}

// us2CheckDisabledRowStaysOff is FR-012: with the switch on, a codex source row with
// enabled = 0 stays off. A changed Claude Code folder is collected in the same run, which
// proves that the daemon did real passes.
//
// @created-by T016
func us2CheckDisabledRowStaysOff(t *testing.T, e *switchEnv, notes, markdownTable, switches string) {
	t.Helper()
	ctx := t.Context()
	row := switchSourceRows(t, e.cfg.DataDir)[codexKind]
	row.Enabled = false
	seedSwitchSources(t, e.cfg.DataDir, row)
	if switchSourceRows(t, e.cfg.DataDir)[codexKind].Enabled {
		t.Fatal("the codex source row is still enabled")
	}

	const lateClaude, lateCodex = "sess-late", "00000000-0000-4000-8000-0000000000a2"
	codexRows := func() [][]string {
		return [][]string{
			us2Dump(t, e.cfg.DataDir, `SELECT json_array(i.id, i.external_id, i.updated_at) FROM items i
				JOIN sources s ON s.id = i.source_id WHERE s.kind = 'codex' ORDER BY i.id`),
			us2Dump(t, e.cfg.DataDir, `SELECT json_array(r.id) FROM sync_runs r
				JOIN sources s ON s.id = r.source_id WHERE s.kind = 'codex' ORDER BY r.id`),
		}
	}
	before := codexRows()

	e.writeConfig(t, switches+"\n\n"+markdownTable, true)
	r := e.start(t, &us1Recorder{})
	us1CopySession(t, us2ClaudeFixture("dialog_bugfix.jsonl"),
		filepath.Join(e.home, ".claude", "projects", "C--Projects-late", lateClaude+".jsonl"),
		switchClaudeSession, lateClaude)
	us1CopySession(t, us2CodexFixture("codex_dialog.jsonl"),
		filepath.Join(e.home, ".codex", "sessions", "2026", "11", "29", "rollout-2026-11-29T09-00-00-"+lateCodex+".jsonl"),
		codexWiringSession, lateCodex)
	r.syncUntil(t, "the sync of the late Claude Code session", func() bool {
		return switchItemExists(t, e.cfg.DataDir, claudeCodeKind, lateClaude)
	})
	answer, err := us1Client(t, e).Sync(ctx, "")
	if err != nil {
		t.Fatalf("sync of all sources: %v", err)
	}
	if got := slices.Concat(answer.Started, answer.Busy, answer.Off); slices.Contains(got, codexName) {
		t.Errorf("sync answer = %+v, want the disabled source %s in no list", answer, codexName)
	}
	us1WriteNote(t, notes, "sixth.md", "Sixth note")
	r.syncUntil(t, "the sync of the sixth note", func() bool {
		return switchKindCounts(t, e.cfg.DataDir, markdownKind).items == 6
	})
	us2Stop(t, r, "run 4")

	if switchSourceRows(t, e.cfg.DataDir)[codexKind].Enabled {
		t.Error("the switch turned on a disabled source row")
	}
	for i, rows := range codexRows() {
		if !slices.Equal(rows, before[i]) {
			t.Errorf("codex rows of a disabled source changed: got %s, want %s", rows, before[i])
		}
	}
}
