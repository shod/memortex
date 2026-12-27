package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// runExportCLI runs exportCommand with the contract flags. args are the
// command flags, for example "--dir", "/x" or "--json".
func runExportCLI(t *testing.T, cfg config.Config, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	if _, err := os.Stat(config.StorePath(cfg.DataDir)); err != nil && cfg.DataDir != "" {
		seedEmptyStore(t, config.StorePath(cfg.DataDir))
	}
	return runExportCLINoSeed(t, cfg, args...)
}

// runExportCLINoSeed is runExportCLI without the empty store that the helper
// adds when the data folder has none.
func runExportCLINoSeed(t *testing.T, cfg config.Config, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.String("dir", "", "export folder for this run")
	fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	done := make(chan int, 1)
	go func() { done <- exportCommand(context.Background(), env, fs.Args()) }()
	select {
	case code = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("exportCommand did not return within 10s")
	}
	return code, out.String(), errOut.String()
}

// stubExport replaces the export function and the lock wait for one test.
// The tests that use it must not run in parallel.
func stubExport(t *testing.T, wait time.Duration, fn func(ctx context.Context, dir string, open func() (*store.Store, error)) (obsidian.Report, error)) {
	t.Helper()
	oldRun, oldWait := exportRun, exportLockWait
	exportRun, exportLockWait = fn, wait
	t.Cleanup(func() { exportRun, exportLockWait = oldRun, oldWait })
}

func sampleReport() obsidian.Report {
	return obsidian.Report{Written: 120, Updated: 3, Removed: 1, Unchanged: 876, BadAtoms: 2, Duration: 1400 * time.Millisecond}
}

// TestExportCommandTextOutput checks the text report of the contract.
//
// @created-by T022
// @spec FR-013
func TestExportCommandTextOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		return sampleReport(), nil
	})
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: dir})
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	want := "written:   120\nupdated:   3\nremoved:   1\nunchanged: 876\nfailed:    0\nduration:  1.4s\n"
	if stdout != want {
		t.Errorf("stdout =\n%q\nwant\n%q", stdout, want)
	}
}

// TestExportCommandJSONOutput checks the exact JSON field names of the contract.
//
// @created-by T022
// @spec FR-013
func TestExportCommandJSONOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		return sampleReport(), nil
	})
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: dir}, "--json")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	wantKeys := []string{"bad_atoms", "dir", "duration_ms", "failed", "removed", "unchanged", "updated", "written"}
	if !reflect.DeepEqual(keys, wantKeys) {
		t.Errorf("JSON keys = %v, want %v", keys, wantKeys)
	}
	want := map[string]any{"dir": dir, "written": 120.0, "updated": 3.0, "removed": 1.0, "unchanged": 876.0, "failed": 0.0, "bad_atoms": 2.0, "duration_ms": 1400.0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON = %v, want %v", got, want)
	}
}

// TestExportCommandDirFlagOverridesConfig checks that --dir wins over the
// config value and that the report names the folder that was used.
//
// @created-by T022
// @spec FR-013
func TestExportCommandDirFlagOverridesConfig(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "from-config")
	flagDir := filepath.Join(t.TempDir(), "from-flag")
	var used string
	stubExport(t, time.Second, func(_ context.Context, dir string, _ func() (*store.Store, error)) (obsidian.Report, error) {
		used = dir
		return sampleReport(), nil
	})
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: cfgDir}, "--dir", flagDir, "--json")
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	if used != flagDir {
		t.Errorf("export folder = %q, want the --dir value %q", used, flagDir)
	}
	var got struct {
		Dir string `json:"dir"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || got.Dir != flagDir {
		t.Errorf("JSON dir = %q (err %v), want %q", got.Dir, err, flagDir)
	}
}

// TestExportCommandConfigDirUsedWithoutFlag checks the fallback to the config
// value.
//
// @created-by T022
// @spec FR-013
func TestExportCommandConfigDirUsedWithoutFlag(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "from-config")
	var used string
	stubExport(t, time.Second, func(_ context.Context, dir string, _ func() (*store.Store, error)) (obsidian.Report, error) {
		used = dir
		return sampleReport(), nil
	})
	if code, _, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: cfgDir}); code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	if used != cfgDir {
		t.Errorf("export folder = %q, want the config value %q", used, cfgDir)
	}
}

// TestExportCommandNoFolderIsUsageError checks exit 2 and the contract message
// with the config path when neither the config nor --dir gives a folder.
//
// @created-by T022
// @spec FR-001
func TestExportCommandNoFolderIsUsageError(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		t.Error("export ran although no folder is set")
		return obsidian.Report{}, nil
	})
	code, stdout, stderr := runExportCLI(t, config.Config{ConfigPath: cfgPath, DataDir: t.TempDir()})
	if code != ExitUsage {
		t.Fatalf("exit code = %d, want %d", code, ExitUsage)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	want := "export is off: set [export] obsidian_dir in " + cfgPath + " or pass --dir"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
}

// TestExportCommandLockHeld checks that a busy export lock gives exit 1 and
// the contract message after the wait, and that the command did wait.
//
// @created-by T022
// @spec FR-013
func TestExportCommandLockHeld(t *testing.T) {
	dir := t.TempDir()
	held, err := platform.AcquireLock(filepath.Join(dir, exportLockName))
	if err != nil {
		t.Fatalf("take lock: %v", err)
	}
	defer func() { _ = held.Release() }()

	const wait = 400 * time.Millisecond
	stubExport(t, wait, runExport)
	begin := time.Now()
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: dir})
	elapsed := time.Since(begin)
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitFailure, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	want := "another export is running in " + dir + "; try again later"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if elapsed < wait/2 {
		t.Errorf("command gave up after %s, want a wait of about %s", elapsed, wait)
	}
}

// TestExportCommandLockReleasedDuringWait checks that the command takes the
// lock when the other holder releases it inside the wait.
//
// @created-by T022
// @spec FR-013
func TestExportCommandLockReleasedDuringWait(t *testing.T) {
	dir := t.TempDir()
	held, err := platform.AcquireLock(filepath.Join(dir, exportLockName))
	if err != nil {
		t.Fatalf("take lock: %v", err)
	}
	released := time.AfterFunc(200*time.Millisecond, func() { _ = held.Release() })
	defer released.Stop()

	dataDir := t.TempDir()
	seedEmptyStore(t, config.StorePath(dataDir))
	stubExport(t, 5*time.Second, func(ctx context.Context, d string, _ func() (*store.Store, error)) (obsidian.Report, error) {
		return runExport(ctx, d, func() (*store.Store, error) {
			return store.Open(ctx, config.StorePath(dataDir), store.ReadOnly)
		})
	})
	code, _, stderr := runExportCLI(t, config.Config{DataDir: dataDir, ObsidianDir: dir})
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
}

// TestExportCommandFailedNotesExitOne checks that failed > 0 prints the report
// and exits 1.
//
// @created-by T022
// @spec FR-016
func TestExportCommandFailedNotesExitOne(t *testing.T) {
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		rep := sampleReport()
		rep.Failed = 2
		return rep, nil
	})
	code, stdout, _ := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: filepath.Join(t.TempDir(), "vault")})
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if !strings.Contains(stdout, "failed:    2\n") {
		t.Errorf("stdout = %q, want the failed count 2", stdout)
	}
}

// TestExportCommandDurationText checks the duration line is a Go duration.
//
// @created-by T022
// @spec FR-013
func TestExportCommandDurationText(t *testing.T) {
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		return obsidian.Report{Duration: 2500 * time.Millisecond}, nil
	})
	_, stdout, _ := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: filepath.Join(t.TempDir(), "vault")})
	if !regexp.MustCompile(`(?m)^duration:  2\.5s$`).MatchString(stdout) {
		t.Errorf("stdout = %q, want a line %q", stdout, "duration:  2.5s")
	}
}

// TestExportCommandWorksWhileDaemonHoldsRunLock checks that the command does
// not need the daemon run lock: it opens the real store read only and
// exports while another holder owns the run lock.
//
// @created-by T022
// @spec FR-013
func TestExportCommandWorksWhileDaemonHoldsRunLock(t *testing.T) {
	dataDir := t.TempDir()
	seedEmptyStore(t, config.StorePath(dataDir))
	daemon, err := platform.AcquireLock(config.LockPath(dataDir))
	if err != nil {
		t.Fatalf("take run lock: %v", err)
	}
	defer func() { _ = daemon.Release() }()

	vault := filepath.Join(t.TempDir(), "vault")
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: dataDir, ObsidianDir: vault})
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "failed:    0\n") {
		t.Errorf("stdout = %q, want a report with failed 0", stdout)
	}
}

func seedEmptyStore(t *testing.T, path string) {
	t.Helper()
	s, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
}

// TestExportCommandInvalidDirIsUsageError checks that a bad --dir gives exit 2
// and that no export runs.
//
// @created-by T023
// @spec FR-001
func TestExportCommandInvalidDirIsUsageError(t *testing.T) {
	dataDir := t.TempDir()
	cases := map[string]string{
		"relative":        "relative/path",
		"inside data dir": filepath.Join(dataDir, "vault"),
	}
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
				t.Error("export ran with an invalid --dir")
				return obsidian.Report{}, nil
			})
			code, stdout, stderr := runExportCLI(t, config.Config{DataDir: dataDir}, "--dir", bad)
			if code != ExitUsage {
				t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitUsage, stderr)
			}
			if stdout != "" || !strings.Contains(stderr, "--dir must") {
				t.Errorf("stdout = %q, stderr = %q, want empty stdout and a --dir message", stdout, stderr)
			}
		})
	}
}

// TestExportCommandMissingStore checks the same message as search for a
// missing database, with no error class and no export run.
//
// @created-by phase-6-review
// @spec FR-013
func TestExportCommandMissingStore(t *testing.T) {
	dataDir := t.TempDir()
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		t.Error("export ran without a store")
		return obsidian.Report{}, nil
	})
	code, stdout, stderr := runExportCLINoSeed(t, config.Config{DataDir: dataDir, ObsidianDir: filepath.Join(t.TempDir(), "vault")})
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	if want := "store not found: " + config.StorePath(dataDir); !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if stdout != "" || strings.Contains(stderr, "not_exist") {
		t.Errorf("stdout = %q, stderr = %q, want empty stdout and no error class", stdout, stderr)
	}
}

// TestExportCommandStoreOpenErrorIsMapped checks that a failed store open goes
// through storeOpenError and not through the class line.
//
// @created-by phase-6-review
// @spec FR-013
func TestExportCommandStoreOpenErrorIsMapped(t *testing.T) {
	stubExport(t, time.Second, func(_ context.Context, _ string, open func() (*store.Store, error)) (obsidian.Report, error) {
		_, err := open()
		return obsidian.Report{}, &exportStepError{step: exportStepOpen, err: err}
	})
	dataDir := t.TempDir()
	if err := os.WriteFile(config.StorePath(dataDir), []byte("not a database"), 0o600); err != nil {
		t.Fatalf("write fake store: %v", err)
	}
	code, stdout, stderr := runExportCLINoSeed(t, config.Config{DataDir: dataDir, ObsidianDir: filepath.Join(t.TempDir(), "vault")})
	if code != ExitFailure || stdout != "" {
		t.Fatalf("exit code = %d, stdout = %q, want %d and empty", code, stdout, ExitFailure)
	}
	if want := "open store " + config.StorePath(dataDir); !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr, want)
	}
	if strings.Contains(stderr, "export failed") {
		t.Errorf("stderr = %q, want the mapped store message, not the class line", stderr)
	}
}

// TestExportCommandStepErrorShowsStep checks that a folder error names the
// step and the class, and an error of obsidian.Export shows only the class.
//
// @created-by phase-6-review
// @spec FR-016
func TestExportCommandStepErrorShowsStep(t *testing.T) {
	cases := map[string]struct {
		err  error
		want string
	}{
		"folder": {
			err:  &exportStepError{step: exportStepFolder, err: &fs.PathError{Op: "mkdir", Path: "/v", Err: fs.ErrPermission}},
			want: "memortex: export failed: create folder (permission)\n",
		},
		"export": {
			err:  fmt.Errorf("write note /v/some-title.md: %w", fs.ErrPermission),
			want: "memortex: export failed (permission)\n",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
				return obsidian.Report{}, c.err
			})
			code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: filepath.Join(t.TempDir(), "vault")})
			if code != ExitFailure || stdout != "" || stderr != c.want {
				t.Errorf("code = %d, stdout = %q, stderr = %q, want %d, empty, %q", code, stdout, stderr, ExitFailure, c.want)
			}
		})
	}
}

// TestExportCommandPrintsFailedNotes checks one stderr line per failed note
// with kind, id and class, a cap of 20 lines plus a rest line, and an
// unchanged stdout.
//
// @created-by phase-6-review
// @spec FR-016
func TestExportCommandPrintsFailedNotes(t *testing.T) {
	stubExport(t, time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		rep := sampleReport()
		rep.Failed = 23
		for i := range 23 {
			rep.Failures = append(rep.Failures, obsidian.NoteFailure{Kind: "card", ID: int64(i + 1), Class: "permission"})
		}
		return rep, nil
	})
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: filepath.Join(t.TempDir(), "vault")})
	if code != ExitFailure {
		t.Fatalf("exit code = %d, want %d", code, ExitFailure)
	}
	lines := strings.Split(strings.TrimSuffix(stderr, "\n"), "\n")
	if len(lines) != 21 {
		t.Fatalf("stderr has %d lines, want 21:\n%s", len(lines), stderr)
	}
	if lines[0] != "failed note: card 1 (permission)" || lines[19] != "failed note: card 20 (permission)" {
		t.Errorf("first/last lines = %q / %q", lines[0], lines[19])
	}
	if lines[20] != "... and 3 more" {
		t.Errorf("last line = %q, want %q", lines[20], "... and 3 more")
	}
	if !strings.Contains(stdout, "failed:    23\n") || strings.Contains(stdout, "failed note") {
		t.Errorf("stdout = %q, want the unchanged report", stdout)
	}
}

// TestExportCommandNonLockErrorNoRetry checks that an error that is not a busy
// lock is not retried, exits 1 and does not say another export is running.
//
// @created-by phase-6-review
// @spec FR-013
func TestExportCommandNonLockErrorNoRetry(t *testing.T) {
	calls := 0
	stubExport(t, 5*time.Second, func(context.Context, string, func() (*store.Store, error)) (obsidian.Report, error) {
		calls++
		return obsidian.Report{}, fmt.Errorf("export: wrapped: %w", fs.ErrNotExist)
	})
	begin := time.Now()
	code, stdout, stderr := runExportCLI(t, config.Config{DataDir: t.TempDir(), ObsidianDir: filepath.Join(t.TempDir(), "vault")})
	if code != ExitFailure || stdout != "" {
		t.Fatalf("exit code = %d, stdout = %q, want %d and empty", code, stdout, ExitFailure)
	}
	if calls != 1 {
		t.Errorf("exportRun calls = %d, want 1 (no retry)", calls)
	}
	if time.Since(begin) > 2*time.Second {
		t.Errorf("command waited %s, want an immediate return", time.Since(begin))
	}
	if strings.Contains(stderr, "another export is running") {
		t.Errorf("stderr = %q, want no lock message", stderr)
	}
}

// TestExportCommandThroughMain runs "export --dir <d> --json" through Main, so
// the commands() entry (flag names, needsConfig) is covered.
//
// @created-by phase-6-review
// @spec FR-013
func TestExportCommandThroughMain(t *testing.T) {
	dataDir := t.TempDir()
	seedEmptyStore(t, config.StorePath(dataDir))
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, nil, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	vault := filepath.Join(t.TempDir(), "vault")
	var used string
	stubExport(t, time.Second, func(_ context.Context, dir string, _ func() (*store.Store, error)) (obsidian.Report, error) {
		used = dir
		return sampleReport(), nil
	})
	var out, errOut bytes.Buffer
	code := Main([]string{"--config", cfgPath, "--data-dir", dataDir, "export", "--dir", vault, "--json"}, &out, &errOut, func(string) string { return "" })
	if code != ExitOK {
		t.Fatalf("exit code = %d, want 0\nstderr: %s", code, errOut.String())
	}
	if used != vault {
		t.Errorf("export folder = %q, want %q", used, vault)
	}
	var got struct {
		Dir     string `json:"dir"`
		Written int    `json:"written"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Dir != vault || got.Written != 120 {
		t.Errorf("JSON = %+v (err %v), want dir %q and written 120\nraw: %s", got, err, vault, out.String())
	}
}
