package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/store"
)

// TestExchangeRunnerOffInTeamOnly checks that the daemon builds no exchange runner in team-only
// mode, even with [sync] dir set: imported cards would get scope personal (FR-021). Normal mode
// builds the runner.
//
// @created-by phase-5-review
// @spec FR-021
func TestExchangeRunnerOffInTeamOnly(t *testing.T) {
	for _, tc := range []struct {
		mode    string
		wantRun bool
	}{{"team-only", false}, {"normal", true}} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx := t.Context()
			cfg := exchangeCLIConfig(t, t.TempDir())
			cfg.InstanceName = "desktop"
			cfg.InstanceMode = tc.mode
			inst, opt, err := loadInstance(cfg)
			if err != nil {
				t.Fatalf("loadInstance: %v", err)
			}
			st, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, opt)
			if err != nil {
				t.Fatalf("open store: %v", err)
			}
			defer func() { _ = st.Close() }()
			runner := buildExchangeRunner(ctx, st, inst, opt, cfg, nil, &runHooks{exchangeClock: newFakeExportClock()})
			if got := runner != nil; got != tc.wantRun {
				t.Errorf("runner built = %v, want %v", got, tc.wantRun)
			}
		})
	}
}

// TestExchangeCommandRefusesInTeamOnly checks that the CLI exchange refuses in team-only mode:
// exit 1, a fixed message, and no call to the daemon.
//
// @created-by phase-5-review
// @spec FR-021
func TestExchangeCommandRefusesInTeamOnly(t *testing.T) {
	cfg := exchangeCLIConfig(t, t.TempDir())
	cfg.InstanceMode = "team-only"
	calls := fakeExchangeDaemon(t, cfg, http.StatusOK, exchangeCLIResult())
	code, stdout, stderr := runExchangeCLI(t, cfg)
	if code != ExitFailure {
		t.Errorf("exit code = %d, want %d; stderr: %s", code, ExitFailure, stderr)
	}
	if !strings.Contains(stderr, exchangeTeamOnlyText) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, exchangeTeamOnlyText)
	}
	if stdout != "" || calls.Load() != 0 {
		t.Errorf("stdout = %q, daemon calls = %d, want empty and 0", stdout, calls.Load())
	}
}

// TestGuardExportOpenHidesInTeamOnly checks that the export opener returns errExportHidden in
// team-only mode when the allowlist state is not ok, and the store in normal mode.
//
// @created-by phase-5-review
// @spec FR-025
func TestGuardExportOpenHidesInTeamOnly(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		hidden bool
	}{{"team-only", true}, {"normal", false}} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx := t.Context()
			cfg := exchangeCLIConfig(t, "")
			cfg.InstanceMode = tc.mode
			open := guardExportOpen(ctx, cfg, func() (*store.Store, error) {
				return store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite)
			})
			st, err := open()
			if tc.hidden {
				if !errors.Is(err, errExportHidden) {
					t.Fatalf("err = %v, want errExportHidden", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			_ = st.Close()
		})
	}
}

// TestExchangeStatusOffInTeamOnly checks that the status reports the exchange as off in
// team-only mode, even with [sync] dir set, and as on in normal mode.
//
// @created-by phase-5-review
// @spec FR-021
func TestExchangeStatusOffInTeamOnly(t *testing.T) {
	inst := brainsync.Instance{ID: "01J000000000000000000000A1", Name: "home-pc"}
	for _, tc := range []struct {
		mode string
		want bool
	}{{"team-only", false}, {"normal", true}} {
		t.Run(tc.mode, func(t *testing.T) {
			cfg := exchangeConfig(t)
			cfg.InstanceMode = tc.mode
			got := buildExchangeStatus(t.Context(), nil, exchangeSyncDir(cfg), inst, nil)
			if got.Enabled != tc.want {
				t.Errorf("enabled = %v, want %v", got.Enabled, tc.want)
			}
			if !tc.want && got.Instance != nil {
				t.Errorf("instance = %+v, want none when the exchange is off", got.Instance)
			}
			// The offline status text path must agree.
			r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
			if err != nil {
				t.Fatalf("BuildStatus: %v", err)
			}
			if r.Exchange == nil || r.Exchange.Enabled != tc.want {
				t.Errorf("BuildStatus exchange = %+v, want enabled = %v", r.Exchange, tc.want)
			}
		})
	}
}

// TestExportRunnerHiddenLogsNoFailure checks that a hidden export (team-only, allowlist not ok)
// logs no export.failed record: it is not a failure.
//
// @created-by phase-5-review
// @spec FR-025
func TestExportRunnerHiddenLogsNoFailure(t *testing.T) {
	logs := &exportLogBuffer{}
	log := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	r := newExportRunner(newFakeExportClock(), func(context.Context) (obsidian.Report, error) {
		return obsidian.Report{}, fmt.Errorf("open: %w", errExportHidden)
	}, log)
	r.runOnce(t.Context())
	if got := logs.records(t, "export.failed"); len(got) != 0 {
		t.Errorf("export.failed records = %d, want 0 for a hidden export", len(got))
	}
}
