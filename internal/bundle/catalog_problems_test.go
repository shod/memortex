package bundle

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// problemWant is one expected problem. When Prefix is true, Message only has to
// start with the given text; this serves messages that the YAML parser words.
type problemWant struct {
	File    string
	Line    int
	Column  int
	Message string
	Prefix  bool
}

// matches tells whether the problem equals the expectation.
func (w problemWant) matches(p Problem) bool {
	if p.File != w.File || p.Line != w.Line || p.Column != w.Column {
		return false
	}
	if w.Prefix {
		return strings.HasPrefix(p.Message, w.Message)
	}
	return p.Message == w.Message
}

// checkProblems compares the problems of a catalog with the expected ones. The
// order does not matter; the count and each field do.
func checkProblems(t *testing.T, got []Problem, want []problemWant) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("problem count = %d, want %d; problems: %v", len(got), len(want), got)
	}
	for _, w := range want {
		if !slices.ContainsFunc(got, w.matches) {
			t.Errorf("no problem %s:%d:%d: %q (prefix=%v); problems: %v", w.File, w.Line, w.Column, w.Message, w.Prefix, got)
		}
	}
}

// TestLoadCatalogProblemFixtures runs every problem fixture of the bundle: the
// exact problems, the disabled items and the items that stay active.
//
// @created-by T040
// @spec FR-020
// @spec FR-021
func TestLoadCatalogProblemFixtures(t *testing.T) {
	cases := []struct {
		name     string
		fixture  string
		problems []problemWant
		// disabled profiles are present and in the disabled state.
		disabled []string
		// absent profiles are not in the catalog at all (the file was dropped).
		absent []string
		// active profiles are present and in the active state.
		active []string
		// absentTypes are card types that must not be declared.
		absentTypes []string
		// resolve maps a path to the id of the profile that must win.
		resolve map[string]string
	}{
		{
			name:    "broken yaml drops the file",
			fixture: "profiles-bad-yaml",
			problems: []problemWant{
				{File: "profiles/broken.yaml", Line: 2, Column: 1, Message: "did not find expected", Prefix: true},
			},
			absent:  []string{"broken"},
			active:  []string{"runbook"},
			resolve: map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "unknown key drops the file",
			fixture: "profiles-unknown-key",
			problems: []problemWant{
				{File: "profiles/typo.yaml", Line: 4, Column: 1, Message: `unknown key "instruction"`},
			},
			absent:  []string{"typo"},
			active:  []string{"runbook"},
			resolve: map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "reserved id drops the file",
			fixture: "profiles-reserved-id",
			problems: []problemWant{
				{File: "profiles/default.yaml", Line: 2, Column: 5, Message: `profile id "default" is reserved`},
			},
			active:  []string{DefaultProfileID, "runbook"},
			resolve: map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "empty card type list disables the profile",
			fixture: "profiles-empty-types",
			problems: []problemWant{
				{File: "profiles/empty.yaml", Line: 6, Column: 13, Message: "card_types must not be empty"},
			},
			disabled: []string{"empty"},
			active:   []string{"runbook"},
			resolve:  map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "undeclared type disables the profile",
			fixture: "profiles-undeclared-type",
			problems: []problemWant{
				{File: "profiles/outage.yaml", Line: 6, Column: 14, Message: `card type "outage" is not declared`},
			},
			disabled: []string{"outage-notes"},
			active:   []string{"runbook"},
			resolve:  map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "broken type file leaves the type undeclared",
			fixture: "profiles-bad-type",
			problems: []problemWant{
				{File: "card-types/broken-type.yaml", Line: 2, Column: 1, Message: "did not find expected", Prefix: true},
				{File: "profiles/uses-bad-type.yaml", Line: 6, Column: 14, Message: `card type "broken-type" is not declared`},
			},
			disabled:    []string{"uses-bad-type"},
			active:      []string{"runbook"},
			absentTypes: []string{"broken-type"},
			resolve:     map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "missing pack is skipped",
			fixture: "profiles-missing-pack",
			problems: []problemWant{
				{File: "bundle.yaml", Line: 3, Column: 9, Message: `pack "meetings" not found`},
			},
			active:  []string{"runbook"},
			resolve: map[string]string{"runbooks/a.md": "runbook"},
		},
		{
			name:    "rule to a missing profile is skipped",
			fixture: "profiles-rule-missing",
			problems: []problemWant{
				{File: "profiles/rules.yaml", Line: 3, Column: 5, Message: `rule profile "x" is not active`},
			},
			active: []string{"runbook"},
			resolve: map[string]string{
				"runbooks/a.md": "runbook",
				"missing/a.md":  DefaultProfileID,
			},
		},
		{
			name:    "rule with an unsupported source is skipped",
			fixture: "profiles-rule-source",
			problems: []problemWant{
				{File: "profiles/rules.yaml", Line: 3, Column: 5, Message: `rule source "email" is not supported`},
			},
			active: []string{"runbook"},
			resolve: map[string]string{
				"runbooks/a.md": "runbook",
				"inbox/a.md":    DefaultProfileID,
			},
		},
		{
			name:     "a secret in the instructions is redacted and is no problem",
			fixture:  "profiles-secret",
			problems: nil,
			active:   []string{"leaky", "runbook"},
			resolve:  map[string]string{"runbooks/a.md": "runbook"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := LoadCatalog(filepath.Join("testdata", tc.fixture))
			checkProblems(t, c.Problems, tc.problems)

			for _, id := range tc.disabled {
				if p, ok := c.Profiles[id]; !ok || p.State != ProfileDisabled {
					t.Errorf("profile %q = %+v, %v; want disabled", id, p, ok)
				}
			}
			for _, id := range tc.absent {
				if _, ok := c.Profiles[id]; ok {
					t.Errorf("profile %q is in the catalog, want it dropped", id)
				}
			}
			for _, id := range tc.active {
				if p, ok := c.Profiles[id]; !ok || p.State != ProfileActive {
					t.Errorf("profile %q = %+v, %v; want active", id, p, ok)
				}
			}
			for _, id := range tc.absentTypes {
				if _, ok := c.Types[id]; ok {
					t.Errorf("card type %q is declared, want it undeclared", id)
				}
			}
			for path, want := range tc.resolve {
				if got, _ := c.Resolve(path); got.ID != want {
					t.Errorf("Resolve(%q) = %q, want %q", path, got.ID, want)
				}
			}
			// Every built-in type and the default profile survive any problem.
			for _, id := range builtinTypeIDs {
				if _, ok := c.Types[id]; !ok {
					t.Errorf("built-in type %q is missing", id)
				}
			}
			if p, ok := c.Profiles[DefaultProfileID]; !ok || p.State != ProfileActive {
				t.Errorf("default profile = %+v, %v; want active", p, ok)
			}
		})
	}
}

// TestLoadCatalogProblemFilesAreBundleRelative checks that every problem of every
// fixture names a slash path relative to the bundle root.
//
// @created-by T040
// @spec FR-020
func TestLoadCatalogProblemFilesAreBundleRelative(t *testing.T) {
	fixtures := []string{
		"profiles-bad-type", "profiles-bad-yaml", "profiles-empty-types", "profiles-missing-pack",
		"profiles-reserved-id", "profiles-rule-missing", "profiles-rule-source",
		"profiles-undeclared-type", "profiles-unknown-key",
	}
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			c := LoadCatalog(filepath.Join("testdata", name))
			if len(c.Problems) == 0 {
				t.Fatal("the fixture gives no problem")
			}
			for _, p := range c.Problems {
				if filepath.IsAbs(p.File) || strings.Contains(p.File, `\`) || p.File == "" {
					t.Errorf("problem file %q is not a slash path relative to the bundle root", p.File)
				}
				if p.Line < 1 || p.Column < 1 || p.Message == "" {
					t.Errorf("problem %q has no position or message", p)
				}
			}
		})
	}
}

// TestLoadCatalogIgnoresFilesThatAreNotYAML checks that only `.yaml` files in
// profiles/ and card-types/ are read, and that an ignored file is no problem.
//
// @created-by T040
// @spec FR-020
func TestLoadCatalogIgnoresFilesThatAreNotYAML(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/p.yaml":           profileYAML("p", "1", "", "Text.", "[note]"),
		"profiles/README.md":        "Not a profile.\n",
		"profiles/notes.yml":        "not: [a profile\n",
		"profiles/notes.txt":        "not: [a profile\n",
		"profiles/p.yaml.bak":       "not: [a profile\n",
		"card-types/README.md":      "Not a type.\n",
		"card-types/extra.yml":      "not: [a type\n",
		"card-types/extra.yaml.bak": "not: [a type\n",
	})
	c := LoadCatalog(root)
	if len(c.Problems) != 0 {
		t.Errorf("problems = %v, want none (the other files are ignored)", c.Problems)
	}
	if p, ok := c.Profiles["p"]; !ok || p.State != ProfileActive {
		t.Errorf("profile p = %+v, %v; want active", p, ok)
	}
	if len(c.Profiles) != 2 {
		t.Errorf("profile count = %d, want 2 (default and p)", len(c.Profiles))
	}
	if len(c.Types) != len(builtinTypeIDs) {
		t.Errorf("type count = %d, want %d", len(c.Types), len(builtinTypeIDs))
	}
}

// TestLoadCatalogNestedFolderGivesWarning checks that a folder inside profiles/
// or card-types/ gives one warning, that nothing inside it loads, and that the
// other files stay active.
//
// @created-by T040
// @spec FR-020
func TestLoadCatalogNestedFolderGivesWarning(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/p.yaml":            profileYAML("p", "1", "", "Text.", "[note]"),
		"profiles/sub/q.yaml":        profileYAML("q", "1", "", "Text.", "[note]"),
		"card-types/t.yaml":          typeYAML("kind", "Text."),
		"card-types/sub/ghost.yaml":  typeYAML("ghost", "Text."),
		"packs/base/profiles/r.yaml": profileYAML("r", "1", "", "Text.", "[note]"),
	})
	writePacksList(t, root, "base")
	c := LoadCatalog(root)

	checkProblems(t, c.Problems, []problemWant{
		{File: "profiles/sub", Line: 1, Column: 1, Message: "nested folder is ignored"},
		{File: "card-types/sub", Line: 1, Column: 1, Message: "nested folder is ignored"},
	})
	for _, id := range []string{"p", "r"} {
		if p, ok := c.Profiles[id]; !ok || p.State != ProfileActive {
			t.Errorf("profile %q = %+v, %v; want active", id, p, ok)
		}
	}
	if _, ok := c.Profiles["q"]; ok {
		t.Error("profile q in a nested folder must not load")
	}
	if _, ok := c.Types["kind"]; !ok {
		t.Error("type kind is missing")
	}
	if _, ok := c.Types["ghost"]; ok {
		t.Error("type ghost in a nested folder must not load")
	}
}
