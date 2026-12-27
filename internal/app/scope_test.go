package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// fakeScopeStore is an in-memory scopeStore.
type fakeScopeStore struct {
	mu    sync.Mutex
	repos []store.ScopeRepo
	ch    chan store.ScopeInput
}

func newFakeScopeStore(repos ...store.ScopeRepo) *fakeScopeStore {
	return &fakeScopeStore{repos: repos, ch: make(chan store.ScopeInput, 16)}
}

func (f *fakeScopeStore) ListScopeRepos(context.Context) ([]store.ScopeRepo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]store.ScopeRepo(nil), f.repos...), nil
}

func (f *fakeScopeStore) ListScopeFolders(context.Context) ([]store.ScopeFolder, error) {
	return nil, nil
}

func (f *fakeScopeStore) ApplyScope(_ context.Context, in store.ScopeInput, _ ...store.ScopeOption) (store.ScopeResult, error) {
	f.ch <- in
	return store.ScopeResult{}, nil
}

func (f *fakeScopeStore) PurgePersonal(context.Context) (store.PurgeResult, error) {
	return store.PurgeResult{}, nil
}

// makeGitRepo creates a fixture repository with the given origin url ("" = no
// origin remote) and returns its root.
func makeGitRepo(t *testing.T, name, origin string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\trepositoryformatversion = 0\n"
	if origin != "" {
		cfg += "[remote \"origin\"]\n\turl = " + origin + "\n"
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// makeBundle writes a bundle folder with the given repo patterns under dir.
func makeBundle(t *testing.T, dir string, patterns ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := "version: 1\nrepos:\n"
	for _, p := range patterns {
		src += "  - " + p + "\n"
	}
	if len(patterns) == 0 {
		src = "version: 1\nrepos: []\n"
	}
	src += "folders: []\n"
	files := map[string]string{"bundle.yaml": "version: 1\nid: test-team\n", "sources.yaml": src}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// targetByID returns the target of one repository id.
func targetByID(t *testing.T, in store.ScopeInput, id int64) store.ScopeTarget {
	t.Helper()
	for _, r := range in.Repos {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no target for repo %d in %+v", id, in.Repos)
	return store.ScopeTarget{}
}

// runScopeOnce starts a runner, fires the first timer and returns the input.
func runScopeOnce(t *testing.T, st *fakeScopeStore, bundlePath string, log *slog.Logger) (*fakeExportClock, *scopeRunner, store.ScopeInput) {
	t.Helper()
	clock := newFakeExportClock()
	r := newScopeRunner(clock, st, bundlePath, nil, log)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitTimers(t, clock, 1)
	clock.advance(scopeFirstDelay)
	return clock, r, waitScopeInput(t, st)
}

func waitTimers(t *testing.T, c *fakeExportClock, n int) {
	t.Helper()
	deadline := time.Now().Add(exportWait)
	for c.pending() < n {
		if time.Now().After(deadline) {
			t.Fatalf("pending timers = %d, want %d", c.pending(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func waitScopeInput(t *testing.T, st *fakeScopeStore) store.ScopeInput {
	t.Helper()
	select {
	case in := <-st.ch:
		return in
	case <-time.After(exportWait):
		t.Fatal("no ApplyScope call arrived")
		return store.ScopeInput{}
	}
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestScopeRunnerTargets checks the target and the reason of each repository.
//
// @created-by T023
// @spec FR-012
func TestScopeRunnerTargets(t *testing.T) {
	team := makeGitRepo(t, "team", "git@github.com:Acme/KB.git")
	other := makeGitRepo(t, "other", "https://github.com/someone/else.git")
	noOrigin := makeGitRepo(t, "noorigin", "")
	// The bundle repository has an origin that no pattern matches.
	bundleRepo := makeGitRepo(t, "bundlerepo", "https://github.com/acme-private/bundle.git")
	bundleDir := makeBundle(t, filepath.Join(bundleRepo, "bundle"), "github.com/acme/*")
	missing := filepath.Join(t.TempDir(), "gone")

	st := newFakeScopeStore(
		store.ScopeRepo{ID: 1, RootPath: team, Scope: "personal", Reason: "no match"},
		store.ScopeRepo{ID: 2, RootPath: other, Scope: "team", Reason: "pattern x"},
		store.ScopeRepo{ID: 3, RootPath: noOrigin, Scope: "personal", Reason: "no origin"},
		store.ScopeRepo{ID: 4, RootPath: bundleRepo, Scope: "personal", Reason: "no match"},
		store.ScopeRepo{ID: 5, RootPath: missing, Scope: "team", Reason: "pattern x"},
	)
	_, _, in := runScopeOnce(t, st, bundleDir, discardLog())

	if in.BundleState != "ok" {
		t.Fatalf("BundleState = %q, want ok", in.BundleState)
	}
	if len(in.Repos) != 5 {
		t.Fatalf("targets = %d, want one for every repository (5)", len(in.Repos))
	}
	want := map[int64][3]string{
		1: {"github.com/acme/kb", "team", "pattern github.com/acme/*"},
		2: {"github.com/someone/else", "personal", "no match"},
		3: {"", "personal", "no origin"},
		4: {"github.com/acme-private/bundle", "team", "bundle repository"},
		5: {"", "personal", "root missing"},
	}
	for id, w := range want {
		got := targetByID(t, in, id)
		if got.Origin != w[0] || got.Scope != w[1] || got.Reason != w[2] {
			t.Errorf("repo %d = {%q %q %q}, want %v", id, got.Origin, got.Scope, got.Reason, w)
		}
	}
}

// TestScopeRunnerBundleRepoWithoutPattern checks FR-012: the bundle repository
// is team even when the allowlist has no pattern at all.
//
// @created-by T023
// @spec FR-012
func TestScopeRunnerBundleRepoWithoutPattern(t *testing.T) {
	bundleRepo := makeGitRepo(t, "bundlerepo", "https://github.com/acme/kb.git")
	bundleDir := makeBundle(t, filepath.Join(bundleRepo, "bundle"))
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: bundleRepo, Scope: "personal", Reason: "no match"})

	_, _, in := runScopeOnce(t, st, bundleDir, discardLog())

	got := targetByID(t, in, 1)
	if got.Scope != "team" || got.Reason != "bundle repository" {
		t.Fatalf("bundle repo = {%q %q}, want team / bundle repository", got.Scope, got.Reason)
	}
}

// TestScopeRunnerNoBundleAndInvalid checks that every repository gets personal
// (fail closed) when there is no bundle or the bundle is invalid.
//
// @created-by T023
// @spec FR-017
func TestScopeRunnerNoBundleAndInvalid(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/acme/kb.git")
	badBundle := t.TempDir()
	if err := os.WriteFile(filepath.Join(badBundle, "bundle.yaml"), []byte("version: 9\nid: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, path, state, reason string
	}{
		{"none", "", "none", "no bundle"},
		{"invalid", badBundle, "invalid", "allowlist invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "team", Reason: "pattern x"})
			_, _, in := runScopeOnce(t, st, tc.path, discardLog())
			if in.BundleState != tc.state {
				t.Fatalf("BundleState = %q, want %q", in.BundleState, tc.state)
			}
			got := targetByID(t, in, 1)
			if got.Scope != "personal" || got.Reason != tc.reason {
				t.Fatalf("target = {%q %q}, want personal / %q", got.Scope, got.Reason, tc.reason)
			}
			if tc.state == "invalid" && (in.Message == "" || len(in.Problems) == 0) {
				t.Fatalf("invalid bundle has no message or problems: %+v", in)
			}
		})
	}
}

// TestScopeRunnerWake checks that Wake starts a cycle before the 2-minute timer
// and that the interval timer starts one too.
//
// @created-by T023
// @spec FR-019
func TestScopeRunnerWake(t *testing.T) {
	st := newFakeScopeStore()
	clock, r, _ := runScopeOnce(t, st, "", discardLog())
	waitTimers(t, clock, 1)

	r.Wake()
	waitScopeInput(t, st)
	waitTimers(t, clock, 1)

	clock.advance(scopeInterval)
	waitScopeInput(t, st)
	select {
	case <-st.ch:
		t.Fatal("unexpected extra cycle")
	case <-time.After(50 * time.Millisecond):
	}
}

// TestScopeRunnerWakeKeepsTimer checks that a Wake keeps the pending interval
// timer. On the real clock each timer holds a goroutine until it fires, so a new
// timer per Wake would keep one goroutine alive for 2 minutes for every Wake.
//
// @created-by review-phase-3
// @spec FR-019
func TestScopeRunnerWakeKeepsTimer(t *testing.T) {
	st := newFakeScopeStore()
	clock, r, _ := runScopeOnce(t, st, "", discardLog())
	waitTimers(t, clock, 1)

	for range 5 {
		r.Wake()
		waitScopeInput(t, st)
	}
	// Give the loop time to set a new timer if it would.
	time.Sleep(20 * time.Millisecond)
	if n := clock.pending(); n != 1 {
		t.Fatalf("pending timers after 5 wakes = %d, want 1", n)
	}
}

// TestScopeRunnerLogsChange checks the "scope changed" log line.
//
// @created-by T023
// @spec FR-022
func TestScopeRunnerLogsChange(t *testing.T) {
	repo := makeGitRepo(t, "r", "https://github.com/acme/kb.git")
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "personal", Reason: "no match"})
	var buf exportLogBuffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	// The log line is written after ApplyScope returns, so wait for it.
	runScopeOnce(t, st, bundleDir, log)

	want := `msg="scope changed" source_kind=repo source=github.com/acme/kb from=personal to=team reason="pattern github.com/acme/*"`
	deadline := time.Now().Add(exportWait)
	for {
		if strings.Contains(buf.text(), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("log lacks %q", want)
		}
		time.Sleep(time.Millisecond)
	}
}
