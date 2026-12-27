package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/store"
)

// @created-by T031
// @spec FR-010, FR-017a, FR-018, SC-007

// safetyBase returns a short fixed folder for the cwd values of the safety
// tests. A long random-looking name would be changed by the redactor, and then
// the folder would no longer match the exclusion (not what these tests check).
func safetyBase() string {
	if runtime.GOOS == "windows" {
		return `C:\brain-test`
	}
	return "/brain-test"
}

// useSafetyCollector replaces the collector with a new one over the same store.
// The config holds the extra keys; llmWorkDir reaches the engine as
// Options.LLMWorkDir. The clock is injected, so idle segments close.
func (e *e2eEnv) useSafetyCollector(now time.Time, extra map[string][]string, llmWorkDir string) {
	e.t.Helper()
	cfg := map[string][]string{"roots": {e.root}}
	for k, v := range extra {
		cfg[k] = v
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	env := map[string]string{"CODEX_HOME": e.home, "USERPROFILE": e.home, "HOME": e.home}
	c, err := New(claudecode.Options{
		SourceID:   e.srcID,
		Store:      e.st,
		Now:        func() time.Time { return now },
		Getenv:     func(k string) string { return env[k] },
		LLMWorkDir: llmWorkDir,
	}, string(b))
	if err != nil {
		e.t.Fatalf("New: %v", err)
	}
	e.c = c
}

// A processed file that is deleted from disk becomes "gone". The item, its
// segments and its card stay (FR-010, SC-007).
//
// @created-by T031
// @spec FR-010, SC-007
func TestSyncDeletedFileIsGoneAndKnowledgeStays(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	id := uuid(301)
	e.put(incrDateDir, id, dialogRollout(id, fixtureCwd).all())
	e.sync()

	it := e.item(id)
	segs := e.segments(it)
	if len(segs) == 0 {
		t.Fatal("no segments after the first sync")
	}
	e.forceSegmentStatus(segs[0].ID, "carded")
	cardID, err := e.st.CreateCard(t.Context(), store.Card{
		ItemID: it.ID, SegmentID: &segs[0].ID, Type: "note", Title: "t", Summary: "s",
		Importance: 1, OccurredAt: fixtureStart,
	})
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	path := e.pathOf(incrDateDir, id)
	if got := e.file(path).State; got != "active" {
		t.Fatalf("state before delete = %q, want active", got)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	e.sync()

	if got := e.file(path).State; got != "gone" {
		t.Errorf("state after delete = %q, want gone", got)
	}
	if got := e.item(id).ID; got != it.ID {
		t.Errorf("item id changed: %d -> %d", it.ID, got)
	}
	after := e.segments(it)
	if len(after) != len(segs) || after[0].ID != segs[0].ID || after[0].Status != "carded" {
		t.Errorf("segments changed: %+v -> %+v", viewSegs(segs), viewSegs(after))
	}
	cards, err := e.st.ListCards(t.Context(), store.CardFilter{ItemID: it.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].ID != cardID {
		t.Errorf("cards = %+v, want only card %d", cards, cardID)
	}
}

// wantAllExcluded fails unless the session has segments and every one is
// skipped with the reason excluded.
func (e *e2eEnv) wantAllExcluded(id string) {
	e.t.Helper()
	segs := e.segments(e.item(id))
	if len(segs) == 0 {
		e.t.Errorf("%s: no segments", id)
	}
	for _, g := range segs {
		if g.Status != "skipped" || g.SkipReason != "excluded" {
			e.t.Errorf("%s: segment %d status/reason = %q/%q, want skipped/excluded",
				id, g.Seq, g.Status, g.SkipReason)
		}
	}
}

// Sessions under exclude_cwd, under the LLM work folder and in a folder that
// matches exclude_projects_glob are skipped as excluded (FR-018, research R11).
//
// @created-by T031
// @spec FR-018
func TestSyncExcludedSessionsAreSkipped(t *testing.T) {
	base := safetyBase()
	excluded := filepath.Join(base, "private")
	work := filepath.Join(base, "llm-workdir")
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useSafetyCollector(fixtureStart.Add(24*time.Hour), map[string][]string{
		"exclude_cwd":           {excluded},
		"exclude_projects_glob": {"tmp-*"},
	}, work)

	cwds := map[string]string{
		uuid(311): excluded,
		uuid(312): filepath.Join(excluded, "deep"),
		uuid(313): work,
		uuid(314): filepath.Join(work, "sub", "dir"),
		uuid(315): filepath.Join(base, "tmp-scratch"),
	}
	for id, cwd := range cwds {
		e.put(incrDateDir, id, dialogRollout(id, cwd).all())
	}
	// A control session in a normal folder must not be excluded.
	control := uuid(316)
	e.put(incrDateDir, control, dialogRollout(control, filepath.Join(base, "normal")).all())
	e.sync()

	for id := range cwds {
		e.wantAllExcluded(id)
	}
	controlSegs := e.segments(e.item(control))
	if len(controlSegs) == 0 {
		t.Error("control: no segments, the filter is not proven selective")
	}
	for _, g := range controlSegs {
		if g.SkipReason == "excluded" || g.Status == "skipped" {
			t.Errorf("control: segment %d status/reason = %q/%q, want not skipped and not excluded",
				g.Seq, g.Status, g.SkipReason)
		}
	}
}

// execRollout is a short session with the given originator and source.
func execRollout(id, cwd, originator, source string) *rollout {
	uri := cwdURI(cwd)
	r := newRollout(fixtureStart)
	r.add(
		sessionMeta(id, cwd, originator, source, fixtureVersion, []string{cwd}),
		turnContext(cwd),
	)
	r.add(taskStarted("turn-1"),
		userItem("Run the tests."),
		agentItem("commentary", "I will run the tests."),
		commandItem(shell("go test ./..."), uri, 0, "PASS"),
		agentItem("final_answer", "The tests pass."),
		taskComplete("turn-1", 1000, "The tests pass."),
	)
	return r
}

// A non-interactive session (originator codex_exec, source exec) is collected
// like an interactive one (FR-017a, research R11).
//
// @created-by T031
// @spec FR-017a
func TestSyncNonInteractiveSessionIsCollectedLikeInteractive(t *testing.T) {
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useSafetyCollector(fixtureStart.Add(24*time.Hour), nil, "")
	cwd := filepath.Join(safetyBase(), "normal")
	inter, exec := uuid(321), uuid(322)
	e.put(incrDateDir, inter, execRollout(inter, cwd, fixtureOrig, fixtureSource).all())
	e.put(incrDateDir, exec, execRollout(exec, cwd, "codex_exec", "exec").all())
	e.sync()

	a, b := e.segments(e.item(inter)), e.segments(e.item(exec))
	if len(b) == 0 {
		t.Fatal("non-interactive session: no segments")
	}
	kinds := func(segs []store.Segment) (out []string) {
		for _, g := range segs {
			out = append(out, g.Kind+"/"+g.Status+"/"+g.SkipReason)
		}
		return out
	}
	if !slices.Equal(kinds(a), kinds(b)) {
		t.Errorf("segments differ: interactive %v, non-interactive %v", kinds(a), kinds(b))
	}
	for _, g := range b {
		if g.SkipReason == "excluded" {
			t.Errorf("non-interactive segment %d is excluded", g.Seq)
		}
	}
	ia, ib := e.item(inter), e.item(exec)
	if ia.Title != ib.Title || e.projectSlug(ia) != e.projectSlug(ib) {
		t.Errorf("item differs: title %q/%q, project %q/%q",
			ia.Title, ib.Title, e.projectSlug(ia), e.projectSlug(ib))
	}
	m := meta(t, ib)
	if m["originator"] != "codex_exec" || m["client_source"] != "exec" {
		t.Errorf("meta originator/client_source = %q/%q, want codex_exec/exec",
			m["originator"], m["client_source"])
	}
}
