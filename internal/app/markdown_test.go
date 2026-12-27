package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/markdown"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

type fakeMarkdownSyncer struct {
	mode  markdown.SyncMode
	calls int
	res   markdown.SyncResult
	err   error
}

func (f *fakeMarkdownSyncer) Sync(_ context.Context, mode markdown.SyncMode) (markdown.SyncResult, error) {
	f.mode = mode
	f.calls++

	return f.res, f.err
}

func markdownTestConfig(t *testing.T) (config.Config, []config.MarkdownSource) {
	t.Helper()

	srcs := []config.MarkdownSource{
		{Name: "notes", Path: filepath.Join(t.TempDir(), "notes"), Namespace: "personal", Exclude: []string{"drafts/**"}},
		{Name: "wiki", Path: filepath.Join(t.TempDir(), "wiki"), Namespace: "work"},
	}

	return config.Config{DataDir: t.TempDir(), MarkdownSources: srcs}, srcs
}

func listMarkdownSources(t *testing.T, st *store.Store) []store.Source {
	t.Helper()

	all, err := st.ListSources(t.Context())
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}

	var out []store.Source

	for _, s := range all {
		if s.Kind == markdownKind {
			out = append(out, s)
		}
	}

	return out
}

func TestSyncMarkdownSourcesCreatesRowPerEntry(t *testing.T) {
	st, _ := openCollectorsStore(t)
	cfg, entries := markdownTestConfig(t)

	if err := syncMarkdownSources(t.Context(), st, cfg); err != nil {
		t.Fatalf("sync sources: %v", err)
	}

	rows := listMarkdownSources(t, st)
	if len(rows) != len(entries) {
		t.Fatalf("rows = %d, want %d", len(rows), len(entries))
	}

	for _, e := range entries {
		idx := slices.IndexFunc(rows, func(s store.Source) bool { return s.Name == "markdown:"+e.Name })
		if idx < 0 {
			t.Fatalf("no row for %q: %+v", e.Name, rows)
		}

		row := rows[idx]
		if row.Namespace != e.Namespace || row.SyncIntervalS != 120 || !row.Enabled {
			t.Errorf("%s: row = %+v", e.Name, row)
		}

		var got struct {
			Root    string   `json:"root"`
			Exclude []string `json:"exclude"`
		}

		if err := json.Unmarshal([]byte(row.ConfigJSON), &got); err != nil {
			t.Fatalf("%s: config_json %q: %v", e.Name, row.ConfigJSON, err)
		}

		if got.Root != e.Path || !slices.Equal(got.Exclude, e.Exclude) {
			t.Errorf("%s: config = %+v, want root %q exclude %v", e.Name, got, e.Path, e.Exclude)
		}
	}
}

func TestSyncMarkdownSourcesSecondStartChangesNothing(t *testing.T) {
	st, _ := openCollectorsStore(t)
	cfg, _ := markdownTestConfig(t)

	if err := syncMarkdownSources(t.Context(), st, cfg); err != nil {
		t.Fatalf("first start: %v", err)
	}

	first := listMarkdownSources(t, st)
	if len(first) == 0 {
		t.Fatal("first start made no rows")
	}

	if err := syncMarkdownSources(t.Context(), st, cfg); err != nil {
		t.Fatalf("second start: %v", err)
	}

	second := listMarkdownSources(t, st)
	if len(second) != len(first) {
		t.Fatalf("rows = %d, want %d", len(second), len(first))
	}

	for i := range first {
		if first[i].ID != second[i].ID || first[i].Name != second[i].Name ||
			first[i].ConfigJSON != second[i].ConfigJSON || first[i].Namespace != second[i].Namespace ||
			first[i].SyncIntervalS != second[i].SyncIntervalS || first[i].Enabled != second[i].Enabled {
			t.Errorf("row %d changed: %+v -> %+v", i, first[i], second[i])
		}
	}
}

func TestSyncMarkdownSourcesNoEntryNoRow(t *testing.T) {
	st, _ := openCollectorsStore(t)

	if err := syncMarkdownSources(t.Context(), st, config.Config{DataDir: t.TempDir()}); err != nil {
		t.Fatalf("sync sources: %v", err)
	}

	if rows := listMarkdownSources(t, st); len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
}

func TestMarkdownFactoryBadConfigIsConfigError(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	f := markdownFactory(st, cfg, nil)

	_, err := f(store.Source{ID: 1, Kind: markdownKind, Name: "markdown:bad", ConfigJSON: `{"root": 5}`})

	var je *scheduler.JobError
	if !errors.As(err, &je) || je.Kind != "config" {
		t.Fatalf("err = %v, want JobError{Kind:config}", err)
	}
}

func TestMarkdownJobRunsSyncFullOnTimer(t *testing.T) {
	f := &fakeMarkdownSyncer{res: markdown.SyncResult{
		ItemsSeen: 1, ItemsNew: 2, ItemsUpdated: 3, SegmentsNew: 4, SegmentsSkipped: 5, ParseErrors: 6,
	}}

	got, err := markdownJob{c: f}.Run(t.Context(), scheduler.TriggerTimer)
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if f.calls != 1 || f.mode != markdown.SyncFull {
		t.Errorf("calls = %d, mode = %v, want 1 call with SyncFull", f.calls, f.mode)
	}

	want := scheduler.Result{
		ItemsSeen: 1, ItemsNew: 2, ItemsUpdated: 3, SegmentsNew: 4, SegmentsSkipped: 5, ParseErrors: 6,
	}
	if got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
}

func TestMarkdownJobReturnsSyncError(t *testing.T) {
	boom := errors.New("boom")

	_, err := markdownJob{c: &fakeMarkdownSyncer{err: boom}}.Run(t.Context(), scheduler.TriggerTimer)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestMarkdownOptionsSkipRoots(t *testing.T) {
	cfg, entries := markdownTestConfig(t)
	cfg.BundlePath = filepath.Join(t.TempDir(), "bundle")
	cfg.ObsidianDir = filepath.Join(t.TempDir(), "export")
	cfg.SyncDir = filepath.Join(t.TempDir(), "sync")

	skip, _ := markdownOptions(cfg, entries[0])

	for _, want := range []string{cfg.BundlePath, cfg.ObsidianDir, cfg.SyncDir} {
		if !slices.Contains(skip, want) {
			t.Errorf("SkipRoots %v lacks %q", skip, want)
		}
	}
}

func TestMarkdownOptionsSkipRootsOmitUnset(t *testing.T) {
	cfg, entries := markdownTestConfig(t)
	cfg.BundlePath = filepath.Join(t.TempDir(), "bundle")

	skip, _ := markdownOptions(cfg, entries[0])

	if !slices.Equal(skip, []string{cfg.BundlePath}) {
		t.Errorf("SkipRoots = %v, want only the bundle path", skip)
	}
}

func TestMarkdownOptionsOtherSources(t *testing.T) {
	cfg, entries := markdownTestConfig(t)

	_, other := markdownOptions(cfg, entries[0])
	if !slices.Equal(other, []string{entries[1].Path}) {
		t.Errorf("OtherSources = %v, want [%q]", other, entries[1].Path)
	}

	_, other = markdownOptions(cfg, entries[1])
	if !slices.Equal(other, []string{entries[0].Path}) {
		t.Errorf("OtherSources = %v, want [%q]", other, entries[0].Path)
	}
}

func TestRegisterCollectorsRegistersMarkdownKind(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	ctx := t.Context()

	root := filepath.Join(t.TempDir(), "notes")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	id, err := st.UpsertSource(ctx, store.Source{
		Kind: markdownKind, Name: "markdown:notes", Enabled: true,
		ConfigJSON: `{"root":` + jsonString(root) + `}`,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	reg := scheduler.NewRegistry()
	registerCollectors(reg, st, cfg, nil)

	sched := scheduler.New(st, reg, scheduler.WithTick(time.Hour))
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)

		_ = sched.Run(runCtx)
	}()
	t.Cleanup(func() { cancel(); <-done })

	// A source of an unregistered kind is skipped and never gets a run. Ask for
	// a manual run until one is recorded.
	deadline := time.Now().Add(10 * time.Second)

	for {
		sched.Trigger(id)

		if run, err := st.GetSyncRun(ctx, 1); err == nil && run.Status != "running" {
			if run.SourceID != id || run.Status != "ok" {
				t.Fatalf("run = %+v, want status ok for source %d", run, id)
			}

			return
		}

		if time.Now().After(deadline) {
			t.Fatal("no finished run for the markdown source: the kind is not registered")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// TestPrepareMarkdownSourcesDisablesRowWithoutEntry checks the start step that runDaemonWith
// calls: a row whose entry left the config is disabled and its items are stale (FR-021).
//
// @created-by phase-4-review
// @spec FR-021
func TestPrepareMarkdownSourcesDisablesRowWithoutEntry(t *testing.T) {
	st, _ := openCollectorsStore(t)
	cfg, _ := markdownTestConfig(t)

	if len(cfg.MarkdownSources) < 2 {
		t.Fatalf("test config has %d entries, want at least 2", len(cfg.MarkdownSources))
	}

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

	if err := prepareMarkdownSources(t.Context(), st, cfg, now); err != nil {
		t.Fatalf("first start: %v", err)
	}

	removed := markdownNamePrefix + cfg.MarkdownSources[1].Name
	rows := map[string]store.Source{}

	for _, s := range listMarkdownSources(t, st) {
		rows[s.Name] = s
	}

	if !rows[removed].Enabled {
		t.Fatalf("row %s is disabled after the first start", removed)
	}

	// The item of the removed source is active before the second start.
	if _, err := st.ApplyDocUpdate(t.Context(), store.DocUpdate{
		SourceID: rows[removed].ID, Path: "x.md", Title: "x", MetaJSON: "{}", OccurredAt: now,
		File:  store.SourceFile{SourceID: rows[removed].ID, Path: "x.md", State: "active", FileHash: "sha256:aa"},
		Parts: []store.DocPart{{Text: "File: x.md\n\nbody", Part: 1, Parts: 1}},
	}); err != nil {
		t.Fatalf("seed item: %v", err)
	}

	cfg.MarkdownSources = cfg.MarkdownSources[:1]

	if err := prepareMarkdownSources(t.Context(), st, cfg, now.Add(time.Hour)); err != nil {
		t.Fatalf("second start: %v", err)
	}

	for _, s := range listMarkdownSources(t, st) {
		switch s.Name {
		case removed:
			if s.Enabled {
				t.Errorf("row %s is still enabled", s.Name)
			}
		case markdownNamePrefix + cfg.MarkdownSources[0].Name:
			if !s.Enabled {
				t.Errorf("row %s was disabled", s.Name)
			}
		}
	}

	files, err := st.ListSourceFiles(t.Context(), rows[removed].ID)
	if err != nil || len(files) != 1 || files[0].State != "gone" {
		t.Errorf("files of the removed source = %+v (err %v), want one gone file", files, err)
	}
}
