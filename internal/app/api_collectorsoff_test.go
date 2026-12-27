package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// seedFailedCodexSource stores an enabled codex source with a failed last sync
// run and an active format warning.
//
// @created-by T022
// @spec FR-009
func seedFailedCodexSource(t *testing.T, dataDir string) {
	t.Helper()
	withSwitchStore(t, dataDir, store.ReadWrite, func(st *store.Store) {
		ctx := t.Context()
		id, err := st.UpsertSource(ctx, store.Source{Kind: codexKind, Name: "codex", Enabled: true, SyncIntervalS: 900})
		if err != nil {
			t.Fatalf("upsert source: %v", err)
		}
		runID, err := st.StartSyncRun(ctx, id, "manual")
		if err != nil {
			t.Fatalf("start sync run: %v", err)
		}
		finished := time.Now()
		if err := st.FinishSyncRun(ctx, store.SyncRun{ID: runID, FinishedAt: &finished, Status: "failed", Error: "root is missing"}); err != nil {
			t.Fatalf("finish sync run: %v", err)
		}
		if err := st.RaiseWarning(ctx, store.SourceWarning{SourceID: id, Kind: "format", Message: "unknown line format"}); err != nil {
			t.Fatalf("raise warning: %v", err)
		}
	})
}

// TestDaemonSourcesMarkOffCollectors goes from the config file through the daemon
// to GET /sources: the source of an off kind is marked and has no warning and no
// failed state, and every off kind has an entry in collectors_off. It fails when
// startAPI does not give the off kinds to the API.
//
// @created-by T022
// @spec FR-009
func TestDaemonSourcesMarkOffCollectors(t *testing.T) {
	e := newSwitchEnv(t)
	seedFailedCodexSource(t, e.base.DataDir)
	e.writeConfig(t, "codex = false\ncursor = false", true)
	answer, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "answers", "example.json"))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}
	r := e.start(t, answerProvider{text: string(answer)})

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{
		ConfigPath: e.cfg.ConfigPath, DataDir: e.cfg.DataDir,
		Getenv: func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	list, err := apiclient.New(ep).Sources(t.Context())
	if err != nil {
		t.Fatalf("Sources: %v", err)
	}

	i := slices.IndexFunc(list.Sources, func(s apiproto.Source) bool { return s.Kind == codexKind })
	if i < 0 {
		t.Fatalf("no codex source in %+v", list.Sources)
	}
	got := list.Sources[i]
	if !got.DisabledByConfig || !got.Enabled || len(got.Warnings) != 0 {
		t.Errorf("codex = %+v, want disabled_by_config, the stored enabled value and no warning", got)
	}
	if got.LastSync == nil || got.LastSync.Status != "" || got.LastSync.Error != "" || got.LastSync.FinishedAt == nil {
		t.Errorf("codex last_sync = %+v, want the finish time with no status and no error", got.LastSync)
	}
	for _, s := range list.Sources {
		if s.Kind != codexKind && s.DisabledByConfig {
			t.Errorf("source of a kind that is on is marked: %+v", s)
		}
	}
	want := []apiproto.CollectorOff{{Kind: codexKind, Sources: 1}, {Kind: "cursor"}}
	if !slices.Equal(list.CollectorsOff, want) {
		t.Errorf("collectors_off = %+v, want %+v", list.CollectorsOff, want)
	}
	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
}
