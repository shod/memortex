package exthost

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/store"
)

// readTestDaemon opens a real store file and returns the ext.Daemon of a module with one table.
func readTestDaemon(t *testing.T) ext.Daemon {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h, err := build([]ext.Module{mod("rmod", nil)}, noTables, CoreNames{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	d, ok := h.Daemon("rmod", DaemonDeps{Store: st})
	if !ok {
		t.Fatal("no daemon")
	}
	return d
}

// @created-by T016
// @spec FR-026b
func TestReadCardsScopeInsideWriteDoNotWait(t *testing.T) {
	d := readTestDaemon(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	err := d.Write(ctx, func(tx ext.Tx) error {
		var n int
		if err := d.Read(ctx, func(q ext.Queryer) error {
			return q.QueryRowContext(ctx, `SELECT COUNT(*) FROM cards`).Scan(&n)
		}); err != nil {
			return err
		}
		if _, err := d.Cards().Page(ctx, ext.CardPageQuery{Limit: 10}); err != nil {
			return err
		}
		if _, err := d.Scope().OfCards(ctx, []int64{1}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reads inside Write: %v", err)
	}
}

// @created-by T016
// @spec FR-026b
func TestReadCannotWrite(t *testing.T) {
	d := readTestDaemon(t)
	ctx := t.Context()
	err := d.Read(ctx, func(q ext.Queryer) error {
		rows, err := q.QueryContext(ctx, `INSERT INTO settings(key, value) VALUES ('k', 'v') RETURNING key`)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
		}
		return rows.Err()
	})
	if err == nil {
		t.Fatal("a write statement through Read did not fail")
	}
	var n int
	if err := d.Write(ctx, func(tx ext.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE key = 'k'`).Scan(&n)
	}); err != nil || n != 0 {
		t.Errorf("rows = %d, %v; want 0", n, err)
	}
}
