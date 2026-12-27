package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// tableNames lists the tables of the database, without internal sqlite_* tables.
//
// @created-by T012
func tableNames(ctx context.Context, t *testing.T, s *Store) []string {
	t.Helper()
	rows, err := s.db.QueryContext(ctx,
		"SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
	return names
}

// tableRowCounts returns the row count of every table, including FTS shadow tables.
// Internal sqlite_* tables are skipped.
//
// @created-by T012
func tableRowCounts(ctx context.Context, t *testing.T, s *Store) map[string]int {
	t.Helper()
	names := tableNames(ctx, t, s)
	counts := make(map[string]int, len(names))
	for _, n := range names {
		var c int
		q := fmt.Sprintf("SELECT COUNT(*) FROM %q", n)
		if err := s.db.QueryRowContext(ctx, q).Scan(&c); err != nil {
			t.Fatalf("count %s: %v", n, err)
		}
		counts[n] = c
	}
	if len(counts) == 0 {
		t.Fatal("no tables found")
	}
	return counts
}

// TestWriteProbeLeavesNoRows checks that a successful probe reports the three steps and
// leaves the row count of every table unchanged, so no card and no event row appears.
//
// @created-by T012
// @spec FR-60
func TestWriteProbeLeavesNoRows(t *testing.T) {
	ctx := t.Context()
	s, _ := openRuntimeStore(t)

	srcID, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "probe-seed"})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	itemID, err := s.CreateItem(ctx, validItem(srcID, "probe-seed"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if _, err := s.CreateCard(ctx, validCard(itemID)); err != nil {
		t.Fatalf("CreateCard: %v", err)
	}

	before := tableRowCounts(ctx, t, s)

	steps, err := s.WriteProbe(ctx)
	if err != nil {
		t.Fatalf("WriteProbe: %v", err)
	}
	want := []string{ProbeStepInsert, ProbeStepRead, ProbeStepRollback}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("steps = %v, want %v", steps, want)
	}

	after := tableRowCounts(ctx, t, s)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("row counts changed by the probe:\nbefore %v\nafter  %v", before, after)
	}
	for _, table := range []string{"cards", "events"} {
		if b, ok := before[table]; ok && after[table] != b {
			t.Errorf("table %s: %d rows before, %d after", table, b, after[table])
		}
	}
}

// TestWriteProbeReadOnlyDatabase checks that a probe on a read-only database fails at the
// insert step with a safe error text that does not name the database file.
//
// @created-by T012
// @spec FR-60
func TestWriteProbeReadOnlyDatabase(t *testing.T) {
	ctx := t.Context()
	rw, path := openRuntimeStore(t)
	if err := rw.Close(); err != nil {
		t.Fatalf("close ReadWrite: %v", err)
	}
	ro := openRuntimeReadOnly(t, path)

	before := tableRowCounts(ctx, t, ro)

	steps, err := ro.WriteProbe(ctx)
	if err == nil {
		t.Fatal("WriteProbe on a read-only database returned nil error")
	}
	if len(steps) != 0 {
		t.Errorf("steps = %v, want none", steps)
	}
	var pe *ProbeError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %T %v, want *ProbeError", err, err)
	}
	if pe.Step != ProbeStepInsert {
		t.Errorf("failed step = %q, want %q", pe.Step, ProbeStepInsert)
	}
	if pe.Msg == "" {
		t.Error("ProbeError.Msg is empty")
	}
	for _, leak := range []string{path, filepath.ToSlash(path), filepath.Base(path), filepath.Dir(path)} {
		if strings.Contains(err.Error(), leak) || strings.Contains(pe.Msg, leak) {
			t.Errorf("error text %q contains %q", err.Error(), leak)
		}
	}

	if after := tableRowCounts(ctx, t, ro); !reflect.DeepEqual(before, after) {
		t.Errorf("row counts changed by a failed probe:\nbefore %v\nafter  %v", before, after)
	}
}
