package logging_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shod/memortex/internal/logging"
)

// newWriter builds a rotating writer or fails the test.
func newWriter(t *testing.T, path string, maxBytes int64, maxFiles int) *logging.RotatingWriter {
	t.Helper()
	w, err := logging.NewRotatingWriter(path, maxBytes, maxFiles)
	if err != nil {
		t.Fatalf("NewRotatingWriter: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// write writes one chunk and checks the result.
func write(t *testing.T, w *logging.RotatingWriter, s string) {
	t.Helper()
	n, err := w.Write([]byte(s))
	if err != nil || n != len(s) {
		t.Fatalf("Write(%q) = %d, %v", s, n, err)
	}
}

// read returns the file content, or "<missing>" when the file does not exist.
func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "<missing>"
	}
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// @created-by T044
// @spec FR-024
func TestRotatingWriterRotatesAndShifts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memortex.log")
	w := newWriter(t, path, 10, 5)

	write(t, w, "aaaaaa\n") // 7 bytes, fits
	if got := read(t, path+".1"); got != "<missing>" {
		t.Fatalf(".1 exists too early: %q", got)
	}
	write(t, w, "bbbbbb\n") // would reach 14 > 10: rotate first
	if got := read(t, path+".1"); got != "aaaaaa\n" {
		t.Fatalf(".1 = %q, want first line", got)
	}
	if got := read(t, path); got != "bbbbbb\n" {
		t.Fatalf("current = %q, want second line", got)
	}
	write(t, w, "cccccc\n")
	if got := read(t, path+".2"); got != "aaaaaa\n" {
		t.Fatalf(".2 = %q, want first line (shifted)", got)
	}
	if got := read(t, path+".1"); got != "bbbbbb\n" {
		t.Fatalf(".1 = %q, want second line", got)
	}
	if got := read(t, path); got != "cccccc\n" {
		t.Fatalf("current = %q, want third line", got)
	}
}

// @created-by T044
// @spec FR-024
func TestRotatingWriterDeletesFilesAboveMax(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memortex.log")
	w := newWriter(t, path, 10, 2)

	for _, s := range []string{"aaaaaa\n", "bbbbbb\n", "cccccc\n", "dddddd\n", "eeeeee\n"} {
		write(t, w, s)
	}
	want := map[string]string{
		path:        "eeeeee\n",
		path + ".1": "dddddd\n",
		path + ".2": "cccccc\n",
		path + ".3": "<missing>",
	}
	for p, c := range want {
		if got := read(t, p); got != c {
			t.Errorf("%s = %q, want %q", filepath.Base(p), got, c)
		}
	}
}

// @created-by T044
// @spec FR-024
func TestRotatingWriterNeverSplitsAWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memortex.log")
	w := newWriter(t, path, 10, 5)

	big := strings.Repeat("x", 25) + "\n" // larger than maxBytes
	write(t, w, big)                      // current file is empty: written whole
	if got := read(t, path); got != big {
		t.Fatalf("current = %q, want the whole big write", got)
	}
	write(t, w, "y\n") // current file is over the limit: rotate first
	if got := read(t, path+".1"); got != big {
		t.Fatalf(".1 = %q, want the big write unsplit", got)
	}
	if got := read(t, path); got != "y\n" {
		t.Fatalf("current = %q, want %q", got, "y\n")
	}
}

// @created-by T044
// @spec FR-024
func TestRotatingWriterAppendsToExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memortex.log")
	if err := os.WriteFile(path, []byte("old---\n"), 0o600); err != nil { // 7 bytes
		t.Fatal(err)
	}
	w := newWriter(t, path, 10, 5)

	write(t, w, "ab\n") // 7 + 3 = 10, still fits
	if got := read(t, path); got != "old---\nab\n" {
		t.Fatalf("current = %q, want appended content", got)
	}
	write(t, w, "c\n") // existing size is counted: rotate
	if got := read(t, path+".1"); got != "old---\nab\n" {
		t.Fatalf(".1 = %q, want the old content", got)
	}
	if got := read(t, path); got != "c\n" {
		t.Fatalf("current = %q, want %q", got, "c\n")
	}
}

// @created-by T044
// @spec FR-024
// @spec SC-009
func TestRotatingWriterTotalSizeBound(t *testing.T) {
	const (
		maxBytes = 100
		maxFiles = 3
	)
	dir := t.TempDir()
	path := filepath.Join(dir, "memortex.log")
	w := newWriter(t, path, maxBytes, maxFiles)

	for i := 0; i < 500; i++ {
		write(t, w, fmt.Sprintf("line %04d %s\n", i, strings.Repeat("z", 20)))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		total += info.Size()
	}
	if len(entries) > maxFiles+1 {
		t.Errorf("%d files, want at most %d", len(entries), maxFiles+1)
	}
	if limit := int64((maxFiles + 1) * maxBytes); total > limit {
		t.Errorf("total size %d exceeds %d", total, limit)
	}
}

// @created-by T044
// @spec FR-024
func TestRotatingWriterConcurrentWritesLoseNoLine(t *testing.T) {
	const (
		goroutines = 8
		perWorker  = 500
	)
	dir := t.TempDir()
	path := filepath.Join(dir, "memortex.log")
	w := newWriter(t, path, 512, 1000)

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				line := fmt.Sprintf("id-%d-%d\n", g, i)
				if n, err := w.Write([]byte(line)); err != nil || n != len(line) {
					t.Errorf("Write(%q) = %d, %v", line, n, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	seen := map[string]int{}
	matches, err := filepath.Glob(path + "*")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) < 2 {
		t.Fatalf("only %d file(s): rotation did not happen", len(matches))
	}
	for _, m := range matches {
		content := read(t, m)
		if content != "" && !strings.HasSuffix(content, "\n") {
			t.Errorf("%s does not end with a newline: a line is broken", filepath.Base(m))
		}
		for _, line := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
			if line != "" {
				seen[line]++
			}
		}
	}
	for g := 0; g < goroutines; g++ {
		for i := 0; i < perWorker; i++ {
			id := fmt.Sprintf("id-%d-%d", g, i)
			if seen[id] != 1 {
				t.Errorf("%s appears %d times, want 1", id, seen[id])
			}
		}
	}
	if len(seen) != goroutines*perWorker {
		t.Errorf("%d distinct lines, want %d (broken or foreign lines)", len(seen), goroutines*perWorker)
	}
}

// @created-by T044
// @spec FR-024
func TestNewRotatingWriterFailsWhenFolderCannotBeWritten(t *testing.T) {
	// The parent of the log path is a regular file, so the folder cannot exist.
	parent := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(parent, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := logging.NewRotatingWriter(filepath.Join(parent, "memortex.log"), 100, 3)
	if err == nil {
		_ = w.Close()
		t.Fatal("NewRotatingWriter returned no error for an unwritable folder")
	}
}

// TestRotatingWriterWriteAfterClose checks that Write after Close returns
// os.ErrClosed and does not reopen the file.
//
// @spec FR-024
func TestRotatingWriterWriteAfterClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memortex.log")
	w := newWriter(t, path, 100, 2)
	write(t, w, "before\n")
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	n, err := w.Write([]byte("after\n"))
	if n != 0 || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Write after Close = %d, %v; want 0, os.ErrClosed", n, err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if got := read(t, path); got != "before\n" {
		t.Fatalf("file = %q, want only the record written before Close", got)
	}
	// No handle is left open: the file can be removed (Windows refuses to
	// remove a file that a handle holds).
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove after Close: %v", err)
	}
}
