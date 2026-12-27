package app

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
)

// configLogRecord is one JSON record of the daemon log that the config tests read.
type configLogRecord struct {
	Level  string `json:"level"`
	Msg    string `json:"msg"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// runDaemonForConfig runs the daemon with cfg until it is ready, stops it and
// returns the exit code and the records of the daemon log.
func runDaemonForConfig(t *testing.T, cfg config.Config) (code int, records []configLogRecord) {
	t.Helper()
	ready := make(chan struct{}, 1)
	hooks := &runHooks{afterReady: func(*slog.Logger) { ready <- struct{}{} }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- runDaemonWith(ctx, cfg, &stderr, hooks) }()

	select {
	case <-ready:
	case code := <-done:
		t.Fatalf("daemon stopped with code %d before ready; stderr: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("daemon was not ready within 10s")
	}
	cancel()
	select {
	case code = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
	}

	data, err := os.ReadFile(config.LogPath(cfg.DataDir))
	if err != nil {
		t.Fatalf("read daemon log: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var rec configLogRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		records = append(records, rec)
	}
	return code, records
}

// configRecords returns the log records about the config file.
func configRecords(records []configLogRecord) []configLogRecord {
	var out []configLogRecord
	for _, r := range records {
		if strings.HasPrefix(r.Msg, "config file") {
			out = append(out, r)
		}
	}
	return out
}

// TestRunDaemonCreatesMissingConfig checks that the daemon creates a missing
// config file and logs one info line with the path.
//
// @created-by T006
// @spec FR-001
// @spec FR-008
func TestRunDaemonCreatesMissingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	cfg := config.Config{DataDir: t.TempDir(), LogLevel: "info", ConfigPath: path}

	code, records := runDaemonForConfig(t, cfg)

	if code != ExitOK {
		t.Errorf("exit code = %d, want %d", code, ExitOK)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("config file was not created: %v", err)
	}
	got := configRecords(records)
	if len(got) != 1 {
		t.Fatalf("config log records = %+v, want exactly one", got)
	}
	if got[0].Msg != "config file created" || got[0].Level != "INFO" || got[0].Path != path {
		t.Errorf("record = %+v, want INFO %q with path %q", got[0], "config file created", path)
	}
}

// TestRunDaemonKeepsExistingConfig checks that an existing config file stays
// as it is and the daemon logs nothing about the config.
//
// @created-by T006
// @spec FR-005
func TestRunDaemonKeepsExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const own = "# my own settings\n"
	if err := os.WriteFile(path, []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: t.TempDir(), LogLevel: "info", ConfigPath: path}

	code, records := runDaemonForConfig(t, cfg)

	if code != ExitOK {
		t.Errorf("exit code = %d, want %d", code, ExitOK)
	}
	if got := configRecords(records); len(got) != 0 {
		t.Errorf("config log records = %+v, want none", got)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != own {
		t.Errorf("config file = %q (err %v), want it unchanged", data, err)
	}
}

// TestRunDaemonConfigNotCreated checks that a config path under a regular file
// gives one warning and the daemon still reaches ready.
//
// @created-by T006
// @spec FR-007
func TestRunDaemonConfigNotCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocker, "config.toml")
	cfg := config.Config{DataDir: t.TempDir(), LogLevel: "info", ConfigPath: path}

	code, records := runDaemonForConfig(t, cfg)

	if code != ExitOK {
		t.Errorf("exit code = %d, want %d", code, ExitOK)
	}
	got := configRecords(records)
	if len(got) != 1 {
		t.Fatalf("config log records = %+v, want exactly one", got)
	}
	if got[0].Msg != "config file not created" || got[0].Level != "WARN" || got[0].Path != path || got[0].Reason == "" {
		t.Errorf("record = %+v, want WARN %q with path %q and a reason", got[0], "config file not created", path)
	}
}

// TestClientsDoNotCreateConfig checks that status and search, and the config
// resolver that the clients use, never create the config file.
//
// @created-by T006
// @spec FR-001
func TestClientsDoNotCreateConfig(t *testing.T) {
	newPath := func(t *testing.T) string {
		return filepath.Join(t.TempDir(), "sub", "config.toml")
	}
	for _, args := range [][]string{{"status"}, {"search", "anything"}} {
		t.Run(args[0], func(t *testing.T) {
			path := newPath(t)
			dataDir := t.TempDir()
			env := func(key string) string {
				switch key {
				case "MEMORTEX_CONFIG":
					return path
				case "MEMORTEX_DATA_DIR":
					return dataDir
				}
				return ""
			}
			var out, errOut bytes.Buffer
			Main(args, &out, &errOut, env)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("%s created the config file (stat err %v)", args[0], err)
			}
			if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
				t.Errorf("%s created the config folder (stat err %v)", args[0], err)
			}
		})
	}
	t.Run("Resolve", func(t *testing.T) {
		path := newPath(t)
		dataDir := t.TempDir()
		env := func(key string) string {
			switch key {
			case "MEMORTEX_CONFIG":
				return path
			case "MEMORTEX_DATA_DIR":
				return dataDir
			}
			return ""
		}
		if _, err := config.Resolve(config.Overrides{}, env, runtime.GOOS, t.TempDir()); err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("Resolve created the config file (stat err %v)", err)
		}
	})
}
