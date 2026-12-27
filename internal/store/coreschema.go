package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sync"
)

// coreSchema is the set of names that the core owns, read once from a migrated in-memory database.
var coreSchema struct {
	once   sync.Once
	tables []string
	err    error
}

// coreTablesQuery lists the tables of the core schema, without SQLite internal tables.
const coreTablesQuery = `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`

// CoreTables returns the names of the tables of the core schema in sorted order, including the
// shadow tables of the full-text index. It reads them from the embedded migrations, so the list
// cannot drift from the schema. The caller gets a new slice.
//
// @created-by T011
// @spec FR-018
func CoreTables() ([]string, error) {
	coreSchema.once.Do(func() {
		coreSchema.tables, coreSchema.err = readCoreTables(context.Background())
	})
	if coreSchema.err != nil {
		return nil, coreSchema.err
	}
	return slices.Clone(coreSchema.tables), nil
}

// readCoreTables applies the embedded migrations to an empty in-memory database and lists its tables.
func readCoreTables(ctx context.Context) ([]string, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("store: core schema: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db, migrationsFS, "migrations"); err != nil {
		return nil, fmt.Errorf("store: core schema: %w", err)
	}
	rows, err := db.QueryContext(ctx, coreTablesQuery)
	if err != nil {
		return nil, fmt.Errorf("store: core schema: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: core schema: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: core schema: %w", err)
	}
	return out, nil
}

// coreTableSet returns CoreTables as a set.
func coreTableSet() (map[string]bool, error) {
	tables, err := CoreTables()
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(tables))
	for _, n := range tables {
		set[n] = true
	}
	return set, nil
}

// CoreSourceKinds returns every name that a module must not use as a derived source kind: the
// core source kinds and the core item kinds, sorted. The caller gets a new slice.
//
// @created-by T012
// @spec FR-018
func CoreSourceKinds() []string {
	set := make(map[string]bool, len(sourceKinds)+len(itemKinds))
	for k := range sourceKinds {
		set[k] = true
	}
	for k := range itemKinds {
		set[k] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// CoreCardTypes returns the core card types in sorted order. The caller gets a new slice.
//
// @created-by T012
// @spec FR-018
func CoreCardTypes() []string {
	out := make([]string, 0, len(cardTypes))
	for k := range cardTypes {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
