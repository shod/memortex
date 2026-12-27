package claudecode

import (
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// @created-by T006
// @spec FR-001, FR-011

// resolveEnv makes an env whose Getenv returns the given home folder.
func resolveEnv(t *testing.T, home string) *collectorEnv {
	t.Helper()
	env := newEnv(t, nil)
	env.c.opts.Getenv = func(k string) string {
		if k == "USERPROFILE" {
			return home
		}
		return ""
	}
	return env
}

func projectBySlug(t *testing.T, env *collectorEnv, slug string) (store.Project, bool) {
	t.Helper()
	all, err := env.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.Slug == slug {
			return p, true
		}
	}
	return store.Project{}, false
}

func countProjects(t *testing.T, env *collectorEnv) int {
	t.Helper()
	all, err := env.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

func resolve(t *testing.T, env *collectorEnv, run *runState, cwd string) *int64 {
	t.Helper()
	id, err := env.c.resolveProject(t.Context(), run, cwd)
	if err != nil {
		t.Fatalf("resolveProject(%q): %v", cwd, err)
	}
	return id
}

func TestResolveProjectCreatesFromLastFolder(t *testing.T) {
	env := resolveEnv(t, `C:\Users\me`)
	run := &runState{slugs: map[string]int64{}}
	id := resolve(t, env, run, `C:\Projects\Tripbot`)
	if id == nil {
		t.Fatal("got nil, want a project ID")
	}
	p, ok := projectBySlug(t, env, "tripbot")
	if !ok {
		t.Fatal("project tripbot not created")
	}
	if p.ID != *id || p.Name != "Tripbot" || p.LocalPath != `C:\Projects\Tripbot` {
		t.Fatalf("project = %+v, id %d", p, *id)
	}
}

func TestResolveProjectSameSlugSameRow(t *testing.T) {
	env := resolveEnv(t, `C:\Users\me`)
	run := &runState{slugs: map[string]int64{}}
	first := resolve(t, env, run, `C:\Projects\Tripbot`)
	before := countProjects(t, env)
	for _, cwd := range []string{`c:\projects\tripbot`, `D:\Work\tripbot`} {
		got := resolve(t, env, run, cwd)
		if first == nil || got == nil || *got != *first {
			t.Fatalf("resolveProject(%q) = %v, want %v", cwd, got, first)
		}
	}
	if n := countProjects(t, env); n != before {
		t.Fatalf("projects = %d, want %d", n, before)
	}
}

func TestResolveProjectNoPrefixMatch(t *testing.T) {
	env := resolveEnv(t, `C:\Users\me`)
	run := &runState{slugs: map[string]int64{}}
	parent := resolve(t, env, run, `C:\Projects\Tripbot`)
	child := resolve(t, env, run, `C:\Projects\tripbot\web`)
	if parent == nil || child == nil || *parent == *child {
		t.Fatalf("parent %v, child %v: want two different IDs", parent, child)
	}
	if _, ok := projectBySlug(t, env, "web"); !ok {
		t.Fatal("project web not created")
	}
}

func TestResolveProjectUnusableFolders(t *testing.T) {
	home := `C:\Users\me`
	env := resolveEnv(t, home)
	before := countProjects(t, env)
	for _, cwd := range []string{"", `C:\`, home} {
		run := &runState{slugs: map[string]int64{}}
		if got := resolve(t, env, run, cwd); got != nil {
			t.Fatalf("resolveProject(%q) = %d, want nil", cwd, *got)
		}
	}
	if n := countProjects(t, env); n != before {
		t.Fatalf("projects = %d, want %d", n, before)
	}
}

func TestResolveProjectHomeFromHOME(t *testing.T) {
	env := newEnv(t, nil)
	env.c.opts.Getenv = func(k string) string {
		if k == "HOME" {
			return "/home/me"
		}
		return ""
	}
	run := &runState{slugs: map[string]int64{}}
	if got := resolve(t, env, run, "/home/me"); got != nil {
		t.Fatalf("home folder gave project %d, want nil", *got)
	}
}

func TestResolveProjectStoresNoSecret(t *testing.T) {
	env := resolveEnv(t, `C:\Users\me`)
	rec := env.recordLogs()
	token := "ghp_" + secretToken(36, secAlnum)
	run := &runState{slugs: map[string]int64{}}
	_ = resolve(t, env, run, `C:\Projects\`+token)
	all, err := env.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		for _, v := range []string{p.Slug, p.Name, p.LocalPath, p.Aliases, p.RepoURL} {
			if strings.Contains(v, token) {
				t.Fatalf("project %+v holds the token", p)
			}
		}
	}
	if strings.Contains(rec.text(), token) {
		t.Fatal("a log line holds the token")
	}
}

func TestResolveProjectFillsRunMap(t *testing.T) {
	env := resolveEnv(t, `C:\Users\me`)
	run := &runState{slugs: map[string]int64{}}
	id := resolve(t, env, run, `C:\Projects\Tripbot`)
	if id == nil || run.slugs["tripbot"] != *id {
		t.Fatalf("run.slugs = %v, want tripbot -> %v", run.slugs, id)
	}
	// A slug that is only in the run map must not reach the store: the ID
	// below is not a real row, so a store write would give another ID.
	const fake int64 = 987654
	run.slugs["ghost"] = fake
	got := resolve(t, env, run, `D:\Work\Ghost`)
	if got == nil || *got != fake {
		t.Fatalf("got %v, want %d from the run map", got, fake)
	}
	if _, ok := projectBySlug(t, env, "ghost"); ok {
		t.Fatal("store got a write for a slug that is in the run map")
	}
}

// resolveEnvRules makes an env whose project rules hold the given home folder.
// Getenv returns a different folder, so a test also proves that
// ProjectRules.Home wins over the environment fallback.
//
// @created-by T005
func resolveEnvRules(t *testing.T, home string) *collectorEnv {
	t.Helper()
	env := resolveEnv(t, `C:\Users\elsewhere`)
	env.c.opts.ProjectRules = store.ProjectRules{Home: home}
	return env
}

// TestResolveProjectHomeFromRulesWinsOverEnv checks that ProjectRules.Home is
// used before the USERPROFILE fallback.
//
// @created-by T005
// @spec FR-001
func TestResolveProjectHomeFromRulesWinsOverEnv(t *testing.T) {
	env := resolveEnvRules(t, `C:\Users\alex`)
	before := countProjects(t, env)
	run := &runState{slugs: map[string]int64{}}
	if got := resolve(t, env, run, `C:\Users\alex`); got != nil {
		t.Fatalf("home folder from the rules gave project %d, want nil", *got)
	}
	if n := countProjects(t, env); n != before {
		t.Fatalf("projects = %d, want %d", n, before)
	}
}

// TestResolveProjectWorktreeLinksToMainProject checks that a worktree session
// and a main session link to one project, whichever comes first (US1).
//
// @created-by T005
// @spec FR-001
func TestResolveProjectWorktreeLinksToMainProject(t *testing.T) {
	env := resolveEnvRules(t, `C:\Users\alex`)
	before := countProjects(t, env)
	run := &runState{slugs: map[string]int64{}}
	worktree := `C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539`
	first := resolve(t, env, run, worktree)
	second := resolve(t, env, run, `C:\Projects\stargazer`)
	if first == nil || second == nil || *first != *second {
		t.Fatalf("worktree %v, main %v: want one project ID", first, second)
	}
	if n := countProjects(t, env); n != before+1 {
		t.Fatalf("projects = %d, want %d", n, before+1)
	}
	p, ok := projectBySlug(t, env, "stargazer")
	if !ok {
		t.Fatal("project stargazer not created")
	}
	if p.ID != *first || p.LocalPath != `C:\Projects\stargazer` {
		t.Fatalf("project = %+v, id %d: want local_path %q", p, *first, `C:\Projects\stargazer`)
	}
}

// TestResolveProjectWorktreeSecretNameStoresNoSecret checks that a worktree
// whose name is a secret still links to the main project, and that no stored
// project field or log line holds the secret (US1 scenario 5, SC-005).
//
// @created-by T005
// @spec FR-001
func TestResolveProjectWorktreeSecretNameStoresNoSecret(t *testing.T) {
	env := resolveEnvRules(t, `C:\Users\alex`)
	rec := env.recordLogs()
	token := "ghp_" + secretToken(36, secAlnum)
	run := &runState{slugs: map[string]int64{}}
	got := resolve(t, env, run, `C:\Projects\stargazer\.claude\worktrees\`+token)
	if got == nil {
		t.Fatal("got nil, want the project ID of stargazer")
	}
	p, ok := projectBySlug(t, env, "stargazer")
	if !ok || p.ID != *got {
		t.Fatalf("project stargazer = %+v (found %v), want ID %d", p, ok, *got)
	}
	all, err := env.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range all {
		for _, v := range []string{q.Slug, q.Name, q.LocalPath, q.Aliases, q.RepoURL} {
			if strings.Contains(v, token) {
				t.Fatalf("project %+v holds the token", q)
			}
		}
	}
	if strings.Contains(rec.text(), token) {
		t.Fatal("a log line holds the token")
	}
}
