package markdown

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// badBodyMarker is text inside the bad files. It must never reach a warning
// or a log line (NFR-06).
const badBodyMarker = "BODY-MARKER-must-not-leak"

// badEnv is an env with a collector that writes to a captured log.
//
// @created-by T044
type badEnv struct {
	*mdEnv

	root string
	log  *bytes.Buffer
	c    *Collector
}

// newBadEnv builds an env over a temporary root with a captured logger.
//
// @created-by T044
func newBadEnv(t *testing.T, cfg Config) *badEnv {
	t.Helper()

	e := &badEnv{mdEnv: newMDEnv(t), root: t.TempDir(), log: &bytes.Buffer{}}
	e.c = e.collectorAt(t, e.root, cfg)

	return e
}

// collectorAt builds a collector for root that logs into e.log.
//
// @created-by T044
func (e *badEnv) collectorAt(t *testing.T, root string, cfg Config) *Collector {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))

	return e.newCollector(t, root, cfg, func(o *Options) { o.Logger = logger })
}

// warning returns the message of the warning of this kind, or "" and false.
//
// @created-by T044
func (e *badEnv) warning(t *testing.T, kind string) (string, bool) {
	t.Helper()

	warns, err := e.store.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}

	for _, w := range warns {
		if w.SourceID == e.srcID && w.Kind == kind {
			return w.Message, true
		}
	}

	return "", false
}

// wantWarning fails when the warning of the kind is missing and returns its message.
//
// @created-by T044
func (e *badEnv) wantWarning(t *testing.T, kind string) string {
	t.Helper()

	msg, ok := e.warning(t, kind)
	if !ok {
		t.Errorf("warning %s is not raised", kind)
	}

	return msg
}

// noLeak fails when a warning or the log holds the body marker.
//
// @created-by T044
func (e *badEnv) noLeak(t *testing.T) {
	t.Helper()

	if strings.Contains(e.log.String(), badBodyMarker) {
		t.Errorf("log holds file text:\n%s", e.log.String())
	}

	warns, err := e.store.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}

	for _, w := range warns {
		if strings.Contains(w.Message, badBodyMarker) {
			t.Errorf("warning %s holds file text: %q", w.Kind, w.Message)
		}
	}
}

// wantItems fails unless the source has exactly the items with these urls.
//
// @created-by T044
func (e *badEnv) wantItems(t *testing.T, want ...string) {
	t.Helper()

	got := itemKeys(e.items(t))
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("items = %v, want %v", got, want)
	}
}

// TestBadInputNotTextFilesGiveNoItem checks FR-030: a file with a NUL byte or
// with invalid UTF-8 gives no item, counts in ParseErrors and raises
// md_not_text. The good file next to them is indexed.
//
// @created-by T044
// @spec FR-030
// @spec NFR-06
func TestBadInputNotTextFilesGiveNoItem(t *testing.T) {
	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "ok.md", "# Good\n\nplain text\n")
	writeFile(t, e.root, "bin.md", "head\x00\x01\x02 "+badBodyMarker+"\n")
	writeFile(t, e.root, "latin1.md", "calf\xe9 "+badBodyMarker+"\n")

	res := syncFull(t, e.c)

	e.wantItems(t, "ok.md")

	if res.ParseErrors != 2 {
		t.Errorf("ParseErrors = %d, want 2 (bin.md and latin1.md)", res.ParseErrors)
	}

	if msg := e.wantWarning(t, "md_not_text"); msg == "" {
		t.Error("md_not_text warning has an empty message")
	}

	out := e.log.String()
	for _, name := range []string{"bin.md", "latin1.md"} {
		if !strings.Contains(out, name) {
			t.Errorf("log lacks the path %s:\n%s", name, out)
		}
	}

	e.noLeak(t)
}

// TestBadInputTooLargeFileIsSkipped checks FR-031: a file above max_file_bytes
// adds 1 to SegmentsSkipped, raises md_too_large and gives no item.
//
// @created-by T044
// @spec FR-031
// @spec NFR-06
func TestBadInputTooLargeFileIsSkipped(t *testing.T) {
	e := newBadEnv(t, Config{MaxFileBytes: 200})

	writeFile(t, e.root, "ok.md", "# Small\n\nfits the limit\n")
	writeFile(t, e.root, "big.md", "# Big\n\n"+badBodyMarker+" "+strings.Repeat("x", 400)+"\n")

	res := syncFull(t, e.c)

	e.wantItems(t, "ok.md")

	if res.SegmentsSkipped != 1 {
		t.Errorf("SegmentsSkipped = %d, want 1", res.SegmentsSkipped)
	}

	if res.ParseErrors != 0 {
		t.Errorf("ParseErrors = %d, want 0 for a too large file", res.ParseErrors)
	}

	e.wantWarning(t, "md_too_large")

	if !strings.Contains(e.log.String(), "big.md") {
		t.Errorf("log lacks the path big.md:\n%s", e.log.String())
	}

	e.noLeak(t)
}

// TestBadInputReadErrorKeepsOldStatAndRetries checks FR-032: a read error
// raises md_read_failed, keeps the stored size and mtime of the file, and the
// next pass reads the file again. The other files are indexed.
//
// @created-by T044
// @spec FR-032
// @spec NFR-06
func TestBadInputReadErrorKeepsOldStatAndRetries(t *testing.T) {
	e := newBadEnv(t, Config{})

	writeFile(t, e.root, "ok.md", "# Good\n")
	writeFile(t, e.root, "flaky.md", "# Flaky\n\nfirst text\n")

	syncFull(t, e.c)
	e.wantItems(t, "flaky.md", "ok.md")

	before := badStoredFile(t, e.mdEnv, "flaky.md")

	// Change the file, then make the opener fail for it.
	writeFile(t, e.root, "flaky.md", "# Flaky\n\nsecond text, longer than before "+badBodyMarker+"\n")

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(e.root, "flaky.md"), later, later); err != nil {
		t.Fatal(err)
	}

	writeFile(t, e.root, "new.md", "# New\n")

	reads, failing := 0, true
	old := readFile

	readFile = func(name string) ([]byte, error) {
		if filepath.Base(name) == "flaky.md" {
			reads++

			if failing {
				return nil, errors.New("simulated sharing violation")
			}
		}

		return old(name)
	}

	t.Cleanup(func() { readFile = old })

	res := syncFull(t, e.c)

	e.wantItems(t, "flaky.md", "new.md", "ok.md")

	if res.ParseErrors != 1 {
		t.Errorf("ParseErrors = %d, want 1 (flaky.md)", res.ParseErrors)
	}

	if msg := e.wantWarning(t, "md_read_failed"); !strings.Contains(msg, "flaky.md") {
		t.Errorf("md_read_failed message = %q, want the path flaky.md", msg)
	}

	after := badStoredFile(t, e.mdEnv, "flaky.md")
	if after.SizeBytes != before.SizeBytes || !badSameTime(after.MTime, before.MTime) {
		t.Errorf("stored size/mtime after the failed read = %d/%v, want the old %d/%v",
			after.SizeBytes, after.MTime, before.SizeBytes, before.MTime)
	}

	// The next pass reads the file again, and the warning goes away.
	failing = false
	readsBefore := reads

	syncFull(t, e.c)

	if reads <= readsBefore {
		t.Errorf("flaky.md was not read again on the next pass (reads %d -> %d)", readsBefore, reads)
	}

	if got := badStoredFile(t, e.mdEnv, "flaky.md"); got.SizeBytes == before.SizeBytes {
		t.Errorf("stored size after the retry = %d, want the new size", got.SizeBytes)
	}

	if msg, ok := e.warning(t, "md_read_failed"); ok {
		t.Errorf("md_read_failed is still raised after a good pass: %q", msg)
	}

	e.noLeak(t)
}

// badStoredFile returns the stored file row of a path of the env source.
//
// @created-by T044
func badStoredFile(t *testing.T, e *mdEnv, rel string) store.SourceFile {
	t.Helper()

	files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}

	for _, f := range files {
		if f.Path == rel {
			return f
		}
	}

	t.Fatalf("no stored file %q", rel)

	return store.SourceFile{}
}

// badSameTime compares two optional mtimes.
//
// @created-by T044
func badSameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}

	return a.Equal(*b)
}

// TestBadInputMissingRootRaisesWarningWithoutError checks FR-033: a missing
// root raises root_missing and Sync returns no error. When the root comes
// back, the warning goes away and the files are indexed.
//
// @created-by T044
// @spec FR-033
func TestBadInputMissingRootRaisesWarningWithoutError(t *testing.T) {
	e := newBadEnv(t, Config{})

	root := filepath.Join(t.TempDir(), "not-there")
	c := e.collectorAt(t, root, Config{})

	res, err := c.Sync(t.Context(), SyncFull)
	if err != nil {
		t.Errorf("Sync of a missing root returned the error %v, want nil", err)
	}

	if res.ItemsSeen != 0 || res.ParseErrors != 0 {
		t.Errorf("result for a missing root = %+v, want no files and no errors", res)
	}

	e.wantWarning(t, "root_missing")

	writeFile(t, root, "a.md", "# Back\n")

	syncFull(t, c)
	e.wantItems(t, "a.md")

	if msg, ok := e.warning(t, "root_missing"); ok {
		t.Errorf("root_missing is still raised after the root came back: %q", msg)
	}
}

// TestBadInputPathConflictKeepsBothFiles checks FR-030 for two names that mask
// to the same text: both files get an item under distinct suffixed masked paths,
// no md_read_failed warning is raised, and no raw token reaches the log, the
// warnings or the stored paths.
//
// @created-by T044
// @modified-by T001
// @spec FR-030
// @spec NFR-06
func TestBadInputPathConflictKeepsBothFiles(t *testing.T) {
	const (
		first  = "AKIAIOSFODNN7EXAMPLE-note.md"
		second = "AKIAIOSFODNN7EXAMPLF-note.md"
	)

	red := redact.Secrets()
	masked := red.Redact(first).Text

	if masked == first || red.Redact(second).Text != masked {
		t.Fatalf("the names must mask to one text, got %q and %q", masked, red.Redact(second).Text)
	}

	e := newBadEnv(t, Config{})
	logger := slog.New(slog.NewTextHandler(e.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.c = e.newCollector(t, e.root, Config{}, func(o *Options) {
		o.Logger = logger
		o.PathRedactor = red
	})

	writeFile(t, e.root, "ok.md", "# Good\n")
	writeFile(t, e.root, first, "# First\n\none\n")
	writeFile(t, e.root, second, "# Second\n\ntwo "+badBodyMarker+"\n")

	res := syncFull(t, e.c)

	want := []string{suffixedMasked(first, masked), suffixedMasked(second, masked), "ok.md"}
	slices.Sort(want)
	e.wantItems(t, want...)

	if res.ParseErrors != 0 {
		t.Errorf("result %+v shows a failed file, want none", res)
	}

	if msg, ok := e.warning(t, "md_read_failed"); ok {
		t.Errorf("md_read_failed is raised: %q", msg)
	}

	out := e.log.String()

	warns, err := e.store.ListWarnings(t.Context())
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}

	for _, raw := range []string{"AKIAIOSFODNN7EXAMPLE", "AKIAIOSFODNN7EXAMPLF"} {
		if strings.Contains(out, raw) {
			t.Errorf("log holds the raw token %s:\n%s", raw, out)
		}

		for _, w := range warns {
			if strings.Contains(w.Message, raw) {
				t.Errorf("warning %s holds the raw token %s: %q", w.Kind, raw, w.Message)
			}
		}

		for _, key := range itemKeys(e.items(t)) {
			if strings.Contains(key, raw) {
				t.Errorf("stored path %q holds the raw token %s", key, raw)
			}
		}
	}

	e.noLeak(t)
}
