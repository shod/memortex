package app

// Lifecycle tests of the markdown source (spec 031, user story 2). "Daemon start"
// is the start-time pair syncMarkdownSources + disableRemovedMarkdownSources
// (mdLifeStart), not the whole runDaemonWith: the full runtime needs a free
// port, the API and a real-time scheduler, and none of them is under test here.
// The jobs, the carder (with a fake provider that counts its calls), the store and
// the searcher are real. Time is a fake clock that the test advances by hand.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/collector/markdown"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
)

// mdLifeMarkerRE finds the unique word of a note in the carder input.
var mdLifeMarkerRE = regexp.MustCompile(`zq[a-z0-9]+`)

// mdLifeClock is a fake clock for the carder and the searcher.
//
// @created-by T027
type mdLifeClock struct {
	mu  sync.Mutex
	now time.Time
}

// Now returns the fake time.
func (c *mdLifeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

// After never fires: the carder pass under test does not wait.
func (*mdLifeClock) After(time.Duration) <-chan time.Time { return make(chan time.Time) }

// Advance moves the fake time forward.
func (c *mdLifeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

// mdLifeProvider is a carder provider that counts its calls and answers with one
// card whose title and keywords carry the unique word of the note.
//
// @created-by T027
type mdLifeProvider struct{ calls atomic.Int64 }

// Name returns the fake name.
func (*mdLifeProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (*mdLifeProvider) Ready(context.Context) error { return nil }

// Call counts the call and returns a valid answer for the first unique word of the input.
func (p *mdLifeProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.calls.Add(1)

	m := mdLifeMarkerRE.FindString(req.Input)
	if m == "" {
		m = "zqnone"
	}

	answer := map[string]any{
		"skip": false, "skip_reason": nil,
		"cards": []any{map[string]any{
			"card_type":  "note",
			"title":      "Note " + m,
			"summary":    "Summary of the note " + m + " with enough words to pass the check.",
			"keywords":   []string{m, "note", "markdown", "lifecycle", "folder"},
			"questions":  []string{"what is in the note " + m + "?", "where is the note " + m + " stored?"},
			"atoms":      []any{},
			"entities":   []any{},
			"importance": 2,
		}},
	}

	raw, err := json.Marshal(answer)
	if err != nil {
		return carder.Response{}, fmt.Errorf("marshal answer: %w", err)
	}

	return carder.Response{Text: string(raw), Model: req.Model, TokensIn: 10, TokensOut: 10, CostUSD: 0.0001, CostReported: true}, nil
}

// mdLifeEnv holds one store with a carder and a searcher on the fake clock.
//
// @created-by T027
type mdLifeEnv struct {
	st    *store.Store
	clk   *mdLifeClock
	prov  *mdLifeProvider
	card  *carder.Carder
	srch  *search.Searcher
	calls func() int
}

// newMdLifeEnv opens a store and builds the carder and the searcher.
//
// @created-by T027
func newMdLifeEnv(t *testing.T) *mdLifeEnv {
	t.Helper()

	st, _ := openCollectorsStore(t)
	// The default daily budget (300 cards) would stop the 1,000-file test.
	for k, v := range map[string]string{"budget.daily_cards": "100000", "budget.daily_usd": "1000"} {
		if err := st.SetSetting(t.Context(), k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}

	clk := &mdLifeClock{now: time.Now().UTC().Truncate(time.Second)}
	prov := &mdLifeProvider{}

	return &mdLifeEnv{
		st: st, clk: clk, prov: prov,
		card:  carder.New(st, prov, carder.WithClock(clk)),
		srch:  search.New(st, search.WithClock(clk.Now)),
		calls: func() int { return int(prov.calls.Load()) },
	}
}

// drain runs the carder until the queue is empty.
//
// @created-by T027
func (e *mdLifeEnv) drain(t *testing.T) {
	t.Helper()

	for range 5000 {
		took, err := e.card.RunOnce(t.Context())
		if err != nil {
			t.Fatalf("carder RunOnce: %v", err)
		}

		if !took {
			return
		}
	}

	t.Fatal("carder did not empty the queue in 5000 passes")
}

// find returns the search results for the unique word m in the personal namespace.
//
// @created-by T027
func (e *mdLifeEnv) find(t *testing.T, m string) []search.Result {
	t.Helper()

	res, err := e.srch.Search(t.Context(), search.Query{Text: m, Namespace: "personal", Limit: 20})
	if err != nil {
		t.Fatalf("search %q: %v", m, err)
	}

	return res
}

// start does what the daemon does at start for markdown: one row per config entry,
// then the disable step for rows without an entry. It returns the markdown rows by name.
//
// @created-by T027
// @spec FR-021
func (e *mdLifeEnv) start(t *testing.T, cfg config.Config) map[string]store.Source {
	t.Helper()

	if err := prepareMarkdownSources(t.Context(), e.st, cfg, e.clk.Now()); err != nil {
		t.Fatalf("prepare markdown sources: %v", err)
	}

	rows := map[string]store.Source{}
	for _, s := range listMarkdownSources(t, e.st) {
		rows[strings.TrimPrefix(s.Name, markdownNamePrefix)] = s
	}

	return rows
}

// job builds the scheduler job of a row, as a fresh daemon process does.
//
// @created-by T027
func (e *mdLifeEnv) job(t *testing.T, cfg config.Config, row store.Source) scheduler.Job {
	t.Helper()

	j, err := markdownFactory(e.st, cfg, nil)(row)
	if err != nil {
		t.Fatalf("markdown factory: %v", err)
	}

	return j
}

// run runs one full check of the job.
//
// @created-by T027
func (e *mdLifeEnv) run(t *testing.T, j scheduler.Job) scheduler.Result {
	t.Helper()

	r, err := j.Run(t.Context(), scheduler.TriggerManual)
	if err != nil {
		t.Fatalf("job run: %v", err)
	}

	return r
}

// mdLifeWrite writes the note file rel under root with a body that holds the unique word m.
//
// @created-by T027
func mdLifeWrite(t *testing.T, root, rel, m string) {
	t.Helper()

	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	body := "# Note " + m + "\n\n" + m + " is a unique word of this note.\n"
	if err := os.WriteFile(abs, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// mdLifeConfig returns a config with the entries name -> root folder.
//
// @created-by T027
func mdLifeConfig(t *testing.T, roots map[string]string) config.Config {
	t.Helper()

	var srcs []config.MarkdownSource

	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for k := range roots {
			if !yield(k) {
				return
			}
		}
	}) {
		srcs = append(srcs, config.MarkdownSource{Name: name, Path: roots[name], Namespace: "personal"})
	}

	return config.Config{DataDir: t.TempDir(), MarkdownSources: srcs}
}

// mdLifeRoot makes an empty note folder.
//
// @created-by T027
func mdLifeRoot(t *testing.T) string {
	t.Helper()

	root := filepath.Join(t.TempDir(), "notes")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}

	return root
}

// TestMarkdownLifecycleRemovedEntryDisablesSource checks that a config entry removed
// between two daemon starts disables its source; the cards stay and are stale (FR-021).
//
// @created-by T027
// @spec FR-021
func TestMarkdownLifecycleRemovedEntryDisablesSource(t *testing.T) {
	env := newMdLifeEnv(t)
	notesRoot, wikiRoot := mdLifeRoot(t), mdLifeRoot(t)
	mdLifeWrite(t, notesRoot, "a.md", "zqnotes1")
	mdLifeWrite(t, wikiRoot, "b.md", "zqwiki1")

	both := mdLifeConfig(t, map[string]string{"notes": notesRoot, "wiki": wikiRoot})

	rows := env.start(t, both)
	for _, name := range []string{"notes", "wiki"} {
		env.run(t, env.job(t, both, rows[name]))
	}

	env.drain(t)

	cardsBefore := countStoreCards(t, env.st)
	if cardsBefore != 2 {
		t.Fatalf("cards before restart = %d, want 2", cardsBefore)
	}

	// Second start: the wiki entry is gone from the config.
	onlyNotes := mdLifeConfig(t, map[string]string{"notes": notesRoot})
	rows = env.start(t, onlyNotes)

	if !rows["notes"].Enabled {
		t.Error("notes row is disabled, want enabled")
	}

	if rows["wiki"].Enabled {
		t.Error("wiki row is still enabled after its entry was removed")
	}

	if got := countStoreCards(t, env.st); got != cardsBefore {
		t.Errorf("cards after restart = %d, want %d (the cards stay)", got, cardsBefore)
	}

	wiki := env.find(t, "zqwiki1")
	if len(wiki) != 1 || wiki[0].StaleSince == nil {
		t.Errorf("wiki card = %+v, want one stale card", wiki)
	}

	notes := env.find(t, "zqnotes1")
	if len(notes) != 1 || notes[0].StaleSince != nil {
		t.Errorf("notes card = %+v, want one active card", notes)
	}
}

// countStoreCards returns the number of cards of the store.
//
// @created-by T027
func countStoreCards(t *testing.T, st *store.Store) int {
	t.Helper()

	cards, err := st.ListCards(t.Context(), store.CardFilter{})
	if err != nil {
		t.Fatalf("list cards: %v", err)
	}

	return len(cards)
}

// mdLifeSignature lists the stored files and the search state of each unique word.
//
// @created-by T027
func mdLifeSignature(t *testing.T, env *mdLifeEnv, sourceID int64, words []string) string {
	t.Helper()

	files, err := env.st.ListSourceFiles(t.Context(), sourceID)
	if err != nil {
		t.Fatalf("list source files: %v", err)
	}

	var lines []string

	for _, f := range files {
		lines = append(lines, fmt.Sprintf("file %s %s %s", f.Path, f.State, f.FileHash))
	}

	for _, w := range words {
		res := env.find(t, w)
		stale := 0

		for _, r := range res {
			if r.StaleSince != nil {
				stale++
			}
		}

		lines = append(lines, fmt.Sprintf("word %s cards=%d stale=%d", w, len(res), stale))
	}

	slices.Sort(lines)

	return strings.Join(lines, "\n")
}

// mdLifeChange runs one change set in a root: a.md is edited, b.md is deleted, d.md is added.
//
// @created-by T027
func mdLifeChange(t *testing.T, root string) (changed []string) {
	t.Helper()

	mdLifeWrite(t, root, "a.md", "zqa2")

	if err := os.Remove(filepath.Join(root, "b.md")); err != nil {
		t.Fatalf("remove b.md: %v", err)
	}

	mdLifeWrite(t, root, "d.md", "zqd1")

	for _, n := range []string{"a.md", "b.md", "d.md"} {
		changed = append(changed, filepath.Join(root, n))
	}

	return changed
}

// TestMarkdownLifecycleStoppedChangesMatchLiveEvents checks that files changed while
// the daemon was stopped are found by the first SyncFull after the start, with the same
// results as live events (FR-020). Scenario "live" keeps one collector and sends the
// changed paths (MarkDirty + SyncDirty); scenario "stopped" builds a fresh job after the change.
//
// @created-by T027
// @spec FR-020
func TestMarkdownLifecycleStoppedChangesMatchLiveEvents(t *testing.T) {
	words := []string{"zqa1", "zqa2", "zqb1", "zqc1", "zqd1"}
	want := strings.Join([]string{
		"word zqa1 cards=0 stale=0", "word zqa2 cards=1 stale=0", "word zqb1 cards=1 stale=1",
		"word zqc1 cards=1 stale=0", "word zqd1 cards=1 stale=0",
	}, "\n")

	scenario := func(t *testing.T, live bool) string {
		t.Helper()

		env := newMdLifeEnv(t)
		root := mdLifeRoot(t)
		mdLifeWrite(t, root, "a.md", "zqa1")
		mdLifeWrite(t, root, "b.md", "zqb1")
		mdLifeWrite(t, root, "c.md", "zqc1")

		cfg := mdLifeConfig(t, map[string]string{"notes": root})
		row := env.start(t, cfg)["notes"]

		var collector *markdown.Collector

		if live {
			mcfg, err := markdown.ParseConfig(row.ConfigJSON)
			if err != nil {
				t.Fatalf("parse config: %v", err)
			}

			collector, err = markdown.New(markdown.Options{SourceID: row.ID, Root: root, Config: mcfg, Store: env.st})
			if err != nil {
				t.Fatalf("new collector: %v", err)
			}

			if _, err := collector.Sync(t.Context(), markdown.SyncFull); err != nil {
				t.Fatalf("first sync: %v", err)
			}
		} else {
			env.run(t, env.job(t, cfg, row))
		}

		env.drain(t)

		changed := mdLifeChange(t, root)

		if live {
			collector.MarkDirty(changed)

			if _, err := collector.Sync(t.Context(), markdown.SyncDirty); err != nil {
				t.Fatalf("dirty sync: %v", err)
			}
		} else {
			// The daemon was stopped: a new start builds a new job and runs one full check.
			row = env.start(t, cfg)["notes"]
			env.run(t, env.job(t, cfg, row))
		}

		env.drain(t)

		return mdLifeSignature(t, env, row.ID, words)
	}

	stopped := scenario(t, false)
	live := scenario(t, true)

	if !strings.Contains(stopped, want) {
		t.Errorf("stopped-daemon result:\n%s\nwant the word lines:\n%s", stopped, want)
	}

	if stopped != live {
		t.Errorf("stopped-daemon result differs from live events\nstopped:\n%s\nlive:\n%s", stopped, live)
	}
}

// TestMarkdownLifecycleUnchangedAndMovedFilesCostNoLLMCall checks SC-002 and SC-003 on
// 1,000 files: a second pass over unchanged files makes 0 LLM calls, and a move of 100 files
// makes 0 LLM calls and keeps 100% of their cards (the same item, the same card).
//
// @created-by T027
// @spec SC-002
// @spec SC-003
func TestMarkdownLifecycleUnchangedAndMovedFilesCostNoLLMCall(t *testing.T) {
	if testing.Short() {
		t.Skip("creates 1,000 files and runs the carder on them")
	}

	const total, moved = 1000, 100

	started := time.Now()
	env := newMdLifeEnv(t)
	root := mdLifeRoot(t)

	for i := range total {
		mdLifeWrite(t, root, fmt.Sprintf("d%02d/n%04d.md", i%10, i), fmt.Sprintf("zqn%04d", i))
	}

	cfg := mdLifeConfig(t, map[string]string{"notes": root})
	row := env.start(t, cfg)["notes"]
	job := env.job(t, cfg, row)

	env.run(t, job)
	env.drain(t)
	t.Logf("first pass and carding of %d files: %v", total, time.Since(started))

	if got := env.calls(); got != total {
		t.Fatalf("LLM calls after the first pass = %d, want %d (one per file)", got, total)
	}

	// SC-002: a second pass over unchanged files.
	r := env.run(t, job)
	env.drain(t)

	if r.ItemsNew != 0 || r.ItemsUpdated != 0 || r.SegmentsNew != 0 {
		t.Errorf("second pass result = %+v, want no new or updated item and no new segment", r)
	}

	if got := env.calls(); got != total {
		t.Errorf("LLM calls after the second pass = %d, want %d (0 new calls)", got, total)
	}

	// SC-003: move 100 files to another folder.
	files, err := env.st.ListSourceFiles(t.Context(), row.ID)
	if err != nil {
		t.Fatalf("list source files: %v", err)
	}

	if len(files) != total {
		t.Fatalf("stored files = %d, want %d", len(files), total)
	}

	slices.SortFunc(files, func(a, b store.SourceFile) int { return strings.Compare(a.Path, b.Path) })

	itemOf := map[string]int64{} // new path -> item id before the move

	for _, f := range files[:moved] {
		newRel := "moved/" + path.Base(f.Path)

		if err := os.MkdirAll(filepath.Join(root, "moved"), 0o750); err != nil {
			t.Fatalf("mkdir moved: %v", err)
		}

		if err := os.Rename(filepath.Join(root, filepath.FromSlash(f.Path)), filepath.Join(root, filepath.FromSlash(newRel))); err != nil {
			t.Fatalf("move %s: %v", f.Path, err)
		}

		itemOf[newRel] = *f.ItemID
	}

	r = env.run(t, job)
	env.drain(t)

	if r.ItemsNew != 0 {
		t.Errorf("move result = %+v, want no new item", r)
	}

	if got := env.calls(); got != total {
		t.Errorf("LLM calls after the move = %d, want %d (0 new calls)", got, total)
	}

	if got := countStoreCards(t, env.st); got != total {
		t.Errorf("cards after the move = %d, want %d", got, total)
	}

	after, err := env.st.ListSourceFiles(t.Context(), row.ID)
	if err != nil {
		t.Fatalf("list source files after the move: %v", err)
	}

	byPath := map[string]store.SourceFile{}
	for _, f := range after {
		byPath[f.Path] = f
	}

	kept := 0

	for newRel, id := range itemOf {
		f, ok := byPath[newRel]
		if !ok || f.State != "active" || f.ItemID == nil || *f.ItemID != id {
			continue
		}

		cards, err := env.st.ListCards(t.Context(), store.CardFilter{ItemID: id})
		if err != nil || len(cards) != 1 {
			continue
		}

		kept++
	}

	if kept != moved {
		t.Errorf("moved files that kept the item and the card = %d of %d, want 100%%", kept, moved)
	}

	t.Logf("whole test with %d files: %v", total, time.Since(started))
}

// TestMarkdownLifecycleNewFileFoundWithinFiveMinutes checks SC-001 with a fake clock: a file
// added to the folder (as after git pull) is found by the next full check, carded by the fake
// provider and returned by search within 5 simulated minutes. The test plays the scheduler:
// it advances the clock by the sync interval of the source row and runs the job.
//
// @created-by T027
// @spec SC-001
func TestMarkdownLifecycleNewFileFoundWithinFiveMinutes(t *testing.T) {
	const limit = 5 * time.Minute

	env := newMdLifeEnv(t)
	root := mdLifeRoot(t)

	for i := range 3 {
		mdLifeWrite(t, root, fmt.Sprintf("old%d.md", i), fmt.Sprintf("zqold%d", i))
	}

	cfg := mdLifeConfig(t, map[string]string{"notes": root})
	row := env.start(t, cfg)["notes"]
	job := env.job(t, cfg, row)

	env.run(t, job)
	env.drain(t)

	interval := time.Duration(row.SyncIntervalS) * time.Second
	if interval <= 0 || interval > limit {
		t.Fatalf("sync interval = %v, want 0 < interval <= %v", interval, limit)
	}

	// The file arrives (git pull); nothing has checked the folder yet.
	mdLifeWrite(t, root, "docs/pulled.md", "zqpulled1")

	if got := env.find(t, "zqpulled1"); len(got) != 0 {
		t.Fatalf("pulled file is found before any check: %+v", got)
	}

	begin := env.clk.Now()
	callsBefore := env.calls()
	found := false

	for env.clk.Now().Sub(begin) < limit && !found {
		env.clk.Advance(interval)
		env.run(t, job)
		env.drain(t)

		found = len(env.find(t, "zqpulled1")) == 1
	}

	if !found {
		t.Fatalf("pulled file is not found by search within %v of simulated time", limit)
	}

	if got := env.clk.Now().Sub(begin); got > limit {
		t.Errorf("found after %v, want within %v", got, limit)
	}

	if got := env.calls() - callsBefore; got != 1 {
		t.Errorf("LLM calls for the pulled file = %d, want 1", got)
	}
}
