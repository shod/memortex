package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sampleRunInfo() RunInfo {
	return RunInfo{
		PID:       4242,
		StartedAt: time.Date(2026, 11, 4, 10, 30, 0, 0, time.UTC),
		Version:   "1.2.3",
		Exe:       `C:\bin\memortex.exe`,
		DataDir:   `C:\data\brain`,
	}
}

// TestRunInfoRoundTrip checks that a written RunInfo is read back equal, with UTC time.
//
// @created-by T019
// @spec FR-004
func TestRunInfoRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	want := sampleRunInfo()
	if err := WriteRunInfo(path, want); err != nil {
		t.Fatalf("WriteRunInfo: %v", err)
	}
	got, err := ReadRunInfo(path)
	if err != nil {
		t.Fatalf("ReadRunInfo: %v", err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got.StartedAt.Location() != time.UTC {
		t.Errorf("started_at location = %v, want UTC", got.StartedAt.Location())
	}
}

// TestWriteRunInfoConvertsToUTC checks that a non-UTC time is stored as UTC.
//
// @created-by T019
// @spec FR-004
func TestWriteRunInfoConvertsToUTC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	ri := sampleRunInfo()
	ri.StartedAt = ri.StartedAt.In(time.FixedZone("X", 3*3600))
	if err := WriteRunInfo(path, ri); err != nil {
		t.Fatalf("WriteRunInfo: %v", err)
	}
	got, err := ReadRunInfo(path)
	if err != nil {
		t.Fatalf("ReadRunInfo: %v", err)
	}
	if !got.StartedAt.Equal(ri.StartedAt) || got.StartedAt.Location() != time.UTC {
		t.Errorf("started_at = %v, want %v in UTC", got.StartedAt, ri.StartedAt.UTC())
	}
}

// TestWriteRunInfoOverwrites checks atomic replace of an existing file and no leftover temp files.
//
// @created-by T019
// @spec FR-004
func TestWriteRunInfoOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.json")
	first := sampleRunInfo()
	if err := WriteRunInfo(path, first); err != nil {
		t.Fatalf("first WriteRunInfo: %v", err)
	}
	second := sampleRunInfo()
	second.PID = 7
	second.Version = "9.9.9"
	if err := WriteRunInfo(path, second); err != nil {
		t.Fatalf("second WriteRunInfo: %v", err)
	}
	got, err := ReadRunInfo(path)
	if err != nil {
		t.Fatalf("ReadRunInfo: %v", err)
	}
	if got != second {
		t.Errorf("got %+v, want %+v", got, second)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "run.json" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("folder entries = %v, want only run.json", names)
	}
}

// TestWriteRunInfoNoTempOnFailure checks that a failed write leaves no temp file.
//
// @created-by T019
// @spec FR-004
func TestWriteRunInfoNoTempOnFailure(t *testing.T) {
	dir := t.TempDir()
	// The target is a non-empty folder, so the final rename must fail.
	path := filepath.Join(dir, "run.json")
	if err := os.MkdirAll(filepath.Join(path, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := WriteRunInfo(path, sampleRunInfo()); err == nil {
		t.Fatal("WriteRunInfo over a folder: want error, got nil")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("folder has %d entries after failed write, want 1", len(entries))
	}
}

// TestRemoveRunInfo checks removal of an existing and a missing file.
//
// @created-by T019
// @spec FR-004
func TestRemoveRunInfo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	if err := RemoveRunInfo(path); err != nil {
		t.Errorf("RemoveRunInfo on missing file = %v, want nil", err)
	}
	if err := WriteRunInfo(path, sampleRunInfo()); err != nil {
		t.Fatal(err)
	}
	if err := RemoveRunInfo(path); err != nil {
		t.Fatalf("RemoveRunInfo: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("file still exists after RemoveRunInfo: %v", err)
	}
}

// TestReadRunInfoMissing checks that a missing file gives an error wrapping fs.ErrNotExist.
//
// @created-by T019
// @spec FR-004
func TestReadRunInfoMissing(t *testing.T) {
	_, err := ReadRunInfo(filepath.Join(t.TempDir(), "run.json"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want it to wrap fs.ErrNotExist", err)
	}
}

// TestReadRunInfoCorrupt checks that invalid JSON gives an error that is not ErrNotExist.
//
// @created-by T019
// @spec FR-004
func TestReadRunInfoCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ReadRunInfo(path)
	if err == nil {
		t.Fatal("want error for corrupt JSON, got nil")
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("corrupt file error must not wrap ErrNotExist: %v", err)
	}
}
