package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/doctor"
	"github.com/shod/memortex/internal/store"
)

// TestBuildDoctorDepsFillsEveryFunction checks that no Deps function is nil and
// that the injected clock reaches Deps.
//
// @created-by T018
// @spec FR-001
func TestBuildDoctorDepsFillsEveryFunction(t *testing.T) {
	fixed := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	d := buildDoctorDeps(cmdEnv{Getenv: func(string) string { return "" }}, doctorOutside{
		now: func() time.Time { return fixed }, shell: runShellCommand, cmd: execCommand,
	})
	if d.Status == nil || d.SchemaVersion == nil || d.Agents == nil || d.Handshake == nil ||
		d.Probe == nil || d.RunHook == nil || d.Retention == nil || d.LastSession == nil || d.LLM == nil {
		t.Fatalf("a Deps function is nil: %+v", d)
	}
	if got := d.Now(); !got.Equal(fixed) {
		t.Fatalf("Now() = %v, want the injected clock %v", got, fixed)
	}
}

// TestDoctorSchemaMissingDatabase checks that a missing store file gives ErrNoDatabase
// and does not create the file.
//
// @created-by T018
// @spec FR-001
func TestDoctorSchemaMissingDatabase(t *testing.T) {
	dir := t.TempDir()
	_, _, err := doctorSchema(context.Background(), dir)
	if !errors.Is(err, doctor.ErrNoDatabase) {
		t.Fatalf("error = %v, want ErrNoDatabase", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "memortex.db")); statErr == nil {
		t.Fatal("the read-only open created the database file")
	}
}

// TestDoctorSchemaCurrentDatabase checks the versions of a database that this build wrote.
//
// @created-by T018
// @spec FR-001
func TestDoctorSchemaCurrentDatabase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := store.Open(ctx, filepath.Join(dir, "memortex.db"), store.ReadWrite)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	_ = s.Close()
	found, want, err := doctorSchema(ctx, dir)
	if err != nil {
		t.Fatalf("doctorSchema: %v", err)
	}
	if found != store.SchemaVersion || want != store.SchemaVersion {
		t.Fatalf("found=%d want=%d, both must be %d", found, want, store.SchemaVersion)
	}
}

// TestDoctorLastSessionReadsNewestSegment checks that the collector time comes
// from the newest saved segment, not from the last sync: a sync that finds
// nothing new still finishes "ok", so it must not hide an old last session.
//
// @created-by fix-029-review
// @spec FR-010
func TestDoctorLastSessionReadsNewestSegment(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	if _, ok, err := doctorLastSession(ctx, dir); err == nil || ok {
		t.Fatalf("missing database: ok=%v err=%v, want an error", ok, err)
	}

	s, err := store.Open(ctx, filepath.Join(dir, "memortex.db"), store.ReadWrite)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if _, ok, err := doctorLastSession(ctx, dir); err != nil || ok {
		t.Fatalf("empty database: ok=%v err=%v, want false and no error", ok, err)
	}

	srcID, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "cc", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	old := time.Now().UTC().Add(-30 * 24 * time.Hour).Truncate(time.Millisecond)
	itemID, err := s.CreateItem(ctx, store.Item{SourceID: srcID, ExternalID: "s1", Kind: "session", OccurredAt: old})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if _, err := s.CreateSegment(ctx, store.Segment{
		ItemID: itemID, Seq: 1, StartedAt: old.Add(-time.Minute), EndedAt: old,
		Text: "old session", ContentHash: "h1",
	}); err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	_ = s.Close()

	got, ok, err := doctorLastSession(ctx, dir)
	if err != nil || !ok || !got.Equal(old) {
		t.Fatalf("doctorLastSession = %v, %v, %v; want %v, true, nil", got, ok, err, old)
	}
}

// TestRunHookInUsesTempFolder checks that the hook runs in a temporary folder
// that is removed afterwards, and that the shell result passes through.
//
// @created-by T018
// @spec FR-001
func TestRunHookInUsesTempFolder(t *testing.T) {
	var seen string
	shell := func(_ context.Context, dir, command string) (int, string, error) {
		seen = dir
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("working folder does not exist while the hook runs: %v", err)
		}
		return 2, "unknown project: " + command, nil
	}
	exit, out, err := runHookIn(context.Background(), shell, "memortex hook")
	if err != nil || exit != 2 || out != "unknown project: memortex hook" {
		t.Fatalf("got exit=%d out=%q err=%v", exit, out, err)
	}
	if seen == "" {
		t.Fatal("the shell was not called")
	}
	if _, err := os.Stat(seen); err == nil {
		t.Fatalf("temporary folder %s was not removed", seen)
	}
}

// TestRunShellCommandExitCodeAndOutput runs the real system shell.
//
// @created-by T018
// @spec FR-001
func TestRunShellCommandExitCodeAndOutput(t *testing.T) {
	exit, out, err := runShellCommand(context.Background(), t.TempDir(), "echo hello && exit 3")
	if err != nil {
		t.Fatalf("a non-zero exit code must not be an error: %v", err)
	}
	if exit != 3 || !strings.Contains(out, "hello") {
		t.Fatalf("exit=%d out=%q, want 3 and hello", exit, out)
	}
}

// TestRunShellCommandTimeout checks that the time limit stops the hook and is reported.
//
// @created-by T018
// @spec FR-001
func TestRunShellCommandTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	cmdLine := "sleep 30"
	if os.PathSeparator == '\\' {
		cmdLine = "ping -n 30 127.0.0.1 >nul"
	}
	start := time.Now()
	_, _, err := runShellCommand(ctx, os.TempDir(), cmdLine) // not a test folder: the killed shell may leave a child that holds its folder
	if err == nil {
		t.Fatal("expected a time-out error")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("the hook ran %v after the limit", elapsed)
	}
}

// TestCapBufferKeepsTheStart checks that the output cap keeps the first bytes and never fails.
//
// @created-by T018
func TestCapBufferKeepsTheStart(t *testing.T) {
	c := &capBuffer{max: 5}
	for _, part := range []string{"abc", "defgh", "ij"} {
		if n, err := c.Write([]byte(part)); err != nil || n != len(part) {
			t.Fatalf("Write(%q) = %d, %v", part, n, err)
		}
	}
	if got := c.buf.String(); got != "abcde" {
		t.Fatalf("buffer = %q, want abcde", got)
	}
}

// TestDoctorRetentionMapping checks that the retention problem comes from the
// settings.json next to the sessions folder.
//
// @created-by T018
// @spec FR-001
func TestDoctorRetentionMapping(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	a := doctor.Agent{Name: "claude-code", SettingsPath: settings}

	if got := doctorRetention(a); got == "" {
		t.Fatal("a missing settings.json must be a problem")
	}
	if err := os.WriteFile(settings, []byte(`{"cleanupPeriodDays": 400}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := doctorRetention(a); got != "" {
		t.Fatalf("retention 400 days gave a problem: %q", got)
	}
	if err := os.WriteFile(settings, []byte(`{"cleanupPeriodDays": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := doctorRetention(a); got == "" {
		t.Fatal("retention 30 days must be a problem")
	}
	if got := doctorRetention(doctor.Agent{}); got != "" {
		t.Fatalf("an agent without settings path gave a problem: %q", got)
	}
}

// TestWriteDoctorReportEmptyJSON checks that an empty report writes "results": [].
//
// @created-by T018
// @spec FR-001
func TestWriteDoctorReportEmptyJSON(t *testing.T) {
	var out bytes.Buffer
	if err := writeDoctorReport(&out, doctor.Report{}, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"results": []`) {
		t.Fatalf("empty results must be an empty array:\n%s", out.String())
	}
}

// TestDoctorHandshakeStartError checks that a command that cannot start gives an
// error and no tools.
//
// @created-by T018
// @spec FR-001
func TestDoctorHandshakeStartError(t *testing.T) {
	a := doctor.Agent{MCPEntry: doctor.MCPEntry{Found: true, Command: filepath.Join(t.TempDir(), "no-such-binary")}}
	tools, err := doctorHandshake(context.Background(), execCommand, a)
	if err == nil || len(tools) != 0 {
		t.Fatalf("tools=%v err=%v, want an error", tools, err)
	}
}
