package bundle

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeBundle builds a bundle folder in a temp dir. An empty content skips the file.
func writeBundle(t *testing.T, bundleYAML, sourcesYAML string) string {
	t.Helper()
	dir := t.TempDir()
	if bundleYAML != "" {
		if err := os.WriteFile(filepath.Join(dir, "bundle.yaml"), []byte(bundleYAML), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if sourcesYAML != "" {
		if err := os.WriteFile(filepath.Join(dir, "sources.yaml"), []byte(sourcesYAML), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const okSources = "version: 1\nrepos:\n  - github.com/acme/kb\nfolders: []\n"

// @created-by T009
func TestLoadNone(t *testing.T) {
	snap := Load("", nil)
	if snap.State != StateNone {
		t.Errorf("State = %q, want %q", snap.State, StateNone)
	}
	if len(snap.Patterns) != 0 || len(snap.Problems) != 0 {
		t.Errorf("none snapshot is not empty: %+v", snap)
	}
}

// @created-by T009
func TestLoadValid(t *testing.T) {
	folder := t.TempDir()
	snap := Load("testdata/valid", map[string]string{"team-notes": folder})
	if snap.State != StateOK {
		t.Fatalf("State = %q, want ok; problems: %v", snap.State, snap.Problems)
	}
	if snap.ID != "test-team" {
		t.Errorf("ID = %q, want test-team", snap.ID)
	}
	wantRoot, err := filepath.Abs("testdata/valid")
	if err != nil {
		t.Fatal(err)
	}
	if snap.Root != filepath.Clean(wantRoot) {
		t.Errorf("Root = %q, want %q", snap.Root, wantRoot)
	}
	wantPatterns := []string{"github.com/acme/kb", "github.com/acme/team-*", "gitlab.com/acme/sub/notes"}
	if !reflect.DeepEqual(snap.Patterns, wantPatterns) {
		t.Errorf("Patterns = %v, want %v", snap.Patterns, wantPatterns)
	}
	if got := snap.Folders["team-notes"]; got != folder {
		t.Errorf("Folders[team-notes] = %q, want %q", got, folder)
	}
	if len(snap.Problems) != 0 {
		t.Errorf("Problems = %v, want none", snap.Problems)
	}
}

// A folder name without a mapping is a warning, not an invalid bundle.
//
// @created-by T009
// @spec FR-009
func TestLoadFolderWithoutMapping(t *testing.T) {
	snap := Load("testdata/valid", map[string]string{})
	if snap.State != StateOK {
		t.Fatalf("State = %q, want ok", snap.State)
	}
	if _, ok := snap.Folders["team-notes"]; ok {
		t.Errorf("unmapped folder was kept: %v", snap.Folders)
	}
	if len(snap.Problems) != 1 {
		t.Fatalf("Problems = %v, want 1", snap.Problems)
	}
	p := snap.Problems[0]
	if p.File != "sources.yaml" || p.Line != 7 || p.Column != 5 || p.Message == "" {
		t.Errorf("Problem = %+v, want sources.yaml:7:5 with a message", p)
	}
}

// @created-by T009
// @spec FR-008
func TestLoadWidePattern(t *testing.T) {
	snap := Load("testdata/wide-pattern", nil)
	if snap.State != StateOK {
		t.Fatalf("State = %q, want ok; problems: %v", snap.State, snap.Problems)
	}
	if want := []string{"github.com/acme/kb"}; !reflect.DeepEqual(snap.Patterns, want) {
		t.Errorf("Patterns = %v, want %v", snap.Patterns, want)
	}
	if len(snap.Problems) != 3 {
		t.Fatalf("Problems = %v, want 3", snap.Problems)
	}
	for i, wantLine := range []int{3, 5, 6} {
		p := snap.Problems[i]
		if p.File != "sources.yaml" || p.Line != wantLine || p.Column != 5 || p.Message == "" {
			t.Errorf("Problems[%d] = %+v, want sources.yaml:%d:5 with a message", i, p, wantLine)
		}
	}
}

// @created-by T009
func TestLoadBadYAML(t *testing.T) {
	snap := Load("testdata/bad-yaml", nil)
	if snap.State != StateInvalid {
		t.Fatalf("State = %q, want invalid", snap.State)
	}
	if len(snap.Problems) == 0 {
		t.Fatal("no problems reported")
	}
	p := snap.Problems[0]
	if p.File != "sources.yaml" || p.Line != 3 || p.Column < 1 {
		t.Errorf("Problem = %+v, want sources.yaml line 3 and column >= 1", p)
	}
}

// @created-by T009
func TestLoadInvalidFixtures(t *testing.T) {
	for _, name := range []string{"unknown-key", "bad-version", "no-sources"} {
		t.Run(name, func(t *testing.T) {
			snap := Load(filepath.Join("testdata", name), nil)
			if snap.State != StateInvalid {
				t.Errorf("State = %q, want invalid", snap.State)
			}
			if len(snap.Problems) == 0 {
				t.Error("no problems reported")
			}
		})
	}
}

// @created-by T009
func TestLoadMissingFolder(t *testing.T) {
	snap := Load(filepath.Join(t.TempDir(), "absent"), nil)
	if snap.State != StateInvalid {
		t.Errorf("State = %q, want invalid", snap.State)
	}
	if len(snap.Problems) == 0 {
		t.Error("no problems reported")
	}
}

// @created-by T009
func TestLoadEmptyLists(t *testing.T) {
	snap := Load("testdata/empty-lists", nil)
	if snap.State != StateOK {
		t.Fatalf("State = %q, want ok; problems: %v", snap.State, snap.Problems)
	}
	if len(snap.Patterns) != 0 {
		t.Errorf("Patterns = %v, want none", snap.Patterns)
	}
}

// @created-by T009
func TestLoadBundleYAMLErrors(t *testing.T) {
	tests := []struct {
		name   string
		bundle string
	}{
		{"version 2", "version: 2\nid: test-team\n"},
		{"missing id", "version: 1\n"},
		{"bad id", "version: 1\nid: Bad_ID\n"},
		{"unknown key", "version: 1\nid: test-team\nextra: []\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := Load(writeBundle(t, tt.bundle, okSources), nil)
			if snap.State != StateInvalid {
				t.Errorf("State = %q, want invalid", snap.State)
			}
			if len(snap.Problems) == 0 {
				t.Fatal("no problems reported")
			}
			if snap.Problems[0].File != "bundle.yaml" {
				t.Errorf("Problems[0].File = %q, want bundle.yaml", snap.Problems[0].File)
			}
		})
	}
}

// makePacks creates the folder packs/<id> for each id in the bundle folder.
func makePacks(t *testing.T, root string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := os.MkdirAll(filepath.Join(root, "packs", id), 0o750); err != nil {
			t.Fatal(err)
		}
	}
}

// The packs key is a known key of bundle.yaml: a valid list does not change the
// snapshot of feature 030.
//
// @created-by T032
// @spec FR-001
func TestLoadAcceptsPacks(t *testing.T) {
	dir := writeBundle(t, "version: 1\nid: acme-team\nname: ACME team\npacks:\n  - base\n  - meetings\n", okSources)
	makePacks(t, dir, "base", "meetings")
	snap := Load(dir, nil)
	if snap.State != StateOK {
		t.Fatalf("State = %q, want ok; problems: %v", snap.State, snap.Problems)
	}
	if snap.ID != "acme-team" {
		t.Errorf("ID = %q, want acme-team", snap.ID)
	}
	if want := []string{"github.com/acme/kb"}; !reflect.DeepEqual(snap.Patterns, want) {
		t.Errorf("Patterns = %v, want %v", snap.Patterns, want)
	}
	if len(snap.Problems) != 0 {
		t.Errorf("Problems = %v, want none", snap.Problems)
	}
}

// A pack problem (repeated id, bad id, missing folder) belongs to the catalog.
// It never changes the state, the allowlist or the problems of Load.
//
// @created-by T032
// @spec FR-001
func TestLoadIgnoresPackProblems(t *testing.T) {
	plain := Load(writeBundle(t, "version: 1\nid: acme-team\n", okSources), nil)

	dir := writeBundle(t, "version: 1\nid: acme-team\npacks:\n  - base\n  - base\n  - Bad_ID\n  - absent\n", okSources)
	makePacks(t, dir, "base")
	snap := Load(dir, nil)

	if snap.State != plain.State {
		t.Errorf("State = %q, want %q", snap.State, plain.State)
	}
	if snap.ID != plain.ID {
		t.Errorf("ID = %q, want %q", snap.ID, plain.ID)
	}
	if !reflect.DeepEqual(snap.Patterns, plain.Patterns) {
		t.Errorf("Patterns = %v, want %v", snap.Patterns, plain.Patterns)
	}
	if !reflect.DeepEqual(snap.Folders, plain.Folders) {
		t.Errorf("Folders = %v, want %v", snap.Folders, plain.Folders)
	}
	if len(snap.Problems) != 0 {
		t.Errorf("Problems = %v, want none (pack problems belong to the catalog)", snap.Problems)
	}
}

// A repeated pack id is a problem at the position of the repeated entry. The
// pack loads once and the other packs still load.
//
// @created-by T032
// @spec FR-001
func TestLoadCatalogRepeatedPackID(t *testing.T) {
	dir := writeBundle(t, "version: 1\nid: acme-team\npacks:\n  - base\n  - base\n  - meetings\n", okSources)
	makePacks(t, dir, "base", "meetings")
	c := LoadCatalog(dir)

	if want := []string{"base", "meetings"}; !reflect.DeepEqual(c.Packs, want) {
		t.Errorf("Packs = %v, want %v", c.Packs, want)
	}
	var found []Problem
	for _, p := range c.Problems {
		if p.File == "bundle.yaml" {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		t.Fatalf("bundle.yaml problems = %v, want 1", found)
	}
	p := found[0]
	if p.Line != 5 || p.Column != 5 || !strings.Contains(p.Message, `"base"`) {
		t.Errorf("Problem = %+v, want bundle.yaml:5:5 naming pack \"base\"", p)
	}
}

// A pack id that does not match the id pattern is a problem at its entry. The
// other packs load.
//
// @created-by T032
// @spec FR-001
func TestLoadCatalogBadPackID(t *testing.T) {
	dir := writeBundle(t, "version: 1\nid: acme-team\npacks:\n  - Bad_ID\n  - base\n", okSources)
	makePacks(t, dir, "base")
	c := LoadCatalog(dir)

	if want := []string{"base"}; !reflect.DeepEqual(c.Packs, want) {
		t.Errorf("Packs = %v, want %v", c.Packs, want)
	}
	var found []Problem
	for _, p := range c.Problems {
		if p.File == "bundle.yaml" {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		t.Fatalf("bundle.yaml problems = %v, want 1", found)
	}
	if p := found[0]; p.Line != 4 || p.Column != 5 {
		t.Errorf("Problem = %+v, want bundle.yaml:4:5", p)
	}
}

// badPacksShapes are bundle.yaml texts whose packs value is not a list of pack
// ids, with the position of the expected catalog problem.
var badPacksShapes = []struct {
	name      string
	bundle    string
	line, col int
}{
	{"scalar", "version: 1\nid: acme-team\npacks: base\n", 3, 8},
	{"mapping", "version: 1\nid: acme-team\npacks: {base: 1}\n", 3, 8},
	{"block mapping", "version: 1\nid: acme-team\npacks:\n  base: 1\n", 4, 3},
	{"nested list", "version: 1\nid: acme-team\npacks: [[base]]\n", 3, 9},
}

// A packs value of the wrong shape belongs to the catalog. The feature-030
// snapshot keeps its id, allowlist and folders and has no problems.
//
// @created-by REVIEW-FIX-032
// @spec FR-001
func TestLoadIgnoresBadPacksShape(t *testing.T) {
	folder := t.TempDir()
	folders := map[string]string{"team-notes": folder}
	sources := "version: 1\nrepos:\n  - github.com/acme/kb\nfolders:\n  - team-notes\n"
	plain := Load(writeBundle(t, "version: 1\nid: acme-team\n", sources), folders)
	for _, tc := range badPacksShapes {
		t.Run(tc.name, func(t *testing.T) {
			snap := Load(writeBundle(t, tc.bundle, sources), folders)
			if snap.State != StateOK {
				t.Fatalf("State = %q, want ok; problems: %v", snap.State, snap.Problems)
			}
			if snap.ID != plain.ID {
				t.Errorf("ID = %q, want %q", snap.ID, plain.ID)
			}
			if !reflect.DeepEqual(snap.Patterns, plain.Patterns) {
				t.Errorf("Patterns = %v, want %v", snap.Patterns, plain.Patterns)
			}
			if !reflect.DeepEqual(snap.Folders, plain.Folders) {
				t.Errorf("Folders = %v, want %v", snap.Folders, plain.Folders)
			}
			if len(snap.Problems) != 0 {
				t.Errorf("Problems = %v, want none (pack problems belong to the catalog)", snap.Problems)
			}
		})
	}
}

// A packs value of the wrong shape is one catalog problem at the value (or at
// the bad list item). No pack loads.
//
// @created-by REVIEW-FIX-032
// @spec FR-001
func TestLoadCatalogBadPacksShape(t *testing.T) {
	for _, tc := range badPacksShapes {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeBundle(t, tc.bundle, okSources)
			makePacks(t, dir, "base")
			c := LoadCatalog(dir)
			if len(c.Packs) != 0 {
				t.Errorf("Packs = %v, want none", c.Packs)
			}
			var found []Problem
			for _, p := range c.Problems {
				if p.File == "bundle.yaml" {
					found = append(found, p)
				}
			}
			if len(found) != 1 {
				t.Fatalf("bundle.yaml problems = %v, want 1", found)
			}
			p := found[0]
			if p.Line != tc.line || p.Column != tc.col || p.Message != "packs must be a list of pack ids" {
				t.Errorf("Problem = %+v, want bundle.yaml:%d:%d packs must be a list of pack ids", p, tc.line, tc.col)
			}
		})
	}
}

// A bad item in a packs list does not stop the good items.
//
// @created-by REVIEW-FIX-032
// @spec FR-001
func TestLoadCatalogPacksMixedItems(t *testing.T) {
	dir := writeBundle(t, "version: 1\nid: acme-team\npacks:\n  - [base]\n  - meetings\n", okSources)
	makePacks(t, dir, "base", "meetings")
	c := LoadCatalog(dir)
	if want := []string{"meetings"}; !reflect.DeepEqual(c.Packs, want) {
		t.Errorf("Packs = %v, want %v", c.Packs, want)
	}
	var found []Problem
	for _, p := range c.Problems {
		if p.File == "bundle.yaml" {
			found = append(found, p)
		}
	}
	if len(found) != 1 || found[0].Line != 4 || found[0].Column != 5 {
		t.Errorf("bundle.yaml problems = %v, want one at 4:5", found)
	}
}

// @created-by T009
func TestProblemString(t *testing.T) {
	p := Problem{File: "sources.yaml", Line: 3, Column: 5, Message: "too wide"}
	if got, want := p.String(), "sources.yaml:3:5: too wide"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

// @created-by T003
func TestProblemWarningSameString(t *testing.T) {
	e := Problem{File: "bundle.yaml", Line: 2, Column: 4, Message: "bad"}
	w := e
	w.Warning = true
	if e.String() != w.String() {
		t.Errorf("error %q and warning %q differ", e.String(), w.String())
	}
	if want := "bundle.yaml:2:4: bad"; w.String() != want {
		t.Errorf("String() = %q, want %q", w.String(), want)
	}
}

// @created-by T003
func TestLoadProblemsAreErrors(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	check := func(name string, problems []Problem) {
		for _, p := range problems {
			seen++
			if p.Warning {
				t.Errorf("%s: problem %q has Warning = true, want false", name, p)
			}
		}
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join("testdata", e.Name())
		check(e.Name()+" (Load)", Load(dir, nil).Problems)
		check(e.Name()+" (LoadCatalog)", LoadCatalog(dir).Problems)
	}
	// Problems built in a temp bundle folder.
	for _, dir := range []string{
		writeBundle(t, "version: 2\nid: kb\n", okSources),
		writeBundle(t, "version: 1\nid: KB\n", okSources),
	} {
		check("temp (Load)", Load(dir, nil).Problems)
		check("temp (LoadCatalog)", LoadCatalog(dir).Problems)
	}
	if seen == 0 {
		t.Fatal("no problems found, the test checks nothing")
	}
}
