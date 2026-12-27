package app

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// TestRunExportBusyLockReturnsErrLocked checks that runExport fails with an
// error that wraps platform.ErrLocked while another holder owns the lock, and
// that it closes nothing it did not open.
//
// @created-by T020
// @spec FR-013
func TestRunExportBusyLockReturnsErrLocked(t *testing.T) {
	dir := t.TempDir()
	held, err := platform.AcquireLock(filepath.Join(dir, exportLockName))
	if err != nil {
		t.Fatalf("take lock: %v", err)
	}
	defer func() { _ = held.Release() }()

	opened := false
	_, err = runExport(t.Context(), dir, func() (*store.Store, error) {
		opened = true
		return nil, errors.New("must not open")
	})
	if !errors.Is(err, platform.ErrLocked) {
		t.Fatalf("runExport error = %v, want ErrLocked", err)
	}
	if opened {
		t.Error("store opened although the lock was busy")
	}
}

// TestRunExportOpenFailureReleasesLock checks that a store open error is
// returned and that the lock is free afterwards.
//
// @created-by T020
// @spec FR-016
func TestRunExportOpenFailureReleasesLock(t *testing.T) {
	dir := t.TempDir()
	_, err := runExport(t.Context(), dir, func() (*store.Store, error) {
		return nil, errors.New("open failed")
	})
	if err == nil || errors.Is(err, platform.ErrLocked) {
		t.Fatalf("runExport error = %v, want an open error", err)
	}
	l, err := platform.AcquireLock(filepath.Join(dir, exportLockName))
	if err != nil {
		t.Fatalf("lock still held after a failed run: %v", err)
	}
	_ = l.Release()
}

// TestRunExportEmptyStoreSucceeds checks a run on a real empty store: no
// error, no failed note, and the lock is free afterwards.
//
// @created-by T020
// @spec FR-013
func TestRunExportEmptyStoreSucceeds(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "memortex.db")
	seed, err := store.Open(t.Context(), dbPath, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}

	dir := filepath.Join(t.TempDir(), "vault")
	rep, err := runExport(t.Context(), dir, func() (*store.Store, error) {
		return store.Open(t.Context(), dbPath, store.ReadOnly)
	})
	if err != nil {
		t.Fatalf("runExport: %v", err)
	}
	if rep.Failed != 0 {
		t.Errorf("report Failed = %d, want 0", rep.Failed)
	}
	l, err := platform.AcquireLock(filepath.Join(dir, exportLockName))
	if err != nil {
		t.Fatalf("lock still held: %v", err)
	}
	_ = l.Release()
}
