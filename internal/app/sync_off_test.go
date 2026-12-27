package app

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// Names of the sources of off kinds in the sync tests. The sources are stored
// in the reverse order of their names, so the answer must sort them.
const (
	offCodexName  = "zz-codex-src"
	offClaudeName = "aa-claude-src"
)

// seedOffSources adds one enabled source of each off kind to the seeded store.
//
// @created-by T012
func seedOffSources(t *testing.T, cfg config.Config) {
	t.Helper()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	for _, src := range []store.Source{
		{Kind: "codex", Name: offCodexName, Enabled: true, SyncIntervalS: 3600},
		{Kind: "claude_code", Name: offClaudeName, Enabled: true, SyncIntervalS: 3600},
	} {
		if _, err := st.UpsertSource(t.Context(), src); err != nil {
			t.Fatalf("upsert source %q: %v", src.Name, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
}

// TestDaemonSyncAnswersOffSources goes from the config through the daemon to
// POST /sync: the answer names the sources of off kinds, sorted, and starts the
// other source. It fails when schedulerSyncer.Sync drops the off names.
//
// @created-by T012
// @spec FR-008
func TestDaemonSyncAnswersOffSources(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	cfg.Collectors = config.Collectors{ClaudeCodeOff: true, CodexOff: true}
	seedPauseStore(t, cfg, false)
	seedOffSources(t, cfg)
	d := startPauseDaemon(t, cfg, pauseHooks(&atomic.Int64{}))

	one, err := d.client.Sync(t.Context(), offCodexName)
	if err != nil {
		t.Fatalf("sync of one off source: %v", err)
	}
	if len(one.Started) != 0 || len(one.Busy) != 0 || !slices.Equal(one.Off, []string{offCodexName}) {
		t.Errorf("answer for one off source = %+v, want only off [%s]", one, offCodexName)
	}

	all, err := d.client.Sync(t.Context(), "")
	if err != nil {
		t.Fatalf("sync of all sources: %v", err)
	}
	if want := []string{offClaudeName, offCodexName}; !slices.Equal(all.Off, want) {
		t.Errorf("off of a sync of all = %q, want %q", all.Off, want)
	}
	// The first pass after the start may still run the source: then it is busy.
	if got := slices.Concat(all.Started, all.Busy); !slices.Equal(got, []string{pauseSourceName}) {
		t.Errorf("started and busy of a sync of all = %q, want [%s]", got, pauseSourceName)
	}

	d.setPause(t, true)
	for _, source := range []string{offCodexName, ""} {
		_, err := d.client.Sync(t.Context(), source)
		var apiErr *apiproto.APIError
		if !errors.As(err, &apiErr) || apiErr.Code != apiproto.CodePaused {
			t.Errorf("sync of %q while paused: error = %v, want code %s (%d)",
				source, err, apiproto.CodePaused, http.StatusConflict)
		}
	}
}
