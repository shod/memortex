package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
)

// TestRunDaemonSignalDuringStartUp checks that a stop signal at each start-up
// step after the log is open gives ExitOK with no stderr message. The run
// closes what is open, removes run.json, releases the lock and logs "stopped"
// with reason=signal as the last record (FR-017, FR-018).
//
// @created-by T030
// @spec FR-017
// @spec FR-018
func TestRunDaemonSignalDuringStartUp(t *testing.T) {
	cases := []struct {
		name string
		set  func(h *runHooks, stop func())
	}{
		{"after log open", func(h *runHooks, stop func()) { h.afterLogOpen = stop }},
		{"during store open", func(h *runHooks, stop func()) { h.beforeStoreOpen = stop }},
		{"during recovery", func(h *runHooks, stop func()) { h.beforeStart = stop }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			hooks := &runHooks{}
			tc.set(hooks, func() { cancel(errStopSignal) })

			var stderr bytes.Buffer
			code := runDaemonWith(ctx, config.Config{DataDir: dir, LogLevel: "info"}, &stderr, hooks)
			if code != ExitOK {
				t.Fatalf("exit code = %d, want %d; stderr: %s", code, ExitOK, stderr.String())
			}
			if stderr.Len() != 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if _, err := os.Stat(config.RunInfoPath(dir)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("run.json exists after an early stop (err = %v)", err)
			}
			lock, err := platform.AcquireLock(config.LockPath(dir))
			if err != nil {
				t.Fatalf("lock not released after an early stop: %v", err)
			}
			_ = lock.Release()

			recs := logRecords(t, config.LogPath(dir))
			for _, rec := range recs {
				if rec["level"] == "ERROR" {
					t.Errorf("error record in the log of an early stop: %v", rec)
				}
			}
			last := recs[len(recs)-1]
			if last["msg"] != "stopped" || last["reason"] != "signal" {
				t.Errorf("last log record = %v, want msg=stopped reason=signal", last)
			}
		})
	}
}
