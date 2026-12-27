package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/search"
)

// mdControlWord is a word that the card of every file of the control set contains (the fake
// carder puts it in the keywords). A search for it must never return a personal card when it
// asks for the team scope.
const mdControlWord = "lifecycle"

// mdControlWriteBundle writes a valid bundle folder. The allowlist names the repository
// github.com/acme/team-kb and, when withFolder is true, the folder name folderTeamName.
// The call overwrites the files of an earlier call, so the test can change the allowlist.
func mdControlWriteBundle(t *testing.T, dir string, withFolder bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sources := "version: 1\nrepos:\n  - github.com/acme/team-kb\nfolders: []\n"
	if withFolder {
		sources = "version: 1\nrepos:\n  - github.com/acme/team-kb\nfolders:\n  - " + folderTeamName + "\n"
	}
	for name, content := range map[string]string{
		"bundle.yaml":  "version: 1\nid: acme-team\n",
		"sources.yaml": sources,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// mdControlLongName is a plain folder name of 39 characters with digits. The default redactor
// masks it with the high_entropy rule; the stored folder and repository roots must stay equal to
// the real path anyway (phase-6-review, CRITICAL).
const mdControlLongName = "engineering-handbook-2024-platform-team"

// mdControlLongDir makes a folder with the long name under a test temp folder.
//
// @created-by phase-6-review
func mdControlLongDir(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), mdControlLongName)
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	return root
}

// mdControlCardID returns the id of the one card that holds the unique word marker.
func mdControlCardID(t *testing.T, dataDir, marker string) int64 {
	t.Helper()
	rows := controlSearch(t, dataDir, "all", marker)
	if len(rows) != 1 {
		t.Fatalf("search %q found %d cards, want exactly one", marker, len(rows))
	}
	return rows[0].CardID
}

// mdControlCheckTeam searches the shared word with the scope team and checks that the result is
// exactly wantTeam, that every row has the scope team, and that no personal card is in it.
func mdControlCheckTeam(t *testing.T, dataDir string, wantTeam, personal []int64) {
	t.Helper()
	rows := controlSearch(t, dataDir, "team", mdControlWord)
	got := sortedScopeIDs(rows)
	want := slices.Clone(wantTeam)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("search --scope team %q: card ids = %v, want the team cards %v", mdControlWord, got, want)
	}
	for _, r := range rows {
		if r.Scope == nil || *r.Scope != "team" {
			t.Errorf("search --scope team: card %d has scope %v, want team", r.CardID, r.Scope)
		}
		if slices.Contains(personal, r.CardID) {
			t.Errorf("search --scope team returned the personal card %d", r.CardID)
		}
	}
}

// TestMarkdownScopeControlSet is the control-set test of the markdown source. Three sources
// hold files with shared words: a source inside an allowlisted repository, a source whose root is
// the mapped path of an allowlisted folder name, and a personal folder source. The collector, the
// carder (a fake provider that counts its calls), the store, the scope runner and the search
// command are real.
//
// Step 1: the allowlist names the repository only. Only its card is team.
// Step 2: the allowlist also names the folder. The files are deleted and only the scope runner
// runs (no sync, no carder pass), so the cards of the folder become team with 0 LLM calls and
// without any file read (FR-028). The files are gone, so a read could not succeed.
//
// @created-by T041
// @modified-by phase-6-review
// @spec FR-028, SC-006
func TestMarkdownScopeControlSet(t *testing.T) {
	st, base := openCollectorsStore(t)
	clk := &mdLifeClock{now: time.Now().UTC().Truncate(time.Second)}
	prov := &mdLifeProvider{}
	env := &mdLifeEnv{
		st: st, clk: clk, prov: prov,
		card:  carder.New(st, prov, carder.WithClock(clk)),
		srch:  search.New(st, search.WithClock(clk.Now)),
		calls: func() int { return int(prov.calls.Load()) },
	}

	// The repository source: a folder inside a fixture repository with the allowlisted origin.
	repoRoot := makeGitRepo(t, mdControlLongName, "https://github.com/acme/team-kb.git")
	repoNotes := filepath.Join(repoRoot, "docs")
	// The folder sources: one mapped by the allowlist, one not mapped.
	// The team folder has a long name with digits, so the stored root must not use high_entropy.
	teamFolder, personalFolder := mdControlLongDir(t), mdLifeRoot(t)

	mdLifeWrite(t, repoNotes, "repo.md", "zqrepo1")
	mdLifeWrite(t, teamFolder, "folder.md", "zqfolder1")
	mdLifeWrite(t, personalFolder, "mine.md", "zqpersonal1")

	cfg := mdLifeConfig(t, map[string]string{"repo": repoNotes, "team": teamFolder, "mine": personalFolder})
	// Use the data folder of the store, so the search command reads the same database.
	cfg.DataDir = base.DataDir
	// env.start runs prepareMarkdownSources, the production path that stores the folder roots.
	rows := env.start(t, cfg)

	for _, name := range []string{"repo", "team", "mine"} {
		env.run(t, env.job(t, cfg, rows[name]))
	}
	env.drain(t)
	if got := env.calls(); got != 3 {
		t.Fatalf("LLM calls after the first sync = %d, want 3 (one per file)", got)
	}

	bundleDir := filepath.Join(t.TempDir(), "bundle")
	mdControlWriteBundle(t, bundleDir, false)
	runner := newScopeRunner(newFakeExportClock(), env.st, bundleDir,
		map[string]string{folderTeamName: teamFolder}, discardLog())
	runner.recompute(t.Context())

	repoCard := mdControlCardID(t, cfg.DataDir, "zqrepo1")
	folderCard := mdControlCardID(t, cfg.DataDir, "zqfolder1")
	personalCard := mdControlCardID(t, cfg.DataDir, "zqpersonal1")

	// Step 1: the repository file is team, the folder files are personal.
	mdControlCheckTeam(t, cfg.DataDir, []int64{repoCard}, []int64{folderCard, personalCard})

	// Step 2: the allowlist change. No sync and no carder pass run, and no file can be read.
	for _, p := range []string{
		filepath.Join(repoNotes, "repo.md"), filepath.Join(teamFolder, "folder.md"),
		filepath.Join(personalFolder, "mine.md"),
	} {
		if err := os.Remove(p); err != nil {
			t.Fatalf("remove %s: %v", p, err)
		}
	}
	callsBefore := env.calls()
	mdControlWriteBundle(t, bundleDir, true)
	runner.recompute(t.Context())

	// SC-006: 0 personal cards in the team scope; both team files are found.
	mdControlCheckTeam(t, cfg.DataDir, []int64{repoCard, folderCard}, []int64{personalCard})
	if got := env.calls(); got != callsBefore {
		t.Errorf("LLM calls = %d after the allowlist change, want %d (no new call)", got, callsBefore)
	}
	// The personal folder stays personal.
	rowsPersonal := controlSearch(t, cfg.DataDir, "personal", mdControlWord)
	if got := sortedScopeIDs(rowsPersonal); !slices.Equal(got, []int64{personalCard}) {
		t.Errorf("search --scope personal %q: card ids = %v, want [%d]", mdControlWord, got, personalCard)
	}
}
