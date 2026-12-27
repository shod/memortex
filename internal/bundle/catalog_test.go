package bundle

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var builtinTypeIDs = []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run"}

// writeCatalogBundle writes the files (slash path -> content) into a new bundle folder.
func writeCatalogBundle(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files["bundle.yaml"] = "version: 1\nid: test-team\n"
	files["sources.yaml"] = "version: 1\nrepos: []\nfolders: []\n"
	for name, text := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// profileYAML builds the text of one profile file. The values are raw YAML.
func profileYAML(id, version, title, instructions, types string) string {
	var sb strings.Builder
	sb.WriteString("version: 1\n")
	fmt.Fprintf(&sb, "id: %s\n", id)
	fmt.Fprintf(&sb, "profile_version: %s\n", version)
	if title != "" {
		fmt.Fprintf(&sb, "title: %s\n", title)
	}
	fmt.Fprintf(&sb, "instructions: %s\n", instructions)
	fmt.Fprintf(&sb, "card_types: %s\n", types)
	return sb.String()
}

func hasProblem(c *Catalog, file string) bool {
	for _, p := range c.Problems {
		if p.File == file {
			return true
		}
	}
	return false
}

// activeCustom counts the active profiles except the built-in default.
func activeCustom(c *Catalog) int {
	n := 0
	for id, p := range c.Profiles {
		if id != DefaultProfileID && p.State == ProfileActive {
			n++
		}
	}
	return n
}

func TestLoadCatalogEmptyRootGivesBuiltinOnly(t *testing.T) {
	c := LoadCatalog("")
	if c == nil {
		t.Fatal("LoadCatalog returned nil")
	}
	for _, id := range builtinTypeIDs {
		ct, ok := c.Types[id]
		if !ok {
			t.Errorf("built-in type %q is missing", id)
			continue
		}
		if ct.Layer != LayerBuiltin {
			t.Errorf("type %q layer = %q, want builtin", id, ct.Layer)
		}
	}
	if len(c.Types) != len(builtinTypeIDs) {
		t.Errorf("type count = %d, want %d", len(c.Types), len(builtinTypeIDs))
	}
	if len(c.Profiles) != 1 {
		t.Fatalf("profile count = %d, want 1 (default)", len(c.Profiles))
	}
	def, ok := c.Profiles[DefaultProfileID]
	if !ok {
		t.Fatal("profile default is missing")
	}
	if def.Layer != LayerBuiltin || def.State != ProfileActive || def.Version < 1 {
		t.Errorf("default profile = %+v, want builtin, active, version >= 1", def)
	}
	if len(c.Rules) != 0 || len(c.Problems) != 0 || len(c.Packs) != 0 {
		t.Errorf("rules=%v problems=%v packs=%v, want all empty", c.Rules, c.Problems, c.Packs)
	}
	got, matched := c.Resolve("runbooks/a.md")
	if matched || got.ID != DefaultProfileID {
		t.Errorf("Resolve = %q, %v; want default, false", got.ID, matched)
	}
}

func TestLoadCatalogNoPacks(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-nopacks"))

	for _, id := range builtinTypeIDs {
		if _, ok := c.Types[id]; !ok {
			t.Errorf("built-in type %q is missing", id)
		}
	}
	if _, ok := c.Profiles[DefaultProfileID]; !ok {
		t.Error("profile default is missing")
	}

	rb, ok := c.Profiles["runbook"]
	if !ok {
		t.Fatalf("profile runbook is missing; problems: %v", c.Problems)
	}
	if rb.Layer != LayerBundle {
		t.Errorf("runbook layer = %q, want bundle", rb.Layer)
	}
	if rb.Version != 1 {
		t.Errorf("runbook version = %d, want 1 (from profile_version)", rb.Version)
	}
	if rb.State != ProfileActive {
		t.Errorf("runbook state = %q, want active", rb.State)
	}
	if !slices.Equal(rb.CardTypes, []string{"howto", "note"}) {
		t.Errorf("runbook card types = %v, want [howto note]", rb.CardTypes)
	}
	if !strings.Contains(rb.Instructions, "runbook") {
		t.Errorf("runbook instructions = %q", rb.Instructions)
	}
	if rb.ContentHash == "" {
		t.Error("runbook content hash is empty")
	}
	if len(c.Problems) != 0 {
		t.Errorf("problems = %v, want none", c.Problems)
	}
	if len(c.Packs) != 0 {
		t.Errorf("packs = %v, want none", c.Packs)
	}

	if len(c.Rules) != 1 {
		t.Fatalf("rule count = %d, want 1", len(c.Rules))
	}
	r := c.Rules[0]
	if r.Glob != "runbooks/*.md" || r.Profile != "runbook" || r.Layer != LayerBundle {
		t.Errorf("rule = %+v", r)
	}
	if r.Source != SourceMarkdown {
		t.Errorf("rule source = %q, want markdown (default)", r.Source)
	}
	if r.File != "profiles/rules.yaml" || r.Line < 1 {
		t.Errorf("rule position = %s:%d", r.File, r.Line)
	}
}

func TestLoadCatalogRulesKeepFileOrderAndSource(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/a.yaml": profileYAML("alpha", "1", "", "Alpha.", "[note]"),
		"profiles/b.yaml": profileYAML("beta", "1", "", "Beta.", "[note]"),
		"profiles/rules.yaml": `version: 1
rules:
  - glob: "one/*.md"
    profile: alpha
  - source: markdown
    glob: "two/*.md"
    profile: beta
  - glob: "three/*.md"
    profile: alpha
`,
	})
	c := LoadCatalog(root)
	if len(c.Problems) != 0 {
		t.Fatalf("problems = %v", c.Problems)
	}
	var globs []string
	for _, r := range c.Rules {
		globs = append(globs, r.Glob)
		if r.Source != SourceMarkdown {
			t.Errorf("rule %q source = %q, want markdown", r.Glob, r.Source)
		}
	}
	if want := []string{"one/*.md", "two/*.md", "three/*.md"}; !slices.Equal(globs, want) {
		t.Errorf("rule globs = %v, want %v", globs, want)
	}
}

func TestLoadCatalogRuleSourceNotSupported(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-rule-source"))
	if len(c.Rules) != 1 || c.Rules[0].Glob != "runbooks/*.md" {
		t.Errorf("rules = %+v, want only the markdown rule", c.Rules)
	}
	if !hasProblem(c, "profiles/rules.yaml") {
		t.Errorf("no problem for the rule with source email: %v", c.Problems)
	}
}

func TestResolve(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-nopacks"))

	got, matched := c.Resolve("runbooks/deploy.md")
	if !matched || got.ID != "runbook" {
		t.Errorf("Resolve(runbooks/deploy.md) = %q, %v; want runbook, true", got.ID, matched)
	}
	got, matched = c.Resolve("other/deploy.md")
	if matched || got.ID != DefaultProfileID {
		t.Errorf("Resolve(other/deploy.md) = %q, %v; want default, false", got.ID, matched)
	}
	got, matched = c.Resolve("")
	if matched || got.ID != DefaultProfileID {
		t.Errorf("Resolve(empty) = %q, %v; want default, false", got.ID, matched)
	}
}

func TestResolveFirstRuleWithActiveProfile(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/good.yaml":  profileYAML("good", "1", "", "Good.", "[note]"),
		"profiles/other.yaml": profileYAML("other", "1", "", "Other.", "[note]"),
		"profiles/bad.yaml":   profileYAML("bad", "1", "", "Bad.", "[outage]"),
		"profiles/rules.yaml": `version: 1
rules:
  - glob: "docs/*.md"
    profile: bad
  - glob: "docs/*.md"
    profile: missing
  - glob: "docs/*.md"
    profile: good
  - glob: "docs/*.md"
    profile: other
`,
	})
	c := LoadCatalog(root)
	got, matched := c.Resolve("docs/a.md")
	if !matched || got.ID != "good" {
		t.Errorf("Resolve = %q, %v; want good, true (skip the disabled and the missing profile)", got.ID, matched)
	}
}

func TestLoadCatalogRedactsInstructions(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-secret"))
	p, ok := c.Profiles["leaky"]
	if !ok {
		t.Fatalf("profile leaky is missing; problems: %v", c.Problems)
	}
	if strings.Contains(p.Instructions, "sk-ant-FIXTUREFAKE") {
		t.Errorf("instructions keep the secret: %q", p.Instructions)
	}
	if p.Instructions == "" {
		t.Error("instructions are empty after redaction")
	}
}

func TestLoadCatalogProfileKeys(t *testing.T) {
	longID := func(n int) string { return "a" + strings.Repeat("b", n-1) }
	words := func(n int) string { return strings.Repeat("x ", n/2) } // n characters
	customTypes := func(n int) (map[string]string, string) {
		files := map[string]string{}
		ids := make([]string, 0, n)
		for i := range n {
			id := fmt.Sprintf("kind-%02d", i)
			ids = append(ids, id)
			files["card-types/"+id+".yaml"] = fmt.Sprintf("version: 1\nid: %s\ndescription: Kind %d.\n", id, i)
		}
		return files, "[" + strings.Join(ids, ", ") + "]"
	}
	types20, list20 := customTypes(20)
	types21, list21 := customTypes(21)

	cases := []struct {
		name  string
		extra map[string]string
		file  string // profile file content
		valid bool
	}{
		{"id 63 chars", nil, profileYAML(longID(63), "1", "", "Text.", "[note]"), true},
		{"id 64 chars", nil, profileYAML(longID(64), "1", "", "Text.", "[note]"), false},
		{"id starts with dash", nil, profileYAML(`"-ab"`, "1", "", "Text.", "[note]"), false},
		{"id upper case", nil, profileYAML("Abc", "1", "", "Text.", "[note]"), false},
		{"id has underscore", nil, profileYAML("a_b", "1", "", "Text.", "[note]"), false},
		{"id default is reserved", nil, profileYAML("default", "1", "", "Text.", "[note]"), false},
		{"version 1", nil, profileYAML("p", "1", "", "Text.", "[note]"), true},
		{"version 7", nil, profileYAML("p", "7", "", "Text.", "[note]"), true},
		{"version 0", nil, profileYAML("p", "0", "", "Text.", "[note]"), false},
		{"version negative", nil, profileYAML("p", "-1", "", "Text.", "[note]"), false},
		{"version text", nil, profileYAML("p", "two", "", "Text.", "[note]"), false},
		{"title 90 chars", nil, profileYAML("p", "1", strings.Repeat("t", 90), "Text.", "[note]"), true},
		{"title 91 chars", nil, profileYAML("p", "1", strings.Repeat("t", 91), "Text.", "[note]"), false},
		{"title 90 multibyte chars", nil, profileYAML("p", "1", strings.Repeat("é", 90), "Text.", "[note]"), true},
		{"instructions 4000 chars", nil, profileYAML("p", "1", "", `"`+words(4000)+`"`, "[note]"), true},
		{"instructions 4001 chars", nil, profileYAML("p", "1", "", `"`+words(4000)+`y"`, "[note]"), false},
		{"instructions empty", nil, profileYAML("p", "1", "", `""`, "[note]"), false},
		{"card_types one", nil, profileYAML("p", "1", "", "Text.", "[note]"), true},
		{"card_types empty", nil, profileYAML("p", "1", "", "Text.", "[]"), false},
		{"card_types 20 ids", types20, profileYAML("p", "1", "", "Text.", list20), true},
		{"card_types 21 ids", types21, profileYAML("p", "1", "", "Text.", list21), false},
		{"unknown key", nil, profileYAML("p", "1", "", "Text.", "[note]") + "instruction: x\n", false},
		{"missing instructions", nil, "version: 1\nid: p\nprofile_version: 1\ncard_types: [note]\n", false},
		{"missing profile_version", nil, "version: 1\nid: p\ninstructions: Text.\ncard_types: [note]\n", false},
		{"missing card_types", nil, "version: 1\nid: p\nprofile_version: 1\ninstructions: Text.\n", false},
		{"file format version 2", nil, strings.Replace(profileYAML("p", "1", "", "Text.", "[note]"), "version: 1", "version: 2", 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"profiles/p.yaml": tc.file}
			for k, v := range tc.extra {
				files[k] = v
			}
			c := LoadCatalog(writeCatalogBundle(t, files))
			if tc.valid {
				if got := activeCustom(c); got != 1 {
					t.Errorf("active custom profiles = %d, want 1; problems: %v", got, c.Problems)
				}
				if len(c.Problems) != 0 {
					t.Errorf("problems = %v, want none", c.Problems)
				}
				return
			}
			if got := activeCustom(c); got != 0 {
				t.Errorf("active custom profiles = %d, want 0", got)
			}
			if !hasProblem(c, "profiles/p.yaml") {
				t.Errorf("no problem for profiles/p.yaml: %v", c.Problems)
			}
		})
	}
}

func TestLoadCatalogIgnoresOtherFiles(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/p.yaml":     profileYAML("p", "1", "", "Text.", "[note]"),
		"profiles/README.md":  "Not a profile.\n",
		"profiles/notes.yml":  "not: a profile\n",
		"profiles/sub/q.yaml": profileYAML("q", "1", "", "Text.", "[note]"),
	})
	c := LoadCatalog(root)
	if _, ok := c.Profiles["p"]; !ok {
		t.Errorf("profile p is missing; problems: %v", c.Problems)
	}
	if _, ok := c.Profiles["q"]; ok {
		t.Error("profile q in a nested folder must be ignored")
	}
}

// typeYAML builds the text of one card type file. The values are raw YAML.
func typeYAML(id, description string) string {
	return fmt.Sprintf("version: 1\nid: %s\ndescription: %s\n", id, description)
}

// TestLoadCatalogCardTypeKeys checks the rules of card-types/<name>.yaml.
//
// @created-by T024
// @spec FR-018
func TestLoadCatalogCardTypeKeys(t *testing.T) {
	words := func(n int) string { return strings.Repeat("x ", n/2) } // n characters
	longID := func(n int) string { return "a" + strings.Repeat("b", n-1) }

	cases := []struct {
		name  string
		file  string
		valid bool
	}{
		{"id 2 chars", typeYAML("ab", "Text."), true},
		{"id 1 char", typeYAML("a", "Text."), false},
		{"id 40 chars", typeYAML(longID(40), "Text."), true},
		{"id 41 chars", typeYAML(longID(41), "Text."), false},
		{"id with digit and dash", typeYAML("a1-b2", "Text."), true},
		{"id starts with digit", typeYAML(`"1ab"`, "Text."), false},
		{"id starts with dash", typeYAML(`"-ab"`, "Text."), false},
		{"id upper case", typeYAML("Abc", "Text."), false},
		{"id has underscore", typeYAML("ab_cd", "Text."), false},
		{"description 1 char", typeYAML("kind", "x"), true},
		{"description 300 chars", typeYAML("kind", `"`+words(300)+`"`), true},
		{"description 301 chars", typeYAML("kind", `"`+words(300)+`y"`), false},
		{"description 300 multibyte chars", typeYAML("kind", `"`+strings.Repeat("é", 300)+`"`), true},
		{"description empty", typeYAML("kind", `""`), false},
		{"missing description", "version: 1\nid: kind\n", false},
		{"missing id", "version: 1\ndescription: Text.\n", false},
		{"unknown key", typeYAML("kind", "Text.") + "title: x\n", false},
		{"file format version 2", strings.Replace(typeYAML("kind", "Text."), "version: 1", "version: 2", 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := LoadCatalog(writeCatalogBundle(t, map[string]string{"card-types/t.yaml": tc.file}))
			if tc.valid {
				if len(c.Problems) != 0 {
					t.Errorf("problems = %v, want none", c.Problems)
				}
				if len(c.Types) != len(builtinTypeIDs)+1 {
					t.Errorf("type count = %d, want %d", len(c.Types), len(builtinTypeIDs)+1)
				}
				return
			}
			if !hasProblem(c, "card-types/t.yaml") {
				t.Errorf("no problem for card-types/t.yaml: %v", c.Problems)
			}
			if len(c.Types) != len(builtinTypeIDs) {
				t.Errorf("type count = %d, want %d (the broken file is dropped)", len(c.Types), len(builtinTypeIDs))
			}
		})
	}
}

// TestLoadCatalogCustomTypeActivatesProfile checks that a profile that lists a
// declared custom type is active.
//
// @created-by T024
// @spec FR-021
func TestLoadCatalogCustomTypeActivatesProfile(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-custom"))
	ct, ok := c.Types["incident"]
	if !ok {
		t.Fatalf("custom type incident is missing; problems: %v", c.Problems)
	}
	if ct.Layer != LayerBundle || ct.File != "card-types/incident.yaml" || ct.Line < 1 {
		t.Errorf("incident = %+v, want bundle layer at card-types/incident.yaml", ct)
	}
	p, ok := c.Profiles["incident-review"]
	if !ok || p.State != ProfileActive {
		t.Errorf("profile incident-review = %+v, %v; want active; problems: %v", p, ok, c.Problems)
	}
	if len(c.Problems) != 0 {
		t.Errorf("problems = %v, want none", c.Problems)
	}
}

// TestLoadCatalogUndeclaredTypeDisablesProfile checks the error and its position.
//
// @created-by T024
// @spec FR-021
func TestLoadCatalogUndeclaredTypeDisablesProfile(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-undeclared-type"))
	p, ok := c.Profiles["outage-notes"]
	if !ok || p.State != ProfileDisabled {
		t.Fatalf("profile outage-notes = %+v, %v; want disabled", p, ok)
	}
	var got *Problem
	for i, pr := range c.Problems {
		if pr.File == "profiles/outage.yaml" {
			got = &c.Problems[i]
		}
	}
	if got == nil {
		t.Fatalf("no problem for profiles/outage.yaml: %v", c.Problems)
	}
	if want := `card type "outage" is not declared`; got.Message != want {
		t.Errorf("message = %q, want %q", got.Message, want)
	}
	// The entry in `card_types: [outage]` starts after the bracket.
	if got.Line != 6 || got.Column != 14 {
		t.Errorf("position = %d:%d, want 6:14 (the list entry)", got.Line, got.Column)
	}
	if _, matched := c.Resolve("outage/a.md"); matched {
		t.Error("a disabled profile must not match a path")
	}
}

// TestLoadCatalogUndeclaredTypePositionInBlockList checks that the problem points
// at the entry that is not declared, not at the start of the list.
//
// @created-by T024
// @spec FR-021
func TestLoadCatalogUndeclaredTypePositionInBlockList(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/p.yaml": profileYAML("p", "1", "", "Text.", "\n  - note\n  - outage\n  - ghost"),
	})
	c := LoadCatalog(root)
	if p := c.Profiles["p"]; p.State != ProfileDisabled {
		t.Fatalf("profile p state = %q, want disabled", p.State)
	}
	var lines []int
	for _, pr := range c.Problems {
		if pr.File != "profiles/p.yaml" {
			continue
		}
		lines = append(lines, pr.Line)
		if pr.Column != 5 {
			t.Errorf("%s: column = %d, want 5", pr, pr.Column)
		}
	}
	// Line 7 holds "outage" and line 8 holds "ghost".
	if !slices.Equal(lines, []int{7, 8}) {
		t.Errorf("problem lines = %v, want [7 8]; problems: %v", lines, c.Problems)
	}
}

// TestLoadCatalogBuiltinIDReplacesOnlyDescription checks that a declared type
// with a built-in id changes the description and nothing else.
//
// @created-by T024
// @spec FR-018
func TestLoadCatalogBuiltinIDReplacesOnlyDescription(t *testing.T) {
	for _, id := range builtinTypeIDs {
		t.Run(id, func(t *testing.T) {
			root := writeCatalogBundle(t, map[string]string{
				"card-types/t.yaml": typeYAML(id, "Custom description."),
				"profiles/p.yaml":   profileYAML("p", "1", "", "Text.", "["+id+"]"),
			})
			c := LoadCatalog(root)
			if len(c.Problems) != 0 {
				t.Fatalf("problems = %v, want none (a built-in id is allowed)", c.Problems)
			}
			if len(c.Types) != len(builtinTypeIDs) {
				t.Errorf("type count = %d, want %d (no new type)", len(c.Types), len(builtinTypeIDs))
			}
			if got := c.Types[id].Description; got != "Custom description." {
				t.Errorf("description = %q, want the custom one", got)
			}
			if p := c.Profiles["p"]; p.State != ProfileActive {
				t.Errorf("profile p state = %q, want active", p.State)
			}
			// The other built-in types keep their text.
			base := LoadCatalog("")
			for _, other := range builtinTypeIDs {
				if other != id && c.Types[other].Description != base.Types[other].Description {
					t.Errorf("type %q description changed to %q", other, c.Types[other].Description)
				}
			}
			if def := c.Profiles[DefaultProfileID]; !slices.Equal(def.CardTypes, base.Profiles[DefaultProfileID].CardTypes) {
				t.Errorf("default profile types = %v, want unchanged", def.CardTypes)
			}
		})
	}
}

// TestLoadCatalogErrorFixOverrideFixture checks that a card-types file for the
// built-in id error_fix (with an underscore) loads: it replaces only the
// description, and a profile that lists error_fix stays active.
//
// @created-by REVIEW-FIX-032
// @spec FR-018
func TestLoadCatalogErrorFixOverrideFixture(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-builtin-override"))
	if len(c.Problems) != 0 {
		t.Fatalf("problems = %v, want none (a built-in id may have an underscore)", c.Problems)
	}
	if len(c.Types) != len(builtinTypeIDs) {
		t.Errorf("type count = %d, want %d (no new type)", len(c.Types), len(builtinTypeIDs))
	}
	ct := c.Types["error_fix"]
	if ct.Layer != LayerBundle || ct.File != "card-types/error_fix.yaml" {
		t.Errorf("error_fix = %+v, want layer bundle from card-types/error_fix.yaml", ct)
	}
	if want := "A failed build or test run, the cause and the change that fixed it."; ct.Description != want {
		t.Errorf("error_fix description = %q, want %q", ct.Description, want)
	}
	if p := c.Profiles["ci-log"]; p.State != ProfileActive {
		t.Errorf("profile ci-log state = %q, want active", p.State)
	}
	// A custom (not built-in) id with an underscore is still rejected.
	bad := LoadCatalog(writeCatalogBundle(t, map[string]string{"card-types/t.yaml": typeYAML("my_type", "Text.")}))
	if !hasProblem(bad, "card-types/t.yaml") {
		t.Errorf("custom id my_type: no problem, want the id pattern problem; problems: %v", bad.Problems)
	}
}

// TestLoadCatalogCustomCaseTypeIsReserved checks that a bundle cannot declare a
// custom card type with the reserved id "case": the file gets a problem record
// and the type is not added to the catalog.
//
// @created-by T049
// @spec FR-020
func TestLoadCatalogCustomCaseTypeIsReserved(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "card-types-reserved-case"))
	if !hasProblem(c, "card-types/case.yaml") {
		t.Errorf("no problem for card-types/case.yaml; problems: %v", c.Problems)
	}
	if ct, ok := c.Types["case"]; ok {
		t.Errorf("type case was added: %+v, want it absent", ct)
	}
	if len(c.Types) != len(builtinTypeIDs) {
		t.Errorf("type count = %d, want %d (no new type)", len(c.Types), len(builtinTypeIDs))
	}
}

// TestLoadCatalogDerivedTypesReserved checks that a custom card type with the id of a derived
// card type that the host passes is refused, and that the same type loads without it.
//
// @created-by T062
// @spec FR-020
func TestLoadCatalogDerivedTypesReserved(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{"card-types/d.yaml": typeYAML("derived-card", "A custom type.")})
	c := LoadCatalog(root, "derived-card")
	if !hasProblem(c, "card-types/d.yaml") {
		t.Errorf("no problem for card-types/d.yaml; problems: %v", c.Problems)
	}
	if _, ok := c.Types["derived-card"]; ok {
		t.Error("type derived-card was added, want it absent")
	}
	if plain := LoadCatalog(root); plain.Types["derived-card"].ID != "derived-card" {
		t.Errorf("without derived types the type must load; problems: %v", plain.Problems)
	}
}

// TestLoadCatalogCardTypeDescriptionRedacted checks that a secret in a
// description never reaches the catalog.
//
// @created-by T024
// @spec FR-022
func TestLoadCatalogCardTypeDescriptionRedacted(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"card-types/leaky.yaml": typeYAML("leaky", "Use the key sk-ant-FIXTUREFAKE0000000000000000 here."),
	})
	c := LoadCatalog(root)
	ct, ok := c.Types["leaky"]
	if !ok {
		t.Fatalf("type leaky is missing; problems: %v", c.Problems)
	}
	if strings.Contains(ct.Description, "sk-ant-FIXTUREFAKE") {
		t.Errorf("description keeps the secret: %q", ct.Description)
	}
	if ct.Description == "" {
		t.Error("description is empty after redaction")
	}
}

// layerPack names the layer of a pack.
func layerPack(id string) Layer { return Layer("pack:" + id) }

// writePacksList replaces bundle.yaml of a bundle from writeCatalogBundle with a
// file that lists the packs.
func writePacksList(t *testing.T, root string, ids ...string) {
	t.Helper()
	text := "version: 1\nid: test-team\npacks:\n"
	for _, id := range ids {
		text += "  - " + id + "\n"
	}
	if err := os.WriteFile(filepath.Join(root, "bundle.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestLoadCatalogPackLayers checks the layers of the valid fixture: the built-in
// items, the pack items and the bundle items.
//
// @created-by T033
// @spec FR-001
func TestLoadCatalogPackLayers(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-valid"))
	if len(c.Problems) != 0 {
		t.Fatalf("problems = %v, want none", c.Problems)
	}
	if want := []string{"base"}; !slices.Equal(c.Packs, want) {
		t.Errorf("packs = %v, want %v", c.Packs, want)
	}

	wantTypes := map[string]Layer{
		"note":       LayerBuiltin,
		"postmortem": layerPack("base"),
		"incident":   LayerBundle,
	}
	for id, layer := range wantTypes {
		ct, ok := c.Types[id]
		if !ok {
			t.Errorf("type %q is missing", id)
			continue
		}
		if ct.Layer != layer {
			t.Errorf("type %q layer = %q, want %q", id, ct.Layer, layer)
		}
	}
	if pm := c.Types["postmortem"]; pm.File != "packs/base/card-types/postmortem.yaml" {
		t.Errorf("postmortem file = %q, want a path relative to the bundle root", pm.File)
	}

	wantProfiles := map[string]Layer{
		DefaultProfileID: LayerBuiltin,
		"runbook":        layerPack("base"),
		"meeting-notes":  LayerBundle,
	}
	for id, layer := range wantProfiles {
		p, ok := c.Profiles[id]
		if !ok {
			t.Errorf("profile %q is missing", id)
			continue
		}
		if p.Layer != layer {
			t.Errorf("profile %q layer = %q, want %q", id, p.Layer, layer)
		}
		if p.State != ProfileActive {
			t.Errorf("profile %q state = %q, want active", id, p.State)
		}
	}
	if len(c.Profiles) != len(wantProfiles) {
		t.Errorf("profile count = %d, want %d", len(c.Profiles), len(wantProfiles))
	}
}

// TestLoadCatalogBundleReplacesPackItem checks that the bundle item replaces the
// pack item with the same id as a whole.
//
// @created-by T033
// @spec FR-001
func TestLoadCatalogBundleReplacesPackItem(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-valid"))
	mn, ok := c.Profiles["meeting-notes"]
	if !ok {
		t.Fatalf("profile meeting-notes is missing; problems: %v", c.Problems)
	}
	if mn.Layer != LayerBundle || mn.Version != 3 || mn.Title != "Meeting notes" {
		t.Errorf("meeting-notes = layer %q, version %d, title %q; want bundle, 3, Meeting notes", mn.Layer, mn.Version, mn.Title)
	}
	if want := []string{"decision", "task", "incident"}; !slices.Equal(mn.CardTypes, want) {
		t.Errorf("meeting-notes card types = %v, want %v", mn.CardTypes, want)
	}
	if !strings.Contains(mn.Instructions, "owner of each") {
		t.Errorf("meeting-notes instructions = %q, want the bundle text", mn.Instructions)
	}

	rb, ok := c.Profiles["runbook"]
	if !ok || rb.Layer != layerPack("base") {
		t.Errorf("runbook = %+v, %v; want a profile of pack:base", rb, ok)
	}
	got, matched := c.Resolve("runbooks/deploy.md")
	if !matched || got.ID != "runbook" || got.Layer != layerPack("base") {
		t.Errorf("Resolve(runbooks/deploy.md) = %q (%q), %v; want runbook from pack:base, true", got.ID, got.Layer, matched)
	}
	got, matched = c.Resolve("notes/meetings/2026/a.md")
	if !matched || got.ID != "meeting-notes" || got.Version != 3 {
		t.Errorf("Resolve(notes/meetings/2026/a.md) = %q v%d, %v; want meeting-notes v3, true", got.ID, got.Version, matched)
	}
}

// TestLoadCatalogLaterPackWins checks that, when two packs declare the same id,
// the pack listed later wins, for a profile and for a card type.
//
// @created-by T033
// @spec FR-001
func TestLoadCatalogLaterPackWins(t *testing.T) {
	check := func(t *testing.T, order []string, winner string) {
		root := writeCatalogBundle(t, map[string]string{
			"packs/one/profiles/shared.yaml":   profileYAML("shared", "1", "", "From one.", "[note]"),
			"packs/two/profiles/shared.yaml":   profileYAML("shared", "2", "", "From two.", "[task]"),
			"packs/one/card-types/kind.yaml":   typeYAML("kind", "From one."),
			"packs/two/card-types/kind.yaml":   typeYAML("kind", "From two."),
			"packs/one/profiles/only-one.yaml": profileYAML("only-one", "1", "", "Only one.", "[note]"),
		})
		writePacksList(t, root, order...)
		c := LoadCatalog(root)
		if len(c.Problems) != 0 {
			t.Fatalf("problems = %v, want none", c.Problems)
		}
		if !slices.Equal(c.Packs, order) {
			t.Errorf("packs = %v, want %v", c.Packs, order)
		}
		p, ok := c.Profiles["shared"]
		if !ok || p.Layer != layerPack(winner) || !strings.Contains(p.Instructions, "From "+winner) {
			t.Errorf("shared profile = %+v, %v; want the one of pack %q", p, ok, winner)
		}
		if ct := c.Types["kind"]; ct.Layer != layerPack(winner) || ct.Description != "From "+winner+"." {
			t.Errorf("kind type = %+v, want the one of pack %q", ct, winner)
		}
		if p := c.Profiles["only-one"]; p.Layer != layerPack("one") {
			t.Errorf("only-one layer = %q, want pack:one (no other pack declares it)", p.Layer)
		}
	}
	t.Run("one then two", func(t *testing.T) { check(t, []string{"one", "two"}, "two") })
	t.Run("two then one", func(t *testing.T) { check(t, []string{"two", "one"}, "one") })
}

// TestLoadCatalogUnlistedPackGivesNothing checks that a pack folder that
// bundle.yaml does not list is not loaded.
//
// @created-by T033
// @spec FR-001
func TestLoadCatalogUnlistedPackGivesNothing(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"packs/listed/profiles/listed.yaml":     profileYAML("listed", "1", "", "Listed.", "[note]"),
		"packs/unlisted/profiles/unlisted.yaml": profileYAML("unlisted", "1", "", "Unlisted.", "[note]"),
		"packs/unlisted/card-types/ghost.yaml":  typeYAML("ghost", "Never loaded."),
	})
	writePacksList(t, root, "listed")
	c := LoadCatalog(root)

	if want := []string{"listed"}; !slices.Equal(c.Packs, want) {
		t.Errorf("packs = %v, want %v", c.Packs, want)
	}
	if _, ok := c.Profiles["listed"]; !ok {
		t.Errorf("profile listed is missing; problems: %v", c.Problems)
	}
	if _, ok := c.Profiles["unlisted"]; ok {
		t.Error("profile unlisted comes from a pack that bundle.yaml does not list")
	}
	if _, ok := c.Types["ghost"]; ok {
		t.Error("type ghost comes from a pack that bundle.yaml does not list")
	}
	if len(c.Problems) != 0 {
		t.Errorf("problems = %v, want none", c.Problems)
	}
}

// TestLoadCatalogMissingPack checks the problem for a pack without a folder and
// that the bundle items still load.
//
// @created-by T033
// @spec FR-001
func TestLoadCatalogMissingPack(t *testing.T) {
	c := LoadCatalog(filepath.Join("testdata", "profiles-missing-pack"))

	if len(c.Packs) != 0 {
		t.Errorf("packs = %v, want none", c.Packs)
	}
	var found []Problem
	for _, p := range c.Problems {
		if p.File == "bundle.yaml" {
			found = append(found, p)
		}
	}
	if len(found) != 1 {
		t.Fatalf("bundle.yaml problems = %v, want 1; all: %v", found, c.Problems)
	}
	// The entry in `packs: [meetings]` starts after the bracket.
	p := found[0]
	if p.Message != `pack "meetings" not found` || p.Line != 3 || p.Column != 9 {
		t.Errorf("problem = %s, want bundle.yaml:3:9: pack \"meetings\" not found", p)
	}
	if len(c.Problems) != 1 {
		t.Errorf("problems = %v, want only the missing pack", c.Problems)
	}

	rb, ok := c.Profiles["runbook"]
	if !ok || rb.Layer != LayerBundle || rb.State != ProfileActive {
		t.Errorf("runbook = %+v, %v; want an active bundle profile", rb, ok)
	}
	got, matched := c.Resolve("runbooks/a.md")
	if !matched || got.ID != "runbook" {
		t.Errorf("Resolve(runbooks/a.md) = %q, %v; want runbook, true", got.ID, matched)
	}
}

// TestLoadCatalogBundleRulesBeforePackRules checks the order of the rules and of
// the rule problems: the bundle first, then the packs from the last to the first.
//
// @created-by T033
// @spec FR-008
func TestLoadCatalogBundleRulesBeforePackRules(t *testing.T) {
	rules := func(profile string) string {
		return fmt.Sprintf("version: 1\nrules:\n  - glob: \"docs/*.md\"\n    profile: %s\n", profile)
	}
	root := writeCatalogBundle(t, map[string]string{
		"profiles/rules.yaml":           rules("ghost-bundle"),
		"packs/one/profiles/rules.yaml": rules("ghost-one"),
		"packs/two/profiles/rules.yaml": rules("ghost-two"),
	})
	writePacksList(t, root, "one", "two")
	c := LoadCatalog(root)

	var layers []Layer
	for _, r := range c.Rules {
		layers = append(layers, r.Layer)
	}
	if want := []Layer{LayerBundle, layerPack("two"), layerPack("one")}; !slices.Equal(layers, want) {
		t.Fatalf("rule layers = %v, want %v", layers, want)
	}

	var files []string
	for _, p := range c.Problems {
		files = append(files, p.File)
	}
	want := []string{"profiles/rules.yaml", "packs/two/profiles/rules.yaml", "packs/one/profiles/rules.yaml"}
	if !slices.Equal(files, want) {
		t.Errorf("problem files = %v, want %v (bundle rules are checked first)", files, want)
	}
}

// TestLoadCatalogPackProblemFilesAreRelative checks that a problem in a pack file
// names the file relative to the bundle root, and that the other files load.
//
// @created-by T033
// @spec FR-020
func TestLoadCatalogPackProblemFilesAreRelative(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"packs/base/profiles/runbook.yaml":    profileYAML("runbook", "1", "", "Text.", "[note]") + "instruction: x\n",
		"packs/base/profiles/good.yaml":       profileYAML("good", "1", "", "Text.", "[note]"),
		"packs/base/card-types/broken.yaml":   "version: 1\nid: broken\n",
		"packs/base/profiles/undeclared.yaml": profileYAML("undeclared", "1", "", "Text.", "[outage]"),
	})
	writePacksList(t, root, "base")
	c := LoadCatalog(root)

	for _, file := range []string{
		"packs/base/profiles/runbook.yaml",
		"packs/base/card-types/broken.yaml",
		"packs/base/profiles/undeclared.yaml",
	} {
		if !hasProblem(c, file) {
			t.Errorf("no problem for %s: %v", file, c.Problems)
		}
	}
	for _, p := range c.Problems {
		if filepath.IsAbs(p.File) || strings.Contains(p.File, `\`) {
			t.Errorf("problem file %q is not a slash path relative to the bundle root", p.File)
		}
	}
	if g, ok := c.Profiles["good"]; !ok || g.Layer != layerPack("base") || g.State != ProfileActive {
		t.Errorf("good = %+v, %v; want an active profile of pack:base", g, ok)
	}
	if u, ok := c.Profiles["undeclared"]; !ok || u.State != ProfileDisabled {
		t.Errorf("undeclared = %+v, %v; want a disabled profile", u, ok)
	}
}
