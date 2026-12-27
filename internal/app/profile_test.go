package app

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

func TestEnsureProfileSourceCreatesRowOnce(t *testing.T) {
	st, _ := openCollectorsStore(t)
	ctx := t.Context()
	for range 2 {
		if err := ensureProfileSource(ctx, st); err != nil {
			t.Fatalf("ensure: %v", err)
		}
	}
	srcs, err := st.ListSources(ctx)
	if err != nil {
		t.Fatalf("list sources: %v", err)
	}
	if len(srcs) != 1 {
		t.Fatalf("sources = %d, want 1", len(srcs))
	}
	got := srcs[0]
	if got.Kind != "manual" || got.Name != "profile" || !got.Enabled ||
		got.SyncIntervalS != 900 || got.ConfigJSON != "{}" {
		t.Fatalf("source = %+v", got)
	}
}

// profileJobFor builds the job of the profile source through the factory.
func profileJobFor(t *testing.T, st *store.Store, cfg config.Config) (scheduler.Job, store.Source) {
	t.Helper()
	ctx := t.Context()
	if err := ensureProfileSource(ctx, st); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	srcs, err := st.ListSources(ctx)
	if err != nil || len(srcs) != 1 {
		t.Fatalf("list sources: %v, %d", err, len(srcs))
	}
	job, err := profileFactory(st, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))(srcs[0])
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	return job, srcs[0]
}

func TestProfileJobWritesCards(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	cfg.ConfigPath = filepath.Join(t.TempDir(), "config.toml")
	text := "## Role\nI am a Go developer.\n\n## Tools\nI use Neovim.\n"
	if err := os.WriteFile(config.DefaultProfilePath(cfg.ConfigPath), []byte(text), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	job, _ := profileJobFor(t, st, cfg)

	res, err := job.Run(t.Context(), scheduler.TriggerTimer)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	cards, err := st.ProfileCards(t.Context())
	if err != nil {
		t.Fatalf("profile cards: %v", err)
	}
	if len(cards) == 0 || res.CardsCreated != len(cards) {
		t.Fatalf("cards = %d, created = %d", len(cards), res.CardsCreated)
	}
}

func TestProfileJobAppliesPathSettingWithoutRestart(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	ctx := t.Context()
	cfg.ConfigPath = filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(config.DefaultProfilePath(cfg.ConfigPath), []byte("## Role\nfirst file\n"), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	job, _ := profileJobFor(t, st, cfg)
	if _, err := job.Run(ctx, scheduler.TriggerTimer); err != nil {
		t.Fatalf("first run: %v", err)
	}

	other := filepath.Join(t.TempDir(), "other.md")
	if err := os.WriteFile(other, []byte("## Role\nsecond file\n"), 0o600); err != nil {
		t.Fatalf("write other: %v", err)
	}
	if err := st.SetSetting(ctx, "profile.path", other); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerTimer); err != nil {
		t.Fatalf("second run: %v", err)
	}
	cards, err := st.ProfileCards(ctx)
	if err != nil {
		t.Fatalf("profile cards: %v", err)
	}
	var all strings.Builder
	for _, c := range cards {
		all.WriteString(c.Summary + "\n")
	}
	if !strings.Contains(all.String(), "second file") || strings.Contains(all.String(), "first file") {
		t.Fatalf("cards after setting change = %q", all.String())
	}
}

// TestProfileJobMissingFileIsOK checks the contract: a missing file is a warning, not a job error.
//
// @modified-by T028
func TestProfileJobMissingFileIsOK(t *testing.T) {
	st, cfg := openCollectorsStore(t)
	cfg.ConfigPath = filepath.Join(t.TempDir(), "config.toml")
	job, _ := profileJobFor(t, st, cfg)
	if _, err := job.Run(t.Context(), scheduler.TriggerTimer); err != nil {
		t.Fatalf("err = %v, want nil for a missing file", err)
	}
	warns, err := st.ListWarnings(t.Context())
	if err != nil || len(warns) != 1 || warns[0].Kind != "profile_missing" {
		t.Fatalf("warnings = %+v, err %v, want one profile_missing", warns, err)
	}
}
