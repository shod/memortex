package app

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Marker words of the team-only control set. The personal markers share the prefix
// teamOnlyPersonalPrefix, so one substring check finds every carder call that saw personal text.
const (
	teamOnlyPersonalPrefix = "zqpersonal"
	teamOnlyTeamSession    = "zqteamsess"
	teamOnlyPersonalSess   = "zqpersonalsess"
)

// teamOnlyProvider is a carder provider that counts its calls and keeps the input of each call.
// The answer is the one of mdLifeProvider.
//
// @created-by T033
type teamOnlyProvider struct {
	inner  mdLifeProvider
	mu     sync.Mutex
	inputs []string
}

// Name returns the fake name.
func (*teamOnlyProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (*teamOnlyProvider) Ready(context.Context) error { return nil }

// Call keeps the input and answers like mdLifeProvider.
func (p *teamOnlyProvider) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	p.mu.Lock()
	p.inputs = append(p.inputs, req.Input)
	p.mu.Unlock()
	return p.inner.Call(ctx, req)
}

// counts returns the number of all calls and the number of calls whose input holds personal text.
func (p *teamOnlyProvider) counts() (all, personal int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, in := range p.inputs {
		if strings.Contains(in, teamOnlyPersonalPrefix) {
			personal++
		}
	}
	return len(p.inputs), personal
}

// teamOnlyWriteSession writes a Claude Code session file with one user turn that holds marker.
// The lines are old, so the collector closes the segment at once.
func teamOnlyWriteSession(t *testing.T, projects, id, marker, cwd string, hour int) {
	t.Helper()
	dir := filepath.Join(projects, "teamonly")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC).Add(time.Duration(hour) * time.Hour)
	lines := controlSessionLines(t, controlSession{id: id, cwd: cwd}, start)
	lines = bytes.ReplaceAll(lines, []byte("Check the invoice export"), []byte("Check the "+marker+" export"))
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), lines, 0o600); err != nil {
		t.Fatal(err)
	}
}

// teamOnlyCount counts the rows of table (a fixed name of the caller) with a read-only database
// handle. It returns -1 when the database cannot be read yet.
func teamOnlyCount(dataDir, table string) int {
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		return -1
	}
	defer func() { _ = db.Close() }()
	queries := map[string]string{
		"items": `SELECT count(*) FROM items`,
		"cards": `SELECT count(*) FROM cards`,
	}
	var n int
	if err := db.QueryRowContext(context.Background(), queries[table]).Scan(&n); err != nil {
		return -1
	}
	return n
}

// teamOnlyRunDaemon runs the daemon on cfg until done reports true, then stops it and checks the
// exit code. While it waits, it triggers a sync of all sources twice a second, so the collectors
// retry after the gate has deferred them.
func teamOnlyRunDaemon(t *testing.T, cfg config.Config, prov *teamOnlyProvider, done func() bool) {
	t.Helper()
	var sched atomic.Pointer[scheduler.Scheduler]
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stderr bytes.Buffer
	exit := make(chan int, 1)
	hooks := &runHooks{
		tick: 20 * time.Millisecond, provider: prov,
		afterStart: func(s *scheduler.Scheduler, _ *store.Store) { sched.Store(s) },
	}
	go func() { exit <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()

	deadline := time.Now().Add(90 * time.Second)
	lastTrigger := time.Time{}
	for !done() {
		select {
		case code := <-exit:
			t.Fatalf("daemon ended with %d before the control set was collected\nstderr: %s", code, stderr.String())
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			raw, _ := os.ReadFile(config.LogPath(cfg.DataDir))
			t.Fatalf("control set not collected within 90s\nstderr: %s\nitems=%d cards=%d\n%s",
				stderr.String(), teamOnlyCount(cfg.DataDir, "items"), teamOnlyCount(cfg.DataDir, "cards"), raw)
		}
		if s := sched.Load(); s != nil && time.Since(lastTrigger) > 500*time.Millisecond {
			s.TriggerAll()
			lastTrigger = time.Now()
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	select {
	case code := <-exit:
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, stderr.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("daemon did not stop within 15s")
	}
}

// teamOnlyPersonalRows counts the rows with scope personal in each scoped table with one raw
// query for each table.
func teamOnlyPersonalRows(t *testing.T, dataDir string) map[string]int {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	out := map[string]int{}
	queries := map[string]string{
		"items":      `SELECT count(*) FROM items WHERE scope = 'personal'`,
		"segments":   `SELECT count(*) FROM segments WHERE scope = 'personal'`,
		"cards":      `SELECT count(*) FROM cards WHERE scope = 'personal'`,
		"entities":   `SELECT count(*) FROM entities WHERE scope = 'personal'`,
		"card_links": `SELECT count(*) FROM card_links WHERE scope = 'personal'`,
	}
	for table, q := range queries {
		var n int
		if err := db.QueryRowContext(t.Context(), q).Scan(&n); err != nil {
			t.Fatalf("count personal %s: %v", table, err)
		}
		out[table] = n
	}
	return out
}

// teamOnlyTeamItems counts the items with scope team whose source has the kind.
func teamOnlyTeamItems(t *testing.T, dataDir, kind string) int {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(t.Context(),
		`SELECT count(*) FROM items i JOIN sources s ON s.id = i.source_id
		 WHERE i.scope = 'team' AND s.kind = ?`, kind).Scan(&n); err != nil {
		t.Fatalf("count team items: %v", err)
	}
	return n
}

// teamOnlyDeletionRow returns the source kind and the item count of the only scope_deletions row.
func teamOnlyDeletionRow(t *testing.T, dataDir string) (kind string, items int) {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.QueryRowContext(t.Context(),
		`SELECT source_kind, items FROM scope_deletions`).Scan(&kind, &items); err != nil {
		t.Fatalf("read scope_deletions: %v", err)
	}
	return kind, items
}

// teamOnlySourceID returns the id of the source with the name.
func teamOnlySourceID(t *testing.T, st *store.Store, name string) int64 {
	t.Helper()
	srcs, err := st.ListSources(t.Context())
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	for _, s := range srcs {
		if s.Name == name {
			return s.ID
		}
	}
	t.Fatalf("source %q not found", name)
	return 0
}

// TestTeamOnlyControlSetEndToEnd is the end-to-end test of User Story 3 (SC-003, SC-006). The
// daemon runs in team-only mode on a new data folder with the control set: a Claude Code session
// in the allowlisted team repository, a markdown file in that repository, a markdown file in a
// mapped team folder (outside any repository), and a personal session (own repository) and a
// personal markdown folder. The collectors, the scope runner, the carder (a fake provider) and the store
// are real, and the daemon wires them as in production.
//
// After the daemon stops, the database (opened read-only) holds 0 personal rows in each table, and
// the provider never saw personal text. Then the team repository rule leaves the allowlist (which
// stays valid), one recompute runs, the repository source (session and markdown file) is gone and exactly one scope_deletions row
// exists with both items; the mapped folder file stays.
//
// @created-by T033
// @spec SC-003, SC-006
func TestTeamOnlyControlSetEndToEnd(t *testing.T) {
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")
	ctx := t.Context()

	// The default Claude Code root is read from the home folder: point it at a test folder.
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	projects := filepath.Join(home, ".claude", "projects")

	dataDir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dataDir) })

	teamRepo := makeGitRepo(t, mdControlLongName, "https://github.com/acme/team-kb.git")
	personalRepo, _ := controlRepo(t, "private", "https://github.com/me/private.git", "notes.md")
	teamFolder, personalFolder := mdControlLongDir(t), mdLifeRoot(t) // the mapped folder keeps the allowlist valid
	mdLifeWrite(t, personalFolder, "mine.md", "zqpersonalmd")
	// Two team markdown sources: a file inside the allowlisted repository (gate admits by the
	// repository rule) and a file in the mapped folder outside any repository (folder rule).
	mdLifeWrite(t, teamRepo, "team-note.md", "zqteamrepomd")
	mdLifeWrite(t, teamFolder, "folder-note.md", "zqteamfoldermd")
	teamOnlyWriteSession(t, projects, "sessteam", teamOnlyTeamSession, teamRepo, 0)
	teamOnlyWriteSession(t, projects, "sesspersonal", teamOnlyPersonalSess, personalRepo, 1)

	bundleDir := filepath.Join(t.TempDir(), "bundle")
	mdControlWriteBundle(t, bundleDir, true)

	cfg := config.Config{
		DataDir: dataDir, LogLevel: "info", InstanceMode: "team-only",
		BundlePath: bundleDir, BundleFolders: map[string]string{folderTeamName: teamFolder},
		MarkdownSources: []config.MarkdownSource{
			{Name: "mine", Path: personalFolder, Namespace: "personal"},
			{Name: "team-repo-md", Path: teamRepo, Namespace: "personal"},
			{Name: "team-folder-md", Path: teamFolder, Namespace: "personal"},
		},
	}

	// Short sessions must pass the collector filter; the daemon keeps these settings.
	seed, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := seed.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	// The gate defers every item until the scope runner holds a valid allowlist snapshot, and the
	// carder waits 60 s on an empty queue. So the daemon runs twice on the same data folder:
	// run 1 stores the team items (the test triggers syncs until the snapshot is valid), run 2
	// starts the carder on the pending team segments, as TestCarderEndToEnd does. Run 2 also
	// proves that the start check accepts a team-only database.
	prov := &teamOnlyProvider{}
	var stableSince time.Time
	teamOnlyRunDaemon(t, cfg, prov, func() bool {
		// The team item is stored; wait 2 s more, so a personal item that a broken gate
		// stores in a later pass would show up.
		if teamOnlyCount(dataDir, "items") != 3 {
			stableSince = time.Time{}
			return false
		}
		if stableSince.IsZero() {
			stableSince = time.Now()
		}
		return time.Since(stableSince) > 2*time.Second
	})
	teamOnlyRunDaemon(t, cfg, prov, func() bool { return teamOnlyCount(dataDir, "cards") >= 3 })

	// SC-003: 0 personal rows in each table, and 0 carder calls for personal text.
	ro, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open read-only: %v", err)
	}
	counts, err := ro.CountPersonal(ctx)
	if err != nil {
		t.Fatalf("count personal: %v", err)
	}
	if counts != (store.PersonalCounts{}) {
		t.Errorf("personal rows = %+v, want all 0", counts)
	}
	ccID := teamOnlySourceID(t, ro, "claude-code")
	if _, err := ro.GetItemByExternalID(ctx, ccID, "sesspersonal"); err == nil {
		t.Error("the personal session is stored")
	}
	if _, err := ro.GetItemByExternalID(ctx, ccID, "sessteam"); err != nil {
		t.Errorf("the team session is not stored: %v", err)
	}
	// The team markdown file (repository rule) and the file of the mapped folder (folder rule)
	// are stored as team; the personal markdown folder stores nothing.
	if n := teamOnlyTeamItems(t, cfg.DataDir, "markdown"); n != 2 {
		t.Errorf("team markdown items = %d, want 2 (repository file and mapped folder file)", n)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("close read-only store: %v", err)
	}
	for table, n := range teamOnlyPersonalRows(t, dataDir) {
		if n != 0 {
			t.Errorf("table %s holds %d personal rows, want 0", table, n)
		}
	}
	all, personal := prov.counts()
	if all < 1 {
		t.Errorf("carder calls = %d, want at least 1 (the team session)", all)
	}
	if personal != 0 {
		t.Errorf("carder calls with personal text = %d, want 0", personal)
	}
	if n := teamOnlyDeletionRows(t, dataDir); n != 0 {
		t.Fatalf("scope_deletions rows before the rule is removed = %d, want 0", n)
	}

	// SC-006: the team repository rule leaves the allowlist; the allowlist stays valid and keeps
	// the mapped folder. The session and the markdown file of the repository are two items of one
	// source, so they give exactly one scope_deletions row with the items summed.
	if err := os.WriteFile(filepath.Join(bundleDir, "sources.yaml"),
		[]byte("version: 1\nrepos: []\nfolders:\n  - "+folderTeamName+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = st.Close() }()
	runner := newScopeRunner(newFakeExportClock(), st, bundleDir, cfg.BundleFolders, discardLog())
	runner.teamOnly = true
	runner.recompute(ctx)

	if _, err := st.GetItemByExternalID(ctx, ccID, "sessteam"); err == nil {
		t.Error("the session of the source that stopped matching is still stored")
	}
	if n := teamOnlyTeamItems(t, dataDir, "markdown"); n != 1 {
		t.Errorf("team markdown items after the purge = %d, want 1 (the mapped folder file stays)", n)
	}
	if n := teamOnlyCount(dataDir, "items"); n != 1 {
		t.Errorf("items after the purge = %d, want 1", n)
	}
	if n := teamOnlyDeletionRows(t, dataDir); n != 1 {
		t.Fatalf("scope_deletions rows = %d, want 1", n)
	}
	if kind, items := teamOnlyDeletionRow(t, dataDir); kind != "repo" || items != 2 {
		t.Errorf("scope_deletions row = (%s, items %d), want (repo, items 2)", kind, items)
	}
}
