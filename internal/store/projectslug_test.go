package store

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// projectCwdCase is one row of testdata/project_cwds.json.
//
// @created-by T002
type projectCwdCase struct {
	Cwd  string `json:"cwd"`
	Home string `json:"home"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

// TestProjectFromCwdFixture checks every fixture case.
//
// @created-by T002
// @spec FR-001
// @spec FR-002
// @spec FR-004
func TestProjectFromCwdFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/project_cwds.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []projectCwdCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("fixture is empty")
	}
	for _, c := range cases {
		t.Run(c.Cwd, func(t *testing.T) {
			ref, ok := ProjectFromCwd(c.Cwd, ProjectRules{Home: c.Home})
			if ref.Slug != c.Slug || ref.Name != c.Name || ok != c.OK {
				t.Errorf("ProjectFromCwd(%q, %q) = (%q, %q, %v), want (%q, %q, %v)",
					c.Cwd, c.Home, ref.Slug, ref.Name, ok, c.Slug, c.Name, c.OK)
			}
			if ok {
				if want := trimmedCwd(c.Cwd); ref.Path != want {
					t.Errorf("Path = %q, want %q", ref.Path, want)
				}
			} else if ref != (ProjectRef{}) {
				t.Errorf("ok=false gave a non-empty ref %+v", ref)
			}
		})
	}
}

// TestProjectFromCwdSameSlugForSpellings checks that case, separators and a
// trailing slash do not change the slug.
//
// @created-by T002
// @spec FR-003
func TestProjectFromCwdSameSlugForSpellings(t *testing.T) {
	const home = `C:\Users\alex`
	spellings := []string{`C:\Projects\Tripbot`, `c:\projects\tripbot`, `C:/Projects/Tripbot/`}
	ref, ok := ProjectFromCwd(spellings[0], ProjectRules{Home: home})
	want := ref.Slug
	if !ok || want == "" {
		t.Fatalf("ProjectFromCwd(%q) = (%q, %v), want a usable slug", spellings[0], want, ok)
	}
	for _, cwd := range spellings[1:] {
		ref, ok := ProjectFromCwd(cwd, ProjectRules{Home: home})
		got := ref.Slug
		if !ok || got != want {
			t.Errorf("ProjectFromCwd(%q) slug = %q (ok=%v), want %q", cwd, got, ok, want)
		}
	}
}

// worktreeCwdCase is one row of testdata/worktree_cwds.json.
//
// @created-by T004
type worktreeCwdCase struct {
	Cwd   string   `json:"cwd"`
	Home  string   `json:"home"`
	Roots []string `json:"roots"`
	Slug  string   `json:"slug"`
	Name  string   `json:"name"`
	Path  string   `json:"path"`
	OK    bool     `json:"ok"`
}

// TestProjectFromCwdWorktreeFixture checks slug, name, path and ok of every
// worktree fixture row.
//
// @created-by T004
// @spec FR-001
// @spec FR-002
// @spec FR-003
// @spec FR-004
func TestProjectFromCwdWorktreeFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/worktree_cwds.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []worktreeCwdCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("fixture is empty")
	}
	for _, c := range cases {
		t.Run(c.Cwd, func(t *testing.T) {
			rules := ProjectRules{Home: c.Home, WorktreeRoots: c.Roots}
			ref, ok := ProjectFromCwd(c.Cwd, rules)
			want := ProjectRef{Slug: c.Slug, Name: c.Name, Path: c.Path}
			if ref != want || ok != c.OK {
				t.Errorf("ProjectFromCwd(%q, %+v) = (%+v, %v), want (%+v, %v)",
					c.Cwd, rules, ref, ok, want, c.OK)
			}
		})
	}
}

// TestProjectFromCwdWorktreeSameSlugForSpellings checks that case, separators,
// a trailing slash and a subfolder of a worktree do not change the slug.
//
// @created-by T004
// @spec FR-005
func TestProjectFromCwdWorktreeSameSlugForSpellings(t *testing.T) {
	const home = `C:\Users\alex`
	spellings := []string{
		`C:\Projects\stargazer\.claude\worktrees\x`,
		`c:/projects/stargazer/.CLAUDE/worktrees/x/`,
		`C:\Projects\stargazer\.claude\worktrees\x\src\`,
	}
	ref, ok := ProjectFromCwd(spellings[0], ProjectRules{Home: home})
	want := ref.Slug
	if !ok || want == "" {
		t.Fatalf("ProjectFromCwd(%q) = (%q, %v), want a usable slug", spellings[0], want, ok)
	}
	for _, cwd := range spellings[1:] {
		ref, ok := ProjectFromCwd(cwd, ProjectRules{Home: home})
		if !ok || ref.Slug != want {
			t.Errorf("ProjectFromCwd(%q) slug = %q (ok=%v), want %q", cwd, ref.Slug, ok, want)
		}
	}
}

// TestProjectFromCwdCodexChatFolder checks that a Codex Desktop chat folder
// (<any>\Codex\<YYYY-MM-DD>\<chat>[\...]) gives no project, and that similar
// folders keep the results of the last-folder rule.
//
// @created-by T015
// @spec FR-013a
func TestProjectFromCwdCodexChatFolder(t *testing.T) {
	cases := []struct {
		name string
		cwd  string
		home string
		slug string // expected slug; empty when ok is false
		ok   bool
	}{
		{"chat folder", `C:\Users\demo\Documents\Codex\2026-11-27\new-chat`, `C:\Users\demo`, "", false},
		{"chat folder with slashes", `C:/Users/demo/Documents/Codex/2026-11-27/new-chat`, `C:\Users\demo`, "", false},
		{"sub-folder of a chat folder", `C:\Users\demo\Documents\Codex\2026-11-27\new-chat\src`, `C:\Users\demo`, "", false},
		{"posix chat folder", `/home/demo/Documents/Codex/2026-11-27/x`, `/home/demo`, "", false},
		{"repo named Codex", `C:\Projects\Codex`, `C:\Users\demo`, "codex", true},
		{"date folder outside Codex", `C:\Work\2026-11-27\x`, `C:\Users\demo`, "x", true},
		{"ordinary project", `C:\Projects\acme-b2c`, `C:\Users\demo`, "acme-b2c", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ref, ok := ProjectFromCwd(c.cwd, ProjectRules{Home: c.home})
			if ok != c.ok || ref.Slug != c.slug {
				t.Errorf("ProjectFromCwd(%q) = (%q, %v), want (%q, %v)",
					c.cwd, ref.Slug, ok, c.slug, c.ok)
			}
			if !ok && ref != (ProjectRef{}) {
				t.Errorf("ok=false gave a non-empty ref %+v", ref)
			}
		})
	}
}

// trimmedCwd returns the expected Path of a usable cwd: spaces trimmed, "/"
// turned into a backslash for a Windows path, and trailing separators removed.
//
// @created-by T002
func trimmedCwd(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if isWindowsPath(cwd) {
		return strings.TrimRight(strings.ReplaceAll(cwd, "/", `\`), `\`)
	}
	return strings.TrimRight(cwd, "/")
}
