package app

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
)

// backfillEnv is a seeded data folder plus the folders used as session cwd values.
//
// @created-by T011
type backfillEnv struct {
	dataDir string
	cwdRoot string // parent of every cwd folder used in the seed
}

// seedBackfillApp creates a store with three sessions that have a cwd in two
// folders and no project. The folders do not need to exist.
//
// @created-by T011
// @spec FR-006
func seedBackfillApp(t *testing.T) backfillEnv {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// Seed with the identity that the command loads, so the cards are own cards for it.
	_, instOpt, err := loadInstance(config.Config{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	src, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "bf", Enabled: true, SyncIntervalS: 300})
	if err != nil {
		t.Fatal(err)
	}
	cwdRoot := filepath.Join(root, "work-folders")
	at := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	for i, folder := range []string{"alpha-app", "alpha-app", "beta-app"} {
		meta, err := json.Marshal(map[string]string{"cwd": filepath.Join(cwdRoot, folder)})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.CreateItem(ctx, store.Item{
			SourceID: src, ExternalID: "bf-" + strconv.Itoa(i), Kind: "session",
			MetaJSON: string(meta), OccurredAt: at, StartedAt: &at,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return backfillEnv{dataDir: dataDir, cwdRoot: cwdRoot}
}

// runBackfill calls Main for backfill-projects with MEMORTEX_DATA_DIR set.
//
// @created-by T011
func runBackfill(dataDir string, args ...string) (code int, stdout, stderr string) {
	base := filepath.Join(filepath.Dir(dataDir), "cfg-base")
	env := func(key string) string {
		switch key {
		case "MEMORTEX_DATA_DIR":
			return dataDir
		case "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			return base
		}
		return ""
	}
	var out, errOut bytes.Buffer
	code = Main(append([]string{"backfill-projects"}, args...), &out, &errOut, env)
	return code, out.String(), errOut.String()
}

// TestBackfillProjectsListedInHelp checks that the top-level help lists the command.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsListedInHelp(t *testing.T) {
	code, stdout, _ := runMain(t, "--help")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d", code, ExitOK)
	}
	if !strings.Contains(stdout, "backfill-projects") {
		t.Errorf("help lacks backfill-projects:\n%s", stdout)
	}
}

// TestBackfillProjectsFlagsParse checks that --dry-run and --json parse and
// that the command help shows them.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsFlagsParse(t *testing.T) {
	code, stdout, stderr := runMain(t, "backfill-projects", "-h")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
	for _, want := range []string{"backfill-projects [--dry-run] [--json]", "-dry-run", "-json"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("command help lacks %q:\n%s", want, stdout)
		}
	}
	e := seedBackfillApp(t)
	if code, _, stderr := runBackfill(e.dataDir, "--dry-run", "--json"); code != ExitOK {
		t.Errorf("--dry-run --json: exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
}

// TestBackfillProjectsTextOutput checks the five text lines of the contract.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsTextOutput(t *testing.T) {
	e := seedBackfillApp(t)
	code, stdout, stderr := runBackfill(e.dataDir)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("output has %d lines, want 5:\n%s", len(lines), stdout)
	}
	want := []string{
		"projects created: 2",
		"items linked:     3",
		"cards linked:     0",
		"items skipped:    0",
		"backup:           ",
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], w) {
			t.Errorf("line %d = %q, want prefix %q", i+1, lines[i], w)
		}
	}
	if strings.Contains(stdout, e.cwdRoot) {
		t.Errorf("output holds a session folder path:\n%s", stdout)
	}
}

// TestBackfillProjectsTextBackupNone checks that a dry run prints backup "none"
// and no folder path.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsTextBackupNone(t *testing.T) {
	e := seedBackfillApp(t)
	code, stdout, stderr := runBackfill(e.dataDir, "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
	if got := textValue(stdout, "backup:"); got != "none" {
		t.Errorf("backup = %q, want none (a dry run makes no backup)", got)
	}
	for _, p := range []string{e.cwdRoot, e.dataDir} {
		if strings.Contains(stdout, p) {
			t.Errorf("output holds the folder path %q:\n%s", p, stdout)
		}
	}
}

// TestBackfillProjectsJSONOutput checks the exact JSON key set and the counts.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsJSONOutput(t *testing.T) {
	e := seedBackfillApp(t)
	code, stdout, stderr := runBackfill(e.dataDir, "--json", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout)
	}
	want := []string{"backup", "cards_linked", "dry_run", "items_linked", "items_skipped", "projects_created"}
	if got := sortedKeys(m); !slices.Equal(got, want) {
		t.Errorf("JSON keys = %v, want %v", got, want)
	}
	if m["projects_created"] != float64(2) || m["items_linked"] != float64(3) {
		t.Errorf("counts = %v / %v, want 2 / 3", m["projects_created"], m["items_linked"])
	}
	if m["dry_run"] != true {
		t.Errorf("dry_run = %v, want true", m["dry_run"])
	}
	if strings.Contains(stdout, e.cwdRoot) {
		t.Errorf("JSON holds a session folder path:\n%s", stdout)
	}
}

// TestBackfillProjectsLockHeld checks that a held single-instance lock gives the
// contract message on stderr and ExitAlreadyRunning, with nothing on stdout.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsLockHeld(t *testing.T) {
	e := seedBackfillApp(t)
	lock, err := platform.AcquireLock(config.LockPath(e.dataDir))
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer func() { _ = lock.Release() }()

	code, stdout, stderr := runBackfill(e.dataDir)
	if code != ExitAlreadyRunning {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitAlreadyRunning, stderr)
	}
	if got := strings.TrimSpace(stderr); got != "the daemon is running; stop it first" {
		t.Errorf("stderr = %q, want the contract message", got)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
}

// TestBackfillProjectsCommandDirect calls the command function without the
// dispatcher: it must return ExitOK for a seeded store.
//
// @created-by T011
// @spec FR-006
func TestBackfillProjectsCommandDirect(t *testing.T) {
	e := seedBackfillApp(t)
	fs := flag.NewFlagSet("backfill-projects", flag.ContinueOnError)
	fs.Bool("dry-run", false, "")
	fs.Bool("json", false, "")
	if err := fs.Parse([]string{"--dry-run"}); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Config: config.Config{DataDir: e.dataDir, LogLevel: "info"}, Flags: fs}
	if code := backfillProjectsCommand(t.Context(), env, nil); code != ExitOK {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, ExitOK, errOut.String())
	}
}

// e2eBackfillCwds are the session folders of the end-to-end test: Windows and
// POSIX paths, different case or place with the same slug, a sub folder, and
// folders that give no project. The "<home>" entry is replaced by the fixed
// home folder of the test; "" means a session with no cwd at all.
//
// @created-by T014
var e2eBackfillCwds = []string{
	`C:\Projects\Tripbot`,
	`D:\work\tripbot`,
	`c:\projects\tripbot\`,
	`C:/Projects/tripbot`,
	`C:\Projects\tripbot\web`,
	`/home/user/Scribe`,
	`/srv/scribe`,
	`/home/user/scribe/`,
	`C:\Projects\my app.v2`,
	`C:\Projects\Projét`,
	`D:\Projét`,
	`C:\`,
	`\\server\share`,
	`<home>`,
	``,
	`.`,
	`C:\Projects\[REDACTED:token]`,
	`/opt/Alpha`,
	`/opt/alpha`,
	`E:\code\alpha`,
	`/var/www/beta`,
	`C:\Projects\Gamma`,
	`/tmp/gamma-two`,
}

// TestBackfillProjectsEndToEnd seeds 23 sessions in many folders, runs the
// command twice and checks the projects, the item and card links, the backup
// file and that the second run changes nothing.
//
// @created-by T014
// @spec FR-006
// @spec SC-001
func TestBackfillProjectsEndToEnd(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "fake-home")
	// os.UserHomeDir reads USERPROFILE on Windows and HOME elsewhere.
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// Seed with the identity that the command loads, so the cards are own cards for it.
	_, instOpt, err := loadInstance(config.Config{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "e2e", Enabled: true, SyncIntervalS: 300})
	if err != nil {
		t.Fatal(err)
	}
	if len(e2eBackfillCwds) != 23 {
		t.Fatalf("case table has %d cwd values, want 23", len(e2eBackfillCwds))
	}

	at := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	wantSlug := map[int64]string{} // item ID -> expected slug ("" = no project)
	cardItem := map[int64]int64{}  // card ID -> item ID
	slugs := map[string]bool{}
	wantSkipped := 0
	for i, raw := range e2eBackfillCwds {
		cwd := raw
		if cwd == "<home>" {
			cwd = home
		}
		meta := "{}"
		if cwd != "" {
			b, err := json.Marshal(map[string]string{"cwd": cwd})
			if err != nil {
				t.Fatal(err)
			}
			meta = string(b)
		}
		id, err := s.CreateItem(ctx, store.Item{
			SourceID: src, ExternalID: "e2e-" + strconv.Itoa(i), Kind: "session",
			MetaJSON: meta, OccurredAt: at, StartedAt: &at,
		})
		if err != nil {
			t.Fatal(err)
		}
		ref, ok := store.ProjectFromCwd(cwd, store.ProjectRules{Home: home})
		if ok {
			wantSlug[id] = ref.Slug
			slugs[ref.Slug] = true
		} else {
			wantSlug[id] = ""
			wantSkipped++ // every item without a usable cwd is counted as skipped
		}
		// Every item gets one card; every third item gets a second one.
		for seq := 0; seq < 1+i%3/2; seq++ {
			cid, err := s.CreateCard(ctx, store.Card{
				ItemID: id, Seq: seq, Type: "note", Title: "card " + strconv.Itoa(i),
				Summary: "summary " + strconv.Itoa(i), Importance: 1, OccurredAt: at,
			})
			if err != nil {
				t.Fatal(err)
			}
			cardItem[cid] = id
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if len(slugs) == 0 || len(slugs) > 23 {
		t.Fatalf("expected distinct slugs = %d, want 1..23", len(slugs))
	}

	type report struct {
		ProjectsCreated int    `json:"projects_created"`
		ItemsLinked     int    `json:"items_linked"`
		CardsLinked     int    `json:"cards_linked"`
		ItemsSkipped    int    `json:"items_skipped"`
		Backup          string `json:"backup"`
	}
	run := func() report {
		t.Helper()
		code, stdout, stderr := runBackfill(dataDir, "--json")
		if code != ExitOK {
			t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
		}
		var r report
		if err := json.Unmarshal([]byte(stdout), &r); err != nil {
			t.Fatalf("invalid JSON: %v\n%s", err, stdout)
		}
		return r
	}
	backups := func() []string {
		t.Helper()
		m, err := filepath.Glob(filepath.Join(dataDir, "*.pre-projects.*.bak"))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	// Run 1.
	r1 := run()
	if r1.ProjectsCreated != len(slugs) {
		t.Errorf("projects created = %d, want %d (distinct slugs)", r1.ProjectsCreated, len(slugs))
	}
	if r1.ProjectsCreated > 23 {
		t.Errorf("projects created = %d, want <= 23 (SC-001)", r1.ProjectsCreated)
	}
	wantLinked := 0
	for _, sl := range wantSlug {
		if sl != "" {
			wantLinked++
		}
	}
	if r1.ItemsLinked != wantLinked {
		t.Errorf("items linked = %d, want %d", r1.ItemsLinked, wantLinked)
	}
	if r1.ItemsSkipped != wantSkipped {
		t.Errorf("items skipped = %d, want %d", r1.ItemsSkipped, wantSkipped)
	}
	if r1.Backup == "none" || r1.Backup == "" {
		t.Errorf("backup = %q, want a backup name after a real run", r1.Backup)
	}
	if got := backups(); len(got) != 1 {
		t.Fatalf("backup files after run 1 = %v, want exactly one", got)
	}

	ro, err := store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	projects, err := ro.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != len(slugs) {
		t.Errorf("projects in store = %d, want %d", len(projects), len(slugs))
	}
	slugByProject := map[int64]string{}
	for _, p := range projects {
		slugByProject[p.ID] = p.Slug
		if !slugs[p.Slug] {
			t.Errorf("unexpected project slug %q", p.Slug)
		}
	}
	itemProject := map[int64]*int64{}
	for id, want := range wantSlug {
		it, err := ro.GetItem(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		itemProject[id] = it.ProjectID
		switch {
		case want == "" && it.ProjectID != nil:
			t.Errorf("item %d has project %q, want none", id, slugByProject[*it.ProjectID])
		case want != "" && it.ProjectID == nil:
			t.Errorf("item %d has no project, want %q", id, want)
		case want != "" && slugByProject[*it.ProjectID] != want:
			t.Errorf("item %d project = %q, want %q", id, slugByProject[*it.ProjectID], want)
		}
	}
	for cid, iid := range cardItem {
		c, err := ro.GetCard(ctx, cid)
		if err != nil {
			t.Fatal(err)
		}
		want := itemProject[iid]
		switch {
		case want == nil && c.ProjectID != nil:
			t.Errorf("card %d has a project, but its item has none", cid)
		case want != nil && (c.ProjectID == nil || *c.ProjectID != *want):
			t.Errorf("card %d project does not match the project of item %d", cid, iid)
		}
	}

	// Run 2: nothing new is created or linked. The skipped count stays the same
	// because those sessions still have no usable folder.
	r2 := run()
	if r2.ProjectsCreated != 0 || r2.ItemsLinked != 0 || r2.CardsLinked != 0 {
		t.Errorf("run 2 counts = %+v, want zero created and linked", r2)
	}
	if r2.ItemsSkipped != wantSkipped {
		t.Errorf("run 2 items skipped = %d, want %d", r2.ItemsSkipped, wantSkipped)
	}
	if r2.Backup != "none" {
		t.Errorf("run 2 backup = %q, want none", r2.Backup)
	}
	if got := backups(); len(got) != 1 {
		t.Errorf("backup files after run 2 = %v, want exactly one", got)
	}
}

// TestBackfillProjectsWorktreeRootsFromConfig writes a config file with
// worktree_roots, seeds one Orca worktree item and one Claude Code worktree
// item, runs the command and checks that both go to the main projects.
//
// @created-by T013
// @spec FR-006
// @spec FR-009
func TestBackfillProjectsWorktreeRootsFromConfig(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "fake-home")
	// os.UserHomeDir reads USERPROFILE on Windows and HOME elsewhere.
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	cfgPath := filepath.Join(root, "config.toml")
	// A TOML literal string (single quotes) keeps the backslashes as they are.
	cfgText := `[projects]
worktree_roots = ['C:\Work\orca']
`
	if err := os.WriteFile(cfgPath, []byte(cfgText), 0o600); err != nil {
		t.Fatal(err)
	}

	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// Seed with the identity that the command loads, so the cards are own cards for it.
	_, instOpt, err := loadInstance(config.Config{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "wt", Enabled: true, SyncIntervalS: 300})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	for i, cwd := range []string{
		`C:\Work\orca\personal-devkit\Workflow`,
		`C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539`,
	} {
		meta, err := json.Marshal(map[string]string{"cwd": cwd})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.CreateItem(ctx, store.Item{
			SourceID: src, ExternalID: "wt-" + strconv.Itoa(i), Kind: "session",
			MetaJSON: string(meta), OccurredAt: at, StartedAt: &at,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runBackfill(dataDir, "--json", "--config", cfgPath, "--data-dir", dataDir)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr)
	}
	var rep struct {
		ProjectsCreated int `json:"projects_created"`
		ItemsLinked     int `json:"items_linked"`
	}
	if err := json.Unmarshal([]byte(stdout), &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout)
	}
	if rep.ProjectsCreated != 2 || rep.ItemsLinked != 2 {
		t.Errorf("report = %+v, want 2 projects created and 2 items linked", rep)
	}

	s, err = store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	projects, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, p := range projects {
		slugs = append(slugs, p.Slug)
	}
	if want := []string{"personal-devkit", "stargazer"}; !slices.Equal(slugs, want) {
		t.Errorf("project slugs = %v, want %v", slugs, want)
	}
}
