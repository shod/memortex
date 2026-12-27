package logging

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRotatingWriterBacksOffAfterFailedRotation checks the back-off rule: after
// a failed rotation, Write does not try again until another maxBytes/4 bytes
// are written, and no record is lost. The test replaces the package-level
// rename, so it must not run in parallel.
//
// @spec FR-024
func TestRotatingWriterBacksOffAfterFailedRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memortex.log")
	// maxFiles 1: one rotation attempt calls rename exactly once.
	w, err := NewRotatingWriter(path, 100, 1)
	if err != nil {
		t.Fatalf("NewRotatingWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })

	calls := 0
	failing := func(string, string) error {
		calls++
		return errors.New("file is locked")
	}
	t.Cleanup(func() { rename = os.Rename })

	record := func(i int) string { return fmt.Sprintf("%09d\n", i) } // 10 bytes
	// writeRec writes record i and reports whether Write returned an error.
	writeRec := func(i int) bool {
		t.Helper()
		n, err := w.Write([]byte(record(i)))
		if n != 10 {
			t.Fatalf("record %d: wrote %d bytes, want 10 (err %v)", i, n, err)
		}
		return err != nil
	}

	// Records 1..10 fill the file to exactly 100 bytes: no rotation.
	for i := 1; i <= 10; i++ {
		if writeRec(i) {
			t.Fatalf("record %d: unexpected error", i)
		}
	}

	rename = failing
	// Record 11 needs a rotation; it fails (size 110, back-off until 135).
	if !writeRec(11) || calls != 1 {
		t.Fatalf("record 11: want a rotation error after 1 rename call, calls = %d", calls)
	}
	// Records 12..14 start at sizes 110, 120, 130 (< 135): no new attempt.
	for i := 12; i <= 14; i++ {
		if writeRec(i) {
			t.Fatalf("record %d: unexpected error during back-off", i)
		}
	}
	if calls != 1 {
		t.Fatalf("rename calls during back-off = %d, want 1", calls)
	}
	// Record 15 starts at size 140 (>= 135): a new attempt, which fails again.
	if !writeRec(15) || calls != 2 {
		t.Fatalf("record 15: want a second failed attempt, calls = %d", calls)
	}

	rename = os.Rename
	// Size 150, back-off until 175. Records 16..18 start at 150, 160, 170.
	for i := 16; i <= 18; i++ {
		if writeRec(i) {
			t.Fatalf("record %d: unexpected error during back-off", i)
		}
	}
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf(".1 exists before the back-off ends (err %v)", err)
	}
	// Record 19 starts at size 180 (>= 175): the rotation now succeeds.
	if writeRec(19) {
		t.Fatal("record 19: unexpected error, rename works again")
	}

	rotated, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("read .1: %v", err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read current: %v", err)
	}
	if string(current) != record(19) {
		t.Errorf("current = %q, want only record 19", current)
	}
	var want strings.Builder
	for i := 1; i <= 18; i++ {
		want.WriteString(record(i))
	}
	if string(rotated) != want.String() {
		t.Errorf(".1 = %q, want records 1..18 in order (no record lost)", rotated)
	}
}
