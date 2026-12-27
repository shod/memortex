package app

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// failClosedProblemRe is the form of the first problem in scope_state.message.
var failClosedProblemRe = regexp.MustCompile(`^[^:\s]+:\d+:\d+: \S`)

// failClosedEnv is the real path of the fail-closed tests: a store, a collector, one team and
// one personal repository, a bundle folder outside both repositories, and one scope runner
// that lives through all cycles (like the daemon).
type failClosedEnv struct {
	ctx          context.Context
	st           *store.Store
	dataDir      string
	bundleDir    string // the same BundlePath for every cycle, like a user who edits the files
	runner       *scopeRunner
	logBuf       *bytes.Buffer
	collect      func()
	sessionsRoot string
	teamRoot     string
	personalRoot string
	teamFile     string
	personalFile string
	srcID        int64
	cards        map[string]int64 // session id -> card id
}

// newFailClosedEnv builds the env, collects one team and one personal session, stores a card
// for each, installs the `valid` bundle and runs one cycle. The team card is team afterwards.
func newFailClosedEnv(t *testing.T) *failClosedEnv {
	t.Helper()
	ctx := t.Context()
	e := &failClosedEnv{ctx: ctx, cards: map[string]int64{}, logBuf: &bytes.Buffer{}}

	var teamFile, personalFile string
	e.teamRoot, teamFile = controlRepo(t, "team-kb", "https://github.com/acme/kb.git", "notes.md")
	e.personalRoot, personalFile = controlRepo(t, "private", "https://github.com/me/private.git", "notes.md")
	e.teamFile, e.personalFile = teamFile, personalFile
	// The bundle folder is outside both repositories: the team mark comes from the pattern.
	e.bundleDir = filepath.Join(t.TempDir(), "bundle")
	e.setBundle(t, "valid")

	e.sessionsRoot = filepath.Join(t.TempDir(), "projects")
	if err := os.MkdirAll(filepath.Join(e.sessionsRoot, "failclosed"), 0o755); err != nil {
		t.Fatal(err)
	}

	e.dataDir = t.TempDir()
	cfg := config.Config{DataDir: e.dataDir, LogLevel: "info"}
	st, err := store.Open(ctx, config.StorePath(e.dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e.st = st
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	srcJSON := `{"roots":[` + jsonString(e.sessionsRoot) + `]}`
	e.srcID, err = st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, nil)(store.Source{ID: e.srcID, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	e.collect = func() {
		t.Helper()
		if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
			t.Fatalf("sync: %v", err)
		}
	}

	e.addSession(t, controlSession{id: "sessteam", cwd: e.teamRoot, reads: []string{teamFile}}, 0)
	e.addSession(t, controlSession{id: "sesspersonal", cwd: e.personalRoot, reads: []string{personalFile}}, 1)

	log := slog.New(slog.NewTextHandler(e.logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	// The valid fixture lists the folder team-notes: map it, so the good bundle has no problems.
	folders := map[string]string{"team-notes": t.TempDir()}
	e.runner = newScopeRunner(newFakeExportClock(), st, e.bundleDir, folders, log)
	e.cycle()
	e.assertTeamBack(t)
	return e
}

// addSession writes the session file, collects it and stores a fixed card for it.
func (e *failClosedEnv) addSession(t *testing.T, s controlSession, hour int) {
	t.Helper()
	start := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC).Add(time.Duration(hour) * time.Hour)
	path := filepath.Join(e.sessionsRoot, "failclosed", s.id+".jsonl")
	if err := os.WriteFile(path, controlSessionLines(t, s, start), 0o644); err != nil {
		t.Fatal(err)
	}
	e.collect()
	it, err := e.st.GetItemByExternalID(e.ctx, e.srcID, s.id)
	if err != nil {
		t.Fatalf("item %s: %v", s.id, err)
	}
	segs, err := e.st.ListSegmentsByItem(e.ctx, it.ID)
	if err != nil || len(segs) == 0 {
		t.Fatalf("segments of %s: %d, %v", s.id, len(segs), err)
	}
	ids, err := e.st.ApplyCardResult(e.ctx, store.CardResult{
		Batch: store.Batch{ID: segs[0].ID, ItemID: it.ID, Mode: "dialog", Segments: segs},
		Cards: []store.CardInput{{Card: store.Card{
			Type:       "decision",
			Title:      "Invoice deploy migration notes " + s.id,
			Summary:    "The invoice export, the deploy script and the migration plan were checked in " + s.id + ".",
			Keywords:   "invoice, deploy, migration, " + s.id,
			Questions:  "how does the invoice export work?\nhow is the deploy done?\nwhen does the migration run?",
			AtomsJSON:  `[{"type":"fact","text":"invoice deploy migration"}]`,
			AtomsText:  "fact: invoice deploy migration",
			Importance: 2, Model: "test-model", PromptVersion: 1,
		}}},
	})
	if err != nil || len(ids) != 1 {
		t.Fatalf("card of %s: ids = %v, err = %v", s.id, ids, err)
	}
	e.cards[s.id] = ids[0]
}

// setBundle replaces the files of the bundle folder with the files of a fixture of the bundle
// package. The folder name stays the same. The name "" deletes the folder.
func (e *failClosedEnv) setBundle(t *testing.T, fixture string) {
	t.Helper()
	if err := os.RemoveAll(e.bundleDir); err != nil {
		t.Fatalf("remove bundle folder: %v", err)
	}
	if fixture == "" {
		return
	}
	src := filepath.Join("..", "bundle", "testdata", fixture)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}
	if err := os.MkdirAll(e.bundleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range entries {
		raw, err := os.ReadFile(filepath.Join(src, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "{{") {
			t.Fatalf("fixture %s/%s has a placeholder; the test does not expand it", fixture, f.Name())
		}
		if err := os.WriteFile(filepath.Join(e.bundleDir, f.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// cycle runs one scope cycle.
func (e *failClosedEnv) cycle() { e.runner.recompute(e.ctx) }

// status reads scope_state.
func (e *failClosedEnv) status(t *testing.T) store.ScopeStatus {
	t.Helper()
	s, err := e.st.ScopeState(e.ctx)
	if err != nil {
		t.Fatalf("scope state: %v", err)
	}
	return s
}

// assertTeamBack checks that the team repository is team, the personal one is personal and the
// team search finds exactly the team card.
func (e *failClosedEnv) assertTeamBack(t *testing.T) {
	t.Helper()
	repos, err := e.st.ListScopeRepos(e.ctx)
	if err != nil {
		t.Fatalf("list scope repos: %v", err)
	}
	for _, r := range repos {
		want := scopePersonal
		if sameRoot(r.RootPath, e.teamRoot) {
			want = scopeTeam
		}
		if r.Scope != want {
			t.Errorf("repository %s: scope = %q (%q), want %q", r.RootPath, r.Scope, r.Reason, want)
		}
	}
	for _, word := range controlSetWords {
		got := sortedScopeIDs(controlSearch(t, e.dataDir, "team", word))
		if want := []int64{e.cards["sessteam"]}; !slices.Equal(got, want) {
			t.Errorf("search --scope team %q: card ids = %v, want %v", word, got, want)
		}
	}
}

// assertClosed checks the fail-closed state after a cycle with a broken bundle.
func (e *failClosedEnv) assertClosed(t *testing.T, lastOK *time.Time) {
	t.Helper()
	repos, err := e.st.ListScopeRepos(e.ctx)
	if err != nil || len(repos) < 2 {
		t.Fatalf("list scope repos: %d, %v", len(repos), err)
	}
	for _, r := range repos {
		if r.Scope != scopePersonal || r.Reason != scopeReasonInvalid {
			t.Errorf("repository %s: scope = %q, reason = %q; want personal, %q", r.RootPath, r.Scope, r.Reason, scopeReasonInvalid)
		}
	}
	for _, word := range controlSetWords {
		if rows := controlSearch(t, e.dataDir, "team", word); len(rows) != 0 {
			t.Errorf("FAIL OPEN: search --scope team %q returned %d cards while the bundle is invalid", word, len(rows))
		}
	}
	s := e.status(t)
	if s.BundleState != "invalid" {
		t.Errorf("scope_state.bundle_state = %q, want invalid", s.BundleState)
	}
	if !failClosedProblemRe.MatchString(s.Message) {
		t.Errorf("scope_state.message = %q, want <file>:<line>:<column>: <text>", s.Message)
	}
	if len(s.Problems) == 0 {
		t.Errorf("scope_state.problems_json is empty, want the problems")
	}
	if s.LastOKReadAt == nil || !s.LastOKReadAt.Equal(*lastOK) {
		t.Errorf("scope_state.last_ok_read_at = %v, want the time of the last good read %v", s.LastOKReadAt, *lastOK)
	}
	// FR-018: personal search keeps working.
	got := sortedScopeIDs(controlSearch(t, e.dataDir, "personal", "invoice"))
	if !slices.Contains(got, e.cards["sesspersonal"]) {
		t.Errorf("search --scope personal found %v, want the personal card %d", got, e.cards["sesspersonal"])
	}
}

// TestScopeFailClosed replaces a good bundle with each broken one, one at a time, and checks
// that one cycle makes everything personal, keeps the last good read time and keeps the
// personal search. Restoring the valid bundle brings the team cards back (US3 scenario 4).
//
// @created-by T029
// @spec FR-017
// @spec FR-018
func TestScopeFailClosed(t *testing.T) {
	e := newFailClosedEnv(t)
	good := e.status(t)
	if good.BundleState != "ok" || good.LastOKReadAt == nil {
		t.Fatalf("after the good cycle: state = %q, last_ok_read_at = %v; want ok and a time", good.BundleState, good.LastOKReadAt)
	}
	lastOK := *good.LastOKReadAt

	for _, fixture := range []string{"bad-yaml", "unknown-key", "bad-version", "no-sources", "missing-folder"} {
		t.Run(fixture, func(t *testing.T) {
			// The store writes times with a resolution of one second: wait, so that a wrongly
			// refreshed last_ok_read_at would differ from the last good one.
			time.Sleep(1100 * time.Millisecond)
			if fixture == "missing-folder" {
				e.setBundle(t, "")
			} else {
				e.setBundle(t, fixture)
			}
			e.cycle()
			e.assertClosed(t, &lastOK)

			e.setBundle(t, "valid")
			e.cycle()
			e.assertTeamBack(t)
			if s := e.status(t); s.BundleState != "ok" {
				t.Errorf("after restoring valid: bundle_state = %q, want ok", s.BundleState)
			} else if s.LastOKReadAt != nil {
				lastOK = *s.LastOKReadAt // a good read moves the time forward
			}
		})
	}
}

// TestScopeFailClosedCollectionKeepsWorking checks FR-018: while the bundle is invalid, a new
// session is still collected and stored, it is personal, and the personal search finds it.
//
// @created-by T029
// @spec FR-018
func TestScopeFailClosedCollectionKeepsWorking(t *testing.T) {
	e := newFailClosedEnv(t)
	e.setBundle(t, "bad-yaml")
	e.cycle()

	e.addSession(t, controlSession{id: "sessnewteamrepo", cwd: e.teamRoot, reads: []string{e.teamFile}}, 2)
	e.addSession(t, controlSession{id: "sessnewpersonal", cwd: e.personalRoot, reads: []string{e.personalFile}}, 3)
	e.cycle()

	got := sortedScopeIDs(controlSearch(t, e.dataDir, "personal", "invoice"))
	for _, id := range []string{"sessnewteamrepo", "sessnewpersonal"} {
		if !slices.Contains(got, e.cards[id]) {
			t.Errorf("search --scope personal lacks the card of %s (%d); found %v", id, e.cards[id], got)
		}
	}
	if rows := controlSearch(t, e.dataDir, "team", "invoice"); len(rows) != 0 {
		t.Errorf("FAIL OPEN: search --scope team returned %d cards while the bundle is invalid", len(rows))
	}

	// After the restore, only the team repository cards come back as team.
	e.setBundle(t, "valid")
	e.cycle()
	team := sortedScopeIDs(controlSearch(t, e.dataDir, "team", "invoice"))
	for _, id := range []string{"sessteam", "sessnewteamrepo"} {
		if !slices.Contains(team, e.cards[id]) {
			t.Errorf("after the restore, search --scope team lacks the card of %s (%d); found %v", id, e.cards[id], team)
		}
	}
	if slices.Contains(team, e.cards["sessnewpersonal"]) || slices.Contains(team, e.cards["sesspersonal"]) {
		t.Errorf("after the restore, search --scope team returned a personal card: %v", team)
	}
}

// TestScopeWidePatternStaysOK checks that a bundle with only warnings (wide patterns) has the
// state ok, the valid pattern still works and the problems are listed.
//
// @created-by T029
// @spec FR-017
func TestScopeWidePatternStaysOK(t *testing.T) {
	e := newFailClosedEnv(t)
	e.setBundle(t, "wide-pattern")
	e.cycle()

	s := e.status(t)
	if s.BundleState != "ok" {
		t.Errorf("bundle_state = %q, want ok", s.BundleState)
	}
	if len(s.Problems) == 0 {
		t.Errorf("problems_json is empty, want the wide patterns listed")
	}
	repos, err := e.st.ListScopeRepos(e.ctx)
	if err != nil {
		t.Fatalf("list scope repos: %v", err)
	}
	for _, r := range repos {
		if sameRoot(r.RootPath, e.teamRoot) && (r.Scope != scopeTeam || r.Reason != scopeReasonPatternPrefix+"github.com/acme/kb") {
			t.Errorf("team repository: scope = %q, reason = %q; want team via the valid pattern", r.Scope, r.Reason)
		}
	}
	e.assertTeamBack(t)
}

// TestScopeFailClosedLogsOncePerProblemSet checks that the same broken bundle gives one
// warning "bundle error" for each distinct problem set, however many cycles read it, and
// that a different problem set gives a new warning.
//
// @created-by T029
// @spec FR-017
func TestScopeFailClosedLogsOncePerProblemSet(t *testing.T) {
	e := newFailClosedEnv(t)
	count := func() int {
		n := 0
		for _, line := range strings.Split(e.logBuf.String(), "\n") {
			if strings.Contains(line, "level=WARN") && strings.Contains(line, `msg="bundle error"`) {
				n++
			}
		}
		return n
	}
	if n := count(); n != 0 {
		t.Fatalf("a good bundle logged %d bundle error warnings, want 0", n)
	}

	e.setBundle(t, "bad-yaml")
	e.cycle()
	e.cycle()
	first := count()
	if first == 0 {
		t.Fatalf("no `level=WARN msg=\"bundle error\"` line for a broken bundle; log:\n%s", e.logBuf.String())
	}
	for _, key := range []string{"file=", "line=", "column=", "error="} {
		if !strings.Contains(e.logBuf.String(), key) {
			t.Errorf("the bundle error line has no %s field; log:\n%s", key, e.logBuf.String())
		}
	}
	e.cycle()
	if n := count(); n != first {
		t.Errorf("same problem set: %d warnings after three cycles, want %d (one per problem)", n, first)
	}

	e.setBundle(t, "unknown-key")
	e.cycle()
	if n := count(); n <= first {
		t.Errorf("a different problem set: %d warnings, want more than %d", n, first)
	}
}

// TestScopeWidePatternLogsOnce checks that the warnings of a valid bundle (state ok) are
// logged once per problem set, not once per cycle.
//
// @created-by T030
// @spec FR-017
func TestScopeWidePatternLogsOnce(t *testing.T) {
	e := newFailClosedEnv(t)
	e.setBundle(t, "wide-pattern")
	e.cycle()
	first := strings.Count(e.logBuf.String(), `msg="bundle error"`)
	if first == 0 {
		t.Fatalf("no bundle error warning for wide patterns; log:\n%s", e.logBuf.String())
	}
	e.cycle()
	e.cycle()
	if n := strings.Count(e.logBuf.String(), `msg="bundle error"`); n != first {
		t.Errorf("same warnings: %d lines after three cycles, want %d", n, first)
	}
}
