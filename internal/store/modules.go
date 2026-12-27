package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// ModuleStep is one forward-only schema step of a module track.
// Version is the NNNN file name prefix; Name is the file name.
//
// @created-by T011
// @spec FR-026b
type ModuleStep struct {
	Version int
	Name    string
	SQL     string
}

// ModuleTrack is the migration track of one module. The track name is the module name.
// Tables lists the tables the module owns: a step may add or change schema objects only on them.
// Adopt is optional. It runs when a declared table exists and the track has no applied step.
// It returns how many steps the existing tables already match.
//
// @created-by T011
// @spec FR-026b
type ModuleTrack struct {
	Name   string
	Steps  []ModuleStep
	Tables []string
	Adopt  func(ctx context.Context, tx *sql.Tx) (int, error)
}

// LoadModuleSteps reads NNNN_name.sql files from dir of fsys. Numbers start at 1 and have no gap.
//
// @created-by T011
// @spec FR-026b
func LoadModuleSteps(fsys fs.FS, dir string) ([]ModuleStep, error) {
	ms, err := loadMigrations(fsys, dir)
	if err != nil {
		return nil, err
	}
	out := make([]ModuleStep, 0, len(ms))
	for i, m := range ms {
		if m.version != i+1 {
			return nil, fmt.Errorf("module steps: %q has number %d, want %d (numbers start at 1 with no gap)",
				m.name, m.version, i+1)
		}
		out = append(out, ModuleStep{Version: m.version, Name: m.name, SQL: m.sql})
	}
	return out, nil
}

// ModuleTrackVersion returns the highest applied step of a track, or 0 when none is applied.
//
// @created-by T011
// @spec FR-026b
func (s *Store) ModuleTrackVersion(ctx context.Context, name string) (int, error) {
	return moduleVersion(ctx, s.db, name)
}

// moduleQuerier is the read part shared by *sql.DB and *sql.Tx.
type moduleQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// moduleVersion reads MAX(version) of one track.
//
// @created-by T011
func moduleVersion(ctx context.Context, q moduleQuerier, name string) (int, error) {
	var v int
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM module_migrations WHERE module = ?`, name).Scan(&v)
	if err != nil {
		return 0, fmt.Errorf("module %q: read version: %w", name, err)
	}
	return v, nil
}

// refuseCoreTables returns an error when the track declares a table of the core schema. A module
// must not adopt or change a core table.
//
// @modified-by T042
// @modified-by T063
func refuseCoreTables(t ModuleTrack) error {
	core, err := coreTableSet()
	if err != nil {
		return fmt.Errorf("module %q: %w", t.Name, err)
	}
	for _, n := range t.Tables {
		if core[n] {
			return fmt.Errorf("module %q: declared table %q is a core table", t.Name, n)
		}
	}
	return nil
}

// ApplyModuleTrack runs every pending step of the track, once and in order.
// Each step and its module_migrations row share one transaction.
// A failed step rolls back and keeps the earlier steps.
//
// @created-by T011
// @spec FR-026b
func (s *Store) ApplyModuleTrack(ctx context.Context, t ModuleTrack) error {
	if s.mode == ReadOnly {
		return ErrReadOnly
	}
	if t.Name == "" {
		return errors.New("module track: name is empty")
	}
	if err := refuseCoreTables(t); err != nil {
		return err
	}
	for i, st := range t.Steps {
		if st.Version != i+1 {
			return fmt.Errorf("module %q: step %q has number %d, want %d", t.Name, st.Name, st.Version, i+1)
		}
	}
	current, err := moduleVersion(ctx, s.db, t.Name)
	if err != nil {
		return err
	}
	if current > len(t.Steps) {
		return fmt.Errorf("module %q: database is at step %d, newer than the %d known steps",
			t.Name, current, len(t.Steps))
	}
	if current == 0 {
		if current, err = s.adoptModule(ctx, t); err != nil {
			return err
		}
	}
	backedUp := false
	for _, st := range t.Steps[current:] {
		// Back up once, before the first pending step of an existing track.
		if !backedUp && current > 0 {
			core, err := s.Version(ctx)
			if err != nil {
				return fmt.Errorf("module %q: %w", t.Name, err)
			}
			if err := backupWithTag(ctx, s.db, core, t.Name, s.now(), s.logger); err != nil {
				return fmt.Errorf("module %q: %w", t.Name, err)
			}
			backedUp = true
		}
		if err := s.applyModuleStep(ctx, t, st); err != nil {
			return err
		}
	}
	return nil
}

// adoptModule handles a track with no applied step. A declared table that already exists needs
// Adopt. Adopt returns N and the rows for steps 1..N are written without running the steps.
// It returns the number of steps that count as applied.
//
// @created-by T011
func (s *Store) adoptModule(ctx context.Context, t ModuleTrack) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("module %q: adopt: begin: %w", t.Name, err)
	}
	n, err := s.adoptInTx(ctx, tx, t)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("module %q: adopt: commit: %w", t.Name, err)
	}
	return n, nil
}

// adoptInTx is the body of adoptModule.
//
// @created-by T011
func (s *Store) adoptInTx(ctx context.Context, tx *sql.Tx, t ModuleTrack) (int, error) {
	existing, err := existingTables(ctx, tx, t.Tables)
	if err != nil {
		return 0, fmt.Errorf("module %q: %w", t.Name, err)
	}
	if len(existing) == 0 {
		return 0, nil
	}
	if t.Adopt == nil {
		return 0, fmt.Errorf("module %q: table %q exists before step 1 and the track has no adoption",
			t.Name, existing[0])
	}
	n, err := t.Adopt(ctx, tx)
	if err != nil {
		return 0, fmt.Errorf("module %q: adopt: %w", t.Name, err)
	}
	if n < 1 {
		return 0, fmt.Errorf("module %q: table %q exists but adoption returned step %d", t.Name, existing[0], n)
	}
	if n > len(t.Steps) {
		return 0, fmt.Errorf("module %q: adoption returned step %d, the track has %d steps", t.Name, n, len(t.Steps))
	}
	now := formatTime(s.now())
	for _, st := range t.Steps[:n] {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO module_migrations(module, version, name, applied_at) VALUES (?, ?, ?, ?)`,
			t.Name, st.Version, st.Name, now); err != nil {
			return 0, fmt.Errorf("module %q: adopt step %s: %w", t.Name, st.Name, err)
		}
	}
	return n, nil
}

// existingTables returns the names from tables that exist as tables in the database.
//
// @created-by T011
func existingTables(ctx context.Context, q moduleQuerier, tables []string) ([]string, error) {
	list, err := json.Marshal(tables)
	if err != nil {
		return nil, fmt.Errorf("encode declared tables: %w", err)
	}
	rows, err := q.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name IN (SELECT value FROM json_each(?)) ORDER BY name`,
		string(list))
	if err != nil {
		return nil, fmt.Errorf("check declared tables: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("scan declared tables: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("check declared tables: %w", err)
	}
	return out, nil
}

// schemaObject is one sqlite_master row without the root page.
type schemaObject struct {
	tbl string
	sql string
}

// schemaSnapshot reads sqlite_master keyed by "type/name".
//
// @created-by T011
func schemaSnapshot(ctx context.Context, q moduleQuerier) (map[string]schemaObject, error) {
	rows, err := q.QueryContext(ctx, `SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_master`)
	if err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]schemaObject{}
	for rows.Next() {
		var typ, name string
		var o schemaObject
		if err := rows.Scan(&typ, &name, &o.tbl, &o.sql); err != nil {
			return nil, fmt.Errorf("scan schema: %w", err)
		}
		// SQLite keeps its own objects (sqlite_sequence for AUTOINCREMENT, sqlite_autoindex_*,
		// sqlite_stat*). A step changes them as a side effect; they are not module schema.
		if strings.HasPrefix(name, "sqlite_") {
			continue
		}
		out[typ+"/"+name] = o
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	return out, nil
}

// foreignChange returns the first schema object that the step added, changed or removed
// on a table outside owned. It returns "" when there is none.
//
// @created-by T011
func foreignChange(before, after map[string]schemaObject, owned map[string]bool) string {
	var first string
	note := func(key string, o schemaObject) {
		if !owned[o.tbl] && (first == "" || key < first) {
			first = key
		}
	}
	for key, a := range after {
		if b, ok := before[key]; !ok || b != a {
			note(key, a)
		}
	}
	for key, b := range before {
		if _, ok := after[key]; !ok {
			note(key, b)
		}
	}
	return first
}

// applyModuleStep runs one step, guards the schema and writes the module_migrations row.
//
// @created-by T011
func (s *Store) applyModuleStep(ctx context.Context, t ModuleTrack, st ModuleStep) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("module %q: step %s: begin: %w", t.Name, st.Name, err)
	}
	if err := s.runModuleStep(ctx, tx, t, st); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("module %q: step %s: commit: %w", t.Name, st.Name, err)
	}
	return nil
}

// runModuleStep is the body of applyModuleStep.
//
// @created-by T011
func (s *Store) runModuleStep(ctx context.Context, tx *sql.Tx, t ModuleTrack, st ModuleStep) error {
	before, err := schemaSnapshot(ctx, tx)
	if err != nil {
		return fmt.Errorf("module %q: step %s: %w", t.Name, st.Name, err)
	}
	if _, err := tx.ExecContext(ctx, st.SQL); err != nil {
		return fmt.Errorf("module %q: step %s: %w", t.Name, st.Name, err)
	}
	after, err := schemaSnapshot(ctx, tx)
	if err != nil {
		return fmt.Errorf("module %q: step %s: %w", t.Name, st.Name, err)
	}
	owned := make(map[string]bool, len(t.Tables))
	for _, n := range t.Tables {
		owned[n] = true
	}
	if key := foreignChange(before, after, owned); key != "" {
		return fmt.Errorf("module %q: step %s: changes schema object %s outside the declared tables",
			t.Name, st.Name, key)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO module_migrations(module, version, name, applied_at) VALUES (?, ?, ?, ?)`,
		t.Name, st.Version, st.Name, formatTime(s.now())); err != nil {
		return fmt.Errorf("module %q: step %s: record: %w", t.Name, st.Name, err)
	}
	return nil
}
