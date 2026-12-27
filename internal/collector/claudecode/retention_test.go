package claudecode

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T041
// @spec FR-024, FR-025

const (
	kindRetention   = "retention"
	kindRootMissing = "root_missing"
)

// claudeEnv is a collectorEnv whose root ends with .claude/projects.
type claudeEnv struct {
	*collectorEnv
	settings string // <home>/.claude/settings.json
}

// newClaudeEnv makes a root <home>/.claude/projects and an env that uses it.
func newClaudeEnv(t *testing.T) *claudeEnv {
	t.Helper()
	home := t.TempDir()
	root := filepath.Join(home, ".claude", "projects")
	e := newEnv(t, func(c *Config) { c.Roots = []string{root} })
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	e.root = root
	return &claudeEnv{collectorEnv: e, settings: filepath.Join(home, ".claude", "settings.json")}
}

// writeSettings writes the settings.json that belongs to the root.
func (e *claudeEnv) writeSettings(content string) {
	e.t.Helper()
	if err := writeFile(e.settings, []byte(content)); err != nil {
		e.t.Fatal(err)
	}
}

// checkRetention runs the retention check and fails on an error.
func (e *claudeEnv) checkRetention() {
	e.t.Helper()
	if err := e.c.checkRetention(e.t.Context()); err != nil {
		e.t.Fatalf("checkRetention: %v", err)
	}
}

// warning returns the active warning of the env source with the given kind.
func (e *collectorEnv) warning(kind string) (store.SourceWarning, bool) {
	e.t.Helper()
	all, err := e.store.ListWarnings(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, w := range all {
		if w.SourceID == e.srcID && w.Kind == kind {
			return w, true
		}
	}
	return store.SourceWarning{}, false
}

// wantWarning fails unless the source has the warning and its message holds
// every part in contains and none of notContains.
func (e *collectorEnv) wantWarning(kind string, contains []string, notContains ...string) {
	e.t.Helper()
	w, ok := e.warning(kind)
	if !ok {
		e.t.Fatalf("no %s warning; active kinds: %v", kind, e.warningKinds())
	}
	for _, part := range contains {
		if !strings.Contains(w.Message, part) {
			e.t.Errorf("%s message %q does not hold %q", kind, w.Message, part)
		}
	}
	for _, part := range notContains {
		if strings.Contains(w.Message, part) {
			e.t.Errorf("%s message %q must not hold %q", kind, w.Message, part)
		}
	}
}

// wantNoWarning fails when the source has the warning.
func (e *collectorEnv) wantNoWarning(kind, when string) {
	e.t.Helper()
	if slices.Contains(e.warningKinds(), kind) {
		e.t.Errorf("%s: unexpected %s warning", when, kind)
	}
}

// countWarnings returns how many active warnings of the kind the source has.
func (e *collectorEnv) countWarnings(kind string) int {
	e.t.Helper()
	n := 0
	for _, k := range e.warningKinds() {
		if k == kind {
			n++
		}
	}
	return n
}

// writeSettingsNextTo writes <parent of root>/settings.json.
func writeSettingsNextTo(t *testing.T, root, content string) {
	t.Helper()
	if err := writeFile(filepath.Join(filepath.Dir(filepath.Clean(root)), "settings.json"), []byte(content)); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRetentionRaisesWarningForBadSettings(t *testing.T) {
	cases := []struct {
		name    string
		content string
		missing bool // no settings file
		asDir   bool // settings.json is a folder
	}{
		{name: "missing file", missing: true},
		{name: "settings.json is a folder", asDir: true},
		{name: "empty file", content: ""},
		{name: "invalid JSON", content: "{not json"},
		{name: "not an object", content: "[1, 2]"},
		{name: "missing key", content: `{"theme": "dark"}`},
		{name: "null value", content: `{"cleanupPeriodDays": null}`},
		{name: "value is a string", content: `{"cleanupPeriodDays": "365"}`},
		{name: "zero", content: `{"cleanupPeriodDays": 0}`},
		{name: "default 30", content: `{"cleanupPeriodDays": 30}`},
		{name: "negative", content: `{"cleanupPeriodDays": -1}`},
		{name: "one below the limit", content: `{"cleanupPeriodDays": 364}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newClaudeEnv(t)
			switch {
			case tc.asDir:
				if err := os.MkdirAll(e.settings, 0o750); err != nil {
					t.Fatal(err)
				}
			case !tc.missing:
				e.writeSettings(tc.content)
			}
			e.checkRetention()
			e.wantWarning(kindRetention, []string{e.root})
		})
	}
}

func TestCheckRetentionClearsWarningWhenLongEnough(t *testing.T) {
	for _, content := range []string{
		`{"cleanupPeriodDays": 365}`,
		`{"theme": "dark", "cleanupPeriodDays": 3650}`,
	} {
		t.Run(content, func(t *testing.T) {
			e := newClaudeEnv(t)
			e.checkRetention() // no settings file: raises the warning
			e.wantWarning(kindRetention, []string{e.root})

			e.writeSettings(content)
			e.checkRetention()
			e.wantNoWarning(kindRetention, "settings with "+content)
		})
	}
}

func TestCheckRetentionRaisesAgainWhenValueDropsBelowLimit(t *testing.T) {
	e := newClaudeEnv(t)
	e.writeSettings(`{"cleanupPeriodDays": 400}`)
	e.checkRetention()
	e.wantNoWarning(kindRetention, "400 days")

	e.writeSettings(`{"cleanupPeriodDays": 30}`)
	e.checkRetention()
	e.wantWarning(kindRetention, []string{e.root})
}

func TestCheckRetentionKeepsOneWarningForRepeatedRuns(t *testing.T) {
	e := newClaudeEnv(t)
	e.checkRetention()
	e.checkRetention()
	if n := e.countWarnings(kindRetention); n != 1 {
		t.Errorf("retention warnings = %d, want 1", n)
	}
}

// The root must exist: a missing root gets only root_missing.
//
// @modified-by T044
func TestCheckRetentionAcceptsRootWithTrailingSeparator(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".claude", "projects")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(c *Config) { c.Roots = []string{root + string(filepath.Separator)} })
	writeSettingsNextTo(t, root, `{"cleanupPeriodDays": 10}`)
	if err := e.c.checkRetention(t.Context()); err != nil {
		t.Fatalf("checkRetention: %v", err)
	}
	e.wantWarning(kindRetention, []string{root})
}

func TestCheckRetentionSkipsRootThatIsNotClaudeProjects(t *testing.T) {
	root := filepath.Join(t.TempDir(), "other", "projects")
	e := newEnv(t, func(c *Config) { c.Roots = []string{root} })
	// A settings.json next to the root must not matter: the root is not a Claude Code folder.
	writeSettingsNextTo(t, root, `{"cleanupPeriodDays": 1}`)
	if err := e.c.checkRetention(t.Context()); err != nil {
		t.Fatalf("checkRetention: %v", err)
	}
	e.wantNoWarning(kindRetention, "root that does not end with .claude/projects")
}

// @modified-by T044
func TestCheckRetentionNamesOnlyTheRootWithTheProblem(t *testing.T) {
	good := filepath.Join(t.TempDir(), ".claude", "projects")
	bad := filepath.Join(t.TempDir(), ".claude", "projects")
	for _, root := range []string{good, bad} {
		if err := os.MkdirAll(root, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	e := newEnv(t, func(c *Config) { c.Roots = []string{good, bad} })
	writeSettingsNextTo(t, good, `{"cleanupPeriodDays": 730}`)
	writeSettingsNextTo(t, bad, `{"cleanupPeriodDays": 7}`)
	if err := e.c.checkRetention(t.Context()); err != nil {
		t.Fatalf("checkRetention: %v", err)
	}
	e.wantWarning(kindRetention, []string{bad}, good)
}

func TestCheckRetentionDoesNotChangeSettingsFile(t *testing.T) {
	e := newClaudeEnv(t)
	content := `{"cleanupPeriodDays": 30, "theme": "dark"}`
	e.writeSettings(content)
	old := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(e.settings, old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(e.settings)
	if err != nil {
		t.Fatal(err)
	}

	e.checkRetention()

	after, err := os.Stat(e.settings)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(e.settings)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Errorf("settings bytes changed: %q", got)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Errorf("settings mtime/size changed: %v/%d -> %v/%d",
			before.ModTime(), before.Size(), after.ModTime(), after.Size())
	}
}

func TestCheckRetentionDoesNotCreateSettingsFile(t *testing.T) {
	e := newClaudeEnv(t)
	e.checkRetention()
	if _, err := os.Stat(e.settings); !os.IsNotExist(err) {
		t.Errorf("settings.json must not be created, stat err = %v", err)
	}
}

func TestSyncFullRaisesAndClearsRetentionWarning(t *testing.T) {
	e := newClaudeEnv(t)
	e.writeSettings(`{"cleanupPeriodDays": 30}`)
	e.syncFull()
	e.wantWarning(kindRetention, []string{e.root})

	e.writeSettings(`{"cleanupPeriodDays": 365}`)
	e.syncFull()
	e.wantNoWarning(kindRetention, "SyncFull after the value is fixed")
}

func TestSyncRunsRetentionOnFirstSyncAfterStartOnly(t *testing.T) {
	e := newClaudeEnv(t)
	e.writeSettings(`{"cleanupPeriodDays": 30}`)

	c := e.newCollector() // a daemon start
	if _, err := c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	e.wantWarning(kindRetention, []string{e.root})

	// The value is fixed, but the next watcher sync does not look again.
	e.writeSettings(`{"cleanupPeriodDays": 365}`)
	if _, err := c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	e.wantWarning(kindRetention, []string{e.root})

	// A full sync looks again.
	if _, err := c.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("SyncFull: %v", err)
	}
	e.wantNoWarning(kindRetention, "SyncFull after the value is fixed")
}

func TestSyncRetentionProblemDoesNotStopFiles(t *testing.T) {
	e := newClaudeEnv(t)
	e.put(demoFolder, "sess-keep.jsonl", readFixture(t, "dialog_bugfix.jsonl"))
	e.writeSettings(`not json`)

	res := e.syncFull()

	e.wantWarning(kindRetention, []string{e.root})
	if res.Partial {
		t.Error("a retention problem must not make the run Partial")
	}
	if res.ItemsSeen == 0 {
		t.Error("the files must still be processed")
	}
}

func TestSyncRootMissingRaisesWarningAndOtherRootsRun(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such", "projects")
	e := newEnv(t, nil)
	e.cfg.Roots = []string{missing, e.root}
	e.c = e.newCollector()
	e.put(demoFolder, "sess-ok.jsonl", readFixture(t, "dialog_bugfix.jsonl"))

	res := e.syncFull()

	e.wantWarning(kindRootMissing, []string{missing}, e.root)
	if res.Partial {
		t.Error("a missing root must not make the run Partial")
	}
	if res.ItemsSeen == 0 {
		t.Error("the other root must still be processed")
	}
}

func TestSyncRootMissingIsClearedWhenRootAppears(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "later", "projects")
	e := newEnv(t, nil)
	e.cfg.Roots = []string{missing}
	e.c = e.newCollector()

	e.syncFull()
	e.wantWarning(kindRootMissing, []string{missing})

	if err := os.MkdirAll(missing, 0o750); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	e.wantNoWarning(kindRootMissing, "SyncFull after the root appears")
}

func TestSyncRootMissingKeepsOneWarningForRepeatedRuns(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such", "projects")
	e := newEnv(t, nil)
	e.cfg.Roots = []string{missing}
	e.c = e.newCollector()

	e.syncFull()
	e.syncFull()

	if n := e.countWarnings(kindRootMissing); n != 1 {
		t.Errorf("root_missing warnings = %d, want 1", n)
	}
}

func TestSyncRootMissingNamesAllMissingRoots(t *testing.T) {
	m1 := filepath.Join(t.TempDir(), "a", "projects")
	m2 := filepath.Join(t.TempDir(), "b", "projects")
	e := newEnv(t, nil)
	e.cfg.Roots = []string{m1, m2, e.root}
	e.c = e.newCollector()

	e.syncFull()

	e.wantWarning(kindRootMissing, []string{m1, m2}, e.root)
}

func TestSyncExistingRootRaisesNoRootMissingWarning(t *testing.T) {
	e := newEnv(t, nil)
	e.syncFull()
	e.wantNoWarning(kindRootMissing, "root that exists")
}

// A missing root is written to the log once with the root path, not on every
// run while it stays missing. When it is cleared and missing again, it is
// logged again.
//
// @created-by T044
// @spec FR-025, FR-026
func TestSyncRootMissingIsLoggedOnce(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such", "projects")
	e := newEnv(t, nil)
	e.cfg.Roots = []string{missing}
	e.c = e.newCollector()
	rec := e.recordLogs()

	e.syncFull()
	e.syncFull()
	logs := rec.warningLogs(kindRootMissing)
	if len(logs) != 1 {
		t.Fatalf("root_missing logs = %d, want 1; log:\n%s", len(logs), rec.text())
	}
	if !strings.Contains(logs[0].attrs["message"], missing) {
		t.Errorf("logged message %q does not name the root %q", logs[0].attrs["message"], missing)
	}

	if err := os.MkdirAll(missing, 0o750); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if err := os.RemoveAll(missing); err != nil {
		t.Fatal(err)
	}
	e.syncFull()
	if n := len(rec.warningLogs(kindRootMissing)); n != 2 {
		t.Errorf("root_missing logs after clear and raise again = %d, want 2", n)
	}
}

// A retention problem is written to the log once with the root path.
//
// @created-by T044
// @spec FR-024, FR-026
func TestSyncRetentionIsLoggedOnce(t *testing.T) {
	e := newClaudeEnv(t)
	e.writeSettings(`{"cleanupPeriodDays": 30}`)
	rec := e.recordLogs()

	e.syncFull()
	e.syncFull()
	logs := rec.warningLogs(kindRetention)
	if len(logs) != 1 {
		t.Fatalf("retention logs = %d, want 1; log:\n%s", len(logs), rec.text())
	}
	if !strings.Contains(logs[0].attrs["message"], e.root) {
		t.Errorf("logged message %q does not name the root %q", logs[0].attrs["message"], e.root)
	}
}

// A settings.json saved with a UTF-8 BOM (for example by Notepad) is valid.
//
// @created-by T044
// @spec FR-024
func TestCheckRetentionAcceptsSettingsWithBOM(t *testing.T) {
	e := newClaudeEnv(t)
	e.writeSettings("\xef\xbb\xbf" + `{"cleanupPeriodDays": 400}`)
	e.checkRetention()
	e.wantNoWarning(kindRetention, "settings.json with a BOM")
}

// On Windows folder names do not depend on case: .Claude\Projects is checked too.
//
// @created-by T044
// @spec FR-024
func TestCheckRetentionRootCaseOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("folder names depend on case outside Windows")
	}
	home := t.TempDir()
	root := filepath.Join(home, ".Claude", "Projects")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(c *Config) { c.Roots = []string{root} })
	writeSettingsNextTo(t, root, `{"cleanupPeriodDays": 30}`)
	if err := e.c.checkRetention(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.wantWarning(kindRetention, []string{root})
}

// A missing .claude/projects root gets only root_missing, not also retention.
//
// @created-by T044
// @spec FR-024, FR-025
func TestSyncMissingClaudeRootGetsOnlyRootMissing(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".claude", "projects")
	e := newEnv(t, func(c *Config) { c.Roots = []string{root} })

	e.syncFull()

	e.wantWarning(kindRootMissing, []string{root})
	e.wantNoWarning(kindRetention, "a missing root")
}
