package brainsync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

const scanTestSelfID = "01JCY0A1B2C3D4E5F6G7H8J9K0"

// scanTestThirdID is a valid instance id that is neither the own nor the foreign one.
const scanTestThirdID = "01JCZ9Z9Z9Z9Z9Z9Z9Z9Z9Z9Z9"

// scanTestMTime is the fixed change time of generated files.
var scanTestMTime = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)

func scanTestSelf() Instance {
	return Instance{ID: scanTestSelfID, Name: "cloudpc"}
}

func scanTestForeign() Instance {
	return Instance{ID: noteTestOrigin, Name: "home-pc"}
}

// scanTestUID returns a valid ULID for card number n.
func scanTestUID(n int) string {
	return fmt.Sprintf("01JCX5A%019d", n)
}

// writeScanHeader creates the instance folder with a valid instance.json.
func writeScanHeader(t *testing.T, root string, inst Instance) string {
	t.Helper()
	dir := filepath.Join(root, FolderName(inst))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	header := fmt.Sprintf(`{"format":1,"instance_id":%q,"name":%q,"written_at":"2026-11-13T10:00:00.000Z"}`,
		inst.ID, inst.Name)
	writeScanFile(t, filepath.Join(dir, "instance.json"), []byte(header))
	return dir
}

// writeScanFile writes a file with the fixed change time.
func writeScanFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	if err := os.Chtimes(path, scanTestMTime, scanTestMTime); err != nil {
		t.Fatalf("chtimes %s: %v", path, err)
	}
}

// scanTestNote returns a valid card note of an instance. A different title
// gives a different body, so a different hash.
func scanTestNote(uid, origin, title string) []byte {
	fields := noteTestFields()
	fields = withField(fields, "uid", strconv.Quote(uid))
	fields = withField(fields, "origin", strconv.Quote(origin))
	fields = withField(fields, "title", strconv.Quote(title))
	fields = append(fields,
		noteField{"project", `"scribe"`},
		noteField{"project_name", `"Scribe App"`},
	)
	return buildNote(fields, "\n# "+title+"\n\nBody text.\n")
}

// scanTestCardPath returns the path of the note of card n in a folder.
func scanTestCardPath(dir string, n int) string {
	return filepath.Join(dir, "cards", "scribe", scanTestUID(n)+".md")
}

// scanTestCardRel returns the slash path of the note of card n.
func scanTestCardRel(n int) string {
	return "cards/scribe/" + scanTestUID(n) + ".md"
}

// scanTestStates turns the file rows of a scan result into the states map.
func scanTestStates(res ScanResult) map[string]map[string]store.SyncFile {
	states := map[string]map[string]store.SyncFile{}
	for _, b := range res.Batches {
		m := map[string]store.SyncFile{}
		for _, f := range b.Files {
			m[f.RelPath] = f
		}
		states[b.Instance.ID] = m
	}
	return states
}

func scanTestBatch(t *testing.T, res ScanResult, id string) store.ImportBatch {
	t.Helper()
	for _, b := range res.Batches {
		if b.Instance.ID == id {
			return b
		}
	}
	t.Fatalf("no batch for instance %s in %+v", id, res.Batches)
	return store.ImportBatch{}
}

func scanTestWarnings(res ScanResult, kind string) []Warning {
	var out []Warning
	for _, w := range res.Warnings {
		if w.Kind == kind {
			out = append(out, w)
		}
	}
	return out
}

func mustScan(t *testing.T, root string, states map[string]map[string]store.SyncFile) ScanResult {
	t.Helper()
	res, err := Scan(context.Background(), root, scanTestSelf(), states)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return res
}

func TestScanFindsForeignFolderAndSkipsOwn(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	for n := 1; n <= 2; n++ {
		writeScanFile(t, scanTestCardPath(dir, n), scanTestNote(scanTestUID(n), foreign.ID, "Card "+strconv.Itoa(n)))
	}
	// The own folder holds a note too; Scan must not read it.
	own := writeScanHeader(t, root, scanTestSelf())
	writeScanFile(t, scanTestCardPath(own, 9), scanTestNote(scanTestUID(9), scanTestSelfID, "Own"))
	// A folder without "--<id>" in the name is not an instance folder.
	writeScanFile(t, filepath.Join(root, "notes", "readme.txt"), []byte("hello"))

	res := mustScan(t, root, nil)

	if len(res.Batches) != 1 {
		t.Fatalf("batches = %d, want 1: %+v", len(res.Batches), res.Batches)
	}
	b := res.Batches[0]
	if b.Instance.ID != foreign.ID || b.Instance.Name != "home-pc" || b.Instance.Folder != FolderName(foreign) {
		t.Errorf("batch instance = %+v", b.Instance)
	}
	if len(b.Cards) != 2 || len(b.Files) != 2 {
		t.Fatalf("cards = %d files = %d, want 2 and 2", len(b.Cards), len(b.Files))
	}
	byUID := map[string]store.ImportCard{}
	for _, c := range b.Cards {
		byUID[c.UID] = c
	}
	c, ok := byUID[scanTestUID(1)]
	if !ok {
		t.Fatalf("card %s missing: %+v", scanTestUID(1), b.Cards)
	}
	if c.Title != "Card 1" || c.RelPath != scanTestCardRel(1) || c.Hash == "" {
		t.Errorf("card = %+v", c)
	}
	if c.Project == nil || c.Project.Slug != "scribe" || c.Project.Name != "Scribe App" {
		t.Errorf("project = %+v", c.Project)
	}
	f := b.Files[0]
	if f.InstanceID != foreign.ID || f.Size == 0 || !f.MTime.Equal(scanTestMTime) || f.Hash == "" || f.UID == "" {
		t.Errorf("file row = %+v", f)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", res.Warnings)
	}
	if res.Read != 2 || res.Unchanged != 0 {
		t.Errorf("Read = %d Unchanged = %d, want 2 and 0", res.Read, res.Unchanged)
	}
}

func TestScanBadHeaderSkipsFolder(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Card 1"))
	// The header names a third instance, not the folder name and not the own one.
	writeScanFile(t, filepath.Join(dir, "instance.json"),
		[]byte(`{"format":1,"instance_id":"`+scanTestThirdID+`","name":"x","written_at":"2026-11-13T10:00:00.000Z"}`))

	res := mustScan(t, root, nil)

	if len(res.Batches) != 0 {
		t.Errorf("batches = %+v, want none", res.Batches)
	}
	ws := scanTestWarnings(res, WarnBadHeader)
	if len(ws) != 1 || ws[0].Folder != FolderName(foreign) || ws[0].RelPath != "" {
		t.Errorf("bad_header warnings = %+v", ws)
	}
}

func TestScanUnchangedFileIsNotRead(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	path := scanTestCardPath(dir, 1)
	note := scanTestNote(scanTestUID(1), foreign.ID, "Card 1")
	writeScanFile(t, path, note)

	first := mustScan(t, root, nil)
	states := scanTestStates(first)

	// Same size and change time, but unreadable content: a read would warn.
	garbage := make([]byte, len(note))
	for i := range garbage {
		garbage[i] = 'x'
	}
	writeScanFile(t, path, garbage)

	second := mustScan(t, root, states)

	if second.Read != 0 || second.Unchanged != 1 {
		t.Errorf("Read = %d Unchanged = %d, want 0 and 1", second.Read, second.Unchanged)
	}
	if len(second.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", second.Warnings)
	}
	for _, b := range second.Batches {
		if len(b.Cards) != 0 {
			t.Errorf("cards = %+v, want none", b.Cards)
		}
	}
}

func TestScanChangedTimeSameHashUpdatesStateOnly(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	path := scanTestCardPath(dir, 1)
	writeScanFile(t, path, scanTestNote(scanTestUID(1), foreign.ID, "Card 1"))

	first := mustScan(t, root, nil)
	states := scanTestStates(first)
	oldHash := first.Batches[0].Files[0].Hash

	// OneDrive touches the file: a new change time, the same content.
	later := scanTestMTime.Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	second := mustScan(t, root, states)

	if second.Read != 1 || second.Unchanged != 1 {
		t.Errorf("Read = %d Unchanged = %d, want 1 and 1", second.Read, second.Unchanged)
	}
	b := scanTestBatch(t, second, foreign.ID)
	if len(b.Cards) != 0 {
		t.Errorf("cards = %+v, want none (same hash)", b.Cards)
	}
	if len(b.Files) != 1 || !b.Files[0].MTime.Equal(later) || b.Files[0].Hash != oldHash {
		t.Errorf("files = %+v, want one row with the new change time and the same hash", b.Files)
	}
}

func TestScanChangedContentIsReturned(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	path := scanTestCardPath(dir, 1)
	writeScanFile(t, path, scanTestNote(scanTestUID(1), foreign.ID, "Card 1"))

	states := scanTestStates(mustScan(t, root, nil))

	writeScanFile(t, path, scanTestNote(scanTestUID(1), foreign.ID, "Card 1 changed and longer"))
	later := scanTestMTime.Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	second := mustScan(t, root, states)

	b := scanTestBatch(t, second, foreign.ID)
	if len(b.Cards) != 1 || b.Cards[0].Title != "Card 1 changed and longer" {
		t.Errorf("cards = %+v", b.Cards)
	}
	if second.Read != 1 || second.Unchanged != 0 {
		t.Errorf("Read = %d Unchanged = %d, want 1 and 0", second.Read, second.Unchanged)
	}
}

func TestScanPartialFileWarnsAndHasNoStateRow(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Good"))
	// A cut file: the body does not match body_sha256.
	cut := scanTestNote(scanTestUID(2), foreign.ID, "Cut")
	writeScanFile(t, scanTestCardPath(dir, 2), cut[:len(cut)-8])

	res := mustScan(t, root, nil)

	ws := scanTestWarnings(res, WarnPartial)
	if len(ws) != 1 || ws[0].RelPath != scanTestCardRel(2) || ws[0].Folder != FolderName(foreign) {
		t.Fatalf("partial warnings = %+v", ws)
	}
	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 1 || b.Cards[0].UID != scanTestUID(1) {
		t.Errorf("cards = %+v, want only the good card", b.Cards)
	}
	for _, f := range b.Files {
		if f.RelPath == scanTestCardRel(2) {
			t.Errorf("state row for the partial file: %+v (it must be retried)", f)
		}
	}
}

func TestScanIgnoresTemporaryNamesWithoutWarning(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Good"))
	// Bad content, so that a read would give a warning.
	bad := []byte("not a note")
	for _, name := range []string{"~card.md", "~$card.md", ".~lock.md", ".hidden.md", "card.md.tmp", "x.tmp"} {
		writeScanFile(t, filepath.Join(dir, "cards", "scribe", name), bad)
	}

	res := mustScan(t, root, nil)

	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", res.Warnings)
	}
	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 1 || len(b.Files) != 1 {
		t.Errorf("cards = %d files = %d, want 1 and 1", len(b.Cards), len(b.Files))
	}
	if res.Read != 1 {
		t.Errorf("Read = %d, want 1", res.Read)
	}
}

func TestScanPlaceholderWarnsAndIsNeverOpened(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Good"))
	placeholder := scanTestCardPath(dir, 2)
	writeScanFile(t, placeholder, scanTestNote(scanTestUID(2), foreign.ID, "Offline"))

	var checked []string
	old := isPlaceholder
	isPlaceholder = func(path string) (bool, error) {
		checked = append(checked, filepath.Base(path))
		return path == placeholder, nil
	}
	t.Cleanup(func() { isPlaceholder = old })

	res := mustScan(t, root, nil)

	ws := scanTestWarnings(res, WarnPlaceholder)
	if len(ws) != 1 || ws[0].RelPath != scanTestCardRel(2) {
		t.Fatalf("placeholder warnings = %+v", ws)
	}
	if len(res.Warnings) != 1 {
		t.Errorf("warnings = %+v, want only the placeholder warning", res.Warnings)
	}
	// Read counts opened files: the placeholder must not be one.
	if res.Read != 1 {
		t.Errorf("Read = %d, want 1 (the placeholder is never opened)", res.Read)
	}
	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 1 || b.Cards[0].UID != scanTestUID(1) {
		t.Errorf("cards = %+v, want only the good card", b.Cards)
	}
	for _, f := range b.Files {
		if f.RelPath == scanTestCardRel(2) {
			t.Errorf("state row for the placeholder: %+v", f)
		}
	}
	if len(checked) < 2 {
		t.Errorf("placeholder check ran for %v, want both notes", checked)
	}
}

// @created-by T033
// @spec FR-015
func TestScanTooLargeNoteWarnsAndHasNoStateRow(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Good"))
	huge := make([]byte, maxNoteSize+1)
	writeScanFile(t, scanTestCardPath(dir, 2), huge)

	res := mustScan(t, root, nil)

	ws := scanTestWarnings(res, WarnTooLarge)
	if len(ws) != 1 || ws[0].RelPath != scanTestCardRel(2) {
		t.Fatalf("too_large warnings = %+v", ws)
	}
	if res.Read != 1 {
		t.Errorf("Read = %d, want 1 (the large file is never read)", res.Read)
	}
	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 1 || len(b.Files) != 1 {
		t.Errorf("cards = %d files = %d, want 1 and 1", len(b.Cards), len(b.Files))
	}
}

// @created-by T033
// @spec FR-015
func TestScanTooLargeHeaderIsBadHeader(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Good"))
	pad := make([]byte, maxHeaderSize)
	for i := range pad {
		pad[i] = ' '
	}
	header := `{"format":1,"instance_id":"` + foreign.ID + `","name":"x"}` + string(pad)
	writeScanFile(t, filepath.Join(dir, "instance.json"), []byte(header))

	res := mustScan(t, root, nil)

	if len(res.Batches) != 0 {
		t.Errorf("batches = %+v, want none", res.Batches)
	}
	if ws := scanTestWarnings(res, WarnBadHeader); len(ws) != 1 {
		t.Errorf("bad_header warnings = %+v, want 1", ws)
	}
}

// @created-by T033
// @spec FR-013
func TestScanRedactsHeaderName(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	secret := noteTestSecret()
	foreign.Name = "pc " + secret + " end"
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Good"))

	res := mustScan(t, root, nil)

	b := scanTestBatch(t, res, foreign.ID)
	if strings.Contains(b.Instance.Name, secret) || !strings.Contains(b.Instance.Name, "[REDACTED:") {
		t.Errorf("instance name = %q, want the secret masked", b.Instance.Name)
	}
}

// A change of the frontmatter only (the body stays the same) must give a new
// hash and a card in the batch.
//
// @created-by T033
// @spec FR-011
func TestScanFrontmatterOnlyChangeIsReturned(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	path := scanTestCardPath(dir, 1)
	writeScanFile(t, path, scanTestNote(scanTestUID(1), foreign.ID, "Card 1"))
	first := mustScan(t, root, nil)
	states := scanTestStates(first)

	fields := noteTestFields()
	fields = withField(fields, "uid", strconv.Quote(scanTestUID(1)))
	fields = withField(fields, "origin", strconv.Quote(foreign.ID))
	fields = withField(fields, "title", strconv.Quote("Card 1"))
	fields = withField(fields, "importance", "4")
	fields = append(fields, noteField{"project", `"scribe"`}, noteField{"project_name", `"Scribe App"`})
	writeScanFile(t, path, buildNote(fields, "\n# Card 1\n\nBody text.\n"))
	later := scanTestMTime.Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	second := mustScan(t, root, states)

	b := scanTestBatch(t, second, foreign.ID)
	if len(b.Cards) != 1 || b.Cards[0].Importance != 4 {
		t.Errorf("cards = %+v, want one card with importance 4", b.Cards)
	}
	if b.Files[0].Hash == first.Batches[0].Files[0].Hash {
		t.Error("file hash did not change with the frontmatter")
	}
}

// writeScanTombstone writes tombstones/<uid>.json in an instance folder.
func writeScanTombstone(t *testing.T, dir, origin, uid string, deletedAt time.Time) {
	t.Helper()
	data := fmt.Sprintf(`{"format":1,"origin":%q,"uid":%q,"deleted_at":%q}`,
		origin, uid, deletedAt.UTC().Format("2006-01-02T15:04:05.000Z"))
	writeScanFile(t, filepath.Join(dir, "tombstones", uid+".json"), []byte(data))
}

// TestScanTombstoneWinsOverNote checks that a tombstone in the same folder
// wins over a note with the same pair: the note is not returned as a card and
// the tombstone is returned (research R8, FR-018).
//
// @created-by T036
// @spec FR-018
func TestScanTombstoneWinsOverNote(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	for n := 1; n <= 2; n++ {
		writeScanFile(t, scanTestCardPath(dir, n), scanTestNote(scanTestUID(n), foreign.ID, "Card "+strconv.Itoa(n)))
	}
	deletedAt := time.Date(2026, 11, 12, 10, 5, 0, 0, time.UTC)
	writeScanTombstone(t, dir, foreign.ID, scanTestUID(1), deletedAt)

	res := mustScan(t, root, nil)

	b := scanTestBatch(t, res, foreign.ID)
	for _, c := range b.Cards {
		if c.UID == scanTestUID(1) {
			t.Errorf("the tombstoned note is returned as a card: %+v", c)
		}
	}
	if len(b.Cards) != 1 || b.Cards[0].UID != scanTestUID(2) {
		t.Errorf("cards = %+v, want only card 2", b.Cards)
	}
	if len(b.Tombstones) != 1 {
		t.Fatalf("tombstones = %+v, want 1", b.Tombstones)
	}
	if got := b.Tombstones[0]; got.Origin != foreign.ID || got.UID != scanTestUID(1) || !got.DeletedAt.Equal(deletedAt) {
		t.Errorf("tombstone = %+v, want origin %s, uid %s, deleted_at %s", got, foreign.ID, scanTestUID(1), deletedAt)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", res.Warnings)
	}
}

// TestScanTombstoneOnlyFolderReturnsBatch checks that a folder with a tombstone
// and no note still gives a batch, so the import can delete the card.
//
// @created-by T036
// @spec FR-018
func TestScanTombstoneOnlyFolderReturnsBatch(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanTombstone(t, dir, foreign.ID, scanTestUID(3), time.Date(2026, 11, 12, 10, 5, 0, 0, time.UTC))

	res := mustScan(t, root, nil)

	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 0 || len(b.Tombstones) != 1 || b.Tombstones[0].UID != scanTestUID(3) {
		t.Errorf("batch = %+v, want one tombstone and no card", b)
	}
}

// copyScanFixture copies a testdata file to path with the given change time.
func copyScanFixture(t *testing.T, rel, path string, mtime time.Time) {
	t.Helper()
	writeScanFile(t, path, readNoteFixture(t, rel))
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("chtimes %s: %v", path, err)
	}
}

// TestScanConflictCopyLaterChangeTimeWins checks research R11: two files with
// the same (origin, uid) and different hashes give one card, from the file with
// the later change time; the other file gets a conflict_copy warning. The
// result does not depend on the file names or their order.
//
// @created-by T038
// @spec FR-011
func TestScanConflictCopyLaterChangeTimeWins(t *testing.T) {
	older := scanTestMTime
	newer := scanTestMTime.Add(2 * time.Hour)
	origName := scanTestCardRel(7)
	copyName := "cards/scribe/" + scanTestUID(7) + "-HOME-PC.md"
	tests := []struct {
		name               string
		origTime, copyTime time.Time
		wantTitle          string
		wantLoser          string
	}{
		{"copy is newer", older, newer, "Choose FTS5 for search (edited on the other PC)", origName},
		{"original is newer", newer, older, "Choose FTS5 for search", copyName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			foreign := scanTestForeign()
			dir := writeScanHeader(t, root, foreign)
			copyScanFixture(t, "conflict/card.note", filepath.Join(dir, filepath.FromSlash(origName)), tt.origTime)
			copyScanFixture(t, "conflict/card_copy.note", filepath.Join(dir, filepath.FromSlash(copyName)), tt.copyTime)

			res := mustScan(t, root, nil)

			b := scanTestBatch(t, res, foreign.ID)
			if len(b.Cards) != 1 || b.Cards[0].UID != scanTestUID(7) || b.Cards[0].Title != tt.wantTitle {
				t.Fatalf("cards = %+v, want one card %s with title %q", b.Cards, scanTestUID(7), tt.wantTitle)
			}
			ws := scanTestWarnings(res, WarnConflictCopy)
			if len(ws) != 1 || ws[0].Folder != FolderName(foreign) || ws[0].RelPath != tt.wantLoser {
				t.Errorf("conflict_copy warnings = %+v, want one for %s", ws, tt.wantLoser)
			}
			if len(res.Warnings) != 1 {
				t.Errorf("warnings = %+v, want only the conflict_copy warning", res.Warnings)
			}
		})
	}
}

// TestScanSameContentCopyIsNotConflict checks that two files with the same
// pair and the same hash are no conflict: one card and no warning.
//
// @created-by T038
// @spec FR-011
func TestScanSameContentCopyIsNotConflict(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	note := scanTestNote(scanTestUID(7), foreign.ID, "Same card")
	writeScanFile(t, scanTestCardPath(dir, 7), note)
	writeScanFile(t, filepath.Join(dir, "cards", "scribe", scanTestUID(7)+"-HOME-PC.md"), note)

	res := mustScan(t, root, nil)

	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 1 {
		t.Errorf("cards = %+v, want one card", b.Cards)
	}
	if ws := scanTestWarnings(res, WarnConflictCopy); len(ws) != 0 {
		t.Errorf("conflict_copy warnings = %+v, want none", ws)
	}
}

// TestScanOwnInstanceHeaderIsSkipped checks research R11: a folder whose name
// has a foreign id but whose header has the own instance id (a copy of the own
// folder) gets own_instance_folder, not bad_header, and is skipped.
//
// @created-by T038
// @spec FR-005
func TestScanOwnInstanceHeaderIsSkipped(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Card 1"))
	writeScanFile(t, filepath.Join(dir, "instance.json"),
		[]byte(`{"format":1,"instance_id":"`+scanTestSelfID+`","name":"cloudpc","written_at":"2026-11-13T10:00:00.000Z"}`))

	res := mustScan(t, root, nil)

	if len(res.Batches) != 0 || res.Read != 0 {
		t.Errorf("batches = %+v, Read = %d, want the folder skipped", res.Batches, res.Read)
	}
	ws := scanTestWarnings(res, WarnOwnInstanceFolder)
	if len(ws) != 1 || ws[0].Folder != FolderName(foreign) || ws[0].RelPath != "" {
		t.Errorf("own_instance_folder warnings = %+v", ws)
	}
	if bad := scanTestWarnings(res, WarnBadHeader); len(bad) != 0 {
		t.Errorf("bad_header warnings = %+v, want none", bad)
	}
}

// TestScanBadHeaderCases checks that a missing header, a header that is not
// JSON, a header without an instance id and a header with the id of a third
// instance each give one bad_header warning and a skipped folder.
//
// @created-by T038
// @spec FR-015
func TestScanBadHeaderCases(t *testing.T) {
	const written = `"written_at":"2026-11-13T10:00:00.000Z"`
	tests := []struct {
		name   string
		header string // "" means the file is missing
	}{
		{"missing file", ""},
		{"not JSON", "this is not json"},
		{"no instance id", `{"format":1,"name":"home-pc",` + written + `}`},
		{"empty instance id", `{"format":1,"instance_id":"","name":"home-pc",` + written + `}`},
		{"id of a third instance", `{"format":1,"instance_id":"` + scanTestThirdID + `","name":"home-pc",` + written + `}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			foreign := scanTestForeign()
			dir := writeScanHeader(t, root, foreign)
			writeScanFile(t, scanTestCardPath(dir, 1), scanTestNote(scanTestUID(1), foreign.ID, "Card 1"))
			header := filepath.Join(dir, "instance.json")
			if tt.header == "" {
				if err := os.Remove(header); err != nil {
					t.Fatalf("remove: %v", err)
				}
			} else {
				writeScanFile(t, header, []byte(tt.header))
			}

			res := mustScan(t, root, nil)

			if len(res.Batches) != 0 {
				t.Errorf("batches = %+v, want none", res.Batches)
			}
			ws := scanTestWarnings(res, WarnBadHeader)
			if len(ws) != 1 || ws[0].Folder != FolderName(foreign) || ws[0].RelPath != "" {
				t.Errorf("bad_header warnings = %+v", ws)
			}
			if own := scanTestWarnings(res, WarnOwnInstanceFolder); len(own) != 0 {
				t.Errorf("own_instance_folder warnings = %+v, want none", own)
			}
		})
	}
}

// TestScanLateCopyOfDeletedNoteIsDropped uses the tombstone fixtures: a late
// copy of a deleted note, in the same folder as its tombstone, is not a card.
//
// @created-by T038
// @spec FR-018
func TestScanLateCopyOfDeletedNoteIsDropped(t *testing.T) {
	root := t.TempDir()
	foreign := scanTestForeign()
	dir := writeScanHeader(t, root, foreign)
	copyScanFixture(t, "tombstone/late_copy.note", scanTestCardPath(dir, 8), scanTestMTime)
	copyScanFixture(t, "tombstone/uid8.json", filepath.Join(dir, "tombstones", scanTestUID(8)+".json"), scanTestMTime)

	res := mustScan(t, root, nil)

	b := scanTestBatch(t, res, foreign.ID)
	if len(b.Cards) != 0 {
		t.Errorf("cards = %+v, want none", b.Cards)
	}
	if len(b.Tombstones) != 1 || b.Tombstones[0].UID != scanTestUID(8) {
		t.Errorf("tombstones = %+v, want one for %s", b.Tombstones, scanTestUID(8))
	}
}

// TestScanConflictWithUnchangedCopy checks that a conflict is resolved when one
// copy is skipped as unchanged (not read) and the other copy is new. The state
// row of the unchanged copy gives its pair and hash.
//
// @created-by T043
// @spec FR-011
func TestScanConflictWithUnchangedCopy(t *testing.T) {
	tests := []struct {
		name      string
		copyTime  time.Time
		wantCards int
		wantTitle string
		wantLoser string
	}{
		{"newer copy appears", scanTestMTime.Add(time.Hour), 1, "Edited copy", scanTestCardRel(7)},
		{"older copy appears", scanTestMTime.Add(-time.Hour), 0, "", "cards/scribe/" + scanTestUID(7) + "-HOME-PC.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			foreign := scanTestForeign()
			dir := writeScanHeader(t, root, foreign)
			writeScanFile(t, scanTestCardPath(dir, 7), scanTestNote(scanTestUID(7), foreign.ID, "Original"))
			states := scanTestStates(mustScan(t, root, nil))

			copyRel := "cards/scribe/" + scanTestUID(7) + "-HOME-PC.md"
			copyPath := filepath.Join(dir, filepath.FromSlash(copyRel))
			writeScanFile(t, copyPath, scanTestNote(scanTestUID(7), foreign.ID, "Edited copy"))
			if err := os.Chtimes(copyPath, tt.copyTime, tt.copyTime); err != nil {
				t.Fatalf("chtimes: %v", err)
			}

			res := mustScan(t, root, states)

			if res.Read != 1 {
				t.Errorf("Read = %d, want 1 (the unchanged copy is not opened)", res.Read)
			}
			b := scanTestBatch(t, res, foreign.ID)
			if len(b.Cards) != tt.wantCards || (tt.wantCards == 1 && b.Cards[0].Title != tt.wantTitle) {
				t.Fatalf("cards = %+v, want %d card(s) %q", b.Cards, tt.wantCards, tt.wantTitle)
			}
			ws := scanTestWarnings(res, WarnConflictCopy)
			if len(ws) != 1 || ws[0].RelPath != tt.wantLoser {
				t.Errorf("conflict_copy warnings = %+v, want one for %s", ws, tt.wantLoser)
			}
		})
	}
}

// scanFilterNote returns a valid note of the foreign instance with the given
// project slug (empty: a card without a project) and namespace.
//
// @created-by T045
func scanFilterNote(uid, project, namespace string) []byte {
	fields := noteTestFields()
	fields = withField(fields, "uid", strconv.Quote(uid))
	fields = withField(fields, "origin", strconv.Quote(noteTestOrigin))
	fields = withField(fields, "namespace", strconv.Quote(namespace))
	fields = withField(fields, "title", strconv.Quote("Card "+uid))
	if project != "" {
		fields = append(fields,
			noteField{"project", strconv.Quote(project)},
			noteField{"project_name", strconv.Quote(project)},
		)
	}
	return buildNote(fields, "\n# Card\n\nBody text.\n")
}

// scanFilterFolder writes four notes into a foreign folder and returns the
// sync root. Card 1 is scribe/personal, 2 is acme-b2c/work, 3 has no project
// (work), 4 is acme-b2c/personal.
//
// @created-by T045
func scanFilterFolder(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := writeScanHeader(t, root, scanTestForeign())
	cards := []struct{ project, namespace string }{
		{"scribe", "personal"},
		{"acme-b2c", "work"},
		{"", "work"},
		{"acme-b2c", "personal"},
	}
	for i, c := range cards {
		n := i + 1
		sub := c.project
		if sub == "" {
			sub = "no-project"
		}
		path := filepath.Join(dir, "cards", sub, scanTestUID(n)+".md")
		writeScanFile(t, path, scanFilterNote(scanTestUID(n), c.project, c.namespace))
	}
	return root
}

// TestScanFilter checks the import filter of the scan (FR-014, US3 scenarios
// 1 to 3, SC-007): the batch holds only the cards that pass, the dropped
// cards are counted in Filtered, and they give no warning.
//
// @created-by T045
// @spec FR-014
func TestScanFilter(t *testing.T) {
	tests := []struct {
		name         string
		filter       Filter
		wantCards    []int
		wantFiltered int
	}{
		{"no filter imports all", Filter{}, []int{1, 2, 3, 4}, 0},
		{"one project", Filter{Projects: []string{"acme-b2c"}}, []int{2, 4}, 2},
		{"card without project fails a project list", Filter{Projects: []string{"scribe"}}, []int{1}, 3},
		{"one namespace", Filter{Namespaces: []string{"work"}}, []int{2, 3}, 2},
		{"project and namespace", Filter{Projects: []string{"acme-b2c"}, Namespaces: []string{"work"}}, []int{2}, 3},
		{"nothing matches", Filter{Projects: []string{"unknown"}}, nil, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := scanFilterFolder(t)
			res, err := ScanFiltered(context.Background(), root, scanTestSelf(), nil, tt.filter)
			if err != nil {
				t.Fatalf("ScanFiltered: %v", err)
			}
			var got []string
			for _, b := range res.Batches {
				for _, c := range b.Cards {
					got = append(got, c.UID)
				}
			}
			slices.Sort(got)
			var want []string
			for _, n := range tt.wantCards {
				want = append(want, scanTestUID(n))
			}
			if !slices.Equal(got, want) {
				t.Errorf("imported uids = %v, want %v", got, want)
			}
			if res.Filtered != tt.wantFiltered {
				t.Errorf("Filtered = %d, want %d", res.Filtered, tt.wantFiltered)
			}
			if len(res.Warnings) != 0 {
				t.Errorf("warnings = %+v, want none (a filtered card is not a problem)", res.Warnings)
			}
		})
	}
}

// TestScanFilterKeepsFileRows checks that a filtered file keeps its state row,
// so the next scan does not read it again (research R11).
//
// @created-by T045
// @spec FR-014
func TestScanFilterKeepsFileRows(t *testing.T) {
	root := scanFilterFolder(t)
	filter := Filter{Projects: []string{"acme-b2c"}}
	res, err := ScanFiltered(context.Background(), root, scanTestSelf(), nil, filter)
	if err != nil {
		t.Fatalf("ScanFiltered: %v", err)
	}
	b := scanTestBatch(t, res, scanTestForeign().ID)
	if len(b.Files) != 5 {
		t.Fatalf("file rows = %d, want 5 (4 notes, also the filtered ones, and the filter row)", len(b.Files))
	}
	res2, err := ScanFiltered(context.Background(), root, scanTestSelf(), scanTestStates(res), filter)
	if err != nil {
		t.Fatalf("second ScanFiltered: %v", err)
	}
	if res2.Read != 0 || res2.Filtered != 0 {
		t.Errorf("second scan read %d files and filtered %d, want 0 and 0", res2.Read, res2.Filtered)
	}
}

// TestScanFilterChangeReadsAgain checks that a changed filter makes the scan
// read the files once again, so cards that an earlier filter dropped arrive
// (contracts/sync-config.md: a changed filter applies from the next import).
//
// @created-by T049
// @spec FR-014
func TestScanFilterChangeReadsAgain(t *testing.T) {
	tests := []struct {
		name      string
		first     Filter
		second    Filter
		wantCards int
	}{
		{"filter cleared", Filter{Projects: []string{"scribe"}}, Filter{}, 4},
		{"project added", Filter{Projects: []string{"scribe"}}, Filter{Projects: []string{"scribe", "acme-b2c"}}, 3},
		{"same filter, other order", Filter{Projects: []string{"scribe", "acme-b2c"}}, Filter{Projects: []string{"acme-b2c", "scribe"}}, 0},
		{"filter set later", Filter{}, Filter{Projects: []string{"scribe"}}, 1}, // the store skips the known card
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := scanFilterFolder(t)
			res, err := ScanFiltered(context.Background(), root, scanTestSelf(), nil, tt.first)
			if err != nil {
				t.Fatalf("first ScanFiltered: %v", err)
			}
			res2, err := ScanFiltered(context.Background(), root, scanTestSelf(), scanTestStates(res), tt.second)
			if err != nil {
				t.Fatalf("second ScanFiltered: %v", err)
			}
			cards := 0
			for _, b := range res2.Batches {
				cards += len(b.Cards)
			}
			if cards != tt.wantCards {
				t.Errorf("second scan gives %d cards, want %d", cards, tt.wantCards)
			}
			wantRead := 0
			if tt.first.fingerprint() != tt.second.fingerprint() {
				wantRead = 4
			}
			if res2.Read != wantRead {
				t.Errorf("second scan read %d files, want %d", res2.Read, wantRead)
			}
		})
	}
}
