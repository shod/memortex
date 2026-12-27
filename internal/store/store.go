package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// SchemaVersion is the schema version this build expects.
//
// @created-by T006
// @modified-by T006
// @modified-by T005
// @modified-by T007
// @modified-by T004
// @modified-by T004 (028)
// @modified-by T006 (030)
// @modified-by T005 (031)
// @modified-by T005 (032)
// @modified-by T007 (035)
// @modified-by T004 (036)
// @modified-by T001 (034)
// @modified-by T009 (038)
// @modified-by T010 (044)
// @modified-by T003 (261216-limit-auto-links)
// @spec FR-002
const SchemaVersion = 18

// Mode selects how the store file is opened.
//
// @created-by T006
type Mode int

const (
	// ReadWrite is for the daemon only: it migrates and uses a single connection.
	ReadWrite Mode = iota
	// ReadOnly is for readers: no migrations, the schema version must match.
	ReadOnly
)

// Errors returned by the store.
//
// @created-by T006
var (
	ErrSchemaTooNew   = errors.New("store: schema version is newer than this build")
	ErrSchemaMismatch = errors.New("store: schema version differs from this build")
	ErrNotFound       = errors.New("store: not found")
	ErrInvalidCard    = errors.New("store: invalid card")
	ErrReadOnly       = errors.New("store: opened read-only")
	// ErrInvalidArgument is returned when a read query gets an argument outside its range.
	ErrInvalidArgument = errors.New("store: invalid argument")
)

// SchemaTooNewError reports a store file whose schema version is newer than this
// build knows. It matches ErrSchemaTooNew with errors.Is and carries the file
// version, so a caller can show it.
//
// @created-by T022
// @spec FR-003
type SchemaTooNewError struct {
	// Found is the schema version of the file.
	Found int
	// Known is the newest schema version of this build.
	Known int
}

// Error describes the version gap.
//
// @created-by T022
// @spec FR-003
func (e *SchemaTooNewError) Error() string {
	return fmt.Sprintf("%v: database is v%d, build knows v%d", ErrSchemaTooNew, e.Found, e.Known)
}

// Unwrap returns ErrSchemaTooNew.
//
// @created-by T022
// @spec FR-003
func (e *SchemaTooNewError) Unwrap() error { return ErrSchemaTooNew }

// SchemaMismatchError reports a store file whose schema version differs from the
// version this build needs. It matches ErrSchemaMismatch with errors.Is and carries
// both versions, so a caller can show them.
//
// @created-by T006
type SchemaMismatchError struct {
	// Found is the schema version of the file.
	Found int
	// Want is the schema version this build needs.
	Want int
}

// Error describes the version difference.
//
// @created-by T006
func (e *SchemaMismatchError) Error() string {
	return fmt.Sprintf("%v: database version %d, build expects %d", ErrSchemaMismatch, e.Found, e.Want)
}

// Unwrap returns ErrSchemaMismatch.
//
// @created-by T006
func (e *SchemaMismatchError) Unwrap() error { return ErrSchemaMismatch }

// readOnlyConns is the pool size of a ReadOnly store (research R7).
const readOnlyConns = 4

// readOnlyPragmas are applied to every connection of a ReadOnly store.
var readOnlyPragmas = []string{
	"busy_timeout(5000)",
	"query_only(1)",
}

// Option configures Open.
//
// @created-by T006
type Option func(*options)

type options struct {
	logger *slog.Logger
	now    func() time.Time
	// migFS and migDir override the embedded migration set (tests only).
	migFS  fs.FS
	migDir string
	// warningHook is called by RaiseWarning after a new or changed warning is committed.
	warningHook func(SourceWarning)
	// instanceID and newUID give identity to new cards; empty means no instance.
	instanceID string
	newUID     func() string
}

// WithLogger sets the logger used by the store.
//
// @created-by T006
func WithLogger(l *slog.Logger) Option {
	return func(o *options) { o.logger = l }
}

// WithClock sets the clock of the store. The store uses it for backup file names,
// stored timestamps and the duration of a write transaction (the slow
// transaction warning).
//
// @created-by T006
// @modified-by T002
func WithClock(now func() time.Time) Option {
	return func(o *options) { o.now = now }
}

// withMigrations replaces the embedded migration set with the files in the root of fsys.
// It is unexported: only tests inject migrations.
//
// @created-by T024
// @spec FR-002
func withMigrations(fsys fs.FS) Option {
	return func(o *options) { o.migFS, o.migDir = fsys, "." }
}

// Store is a handle to the SQLite database.
//
// @created-by T006
// @modified-by T007
type Store struct {
	db *sql.DB
	// rdb is a separate read-only pool on the same file of a ReadWrite store. It is nil for an
	// in-memory database; readDB then falls back to db.
	rdb    *sql.DB
	mode   Mode
	logger *slog.Logger
	now    func() time.Time
	// warningHook is nil when no hook is set.
	warningHook func(SourceWarning)
	// instanceID and newUID give identity to new cards; empty means no instance.
	instanceID string
	newUID     func() string
	// derivedMu guards derivedKinds, the derived kinds that modules registered on this store.
	derivedMu    sync.RWMutex
	derivedKinds map[string]DerivedKind // by source kind
}

// pragmas are applied to every connection. ReadWrite uses a single connection.
var pragmas = []string{
	"busy_timeout(5000)",
	"journal_mode(WAL)",
	"foreign_keys(1)",
	"synchronous(NORMAL)",
}

// Open opens (and in ReadWrite mode creates) the store at path.
// ReadWrite uses one connection (research R7) and applies embedded migrations (R5).
//
// @created-by T006
// @modified-by T007
// @modified-by T008
// @modified-by T009
// @spec FR-002
func Open(ctx context.Context, path string, mode Mode, opts ...Option) (*Store, error) {
	o := options{logger: slog.Default(), now: time.Now, migFS: migrationsFS, migDir: "migrations"}
	for _, opt := range opts {
		opt(&o)
	}
	if mode == ReadOnly {
		return openReadOnly(ctx, path, o)
	}

	// Check write access first: switching to WAL on a read-only file must not touch it.
	if _, err := os.Stat(path); err == nil {
		f, err := os.OpenFile(filepath.Clean(path), os.O_RDWR, 0)
		if err != nil {
			return nil, fmt.Errorf("store: open %s: %w", path, err)
		}
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("store: open %s: %w", path, err)
		}
	}

	q := url.Values{}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	db, err := sql.Open("sqlite", path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	if err := migrate(ctx, db, o.migFS, o.migDir, func(c *migrateConfig) { c.now, c.logger = o.now, o.logger }); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	s := &Store{
		db: db, mode: mode, logger: o.logger, now: o.now, warningHook: o.warningHook,
		instanceID: o.instanceID, newUID: o.newUID,
	}
	if _, err := s.EnsureCardIdentity(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	if err := s.openReadPool(ctx, o); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	return s, nil
}

// Close releases the store.
//
// @created-by T006
// @modified-by T007
func (s *Store) Close() error {
	var rerr error
	if s.rdb != nil {
		rerr = s.rdb.Close()
	}
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("store: close: %w", err)
	}
	if rerr != nil {
		return fmt.Errorf("store: close: %w", rerr)
	}
	return nil
}

// Version returns the schema version stored in the database (PRAGMA user_version).
//
// @created-by T006
// @modified-by T007
func (s *Store) Version(ctx context.Context) (int, error) {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("store: read user_version: %w", err)
	}
	return v, nil
}

// fileURI builds a SQLite URI for path with the given access mode and pragmas.
//
// @created-by T033
func fileURI(path, mode string, pragmas []string) string {
	p := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p // file:///C:/dir/brain.sqlite
	}
	q := url.Values{}
	q.Set("mode", mode)
	for _, pr := range pragmas {
		q.Add("_pragma", pr)
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}
	return u.String()
}

// isCantOpen reports whether err is SQLITE_CANTOPEN (including extended codes).
//
// @created-by T033
func isCantOpen(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_CANTOPEN
}

// openReadOnlyDB opens a pool of read-only connections in the given SQLite mode.
//
// @created-by T033
func openReadOnlyDB(ctx context.Context, path, mode string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", fileURI(path, mode, readOnlyPragmas))
	if err != nil {
		return nil, err //nolint:wrapcheck // wrapped by the caller
	}
	db.SetMaxOpenConns(readOnlyConns)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err //nolint:wrapcheck // wrapped by the caller
	}
	return db, nil
}

// openReadPool opens the read-only pool of a ReadWrite store on the same file. WAL mode lets
// these connections read while the write connection holds a transaction. An in-memory database
// has no file to share, so it gets no pool.
func (s *Store) openReadPool(ctx context.Context, o options) error {
	file, err := dbFilePath(ctx, s.db)
	if err != nil {
		return err
	}
	if file == "" {
		return nil
	}
	rdb, err := openReadOnlyDB(ctx, file, "ro")
	if err != nil && isCantOpen(err) {
		o.logger.Debug("store: mode=ro failed, retrying with mode=rw and query_only", "path", file)
		rdb, err = openReadOnlyDB(ctx, file, "rw")
	}
	if err != nil {
		return fmt.Errorf("open read pool: %w", err)
	}
	s.rdb = rdb
	return nil
}

// readDB returns the handle for read queries: the read-only pool when the store has one,
// otherwise the main handle.
func (s *Store) readDB() *sql.DB {
	if s.rdb != nil {
		return s.rdb
	}
	return s.db
}

// openReadOnly opens the store for readers: no migrations, the schema version must match.
// If mode=ro fails with SQLITE_CANTOPEN (WAL files missing while the daemon is down),
// it retries with mode=rw; query_only keeps the connection read-only (research R7).
//
// @created-by T033
// @modified-by T022
// @spec FR-003
// @spec NFR-05
func openReadOnly(ctx context.Context, path string, o options) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("store: open %s read-only: %w", path, err)
	}
	db, err := openReadOnlyDB(ctx, path, "ro")
	if err != nil && isCantOpen(err) {
		o.logger.Debug("store: mode=ro failed, retrying with mode=rw and query_only", "path", path)
		db, err = openReadOnlyDB(ctx, path, "rw")
	}
	if err != nil {
		return nil, fmt.Errorf("store: open %s read-only: %w", path, err)
	}
	s := &Store{
		db: db, mode: ReadOnly, logger: o.logger, now: o.now,
		instanceID: o.instanceID, newUID: o.newUID,
	}
	v, err := s.Version(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open %s read-only: %w", path, err)
	}
	if v != SchemaVersion {
		_ = db.Close()
		var err error = &SchemaMismatchError{Found: v, Want: SchemaVersion}
		if v > SchemaVersion {
			// A newer file also matches ErrSchemaTooNew and carries its version.
			err = fmt.Errorf("%w: %w", &SchemaTooNewError{Found: v, Known: SchemaVersion}, err)
		}
		return nil, fmt.Errorf("store: open %s read-only: %w", path, err)
	}
	return s, nil
}

// WithWarningHook sets a function that RaiseWarning calls after it stored a new
// warning or a changed message. It is not called for an unchanged warning.
// The hook runs after the commit and must not block. The value it gets carries
// the source name (SourceWarning.SourceName), so the hook needs no store read.
// A nil hook does nothing.
//
// @created-by T026
// @modified-by T033
// @spec FR-030
// @spec FR-031
func WithWarningHook(h func(SourceWarning)) Option {
	return func(o *options) { o.warningHook = h }
}
