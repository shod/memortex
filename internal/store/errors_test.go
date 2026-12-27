package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// busyError returns the error of a second writer while a first one holds the write lock.
//
// @created-by T005
func busyError(t *testing.T) error {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dsn := filepath.Join(dir, "busy.sqlite") + "?_pragma=busy_timeout(0)"

	conn := func() *sql.Conn {
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		c, err := db.Conn(t.Context())
		if err != nil {
			t.Fatalf("conn: %v", err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	holder, other := conn(), conn()
	if _, err := holder.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatalf("hold the write lock: %v", err)
	}
	_, err = other.ExecContext(t.Context(), "BEGIN IMMEDIATE")
	if err == nil {
		t.Fatal("second writer got the write lock, want a busy error")
	}
	return err
}

// TestIsBusy checks IsBusy against a real SQLite busy error and against other errors.
//
// @created-by T005
func TestIsBusy(t *testing.T) {
	busy := busyError(t)

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "busy", err: busy, want: true},
		{name: "wrapped busy", err: fmt.Errorf("x: %w", busy), want: true},
		{name: "nil", err: nil, want: false},
		{name: "canceled", err: context.Canceled, want: false},
		{name: "plain", err: errors.New("database is locked"), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsBusy(tt.err); got != tt.want {
				t.Fatalf("IsBusy(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
