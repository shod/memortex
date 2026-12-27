package brainsync

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Valid ULIDs (Crockford base32, no I, L, O, U) for the export tests.
const (
	exportSelfID    = "01JCX4ZK8Q2M7N3P5R6S8T9V0W"
	exportForeignID = "01JCY0A1B2C3D4E5F6G7H8J9K0"
	exportUIDOne    = "01JCX5A0000000000000000001"
	exportUIDTwo    = "01JCX5A0000000000000000002"
	exportUIDThree  = "01JCX5A0000000000000000003"
)

// exportSelf returns the own instance of the export tests.
//
// @created-by T023
func exportSelf() Instance {
	return Instance{ID: exportSelfID, Name: "home-pc", CreatedAt: "2026-11-01T09:00:00Z"}
}

// exportCard builds one own card of the snapshot.
//
// @created-by T023
func exportCard(id int64, uid, title string, project *int64) store.ExportCard {
	return store.ExportCard{
		Card: store.Card{
			ID:         id,
			UID:        uid,
			Origin:     exportSelfID,
			Namespace:  "personal",
			Type:       "decision",
			Title:      title,
			Summary:    "Summary of " + title,
			Importance: 2,
			OccurredAt: time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC),
		},
		ProjectID: project,
		Source: store.SourceRef{
			SourceName:  "claude-code",
			RecordKind:  "session",
			RecordID:    "session-" + uid,
			RecordTitle: "Session",
			Location:    "C:/work",
		},
	}
}

// exportSnapshot returns three own cards: two in one project and one without a project.
//
// @created-by T023
func exportSnapshot() store.ExportSnapshot {
	pid := int64(1)
	return store.ExportSnapshot{
		Cards: []store.ExportCard{
			exportCard(1, exportUIDOne, "Choose FTS5", &pid),
			exportCard(2, exportUIDTwo, "Pick a tokenizer", &pid),
			exportCard(3, exportUIDThree, "Plain card", nil),
		},
		Projects: []store.ExportProject{{ID: pid, Slug: "scribe", Name: "Scribe", Namespace: "personal"}},
	}
}

// fileState is the content and the change time of one file.
//
// @created-by T023
type fileState struct {
	data    []byte
	modTime time.Time
}

// readTree returns every file under root, keyed by its slash path relative to root.
//
// @created-by T023
func readTree(t *testing.T, root string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = fileState{data: data, modTime: info.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// TestExportWritesHeaderAndNotes checks the header fields and the note paths.
//
// @created-by T023
// @spec FR-005
func TestExportWritesHeaderAndNotes(t *testing.T) {
	self := exportSelf()
	// The sync folder does not exist yet: Export creates it.
	syncDir := filepath.Join(t.TempDir(), "sync")

	rep, err := Export(context.Background(), exportSnapshot(), syncDir, self, ExportFilter{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !rep.HeaderWritten {
		t.Error("HeaderWritten = false on the first run, want true")
	}
	if got := rep.Notes.Written; got < 3 {
		t.Errorf("Notes.Written = %d, want at least the 3 card notes", got)
	}
	if rep.Notes.Failed != 0 {
		t.Errorf("Notes.Failed = %d, want 0", rep.Notes.Failed)
	}

	folder := filepath.Join(syncDir, FolderName(self))
	raw, err := os.ReadFile(filepath.Join(folder, "instance.json"))
	if err != nil {
		t.Fatalf("read header: %v", err)
	}
	var header struct {
		Format     int    `json:"format"`
		InstanceID string `json:"instance_id"`
		Name       string `json:"name"`
		WrittenAt  string `json:"written_at"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		t.Fatalf("header is not JSON: %v\n%s", err, raw)
	}
	if header.Format != 1 {
		t.Errorf("format = %d, want 1", header.Format)
	}
	if header.InstanceID != self.ID {
		t.Errorf("instance_id = %q, want %q", header.InstanceID, self.ID)
	}
	if header.Name != self.Name {
		t.Errorf("name = %q, want %q", header.Name, self.Name)
	}
	writtenAt, err := time.Parse(time.RFC3339, header.WrittenAt)
	if err != nil {
		t.Fatalf("written_at %q is not RFC 3339: %v", header.WrittenAt, err)
	}
	if d := time.Since(writtenAt); d < -time.Minute || d > time.Minute {
		t.Errorf("written_at %s is not close to now", header.WrittenAt)
	}
	if !bytes.HasSuffix(raw, []byte("\n")) || bytes.Contains(raw, []byte("\r")) {
		t.Errorf("header must end with one LF and hold no CR: %q", raw)
	}

	// One note per card at cards/<project folder>/<uid>.md.
	notes := map[string]string{}
	for rel := range readTree(t, folder) {
		if strings.HasPrefix(rel, "cards/") {
			notes[path.Base(rel)] = rel
		}
	}
	for _, uid := range []string{exportUIDOne, exportUIDTwo, exportUIDThree} {
		rel, ok := notes[uid+".md"]
		if !ok {
			t.Errorf("no note cards/<project folder>/%s.md in %s", uid, folder)
			continue
		}
		if strings.Count(rel, "/") != 2 {
			t.Errorf("note path %q, want cards/<project folder>/<uid>.md", rel)
		}
	}
	if rel := notes[exportUIDThree+".md"]; rel != "cards/_no-project/"+exportUIDThree+".md" {
		t.Errorf("card without a project is at %q, want cards/_no-project/%s.md", rel, exportUIDThree)
	}
	body, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(notes[exportUIDOne+".md"])))
	if err != nil {
		t.Fatalf("read note: %v", err)
	}
	for _, want := range []string{"uid: \"" + exportUIDOne + "\"", "origin: \"" + exportSelfID + "\"", "body_sha256:"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("note is not in sync mode: %q missing", want)
		}
	}
}

// TestExportSecondRunWritesNothing checks that an unchanged snapshot changes no file.
// "Writes nothing" means: no file content and no change time moves, and the header
// is not rewritten, so written_at keeps the time of the first run.
//
// @created-by T023
// @spec FR-005
func TestExportSecondRunWritesNothing(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	snap := exportSnapshot()

	if _, err := Export(context.Background(), snap, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("first Export: %v", err)
	}
	before := readTree(t, syncDir)
	if len(before) == 0 {
		t.Fatal("first Export wrote no file")
	}

	rep, err := Export(context.Background(), snap, syncDir, self, ExportFilter{})
	if err != nil {
		t.Fatalf("second Export: %v", err)
	}
	if rep.HeaderWritten {
		t.Error("HeaderWritten = true on the second run, want false")
	}
	if n := rep.Notes.Written + rep.Notes.Updated + rep.Notes.Removed + rep.Notes.Failed; n != 0 {
		t.Errorf("second run report: %+v, want no written, updated, removed or failed note", rep.Notes)
	}
	if rep.Notes.Unchanged < 3 {
		t.Errorf("Notes.Unchanged = %d, want at least the 3 card notes", rep.Notes.Unchanged)
	}

	after := readTree(t, syncDir)
	if len(after) != len(before) {
		t.Errorf("file count %d after the second run, want %d", len(after), len(before))
	}
	for rel, b := range before {
		a, ok := after[rel]
		switch {
		case !ok:
			t.Errorf("%s disappeared on the second run", rel)
		case !bytes.Equal(a.data, b.data):
			t.Errorf("%s changed content on the second run", rel)
		case !a.modTime.Equal(b.modTime):
			t.Errorf("%s was rewritten on the second run (change time moved)", rel)
		}
	}
}

// TestExportWritesOnlyOwnFolder checks that Export touches nothing outside the
// own instance folder, also when a foreign instance folder exists (FR-005).
//
// @created-by T023
// @spec FR-005
func TestExportWritesOnlyOwnFolder(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()

	foreignDir := filepath.Join(syncDir, "cloudpc--"+exportForeignID)
	if err := os.MkdirAll(filepath.Join(foreignDir, "cards", "_no-project"), 0o750); err != nil {
		t.Fatalf("mkdir foreign: %v", err)
	}
	foreignFiles := map[string]string{
		"instance.json": `{"format":1,"instance_id":"` + exportForeignID +
			`","name":"cloudpc","written_at":"2026-11-12T10:00:00.000Z"}` + "\n",
		"cards/_no-project/01JCY0B0000000000000000001.md": "foreign note\n",
	}
	for rel, content := range foreignFiles {
		if err := os.WriteFile(filepath.Join(foreignDir, filepath.FromSlash(rel)), []byte(content), 0o600); err != nil {
			t.Fatalf("write foreign file: %v", err)
		}
	}
	foreignBefore := readTree(t, foreignDir)

	for run := 1; run <= 2; run++ {
		if _, err := Export(context.Background(), exportSnapshot(), syncDir, self, ExportFilter{}); err != nil {
			t.Fatalf("Export run %d: %v", run, err)
		}
	}

	ownPrefix := FolderName(self) + "/"
	foreignPrefix := filepath.Base(foreignDir) + "/"
	for rel := range readTree(t, syncDir) {
		if !strings.HasPrefix(rel, ownPrefix) && !strings.HasPrefix(rel, foreignPrefix) {
			t.Errorf("file %q is outside the own instance folder %q", rel, FolderName(self))
		}
	}

	foreignAfter := readTree(t, foreignDir)
	if len(foreignAfter) != len(foreignBefore) {
		t.Errorf("foreign folder has %d files, want %d", len(foreignAfter), len(foreignBefore))
	}
	for rel, b := range foreignBefore {
		a, ok := foreignAfter[rel]
		if !ok || !bytes.Equal(a.data, b.data) || !a.modTime.Equal(b.modTime) {
			t.Errorf("foreign file %s was changed or removed", rel)
		}
	}
}

// exportWithout returns the snapshot without the card of the given uid.
func exportWithout(snap store.ExportSnapshot, uid string) store.ExportSnapshot {
	var cards []store.ExportCard
	for _, c := range snap.Cards {
		if c.Card.UID != uid {
			cards = append(cards, c)
		}
	}
	snap.Cards = cards
	return snap
}

// exportNotePaths returns the card note paths of an instance folder by uid.
func exportNotePaths(t *testing.T, folder string) map[string]string {
	t.Helper()
	notes := map[string]string{}
	for rel := range readTree(t, folder) {
		if strings.HasPrefix(rel, "cards/") {
			notes[strings.TrimSuffix(path.Base(rel), ".md")] = rel
		}
	}
	return notes
}

// writeExportTombstone writes tombstones/<uid>.json in the own folder.
func writeExportTombstone(t *testing.T, folder, uid string, deletedAt time.Time) string {
	t.Helper()
	p := filepath.Join(folder, "tombstones", uid+".json")
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data := `{"format":1,"origin":"` + exportSelfID + `","uid":"` + uid + `","deleted_at":"` +
		deletedAt.UTC().Format("2006-01-02T15:04:05.000Z") + `"}` + "\n"
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatalf("write tombstone: %v", err)
	}
	return p
}

// TestExportWritesTombstoneForDeletedCard checks that a run after an own card
// is deleted writes tombstones/<uid>.json and removes the note (research R8,
// FR-018). The tombstone is written before the note is removed, so a crash
// between the two steps never loses the delete. The test checks the end state:
// both facts hold after the run, and the tombstone survives a later run that
// finds nothing to do.
//
// @created-by T036
// @spec FR-018
func TestExportWritesTombstoneForDeletedCard(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))
	snap := exportSnapshot()
	if _, err := Export(context.Background(), snap, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("first Export: %v", err)
	}

	after := exportWithout(snap, exportUIDTwo)
	rep, err := Export(context.Background(), after, syncDir, self, ExportFilter{})
	if err != nil {
		t.Fatalf("second Export: %v", err)
	}
	if rep.Notes.Removed < 1 {
		t.Errorf("Notes.Removed = %d, want the removed note", rep.Notes.Removed)
	}

	notes := exportNotePaths(t, folder)
	if _, ok := notes[exportUIDTwo]; ok {
		t.Errorf("the note of the deleted card is still there: %s", notes[exportUIDTwo])
	}
	for _, uid := range []string{exportUIDOne, exportUIDThree} {
		if _, ok := notes[uid]; !ok {
			t.Errorf("the note of card %s disappeared", uid)
		}
	}

	tombPath := filepath.Join(folder, "tombstones", exportUIDTwo+".json")
	raw, err := os.ReadFile(tombPath)
	if err != nil {
		t.Fatalf("no tombstone for the deleted card: %v", err)
	}
	var tomb struct {
		Format    int    `json:"format"`
		Origin    string `json:"origin"`
		UID       string `json:"uid"`
		DeletedAt string `json:"deleted_at"`
	}
	if err := json.Unmarshal(raw, &tomb); err != nil {
		t.Fatalf("tombstone is not JSON: %v\n%s", err, raw)
	}
	if tomb.Format != 1 || tomb.Origin != exportSelfID || tomb.UID != exportUIDTwo {
		t.Errorf("tombstone = %+v, want format 1, origin %s, uid %s", tomb, exportSelfID, exportUIDTwo)
	}
	deletedAt, err := time.Parse(time.RFC3339, tomb.DeletedAt)
	if err != nil {
		t.Fatalf("deleted_at %q is not RFC 3339: %v", tomb.DeletedAt, err)
	}
	if d := time.Since(deletedAt); d < -time.Minute || d > time.Minute {
		t.Errorf("deleted_at %s is not close to now", tomb.DeletedAt)
	}
	if !bytes.HasSuffix(raw, []byte("\n")) || bytes.Contains(raw, []byte("\r")) {
		t.Errorf("tombstone must end with one LF and hold no CR: %q", raw)
	}
	if _, ok := readTree(t, folder)["tombstones/"+exportUIDOne+".json"]; ok {
		t.Error("a tombstone was written for a card that still exists")
	}

	// A third run with the same snapshot keeps the tombstone as it is.
	before := readTree(t, folder)["tombstones/"+exportUIDTwo+".json"]
	if _, err := Export(context.Background(), after, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("third Export: %v", err)
	}
	again, ok := readTree(t, folder)["tombstones/"+exportUIDTwo+".json"]
	if !ok || !bytes.Equal(again.data, before.data) || !again.modTime.Equal(before.modTime) {
		t.Error("the tombstone changed or disappeared on the third run")
	}
}

// TestExportRecardedCardKeepsNoteAndWritesNoTombstone checks that a card whose
// local id changes but whose uid stays (re-carding) gets no tombstone and keeps
// its note (FR-018).
//
// @spec FR-018
func TestExportRecardedCardKeepsNoteAndWritesNoTombstone(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))
	snap := exportSnapshot()
	if _, err := Export(context.Background(), snap, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("first Export: %v", err)
	}

	pid := int64(1)
	recarded := exportSnapshot()
	recarded.Cards[1] = exportCard(20, exportUIDTwo, "Pick a tokenizer", &pid)
	if _, err := Export(context.Background(), recarded, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("second Export: %v", err)
	}

	notes := exportNotePaths(t, folder)
	for _, uid := range []string{exportUIDOne, exportUIDTwo, exportUIDThree} {
		if _, ok := notes[uid]; !ok {
			t.Errorf("the note of card %s is missing after re-carding", uid)
		}
	}
	if len(notes) != 3 {
		t.Errorf("card notes = %v, want exactly 3", notes)
	}
	for rel := range readTree(t, folder) {
		if strings.HasPrefix(rel, "tombstones/") {
			t.Errorf("unexpected tombstone %s for a live card", rel)
		}
	}
}

// TestExportPrunesOldTombstones checks that a run removes own tombstones older
// than 30 days and keeps newer ones (research R8).
//
// @created-by T036
// @spec FR-018
func TestExportPrunesOldTombstones(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))
	snap := exportSnapshot()
	if _, err := Export(context.Background(), snap, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("first Export: %v", err)
	}
	oldUID := "01JCX5A0000000000000000008"
	newUID := "01JCX5A0000000000000000009"
	oldPath := writeExportTombstone(t, folder, oldUID, time.Now().Add(-31*24*time.Hour))
	newPath := writeExportTombstone(t, folder, newUID, time.Now().Add(-29*24*time.Hour))

	if _, err := Export(context.Background(), snap, syncDir, self, ExportFilter{}); err != nil {
		t.Fatalf("second Export: %v", err)
	}

	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Errorf("the tombstone older than 30 days is still there (stat error: %v)", err)
	}
	if _, err := os.Stat(newPath); err != nil {
		t.Errorf("the tombstone younger than 30 days was removed: %v", err)
	}
}

// Marker texts of the filter export tests. Each one is unique, so a search of
// the folder finds a leak of the card, the project or the entity.
const (
	filterTitleB   = "Zebra-ledger decision of project b"
	filterTitleNo  = "Orphan-lantern card without a project"
	filterProjectB = "Quasar-bravo project"
	filterEntityB  = "marmot-bravo-only"
)

// filterExportSnapshot returns own cards of project a, project b and no
// project. Project b and one entity belong to the b card only.
//
// @created-by T009
// @spec FR-002
func filterExportSnapshot() store.ExportSnapshot {
	idA, idB := int64(1), int64(2)
	cardA1 := exportCard(1, exportUIDOne, "Choose FTS5", &idA)
	cardA1.EntityIDs = []int64{100}
	cardA2 := exportCard(2, exportUIDTwo, "Pick a tokenizer", &idA)
	cardB := exportCard(3, exportUIDThree, filterTitleB, &idB)
	cardB.EntityIDs = []int64{101}
	cardNo := exportCard(4, "01JCX5A0000000000000000004", filterTitleNo, nil)
	return store.ExportSnapshot{
		Cards: []store.ExportCard{cardA1, cardA2, cardB, cardNo},
		Entities: []store.Entity{
			{ID: 100, Kind: "tech", Name: "sqlite", DisplayName: "SQLite"},
			{ID: 101, Kind: "topic", Name: filterEntityB, DisplayName: filterEntityB},
		},
		Projects: []store.ExportProject{
			{ID: idA, Slug: "a", Name: "Alpha", Namespace: "personal"},
			{ID: idB, Slug: "b", Name: filterProjectB, Namespace: "personal"},
		},
	}
}

// TestExportFilterWritesOnlySelectedProject checks that a filter for project a
// writes the header and the notes of a, and nothing of b, of the card without a
// project, or of an entity that only b links (FR-002, SC-001).
//
// @created-by T009
// @spec FR-002, SC-001
func TestExportFilterWritesOnlySelectedProject(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))

	if _, err := Export(context.Background(), filterExportSnapshot(), syncDir, self, ExportFilter{Projects: []string{"a"}}); err != nil {
		t.Fatalf("Export: %v", err)
	}

	tree := readTree(t, folder)
	if _, ok := tree["instance.json"]; !ok {
		t.Error("instance.json is missing")
	}
	notes := exportNotePaths(t, folder)
	for _, uid := range []string{exportUIDOne, exportUIDTwo} {
		if _, ok := notes[uid]; !ok {
			t.Errorf("no note of the card %s of project a", uid)
		}
	}
	for _, uid := range []string{exportUIDThree, "01JCX5A0000000000000000004"} {
		if rel, ok := notes[uid]; ok {
			t.Errorf("note %s of a card outside project a was written", rel)
		}
	}
	for rel, st := range tree {
		if strings.HasPrefix(rel, "tombstones/") {
			t.Errorf("unexpected tombstone file %s", rel)
		}
		lowerRel := strings.ToLower(rel)
		if strings.Contains(lowerRel, strings.ToLower(filterProjectB)) ||
			strings.Contains(lowerRel, filterEntityB) ||
			strings.Contains(lowerRel, "no-project") {
			t.Errorf("file %s belongs to project b, to the card without a project, or to a b-only entity", rel)
		}
		for _, marker := range []string{filterTitleB, filterTitleNo, filterProjectB, filterEntityB} {
			if bytes.Contains(st.data, []byte(marker)) {
				t.Errorf("file %s holds the marker %q", rel, marker)
			}
		}
	}
}

// TestExportFilterUnknownSlugWritesNoNote checks that a filter with unknown
// slugs writes no card note, and still writes instance.json.
//
// @created-by T009
// @spec FR-002
func TestExportFilterUnknownSlugWritesNoNote(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))

	if _, err := Export(context.Background(), filterExportSnapshot(), syncDir, self, ExportFilter{Projects: []string{"nope", "none-either"}}); err != nil {
		t.Fatalf("Export: %v", err)
	}

	tree := readTree(t, folder)
	if _, ok := tree["instance.json"]; !ok {
		t.Error("instance.json is missing")
	}
	if notes := exportNotePaths(t, folder); len(notes) != 0 {
		t.Errorf("card notes = %v, want none", notes)
	}
}

// TestExportEmptyFilterKeepsOldResult checks that an empty filter writes the
// same folder and the same report counts as a run before the filter existed
// (FR-003, SC-003).
//
// @created-by T009
// @spec FR-003, SC-003
func TestExportEmptyFilterKeepsOldResult(t *testing.T) {
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))
	snap := filterExportSnapshot()

	rep, err := Export(context.Background(), snap, syncDir, self, ExportFilter{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}

	notes := exportNotePaths(t, folder)
	for _, uid := range []string{exportUIDOne, exportUIDTwo, exportUIDThree, "01JCX5A0000000000000000004"} {
		if _, ok := notes[uid]; !ok {
			t.Errorf("no note of the card %s with an empty filter", uid)
		}
	}
	if len(notes) != len(snap.Cards) {
		t.Errorf("card notes = %d, want %d", len(notes), len(snap.Cards))
	}
	if rep.FilteredOut != 0 || rep.Tombstones != 0 {
		t.Errorf("FilteredOut = %d, Tombstones = %d, want 0 and 0", rep.FilteredOut, rep.Tombstones)
	}
	if rep.Notes.Failed != 0 || rep.Notes.Written < len(snap.Cards) || len(rep.Notes.RemovedCardKeys) != 0 {
		t.Errorf("report = %+v, want %d or more written notes and nothing failed or removed", rep.Notes, len(snap.Cards))
	}
	for rel := range readTree(t, folder) {
		if strings.HasPrefix(rel, "tombstones/") {
			t.Errorf("unexpected tombstone file %s", rel)
		}
	}
}

// TestExportFilterRedactsSelectedCard checks that a selected card with a
// secret in its summary is written with a redaction marker and without the raw
// secret (FR-014, PRD FR-20).
//
// @created-by T009
// @spec FR-014
func TestExportFilterRedactsSelectedCard(t *testing.T) {
	var sample secretSample
	for _, s := range secretSamples() {
		if s.marker == "anthropic_key" {
			sample = s
		}
	}
	if len(sample.raw) == 0 {
		t.Fatal("no anthropic_key sample in secretSamples")
	}
	self := exportSelf()
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(self))
	snap := filterExportSnapshot()
	snap.Cards[0].Card.Summary = "Key in use: " + sample.text

	if _, err := Export(context.Background(), snap, syncDir, self, ExportFilter{Projects: []string{"a"}}); err != nil {
		t.Fatalf("Export: %v", err)
	}

	rel, ok := exportNotePaths(t, folder)[exportUIDOne]
	if !ok {
		t.Fatalf("no note of the card %s", exportUIDOne)
	}
	body, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read note: %v", err)
	}
	if !bytes.Contains(body, []byte("[REDACTED:")) {
		t.Errorf("note holds no [REDACTED: marker:\n%s", body)
	}
	for _, raw := range sample.raw {
		if bytes.Contains(body, []byte(raw)) {
			t.Errorf("note holds the raw secret %q", raw)
		}
	}
}

// exportRun runs Export with the projects filter and fails the test on error.
func exportRun(t *testing.T, snap store.ExportSnapshot, syncDir string, projects ...string) ExportReport {
	t.Helper()
	rep, err := Export(context.Background(), snap, syncDir, exportSelf(), ExportFilter{Projects: projects})
	if err != nil {
		t.Fatalf("Export with filter %v: %v", projects, err)
	}
	return rep
}

// exportTombstoneFiles returns the tombstone files of an instance folder.
func exportTombstoneFiles(t *testing.T, folder string) []string {
	t.Helper()
	var out []string
	for rel := range readTree(t, folder) {
		if strings.HasPrefix(rel, "tombstones/") {
			out = append(out, rel)
		}
	}
	return out
}

// TestExportNarrowedFilterRemovesNotesWithoutTombstone checks that a narrower
// filter removes the notes of the dropped project, writes no tombstone and
// counts the removals as FilteredOut, not as Tombstones (FR-004, FR-005, SC-002).
//
// @created-by T013
// @spec FR-004, FR-005, SC-002
func TestExportNarrowedFilterRemovesNotesWithoutTombstone(t *testing.T) {
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(exportSelf()))
	snap := filterExportSnapshot()

	exportRun(t, snap, syncDir, "a", "b")
	if _, ok := exportNotePaths(t, folder)[exportUIDThree]; !ok {
		t.Fatalf("no note of the b card after the wide run")
	}

	rep := exportRun(t, snap, syncDir, "a")
	notes := exportNotePaths(t, folder)
	if rel, ok := notes[exportUIDThree]; ok {
		t.Errorf("note %s of project b is still there", rel)
	}
	for _, uid := range []string{exportUIDOne, exportUIDTwo} {
		if _, ok := notes[uid]; !ok {
			t.Errorf("the note of the card %s of project a disappeared", uid)
		}
	}
	if files := exportTombstoneFiles(t, folder); len(files) != 0 {
		t.Errorf("tombstone files = %v, want none", files)
	}
	if rep.FilteredOut != 1 || rep.Tombstones != 0 {
		t.Errorf("FilteredOut = %d, Tombstones = %d, want 1 and 0", rep.FilteredOut, rep.Tombstones)
	}
}

// TestExportWidenedFilterWritesNotesAgain checks that a filter that selects
// project b again writes its notes again (FR-006).
//
// @created-by T013
// @spec FR-006
func TestExportWidenedFilterWritesNotesAgain(t *testing.T) {
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(exportSelf()))
	snap := filterExportSnapshot()

	exportRun(t, snap, syncDir, "a", "b")
	exportRun(t, snap, syncDir, "a")
	rep := exportRun(t, snap, syncDir, "a", "b")

	if _, ok := exportNotePaths(t, folder)[exportUIDThree]; !ok {
		t.Error("the note of the b card was not written again")
	}
	if rep.Notes.Written < 1 {
		t.Errorf("Notes.Written = %d, want 1 or more", rep.Notes.Written)
	}
	if files := exportTombstoneFiles(t, folder); len(files) != 0 {
		t.Errorf("tombstone files = %v, want none", files)
	}
}

// TestExportCardMovedOutOfFilterIsFilteredOut checks that a card that moves to
// a project outside the filter loses its note, counts as FilteredOut and gets
// no tombstone (US2 scenario 4).
//
// @created-by T013
// @spec FR-004, FR-005
func TestExportCardMovedOutOfFilterIsFilteredOut(t *testing.T) {
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(exportSelf()))
	snap := filterExportSnapshot()

	exportRun(t, snap, syncDir, "a")
	if _, ok := exportNotePaths(t, folder)[exportUIDTwo]; !ok {
		t.Fatal("no note of the card before the move")
	}

	idC := int64(3)
	moved := filterExportSnapshot()
	moved.Cards[1].ProjectID = &idC
	moved.Projects = append(moved.Projects, store.ExportProject{ID: idC, Slug: "c", Name: "Charlie", Namespace: "personal"})
	rep := exportRun(t, moved, syncDir, "a")

	if rel, ok := exportNotePaths(t, folder)[exportUIDTwo]; ok {
		t.Errorf("note %s of the moved card is still there", rel)
	}
	if files := exportTombstoneFiles(t, folder); len(files) != 0 {
		t.Errorf("tombstone files = %v, want none", files)
	}
	if rep.FilteredOut != 1 || rep.Tombstones != 0 {
		t.Errorf("FilteredOut = %d, Tombstones = %d, want 1 and 0", rep.FilteredOut, rep.Tombstones)
	}
}

// TestExportFilteredDeletedCardGetsTombstone checks that a deleted card of a
// project outside the filter, whose note an earlier unfiltered run wrote, gets
// a tombstone and counts as a tombstone, not as FilteredOut (FR-007). The live
// card without a project is filtered out in the same run and is the one
// FilteredOut.
//
// @created-by T013
// @spec FR-007
func TestExportFilteredDeletedCardGetsTombstone(t *testing.T) {
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(exportSelf()))
	snap := filterExportSnapshot()

	exportRun(t, snap, syncDir)
	rep := exportRun(t, exportWithout(snap, exportUIDThree), syncDir, "a")

	if _, ok := readTree(t, folder)["tombstones/"+exportUIDThree+".json"]; !ok {
		t.Error("no tombstone for the deleted card of project b")
	}
	if rel, ok := exportNotePaths(t, folder)[exportUIDThree]; ok {
		t.Errorf("note %s of the deleted card is still there", rel)
	}
	if rep.Tombstones != 1 || rep.FilteredOut != 1 {
		t.Errorf("Tombstones = %d, FilteredOut = %d, want 1 and 1 (the deleted b card, the live card without a project)", rep.Tombstones, rep.FilteredOut)
	}
}

// TestExportFilteredDeletedCardOfSelectedProjectGetsTombstone checks that a
// deleted card of a selected project gets a tombstone as before (FR-007).
//
// @created-by T013
// @spec FR-007
func TestExportFilteredDeletedCardOfSelectedProjectGetsTombstone(t *testing.T) {
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(exportSelf()))
	snap := filterExportSnapshot()

	exportRun(t, snap, syncDir, "a")
	rep := exportRun(t, exportWithout(snap, exportUIDTwo), syncDir, "a")

	if _, ok := readTree(t, folder)["tombstones/"+exportUIDTwo+".json"]; !ok {
		t.Error("no tombstone for the deleted card of project a")
	}
	if rep.Tombstones != 1 || rep.FilteredOut != 0 {
		t.Errorf("Tombstones = %d, FilteredOut = %d, want 1 and 0", rep.Tombstones, rep.FilteredOut)
	}
}

// TestExportFailedRemovalIsNotFilteredOut checks that a filtered note whose
// removal fails is not counted as FilteredOut or as a tombstone, and counts as
// Notes.Failed. The test replaces the note file with a non-empty folder of the
// same name. A read-only file would not do: Linux removes a read-only file from
// a writable folder (constitution X). The folder forces the unsafe-path branch
// of removeManifestFile. That branch drops the entry from the manifest by
// design, so the test checks only the counts.
//
// @created-by T013
// @spec FR-004
func TestExportFailedRemovalIsNotFilteredOut(t *testing.T) {
	syncDir := t.TempDir()
	folder := filepath.Join(syncDir, FolderName(exportSelf()))
	snap := filterExportSnapshot()

	exportRun(t, snap, syncDir, "a", "b")
	rel, ok := exportNotePaths(t, folder)[exportUIDThree]
	if !ok {
		t.Fatal("no note of the b card after the wide run")
	}
	full := filepath.Join(folder, filepath.FromSlash(rel))
	if err := os.Remove(full); err != nil {
		t.Fatalf("remove note: %v", err)
	}
	if err := os.MkdirAll(full, 0o750); err != nil {
		t.Fatalf("make folder in place of the note: %v", err)
	}
	if err := os.WriteFile(filepath.Join(full, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write file in the folder: %v", err)
	}

	rep := exportRun(t, snap, syncDir, "a")

	if rep.Notes.Failed < 1 {
		t.Errorf("Notes.Failed = %d, want 1 or more", rep.Notes.Failed)
	}
	if rep.FilteredOut != 0 {
		t.Errorf("FilteredOut = %d, want 0 for a removal that failed", rep.FilteredOut)
	}
	if rep.Tombstones != 0 {
		t.Errorf("Tombstones = %d, want 0 for a removal that failed", rep.Tombstones)
	}
	if files := exportTombstoneFiles(t, folder); len(files) != 0 {
		t.Errorf("tombstone files = %v, want none", files)
	}
}
