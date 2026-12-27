package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// reservedVersions are core migration numbers that no file may use. The workflow tables of
// these steps moved to the module track of an Enterprise extension, and a
// database that already ran them stays at user_version 16. A new core step takes a number
// above the newest one.
//
// @created-by T063
// @spec FR-024
var reservedVersions = []int{11, 12, 14, 15}

// migration is one embedded schema step. Version is the NNNN file name prefix.
//
// @created-by T008
type migration struct {
	version int
	name    string
	sql     string
}

// loadMigrations reads NNNN_name.sql files from dir of fsys, sorted by version.
//
// @created-by T008
// @modified-by T063
// @spec FR-002
func loadMigrations(fsys fs.FS, dir string) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var out []migration
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, _ := strings.Cut(name, "_")
		v, err := strconv.Atoi(prefix)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("migration %q: name must start with NNNN", name)
		}
		if slices.Contains(reservedVersions, v) {
			return nil, fmt.Errorf("migration %q: version %d is reserved", name, v)
		}
		body, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", name, err)
		}
		out = append(out, migration{version: v, name: name, sql: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i := 1; i < len(out); i++ {
		if out[i].version == out[i-1].version {
			return nil, fmt.Errorf("duplicate migration version %d", out[i].version)
		}
	}
	return out, nil
}

// migrateConfig carries the clock and logger used for backups.
//
// @created-by T025
type migrateConfig struct {
	now    func() time.Time
	logger *slog.Logger
}

// migrateOption configures migrate.
//
// @created-by T025
type migrateOption func(*migrateConfig)

// migrate applies every migration newer than the stored user_version.
// Each step runs in one transaction that also sets user_version.
//
// @created-by T008
// @spec FR-002
// @modified-by T025
// @modified-by T022
// @spec FR-003
// @spec FR-004
// @spec FR-005
func migrate(ctx context.Context, db *sql.DB, fsys fs.FS, dir string, opts ...migrateOption) error {
	cfg := migrateConfig{now: time.Now, logger: slog.Default()}
	for _, opt := range opts {
		opt(&cfg)
	}
	steps, err := loadMigrations(fsys, dir)
	if err != nil {
		return err
	}
	var current int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if len(steps) > 0 && current > steps[len(steps)-1].version {
		return &SchemaTooNewError{Found: current, Known: steps[len(steps)-1].version}
	}
	backedUp := false
	for _, m := range steps {
		if m.version <= current {
			continue
		}
		// Back up once, before the first pending step of an existing store.
		if !backedUp && current >= 1 {
			if err := backupBeforeUpgrade(ctx, db, current, cfg.now(), cfg.logger); err != nil {
				return err
			}
			backedUp = true
		}
		if err := applyMigration(ctx, db, m); err != nil {
			return err
		}
	}
	return nil
}

// applyMigration runs one step and sets user_version in the same transaction.
//
// @created-by T008
func applyMigration(ctx context.Context, db *sql.DB, m migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migration %s: begin: %w", m.name, err)
	}
	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("migration %s: %w", m.name, err)
	}
	// PRAGMA does not accept bound parameters; the version is an int.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("migration %s: set user_version: %w", m.name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migration %s: commit: %w", m.name, err)
	}
	return nil
}
