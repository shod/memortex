package app

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// syncOptOutCard is one card to seed: the source row and the title of the card.
type syncOptOutCard struct {
	kind, source, title string
}

// seedSyncOptOutCards writes one card per entry into a real store of the data
// dir. Every card gets the project slug, so only the source decides the export.
//
// @created-by T004
func seedSyncOptOutCards(t *testing.T, cfg config.Config, project string, cards []syncOptOutCard) {
	t.Helper()
	ctx := context.Background()
	_, opt, err := loadInstance(cfg)
	if err != nil {
		t.Fatalf("loadInstance: %v", err)
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, opt)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	projID, err := st.UpsertProject(ctx, store.Project{Slug: project, Name: project, Namespace: "personal"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for i, c := range cards {
		srcID, err := st.UpsertSource(ctx, store.Source{Kind: c.kind, Name: c.source, Namespace: "personal", Enabled: true})
		if err != nil {
			t.Fatalf("UpsertSource %q: %v", c.source, err)
		}
		item, err := st.CreateItem(ctx, store.Item{
			SourceID: srcID, ExternalID: fmt.Sprintf("ext-%d", i), Kind: "note", Title: c.title, OccurredAt: at,
		})
		if err != nil {
			t.Fatalf("CreateItem: %v", err)
		}
		if _, err := st.CreateCard(ctx, store.Card{
			ItemID: item, ProjectID: &projID, Namespace: "personal", Type: "note", Title: c.title,
			Summary: "Summary of " + c.title, Keywords: "alpha", AtomsJSON: "[]", Importance: 2, OccurredAt: at,
		}); err != nil {
			t.Fatalf("CreateCard %q: %v", c.title, err)
		}
	}
}

// syncFolderHas reports whether a note file in the sync folder holds the text.
func syncFolderHas(t *testing.T, dir, text string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		if strings.Contains(string(b), text) {
			found = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk sync folder: %v", err)
	}
	return found
}

// TestExchangeSkipsMarkdownSourceWithSyncOff goes through the real path: a TOML
// config parsed by config.Resolve, a real store, and exchangeLocalRun (the code
// of the memortex exchange command). A card of a source with sync = false and a
// listed project gets no note file; the control cards do.
//
// @created-by T004
func TestExchangeSkipsMarkdownSourceWithSyncOff(t *testing.T) {
	ctx := context.Background()
	// A short path: it goes through pkg/redact, and a long name looks like a secret.
	base, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	slash := filepath.ToSlash
	syncDir := filepath.Join(base, "sync")
	dataDir := filepath.Join(base, "data")
	for _, d := range []string{syncDir, dataDir, filepath.Join(base, "priv"), filepath.Join(base, "pub")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfgPath := filepath.Join(base, "config.toml")
	toml := fmt.Sprintf(`[sync]
dir = '%s'
export_projects = ['acme']

[[markdown.sources]]
path = '%s'
name = 'private'
sync = false

[[markdown.sources]]
path = '%s'
name = 'public'
`, slash(syncDir), slash(filepath.Join(base, "priv")), slash(filepath.Join(base, "pub")))
	if err := os.WriteFile(cfgPath, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Resolve(config.Overrides{ConfigPath: cfgPath, DataDir: dataDir},
		func(string) string { return "" }, runtime.GOOS, base)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(cfg.MarkdownSources) != 2 || cfg.MarkdownSources[0].Sync || !cfg.MarkdownSources[1].Sync {
		t.Fatalf("markdown sources = %+v, want private (sync off) and public (sync on)", cfg.MarkdownSources)
	}

	seedSyncOptOutCards(t, cfg, "acme", []syncOptOutCard{
		{kind: "markdown", source: "markdown:private", title: "PrivateSpecCard"},
		{kind: "markdown", source: "markdown:public", title: "PublicNotesCard"},
		{kind: "claude_code", source: "cc-main", title: "SessionCard"},
	})

	res, err := exchangeLocalRun(ctx, cmdEnv{Config: cfg})
	if err != nil {
		t.Fatalf("exchangeLocalRun: %v", err)
	}
	if res.Skipped || res.Export.Written == 0 {
		t.Fatalf("export = %+v skipped = %v, want notes written", res.Export, res.Skipped)
	}
	for _, title := range []string{"PublicNotesCard", "SessionCard"} {
		if !syncFolderHas(t, syncDir, title) {
			t.Errorf("no note file for the control card %q in the sync folder", title)
		}
	}
	if syncFolderHas(t, syncDir, "PrivateSpecCard") {
		t.Error("a note file for the card of the source with sync = false is in the sync folder")
	}
}

// syncOptOutConfig parses a TOML config with config.Resolve inside a short temp dir.
// It returns the config, the sync folder and the data dir of the instance.
//
// @created-by phase-1-review
func syncOptOutConfig(t *testing.T, base, toml string) config.Config {
	t.Helper()
	cfgPath := filepath.Join(base, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Resolve(config.Overrides{ConfigPath: cfgPath, DataDir: filepath.Join(base, "data")},
		func(string) string { return "" }, runtime.GOOS, base)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return cfg
}

// syncOptOutBase makes a short temp dir with the sync, data and source folders.
//
// @created-by phase-1-review
func syncOptOutBase(t *testing.T) string {
	t.Helper()
	// A short path: it goes through pkg/redact, and a long name looks like a secret.
	base, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	for _, d := range []string{"sync", "data", "priv", "pub"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

// TestExchangeKeepsSyncOffAfterEntryChanges is the fail-open regression test. The source
// has sync = false in a valid entry, and the real syncMarkdownSources stores that on its
// row. Then the entry is broken (bad namespace) or removed. The next export must still
// keep the cards of the source out of the sync folder.
//
// @created-by phase-1-review
func TestExchangeKeepsSyncOffAfterEntryChanges(t *testing.T) {
	head := func(base string) string {
		return fmt.Sprintf("[sync]\ndir = '%s'\nexport_projects = ['acme']\n\n", filepath.ToSlash(filepath.Join(base, "sync")))
	}
	entry := func(base, dir, name, extra string) string {
		return fmt.Sprintf("[[markdown.sources]]\npath = '%s'\nname = '%s'\n%s\n", filepath.ToSlash(filepath.Join(base, dir)), name, extra)
	}
	for _, tc := range []struct {
		name  string
		after func(base string) string
	}{
		{"removed", func(base string) string { return head(base) + entry(base, "pub", "public", "") }},
		{"bad namespace", func(base string) string {
			return head(base) + entry(base, "priv", "private", "namespace = 'Bad Namespace!'\nsync = false") +
				entry(base, "pub", "public", "")
		}},
		{"bad sync value", func(base string) string {
			return head(base) + entry(base, "priv", "private", "sync = 'maybe'") + entry(base, "pub", "public", "")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			base := syncOptOutBase(t)
			cfg := syncOptOutConfig(t, base, head(base)+
				entry(base, "priv", "private", "sync = false")+entry(base, "pub", "public", ""))
			if len(cfg.MarkdownSources) != 2 || cfg.MarkdownSources[0].Sync {
				t.Fatalf("markdown sources = %+v, want private (sync off) and public", cfg.MarkdownSources)
			}
			seedSyncOptOutCards(t, cfg, "acme", []syncOptOutCard{
				{kind: "markdown", source: "markdown:private", title: "PrivateSpecCard"},
				{kind: "markdown", source: "markdown:public", title: "PublicNotesCard"},
			})
			// The real daemon step: the row of the source gets no_sync.
			_, opt, err := loadInstance(cfg)
			if err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, opt)
			if err != nil {
				t.Fatal(err)
			}
			if err := syncMarkdownSources(ctx, st, cfg); err != nil {
				t.Fatalf("syncMarkdownSources: %v", err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := exchangeLocalRun(ctx, cmdEnv{Config: cfg}); err != nil {
				t.Fatalf("first export: %v", err)
			}
			syncDir := filepath.Join(base, "sync")
			if syncFolderHas(t, syncDir, "PrivateSpecCard") || !syncFolderHas(t, syncDir, "PublicNotesCard") {
				t.Fatal("first export: want the control card written and the private card not written")
			}

			// The config changes. The private source has no valid sync = false entry now.
			cfg2 := syncOptOutConfig(t, base, tc.after(base))
			for _, s := range cfg2.MarkdownSources {
				if s.Name == "private" {
					t.Fatalf("the private entry is still valid: %+v", s)
				}
			}
			if _, err := exchangeLocalRun(ctx, cmdEnv{Config: cfg2}); err != nil {
				t.Fatalf("second export: %v", err)
			}
			if syncFolderHas(t, syncDir, "PrivateSpecCard") {
				t.Error("a note file for the card of the opted-out source is in the sync folder")
			}
			if !syncFolderHas(t, syncDir, "PublicNotesCard") {
				t.Error("the control card has no note file")
			}
		})
	}
}

// TestExchangeRunnerSkipsMarkdownSourceWithSyncOff goes through the daemon path
// buildExchangeRunner. The card of a source with sync = false gets no note file; the
// control card does. The test fails when the runner stops using exportFilterFor.
//
// @created-by phase-1-review
func TestExchangeRunnerSkipsMarkdownSourceWithSyncOff(t *testing.T) {
	ctx := t.Context()
	base := syncOptOutBase(t)
	syncDir := filepath.Join(base, "sync")
	cfg := config.Config{
		DataDir:            filepath.Join(base, "data"),
		SyncDir:            syncDir,
		SyncExportProjects: []string{"acme"},
		InstanceName:       "desktop",
		MarkdownSources: []config.MarkdownSource{
			{Name: "private", Path: filepath.Join(base, "priv"), Sync: false},
			{Name: "public", Path: filepath.Join(base, "pub"), Sync: true},
		},
	}
	seedSyncOptOutCards(t, cfg, "acme", []syncOptOutCard{
		{kind: "markdown", source: "markdown:private", title: "PrivateSpecCard"},
		{kind: "markdown", source: "markdown:public", title: "PublicNotesCard"},
	})
	inst, opt, err := loadInstance(cfg)
	if err != nil {
		t.Fatalf("loadInstance: %v", err)
	}
	st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, opt)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	runner := buildExchangeRunner(ctx, st, inst, opt, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), &runHooks{exchangeClock: newFakeExportClock()})
	if runner == nil {
		t.Fatal("buildExchangeRunner returned nil")
	}
	runner.runOnce(ctx, "manual")
	if !syncFolderHas(t, syncDir, "PublicNotesCard") {
		t.Error("no note file for the control card in the sync folder")
	}
	if syncFolderHas(t, syncDir, "PrivateSpecCard") {
		t.Error("a note file for the card of the source with sync = false is in the sync folder")
	}
}

// TestExchangeExcludesEntryThatNeverHadValidSyncOff is the fail-open regression test for an
// entry that never had a valid sync = false. The source first runs with the default sync
// (its row has no no_sync), and the first export writes its note. Then the entry gets a
// sync value that is not true. The next export writes no note for the card, removes the
// earlier note, and keeps the note of the control card.
//
// @created-by phase-1-review
func TestExchangeExcludesEntryThatNeverHadValidSyncOff(t *testing.T) {
	head := func(base string) string {
		return fmt.Sprintf("[sync]\ndir = '%s'\nexport_projects = ['acme']\n\n", filepath.ToSlash(filepath.Join(base, "sync")))
	}
	entry := func(base, dir, name, extra string) string {
		return fmt.Sprintf("[[markdown.sources]]\npath = '%s'\nname = '%s'\n%s\n", filepath.ToSlash(filepath.Join(base, dir)), name, extra)
	}
	for _, tc := range []struct{ name, extra string }{
		{"sync as string", "sync = \"false\""},
		{"sync false and bad namespace", "sync = false\nnamespace = 'Bad Namespace!'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			base := syncOptOutBase(t)
			cfg := syncOptOutConfig(t, base, head(base)+entry(base, "priv", "private", "")+entry(base, "pub", "public", ""))
			seedSyncOptOutCards(t, cfg, "acme", []syncOptOutCard{
				{kind: "markdown", source: "markdown:private", title: "PrivateSpecCard"},
				{kind: "markdown", source: "markdown:public", title: "PublicNotesCard"},
			})
			_, opt, err := loadInstance(cfg)
			if err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, opt)
			if err != nil {
				t.Fatal(err)
			}
			if err := syncMarkdownSources(ctx, st, cfg); err != nil {
				t.Fatalf("syncMarkdownSources: %v", err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := exchangeLocalRun(ctx, cmdEnv{Config: cfg}); err != nil {
				t.Fatalf("first export: %v", err)
			}
			syncDir := filepath.Join(base, "sync")
			if !syncFolderHas(t, syncDir, "PrivateSpecCard") || !syncFolderHas(t, syncDir, "PublicNotesCard") {
				t.Fatal("first export: want both notes written")
			}

			cfg2 := syncOptOutConfig(t, base, head(base)+entry(base, "priv", "private", tc.extra)+entry(base, "pub", "public", ""))
			for _, s := range cfg2.MarkdownSources {
				if s.Name == "private" {
					t.Fatalf("the private entry is still valid: %+v", s)
				}
			}
			if _, err := exchangeLocalRun(ctx, cmdEnv{Config: cfg2}); err != nil {
				t.Fatalf("second export: %v", err)
			}
			if syncFolderHas(t, syncDir, "PrivateSpecCard") {
				t.Error("a note file for the card of the opted-out source is in the sync folder")
			}
			if !syncFolderHas(t, syncDir, "PublicNotesCard") {
				t.Error("the control card has no note file")
			}
		})
	}
}
