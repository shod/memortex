package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pragmaInt reads an integer PRAGMA through the store's own connection.
//
// @created-by T006
func pragmaInt(ctx context.Context, t *testing.T, s *Store, name string) int {
	t.Helper()
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA "+name).Scan(&v); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	return v
}

// TestOpenCreatesMissingFile checks that Open(ReadWrite, testInstance()) creates the file,
// applies the schema and sets the connection pragmas.
//
// @created-by T006
// @spec FR-002
func TestOpenCreatesMissingFile(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("store file was not created: %v", err)
	}
	if v, err := s.Version(ctx); err != nil || v != SchemaVersion {
		t.Fatalf("Version() = %d, %v; want %d, nil", v, err, SchemaVersion)
	}
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q; want wal", mode)
	}
	if fk := pragmaInt(ctx, t, s, "foreign_keys"); fk != 1 {
		t.Errorf("foreign_keys = %d; want 1", fk)
	}
}

// TestOpenPathWithSpacesAndCyrillic checks that unusual path characters work.
//
// @created-by T006
// @spec FR-002
func TestOpenPathWithSpacesAndCyrillic(t *testing.T) {
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "Més données")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, "brain db.sqlite")

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if v, err := s.Version(ctx); err != nil || v != SchemaVersion {
		t.Fatalf("Version() = %d, %v; want %d, nil", v, err, SchemaVersion)
	}
}

// TestOpenReadOnlyFileFailsAndKeepsBytes checks that a read-only store file
// gives an error with the path and stays unchanged.
//
// @created-by T006
// @spec FR-002
// @spec FR-005a
func TestOpenReadOnlyFileFailsAndKeepsBytes(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

	s2, err := Open(ctx, path, ReadWrite, testInstance())
	if err == nil {
		_ = s2.Close()
		t.Fatal("Open(ReadWrite, testInstance()) on a read-only file returned nil error")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error %q does not name the path %q", err, path)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("store file bytes changed after the failed Open")
	}
}

// TestReadOnlyOpenSchemaMismatchCarriesVersions checks that a ReadOnly open of a store with
// another schema version returns a SchemaMismatchError with both versions, and that a newer
// file still matches ErrSchemaTooNew.
//
// @created-by T006
func TestReadOnlyOpenSchemaMismatchCarriesVersions(t *testing.T) {
	ctx := t.Context()
	rw, _, path := seedReadWriteStore(t)
	if err := rw.Close(); err != nil {
		t.Fatalf("close ReadWrite: %v", err)
	}
	db := openRawDB(t, path)
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	ro, err := Open(ctx, path, ReadOnly)
	if err == nil {
		_ = ro.Close()
	}
	var mismatch *SchemaMismatchError
	if !errors.Is(err, ErrSchemaMismatch) || !errors.As(err, &mismatch) {
		t.Fatalf("Open ReadOnly error = %v; want SchemaMismatchError", err)
	}
	if mismatch.Found != 99 || mismatch.Want != SchemaVersion {
		t.Fatalf("SchemaMismatchError = %+v; want Found 99, Want %d", mismatch, SchemaVersion)
	}
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("Open ReadOnly error = %v; want ErrSchemaTooNew for a newer file", err)
	}
}
