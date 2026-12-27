package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// concurrentRunEnv enables the full 60 s concurrent run. `mise run test` and CI call
// plain `go test ./...` without -short, so the long run is opt-in to keep every run
// fast; the default is the same 3 s run that -short uses.
const concurrentRunEnv = "MEMORTEX_STORE_LONG_TEST"

// concurrentDuration returns how long the writer adds cards in the concurrent test:
// 60 s when concurrentRunEnv is set and -short is not, otherwise 3 s.
//
// @created-by T032
func concurrentDuration() time.Duration {
	if !testing.Short() && os.Getenv(concurrentRunEnv) != "" {
		return 60 * time.Second
	}
	return 3 * time.Second
}

// seedReadWriteStore creates a store file, seeds one source and one item and
// returns the open ReadWrite store, the item ID and the file path.
//
// @created-by T032
func seedReadWriteStore(t *testing.T) (*Store, int64, string) {
	t.Helper()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open ReadWrite: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })

	res, err := rw.db.ExecContext(ctx,
		`INSERT INTO sources(kind, name) VALUES ('manual', 'concurrent-test')`)
	if err != nil {
		t.Fatalf("insert source: %v", err)
	}
	sourceID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("source id: %v", err)
	}
	return rw, insertItem(ctx, t, rw, sourceID, "item-1"), path
}

// TestConcurrentWriterAndReaders runs one ReadWrite store and four ReadOnly stores on
// the same file: the writer adds cards while the readers search in loops. No call may fail.
//
// @created-by T032
// @spec NFR-05
func TestConcurrentWriterAndReaders(t *testing.T) {
	const readers = 4
	rw, itemID, path := seedReadWriteStore(t)

	// Seed one card so the readers always have something to find.
	if _, err := rw.CreateCard(t.Context(), validCard(itemID)); err != nil {
		t.Fatalf("seed card: %v", err)
	}

	ros := make([]*Store, readers)
	for i := range ros {
		ro, err := Open(t.Context(), path, ReadOnly)
		if err != nil {
			t.Fatalf("Open ReadOnly #%d: %v", i, err)
		}
		t.Cleanup(func() { _ = ro.Close() })
		ros[i] = ro
	}

	ctx, cancel := context.WithTimeout(t.Context(), concurrentDuration())
	defer cancel()

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		failures []error
		written  atomic.Int64
		searched atomic.Int64
	)
	fail := func(err error) {
		mu.Lock()
		defer mu.Unlock()
		if len(failures) < 10 {
			failures = append(failures, err)
		}
		cancel()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		// Context is the stop signal only; each write uses a context that outlives it,
		// so a write in flight at the deadline is not reported as an error.
		for seq := 1; ctx.Err() == nil; seq++ {
			c := validCard(itemID)
			c.Seq = seq
			c.Title = fmt.Sprintf("Alpha title %d", seq)
			if _, err := rw.CreateCard(context.WithoutCancel(ctx), c); err != nil {
				fail(fmt.Errorf("writer: CreateCard seq %d: %w", seq, err))
				return
			}
			written.Add(1)
		}
	}()

	for i, ro := range ros {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				got, err := ro.SearchCandidates(context.WithoutCancel(ctx), CandidateQuery{Match: "alpha", Limit: 20})
				if err != nil {
					fail(fmt.Errorf("reader %d: SearchCandidates: %w", i, err))
					return
				}
				if len(got) == 0 {
					fail(fmt.Errorf("reader %d: SearchCandidates found nothing, want at least the seed card", i))
					return
				}
				searched.Add(1)
			}
		}()
	}
	wg.Wait()

	for _, err := range failures {
		t.Error(err)
	}
	if written.Load() == 0 || searched.Load() == 0 {
		t.Errorf("no progress: %d cards written, %d searches done", written.Load(), searched.Load())
	}
	t.Logf("%d cards written, %d searches done in %s", written.Load(), searched.Load(), concurrentDuration())
}

// assertEveryWriteIsReadOnly calls every exported mutating method of *Store and
// expects ErrReadOnly. Keep this list in step with the write methods of the package.
//
// @created-by T032
func assertEveryWriteIsReadOnly(t *testing.T, ro *Store) {
	t.Helper()
	ctx := t.Context()

	writes := map[string]func() error{
		"CreateCard":    func() error { _, err := ro.CreateCard(ctx, validCard(1)); return err },
		"UpdateCard":    func() error { c := validCard(1); c.ID = 1; return ro.UpdateCard(ctx, c) },
		"DeleteCard":    func() error { return ro.DeleteCard(ctx, 1) },
		"UpsertProject": func() error { _, err := ro.UpsertProject(ctx, Project{Slug: "p", Name: "P"}); return err },
		"UpsertSource":  func() error { _, err := ro.UpsertSource(ctx, Source{Kind: "manual", Name: "s"}); return err },
		"CreateItem":    func() error { _, err := ro.CreateItem(ctx, validItem(1, "x")); return err },
		"UpdateItem":    func() error { it := validItem(1, "x"); it.ID = 1; return ro.UpdateItem(ctx, it) },
		"CreateSegment": func() error { _, err := ro.CreateSegment(ctx, validSegment(1, 0)); return err },
		"SetSetting":    func() error { return ro.SetSetting(ctx, "search.top_k", "5") },

		"StartSyncRun":     func() error { _, err := ro.StartSyncRun(ctx, 1, "timer"); return err },
		"FinishSyncRun":    func() error { return ro.FinishSyncRun(ctx, SyncRun{ID: 1, Status: "ok"}) },
		"UpsertSourceFile": func() error { _, err := ro.UpsertSourceFile(ctx, SourceFile{SourceID: 1, Path: "p"}); return err },

		"UpsertEntity":   func() error { _, err := ro.UpsertEntity(ctx, Entity{Kind: "tech", Name: "go"}); return err },
		"LinkCardEntity": func() error { return ro.LinkCardEntity(ctx, 1, 1) },
		"UpsertCardLink": func() error { return ro.UpsertCardLink(ctx, CardLink{SrcCardID: 1, DstCardID: 2}) },
	}
	for name, call := range writes {
		if err := call(); !errors.Is(err, ErrReadOnly) {
			t.Errorf("%s on a ReadOnly store: err = %v, want ErrReadOnly", name, err)
		}
	}
}

// TestReadOnlyStoreRejectsEveryWrite checks that a store opened ReadOnly returns
// ErrReadOnly from each write method and still serves reads.
//
// @created-by T032
// @spec NFR-05
func TestReadOnlyStoreRejectsEveryWrite(t *testing.T) {
	rw, itemID, path := seedReadWriteStore(t)
	if _, err := rw.CreateCard(t.Context(), validCard(itemID)); err != nil {
		t.Fatalf("seed card: %v", err)
	}

	ro, err := Open(t.Context(), path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ReadOnly: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	assertEveryWriteIsReadOnly(t, ro)

	if _, err := ro.GetCard(t.Context(), 1); err != nil {
		t.Errorf("GetCard on a ReadOnly store: %v", err)
	}
}

// TestReadOnlyOpenRejectsOtherVersion checks that a ReadOnly open of a store whose
// schema version differs from this build gives ErrSchemaMismatch.
//
// @created-by T032
// @modified-by T022
// @spec FR-003
func TestReadOnlyOpenRejectsOtherVersion(t *testing.T) {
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
	if !errors.Is(err, ErrSchemaMismatch) {
		t.Fatalf("Open ReadOnly error = %v; want ErrSchemaMismatch", err)
	}
	// A newer file also matches ErrSchemaTooNew and carries its version (T022).
	var tooNew *SchemaTooNewError
	if !errors.Is(err, ErrSchemaTooNew) || !errors.As(err, &tooNew) || tooNew.Found != 99 {
		t.Fatalf("Open ReadOnly error = %v; want ErrSchemaTooNew with Found 99", err)
	}
}

// TestReadOnlyOpenWithoutWalFiles covers the research R7 risk: a mode=ro connection to a
// WAL database can fail with SQLITE_CANTOPEN when the -wal/-shm files do not exist
// (the daemon is not running). The open must still succeed, reads must work, writes must fail.
//
// @created-by T032
// @spec NFR-05
func TestReadOnlyOpenWithoutWalFiles(t *testing.T) {
	ctx := t.Context()
	rw, itemID, path := seedReadWriteStore(t)
	if _, err := rw.CreateCard(ctx, validCard(itemID)); err != nil {
		t.Fatalf("seed card: %v", err)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("close ReadWrite: %v", err)
	}
	// The last connection normally removes both files on close. Remove them if a
	// platform keeps them, so the test always starts from the risky state.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("remove %s: %v", suffix, err)
		}
		if _, err := os.Stat(path + suffix); err == nil {
			t.Fatalf("%s still exists", suffix)
		}
	}

	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ReadOnly without -wal/-shm: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	got, err := ro.SearchCandidates(ctx, CandidateQuery{Match: "alpha", Limit: 10})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("SearchCandidates found %d cards, want 1", len(got))
	}

	assertEveryWriteIsReadOnly(t, ro)

	// The Go guard is not the only barrier: SQLite itself must refuse a write
	// (query_only), also in the mode=rw fallback of research R7.
	if _, err := ro.db.ExecContext(ctx,
		`INSERT INTO sources(kind, name) VALUES ('manual', 'raw-write')`); err == nil {
		t.Error("raw INSERT on a ReadOnly store succeeded, want an error")
	}
}
