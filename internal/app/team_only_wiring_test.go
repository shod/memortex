package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// TestTeamOnlyGateReachesClaudeCodeCollector checks that setGate puts the scope gate into the
// claude_code collectors: a gate without a valid snapshot defers, so no item is stored. Without
// a gate (normal mode) the same session is stored.
//
// @created-by T031
// @spec FR-020
func TestTeamOnlyGateReachesClaudeCodeCollector(t *testing.T) {
	for _, tc := range []struct {
		name     string
		gated    bool
		wantItem bool
	}{
		{"team-only gate defers without a snapshot", true, false},
		{"normal mode has no gate", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newFailClosedEnv(t)
			root := filepath.Join(t.TempDir(), "projects")
			if err := os.MkdirAll(filepath.Join(root, "wired"), 0o755); err != nil {
				t.Fatal(err)
			}
			session := controlSession{id: "sesswired", cwd: e.personalRoot, reads: []string{e.personalFile}}
			start := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
			if err := os.WriteFile(filepath.Join(root, "wired", session.id+".jsonl"), controlSessionLines(t, session, start), 0o644); err != nil {
				t.Fatal(err)
			}
			srcJSON := `{"roots":[` + jsonString(root) + `]}`
			src := store.Source{Kind: "claude_code", Name: "wired", Enabled: true, ConfigJSON: srcJSON}
			id, err := e.st.UpsertSource(e.ctx, src)
			if err != nil {
				t.Fatalf("upsert source: %v", err)
			}
			src.ID = id

			set := newClaudeCodeSet(e.st, config.Config{DataDir: e.dataDir}, nil)
			if tc.gated {
				set.setGate(newScopeGate(func() bundle.Snapshot { return bundle.Snapshot{} }))
			}
			job, err := set.factory()(src)
			if err != nil {
				t.Fatalf("factory: %v", err)
			}
			if _, err := job.Run(e.ctx, scheduler.TriggerManual); err != nil {
				t.Fatalf("sync: %v", err)
			}

			_, err = e.st.GetItemByExternalID(e.ctx, id, session.id)
			if got := err == nil; got != tc.wantItem {
				t.Errorf("item stored = %v, want %v (err %v)", got, tc.wantItem, err)
			}
		})
	}
}

// TestTeamOnlyRegistersNoProfileSource checks that team-only mode adds no profile.md source,
// so no profile card comes from it (FR-022). Normal mode adds the source.
//
// @created-by T031
// @spec FR-022
func TestTeamOnlyRegistersNoProfileSource(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want int
	}{{"team-only", 0}, {"normal", 1}} {
		t.Run(tc.mode, func(t *testing.T) {
			st, cfg := openCollectorsStore(t)
			cfg.InstanceMode = tc.mode
			if err := registerProfileKind(t.Context(), scheduler.NewRegistry(), st, cfg, nil); err != nil {
				t.Fatalf("register profile kind: %v", err)
			}
			srcs, err := st.ListSources(t.Context())
			if err != nil {
				t.Fatalf("list sources: %v", err)
			}
			if len(srcs) != tc.want {
				t.Errorf("sources = %d, want %d", len(srcs), tc.want)
			}
		})
	}
}

// codexWiringSession is the id of the session in the codex_dialog fixture.
const codexWiringSession = "00000000-0000-4000-8000-000000000001"

// writeCodexWiringSession copies the codex_dialog fixture into a new sessions root and sets
// its working folder to cwd. It returns the source config JSON for the root.
func writeCodexWiringSession(t *testing.T, cwd string) string {
	t.Helper()
	// A short temp dir: a long t.TempDir() name looks like a secret in redact.
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	data, err := os.ReadFile(filepath.Join("..", "collector", "codex", "testdata", "codex_dialog.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	// The fixture holds the folder as a JSON string; replace it with the escaped cwd.
	escaped := strings.Trim(jsonString(cwd), `"`)
	text := strings.ReplaceAll(string(data), `C:\Projects\demo-app`, escaped)
	dayDir := filepath.Join(root, "2026", "11", "27")
	if err := os.MkdirAll(dayDir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	name := "rollout-2026-11-27T09-00-00-" + codexWiringSession + ".jsonl"
	if err := os.WriteFile(filepath.Join(dayDir, name), []byte(text), 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
	return `{"roots":[` + jsonString(root) + `]}`
}

// TestTeamOnlyGateReachesCodexCollector checks that the gate of the claude_code set reaches the
// codex collectors too (FR-020): a gate without a valid snapshot defers, so no item is stored.
// Without a gate (normal mode) the same session is stored. The test fails when the codex
// collector is built without the gate.
//
// @created-by T020
// @spec FR-020
func TestTeamOnlyGateReachesCodexCollector(t *testing.T) {
	for _, tc := range []struct {
		name     string
		gated    bool
		wantItem bool
	}{
		{"team-only gate defers without a snapshot", true, false},
		{"normal mode has no gate", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newFailClosedEnv(t)
			src := store.Source{Kind: "codex", Name: "codex", Enabled: true, ConfigJSON: writeCodexWiringSession(t, e.personalRoot)}
			id, err := e.st.UpsertSource(e.ctx, src)
			if err != nil {
				t.Fatalf("upsert source: %v", err)
			}
			src.ID = id

			reg := scheduler.NewRegistry()
			set := registerCollectors(reg, e.st, config.Config{DataDir: e.dataDir}, nil)
			if tc.gated {
				set.setGate(newScopeGate(func() bundle.Snapshot { return bundle.Snapshot{} }))
			}
			job, err := set.codex.factory()(src)
			if err != nil {
				t.Fatalf("factory: %v", err)
			}
			if _, err := job.Run(e.ctx, scheduler.TriggerManual); err != nil {
				t.Fatalf("sync: %v", err)
			}

			_, err = e.st.GetItemByExternalID(e.ctx, id, codexWiringSession)
			if got := err == nil; got != tc.wantItem {
				t.Errorf("item stored = %v, want %v (err %v)", got, tc.wantItem, err)
			}
		})
	}
}

// TestCodexCollectorGetsRepoProbe checks that the codex collector has the repository probe and
// the wake function of the claude_code set: a session in a git repository stores a repository
// fact and wakes the scope runner. The test fails when the codex collector has no probe.
//
// @created-by T020
// @spec FR-020
func TestCodexCollectorGetsRepoProbe(t *testing.T) {
	e := newFailClosedEnv(t)
	src := store.Source{Kind: "codex", Name: "codex", Enabled: true, ConfigJSON: writeCodexWiringSession(t, e.teamRoot)}
	id, err := e.st.UpsertSource(e.ctx, src)
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	src.ID = id

	reg := scheduler.NewRegistry()
	set := registerCollectors(reg, e.st, config.Config{DataDir: e.dataDir}, nil)
	wakes := 0
	set.setWake(func() { wakes++ })
	job, err := set.codex.factory()(src)
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(e.ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := e.st.GetItemByExternalID(e.ctx, id, codexWiringSession); err != nil {
		t.Fatalf("item not stored: %v", err)
	}
	if wakes == 0 {
		t.Error("wake calls = 0, want at least 1: the codex collector has no repository probe or wake function")
	}
}
