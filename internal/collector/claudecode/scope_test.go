package claudecode

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// @created-by T015
// @spec FR-001

// fakeProbe is a RepoProbe over a fixed list of repositories: the longest root that holds the
// path wins.
type fakeProbe struct {
	repos map[string]string // root -> origin
}

func (f fakeProbe) Root(path string) (string, string, bool) {
	best := ""
	for root := range f.repos {
		rel, err := filepath.Rel(root, filepath.Clean(path))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if len(root) > len(best) {
			best = root
		}
	}
	if best == "" {
		return "", "", false
	}
	return best, f.repos[best], true
}

// scopeWorld is a temp tree with two repositories and a folder outside of them.
type scopeWorld struct {
	repoA, repoB, outside string
	probe                 fakeProbe
}

func newScopeWorld(t *testing.T) scopeWorld {
	t.Helper()
	base := t.TempDir()
	w := scopeWorld{
		repoA:   filepath.Join(base, "repo-a"),
		repoB:   filepath.Join(base, "repo-b"),
		outside: filepath.Join(base, "notes"),
	}
	w.probe = fakeProbe{repos: map[string]string{
		w.repoA: "github.com/acme/repo-a",
		w.repoB: "github.com/acme/repo-b",
	}}
	return w
}

// scopeUpdate builds the FileUpdate of one pass over the session file from the offset from.
// It returns the update and the offset after the pass, for the next pass of the same file.
func scopeUpdate(t *testing.T, probe RepoProbe, b *sessionBuilder, from int64) (store.FileUpdate, int64) {
	t.Helper()
	env := newEnv(t, nil)
	env.c.opts.Repos = probe
	path := env.put(demoFolder, "sess-scope.jsonl", b.bytes())
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	run, err := env.c.loadRun(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var res FileResult
	read, err := readFrom(t.Context(), path, from, from, &res)
	if err != nil {
		t.Fatal(err)
	}
	sf := store.SourceFile{Path: path}
	upd, err := env.c.buildUpdate(t.Context(), run, path, info, sf, read, nil, nil, from == 0, &res)
	if err != nil {
		t.Fatalf("buildUpdate: %v", err)
	}
	return upd, read.next
}

// sessionIn starts a session with the working folder cwd and a user turn.
func sessionIn(cwd string) *sessionBuilder {
	return newSession("sess-scope", cwd, fixtureStart()).userText("start the work")
}

func touchedRoots(u store.FileUpdate) []string {
	var out []string
	for _, r := range u.TouchedRoots {
		out = append(out, r.Root)
	}
	slices.Sort(out)
	return out
}

func TestScopeCwdInsideRepository(t *testing.T) {
	w := newScopeWorld(t)
	upd, _ := scopeUpdate(t, w.probe, sessionIn(filepath.Join(w.repoA, "sub")), 0)
	if upd.RepoRoot != w.repoA || upd.Origin != "github.com/acme/repo-a" {
		t.Fatalf("RepoRoot, Origin = %q, %q; want %q, %q", upd.RepoRoot, upd.Origin, w.repoA, "github.com/acme/repo-a")
	}
	if upd.TouchedOutside || len(upd.TouchedRoots) != 0 {
		t.Fatalf("touched = %v, outside %v; want none", upd.TouchedRoots, upd.TouchedOutside)
	}
}

func TestScopeCwdOutsideRepository(t *testing.T) {
	w := newScopeWorld(t)
	upd, _ := scopeUpdate(t, w.probe, sessionIn(w.outside), 0)
	if upd.RepoRoot != "" || upd.Origin != "" {
		t.Fatalf("RepoRoot, Origin = %q, %q; want empty", upd.RepoRoot, upd.Origin)
	}
}

func TestScopeNilProbeGivesNoFacts(t *testing.T) {
	w := newScopeWorld(t)
	b := sessionIn(w.repoA).assistantToolUse("Read", map[string]any{"file_path": filepath.Join(w.repoB, "x.go")})
	upd, _ := scopeUpdate(t, nil, b, 0)
	if upd.RepoRoot != "" || upd.Origin != "" || len(upd.TouchedRoots) != 0 || upd.TouchedOutside {
		t.Fatalf("facts with a nil probe: %+v", upd)
	}
}

func TestScopeTouchedToolInputs(t *testing.T) {
	w := newScopeWorld(t)
	file := filepath.Join(w.repoB, "pkg", "x.go")
	dir := filepath.Join(w.repoB, "pkg")
	tools := []struct {
		name  string
		input map[string]any
	}{
		{"Read", map[string]any{"file_path": file}},
		{"Edit", map[string]any{"file_path": file, "old_string": "a", "new_string": "b"}},
		{"Write", map[string]any{"file_path": file, "content": "c"}},
		{"MultiEdit", map[string]any{"file_path": file, "edits": []any{}}},
		{"NotebookEdit", map[string]any{"notebook_path": file, "new_source": "x"}},
		{"Grep", map[string]any{"path": dir, "pattern": "x"}},
		{"Glob", map[string]any{"path": dir, "pattern": "*.go"}},
	}
	for _, tc := range tools {
		t.Run(tc.name, func(t *testing.T) {
			b := sessionIn(w.repoA).assistantToolUse(tc.name, tc.input)
			upd, _ := scopeUpdate(t, w.probe, b, 0)
			if !slices.Equal(touchedRoots(upd), []string{w.repoB}) {
				t.Fatalf("TouchedRoots = %v, want [%s]", upd.TouchedRoots, w.repoB)
			}
			if got := upd.TouchedRoots[0].Origin; got != "github.com/acme/repo-b" {
				t.Fatalf("touched origin = %q", got)
			}
			if upd.TouchedOutside {
				t.Fatal("TouchedOutside is set for a file inside a repository")
			}
		})
	}
}

func TestScopeRelativePathUsesCwd(t *testing.T) {
	w := newScopeWorld(t)
	// From repo-a/sub, "../../repo-b/x.go" is a file of repo-b.
	rel := filepath.Join("..", "..", "repo-b", "x.go")
	b := sessionIn(filepath.Join(w.repoA, "sub")).assistantToolUse("Read", map[string]any{"file_path": rel})
	upd, _ := scopeUpdate(t, w.probe, b, 0)
	if !slices.Equal(touchedRoots(upd), []string{w.repoB}) {
		t.Fatalf("TouchedRoots = %v, want [%s]", upd.TouchedRoots, w.repoB)
	}
}

func TestScopeTouchedOutside(t *testing.T) {
	w := newScopeWorld(t)
	b := sessionIn(w.repoA).assistantToolUse("Write", map[string]any{"file_path": filepath.Join(w.outside, "todo.md"), "content": "x"})
	upd, _ := scopeUpdate(t, w.probe, b, 0)
	if !upd.TouchedOutside {
		t.Fatal("TouchedOutside is not set for a file outside any repository")
	}
	if len(upd.TouchedRoots) != 0 {
		t.Fatalf("TouchedRoots = %v, want none", upd.TouchedRoots)
	}
}

func TestScopeBashIsNotParsed(t *testing.T) {
	w := newScopeWorld(t)
	cmd := "cat " + filepath.Join(w.outside, "secret.txt") + " " + filepath.Join(w.repoB, "x.go")
	b := sessionIn(w.repoA).assistantToolUse("Bash", map[string]any{"command": cmd, "path": filepath.Join(w.outside, "p")})
	upd, _ := scopeUpdate(t, w.probe, b, 0)
	if upd.TouchedOutside || len(upd.TouchedRoots) != 0 {
		t.Fatalf("Bash call gave facts: roots %v, outside %v", upd.TouchedRoots, upd.TouchedOutside)
	}
}

func TestScopeRedactsRootsAndOrigins(t *testing.T) {
	base := t.TempDir()
	token := "ghp_" + strings.Repeat("a", 36)
	repo := filepath.Join(base, "repo-t")
	probe := fakeProbe{repos: map[string]string{repo: "https://" + token + "@github.com/acme/repo-t"}}
	b := sessionIn(repo).assistantToolUse("Read", map[string]any{"file_path": filepath.Join(repo, "x.go")})
	upd, _ := scopeUpdate(t, probe, b, 0)
	if upd.Origin == "" || strings.Contains(upd.Origin, token) {
		t.Fatalf("Origin = %q, want it masked", upd.Origin)
	}
	if len(upd.TouchedRoots) != 1 || upd.TouchedRoots[0].Origin == "" || strings.Contains(upd.TouchedRoots[0].Origin, token) {
		t.Fatalf("TouchedRoots = %+v, want a masked origin", upd.TouchedRoots)
	}
}

// A pass reports the facts of its own events only. The second pass adds roots and, with no outside
// file in it, leaves TouchedOutside unset: the collector never sends a clearing value, and the
// store keeps the flag sticky (T020).
func TestScopeSecondPassAddsRootsAndNeverClears(t *testing.T) {
	w := newScopeWorld(t)
	b := sessionIn(w.repoA).
		assistantToolUse("Write", map[string]any{"file_path": filepath.Join(w.outside, "todo.md"), "content": "x"})
	first, next := scopeUpdate(t, w.probe, b, 0)
	if !first.TouchedOutside {
		t.Fatal("first pass: TouchedOutside is not set")
	}

	b.assistantToolUse("Read", map[string]any{"file_path": filepath.Join(w.repoB, "x.go")})
	second, _ := scopeUpdate(t, w.probe, b, next)
	if !slices.Equal(touchedRoots(second), []string{w.repoB}) {
		t.Fatalf("second pass TouchedRoots = %v, want [%s]", second.TouchedRoots, w.repoB)
	}
	if second.TouchedOutside {
		t.Fatal("second pass reports TouchedOutside for a pass without an outside file")
	}
}

// A relative path with no cwd to resolve it against has an unknown location. The collector fails
// closed: the pass counts as touching a file outside any repository.
//
// @created-by T019
func TestScopeRelativePathWithoutCwdFailsClosed(t *testing.T) {
	w := newScopeWorld(t)
	b := sessionIn("").assistantToolUse("Read", map[string]any{"file_path": filepath.Join("pkg", "x.go")})
	upd, _ := scopeUpdate(t, w.probe, b, 0)
	if !upd.TouchedOutside {
		t.Fatal("TouchedOutside is not set for a relative path without a cwd")
	}
	if len(upd.TouchedRoots) != 0 {
		t.Fatalf("TouchedRoots = %v, want none", upd.TouchedRoots)
	}
}

// @created-by T024
// @modified-by review-phase-3
func TestOnRepoFactsCalledOnlyWithRoots(t *testing.T) {
	w := newScopeWorld(t)
	tests := []struct {
		name string
		cwd  string
		want int
	}{
		{"session in a repository", filepath.Join(w.repoA, "sub"), 1},
		{"session outside a repository", w.outside, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newEnv(t, nil)
			calls := 0
			env.c.opts.Repos = w.probe
			env.c.opts.OnRepoFacts = func() { calls++ }
			env.put(demoFolder, "sess-scope.jsonl", sessionIn(tt.cwd).bytes())
			if _, err := env.c.Sync(t.Context(), SyncFull); err != nil {
				t.Fatalf("Sync: %v", err)
			}
			if calls != tt.want {
				t.Fatalf("OnRepoFacts calls = %d, want %d", calls, tt.want)
			}
		})
	}
}

// The repository of the first cwd stays the session root. A later cwd in another repository is a
// working-folder fact: it joins the touched roots (review phase 3).
//
// @created-by review-phase-3
func TestScopeCwdChangeToOtherRepositoryIsTouched(t *testing.T) {
	w := newScopeWorld(t)
	b := sessionIn(w.repoA).assistantText("ok")
	b.cwd = w.repoB
	b.userText("move on").assistantText("ok")
	upd, _ := scopeUpdate(t, w.probe, b, 0)
	if upd.RepoRoot != w.repoA {
		t.Fatalf("RepoRoot = %q, want %q", upd.RepoRoot, w.repoA)
	}
	if !slices.Equal(touchedRoots(upd), []string{w.repoB}) {
		t.Fatalf("TouchedRoots = %v, want [%s]", upd.TouchedRoots, w.repoB)
	}
	if upd.TouchedOutside {
		t.Fatal("TouchedOutside is set for two repository folders")
	}
}

// A later cwd outside any repository sets TouchedOutside.
//
// @created-by review-phase-3
func TestScopeCwdChangeOutsideRepositoryIsOutside(t *testing.T) {
	w := newScopeWorld(t)
	b := sessionIn(w.repoA).assistantText("ok")
	b.cwd = w.outside
	b.userText("move on").assistantText("ok")
	upd, _ := scopeUpdate(t, w.probe, b, 0)
	if upd.RepoRoot != w.repoA {
		t.Fatalf("RepoRoot = %q, want %q", upd.RepoRoot, w.repoA)
	}
	if !upd.TouchedOutside {
		t.Fatal("TouchedOutside is not set for a cwd outside any repository")
	}
}

// OnRepoFacts fires for the first pass that stores a repository fact and not again for a pass
// that adds none.
//
// @created-by review-phase-3
func TestOnRepoFactsNotCalledWithoutNewFacts(t *testing.T) {
	w := newScopeWorld(t)
	env := newEnv(t, nil)
	calls := 0
	env.c.opts.Repos = w.probe
	env.c.opts.OnRepoFacts = func() { calls++ }
	b := sessionIn(w.repoA).assistantText("ok")
	part := b.bytes()
	path := env.put(demoFolder, "sess-scope.jsonl", part)
	if _, err := env.c.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls after the first pass = %d, want 1", calls)
	}
	b.userText("more").assistantText("ok")
	appendTo(t, path, b.bytes()[len(part):])
	if _, err := env.c.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls after a pass without new facts = %d, want 1", calls)
	}
}
