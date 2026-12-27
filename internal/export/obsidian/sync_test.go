package obsidian

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// snapCard builds an export card with a fixed date.
//
// @created-by T012
func snapCard(id int64, title string, project *int64) store.ExportCard {
	return store.ExportCard{
		Card: store.Card{
			ID:         id,
			Namespace:  "personal",
			Type:       "decision",
			Title:      title,
			Summary:    "Summary of " + title,
			OccurredAt: time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC),
		},
		ProjectID: project,
		Source:    cardSource("s"+title, "Session", "C:/work"),
	}
}

// testSnapshot returns one card in a project and one card without a project.
//
// @created-by T012
func testSnapshot() store.ExportSnapshot {
	pid := int64(1)
	return store.ExportSnapshot{
		Cards: []store.ExportCard{
			snapCard(1, "Choose FTS5", &pid),
			snapCard(2, "Plain card", nil),
		},
		Projects: []store.ExportProject{{ID: pid, Slug: "scribe", Name: "Scribe", Namespace: "personal"}},
	}
}

// walkFiles returns the slash paths of all files under dir.
//
// @created-by T012
func walkFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, rerr := filepath.Rel(dir, p)
			if rerr != nil {
				return rerr
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	return out
}

// noTempFiles fails the test when a .tmp- file is left under dir.
//
// @created-by T012
func noTempFiles(t *testing.T, dir string) {
	t.Helper()
	for _, f := range walkFiles(t, dir) {
		if strings.Contains(f, ".tmp-") {
			t.Errorf("temp file left: %s", f)
		}
	}
}

// TestExportEmptyFolderWritesNotes checks paths, manifest and report.
//
// @created-by T012
// @spec FR-001
func TestExportEmptyFolderWritesNotes(t *testing.T) {
	dir := t.TempDir()
	snap := testSnapshot()

	rep, err := Export(context.Background(), snap, dir)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	// Two card notes and one project note (the project has a card).
	if rep.Written != len(snap.Cards)+len(snap.Projects) {
		t.Errorf("Written = %d, want %d", rep.Written, len(snap.Cards)+len(snap.Projects))
	}

	want := []string{
		"projects/" + ProjectNoteName("Scribe") + ".md",
		"cards/scribe/" + CardNoteName("Choose FTS5", 1) + ".md",
		"cards/_no-project/" + CardNoteName("Plain card", 2) + ".md",
	}
	for _, rel := range want {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("note %q missing: %v", rel, err)
		}
	}
	noTempFiles(t, dir)

	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("manifest JSON: %v", err)
	}
	if m.Version != ManifestVersion {
		t.Errorf("manifest version = %d, want %d", m.Version, ManifestVersion)
	}
	if len(m.Notes) != len(want) {
		t.Errorf("manifest has %d notes, want %d", len(m.Notes), len(want))
	}
	for _, rel := range want {
		e, ok := m.Notes[rel]
		if !ok {
			t.Errorf("manifest lacks %q", rel)
			continue
		}
		if e.State != StateDone {
			t.Errorf("%q state = %q, want %q", rel, e.State, StateDone)
		}
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		sum := sha256.Sum256(body)
		if e.Hash != hex.EncodeToString(sum[:]) {
			t.Errorf("%q manifest hash does not match the file", rel)
		}
	}
}

// TestExportSameTitleTwoNotes checks that equal titles do not collide.
//
// @created-by T012
// @spec FR-009
func TestExportSameTitleTwoNotes(t *testing.T) {
	dir := t.TempDir()
	snap := store.ExportSnapshot{Cards: []store.ExportCard{
		snapCard(1, "Same title", nil),
		snapCard(2, "Same title", nil),
	}}

	rep, err := Export(context.Background(), snap, dir)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if rep.Written != 2 {
		t.Errorf("Written = %d, want 2", rep.Written)
	}
	notes := 0
	for _, f := range walkFiles(t, dir) {
		if strings.HasPrefix(f, "cards/") && strings.HasSuffix(f, ".md") {
			notes++
		}
	}
	if notes != 2 {
		t.Errorf("got %d note files, want 2", notes)
	}
}

// TestExportCreatesMissingFolder checks that a missing export folder is created.
//
// @created-by T012
// @spec FR-001
func TestExportCreatesMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault", "acme-store")

	if _, err := Export(context.Background(), testSnapshot(), dir); err != nil {
		t.Fatalf("Export: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("export folder not created: %v", err)
	}
	noTempFiles(t, dir)
}

// TestExportRenameFailureLeavesNoHalfNote checks that a failure after the
// temp write leaves no target file and no temp file.
//
// @created-by T012
// @spec FR-015
func TestExportRenameFailureLeavesNoHalfNote(t *testing.T) {
	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	renameFile = func(_, _ string) error { return errors.New("injected rename failure") }

	dir := t.TempDir()
	snap := store.ExportSnapshot{Cards: []store.ExportCard{snapCard(1, "Only card", nil)}}

	rep, _ := Export(context.Background(), snap, dir)
	if rep.Written != 0 || rep.Failed != 1 {
		t.Errorf("Written = %d, Failed = %d, want 0 and 1 after a failed write", rep.Written, rep.Failed)
	}
	target := filepath.Join(dir, "cards", "_no-project", CardNoteName("Only card", 1)+".md")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("target exists after failed write: %v", err)
	}
	noTempFiles(t, dir)
	if raw, err := os.ReadFile(filepath.Join(dir, ManifestFile)); err == nil {
		var m Manifest
		if json.Unmarshal(raw, &m) == nil {
			for p, e := range m.Notes {
				if e.State == StateDone {
					t.Errorf("%q is done in the manifest after a failed write", p)
				}
			}
		}
	}
}

// exportSecretToken builds a sample token at run time from parts, so no secret
// scanner sees one literal.
func exportSecretToken(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var b strings.Builder
	for i := range n {
		b.WriteByte(alphabet[(i*7+3)%len(alphabet)])
	}
	return b.String()
}

// TestExportRedactsAtomsAndSourceFields checks that secrets inside atoms (on a
// later line, and as a KEY=value line) and in the record id leave no trace in
// any note or file name (FR-017).
//
// @created-by T013
// @spec FR-017
func TestExportRedactsAtomsAndSourceFields(t *testing.T) {
	multiLine := "hunter2" + "hunter2"
	keyValue := "abcdef" + "123456"
	recordSecret := "ghp_" + exportSecretToken(36)
	typeSecret := "sk-" + exportSecretToken(32)

	atoms, err := json.Marshal([]map[string]string{
		{"type": "fact", "text": "first line\nexport DB_PASS" + "WORD=" + multiLine},
		{"type": "command", "text": "MY_TOK" + "EN=" + keyValue + " run"},
		{"type": typeSecret, "text": "plain"},
	})
	if err != nil {
		t.Fatal(err)
	}
	c := snapCard(1, "Secret card", nil)
	c.Card.AtomsJSON = string(atoms)
	c.Source.RecordID = recordSecret
	c.Source.RecordKind = "kind-" + recordSecret
	c.Card.Type = "decision-" + recordSecret
	c.Card.Namespace = "ns-" + recordSecret
	snap := store.ExportSnapshot{Cards: []store.ExportCard{c}}

	dir := t.TempDir()
	if _, err := Export(context.Background(), snap, dir); err != nil {
		t.Fatalf("Export: %v", err)
	}

	secrets := []string{multiLine, keyValue, recordSecret, typeSecret}
	marker := false
	for _, rel := range walkFiles(t, dir) {
		for _, s := range secrets {
			if strings.Contains(rel, s) {
				t.Errorf("secret left in a file name")
			}
		}
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read note: %v", err)
		}
		for _, s := range secrets {
			if strings.Contains(string(raw), s) {
				t.Errorf("secret value left in file %q", rel)
			}
		}
		if strings.Contains(string(raw), "[REDACTED:") {
			marker = true
		}
	}
	if !marker {
		t.Error("no [REDACTED: marker in any written file")
	}
}

// TestExportBadAtomsJSONNeverLeaks checks that atom JSON that does not parse
// gives no Atoms section, sets BadAtoms and leaks no raw text.
//
// @created-by T013
// @spec FR-017
func TestExportBadAtomsJSONNeverLeaks(t *testing.T) {
	secret := "hunter2" + "hunter2"
	c := snapCard(1, "Broken atoms", nil)
	c.Card.AtomsJSON = `[{"type":"fact","text":"x\nMY_PASS` + `WORD=` + secret
	dir := t.TempDir()
	rep, err := Export(context.Background(), store.ExportSnapshot{Cards: []store.ExportCard{c}}, dir)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if rep.BadAtoms != 1 {
		t.Errorf("BadAtoms = %d, want 1", rep.BadAtoms)
	}
	for _, rel := range walkFiles(t, dir) {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "## Atoms") {
			t.Errorf("file %q leaks raw atom text or has an Atoms section", rel)
		}
	}
}

// loadLinksSnapshot reads the link fixture.
//
// @created-by T016
func loadLinksSnapshot(t *testing.T) store.ExportSnapshot {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "snapshot_links.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var snap store.ExportSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return snap
}

// wikiLinkRe finds the target of every [[target|display]] link.
var wikiLinkRe = regexp.MustCompile(`\[\[([^|\]]+)\|[^\]]*\]\]`)

// TestExportLinksResolve checks that every [[target|...]] of every written
// file has a file <target>.md in the export (SC-002), and that every entity
// and project with a card has one note (FR-007).
//
// @created-by T016
// @spec SC-002
// @spec FR-007
func TestExportLinksResolve(t *testing.T) {
	snap := loadLinksSnapshot(t)
	if len(snap.Cards) != 20 {
		t.Fatalf("fixture has %d cards, want 20", len(snap.Cards))
	}
	dir := t.TempDir()
	rep, err := Export(context.Background(), snap, dir)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	wantNotes := len(snap.Cards) + len(snap.Entities) + len(snap.Projects)
	if rep.Written != wantNotes || rep.Failed != 0 {
		t.Errorf("Written = %d, Failed = %d, want %d and 0", rep.Written, rep.Failed, wantNotes)
	}

	files := walkFiles(t, dir)
	names := map[string]string{} // lower-case note name -> path
	entityNotes, projectNotes, cardNotes := 0, 0, 0
	for _, f := range files {
		switch {
		case strings.HasPrefix(f, "entities/"):
			entityNotes++
		case strings.HasPrefix(f, "projects/"):
			projectNotes++
		case strings.HasPrefix(f, "cards/"):
			cardNotes++
		}
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		name := strings.ToLower(strings.TrimSuffix(f[strings.LastIndex(f, "/")+1:], ".md"))
		if prev, dup := names[name]; dup {
			t.Errorf("note name used twice: %q and %q", prev, f)
		}
		names[name] = f
	}
	if entityNotes != len(snap.Entities) {
		t.Errorf("entity notes = %d, want %d", entityNotes, len(snap.Entities))
	}
	if projectNotes != len(snap.Projects) {
		t.Errorf("project notes = %d, want %d", projectNotes, len(snap.Projects))
	}
	if cardNotes != len(snap.Cards) {
		t.Errorf("card notes = %d, want %d", cardNotes, len(snap.Cards))
	}

	links := 0
	for _, f := range files {
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		for _, m := range wikiLinkRe.FindAllStringSubmatch(string(raw), -1) {
			links++
			if _, ok := names[strings.ToLower(m[1])]; !ok {
				t.Errorf("file %q links to %q, which has no note", f, m[1])
			}
		}
	}
	if links == 0 {
		t.Error("no [[target|...]] link found in any file")
	}
}

// TestExportRedactsNamesBeforeNaming checks that a secret in a card title, an
// entity display name and a project name is in no file name and no file body.
//
// @created-by T016
// @spec FR-017
func TestExportRedactsNamesBeforeNaming(t *testing.T) {
	cardSecret := "ghp_" + exportSecretToken(36)
	entitySecret := "sk-" + exportSecretToken(32)
	projectSecret := "ghp_" + exportSecretToken(37)

	pid := int64(1)
	c := snapCard(1, "Title "+cardSecret, &pid)
	c.EntityIDs = []int64{1}
	snap := store.ExportSnapshot{
		Cards:    []store.ExportCard{c},
		Entities: []store.Entity{{ID: 1, Kind: "tech", Name: "e", DisplayName: "Ent " + entitySecret}},
		Projects: []store.ExportProject{{ID: pid, Slug: "p", Name: "Proj " + projectSecret, Namespace: "personal"}},
	}
	dir := t.TempDir()
	if _, err := Export(context.Background(), snap, dir); err != nil {
		t.Fatalf("Export: %v", err)
	}

	secrets := []string{cardSecret, entitySecret, projectSecret}
	files := walkFiles(t, dir)
	if len(files) < 4 {
		t.Fatalf("got %d files, want card, entity, project and manifest", len(files))
	}
	for _, rel := range files {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		for _, s := range secrets {
			if strings.Contains(rel, s) {
				t.Errorf("secret left in a file name")
			}
			if strings.Contains(string(raw), s) {
				t.Errorf("secret left in file %q", rel)
			}
		}
	}
}

// oldTime is the modification time that tests set on every written file
// before a second run. A rewrite gives the file a new time, so the test sees
// it without a wall-clock sleep.
var oldTime = time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)

// mustExport runs Export and fails the test on a run error.
//
// @created-by T017
func mustExport(t *testing.T, snap store.ExportSnapshot, dir string) Report {
	t.Helper()
	rep, err := Export(context.Background(), snap, dir)
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	return rep
}

// wantCounts checks the five counters of a report.
//
// @created-by T017
func wantCounts(t *testing.T, got Report, written, updated, removed, unchanged, failed int) {
	t.Helper()
	if got.Written != written || got.Updated != updated || got.Removed != removed ||
		got.Unchanged != unchanged || got.Failed != failed {
		t.Errorf("report = written %d, updated %d, removed %d, unchanged %d, failed %d; "+
			"want %d, %d, %d, %d, %d",
			got.Written, got.Updated, got.Removed, got.Unchanged, got.Failed,
			written, updated, removed, unchanged, failed)
	}
}

// setOldTimes sets oldTime on every file of dir except the manifest.
//
// @created-by T017
func setOldTimes(t *testing.T, dir string) {
	t.Helper()
	for _, f := range walkFiles(t, dir) {
		if f == ManifestFile {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.Chtimes(full, oldTime, oldTime); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}
}

// rewrittenFiles returns the sorted files (not the manifest) whose time is no
// longer oldTime, so the export wrote them after setOldTimes.
//
// @created-by T017
func rewrittenFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, f := range walkFiles(t, dir) {
		if f == ManifestFile {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			t.Fatalf("stat: %v", err)
		}
		if !info.ModTime().Equal(oldTime) {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// readRel reads the file rel (slash path) of dir.
//
// @created-by T017
func readRel(t *testing.T, dir, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %q: %v", rel, err)
	}
	return string(raw)
}

// writeRel writes a user file at rel (slash path) of dir.
//
// @created-by T017
func writeRel(t *testing.T, dir, rel, body string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// exists reports whether the path rel of dir exists.
//
// @created-by T017
func exists(dir, rel string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil
}

// findCard returns the export card with the id.
//
// @created-by T017
func findCard(t *testing.T, snap *store.ExportSnapshot, id int64) *store.ExportCard {
	t.Helper()
	for i := range snap.Cards {
		if snap.Cards[i].Card.ID == id {
			return &snap.Cards[i]
		}
	}
	t.Fatalf("card %d not in snapshot", id)
	return nil
}

// dropCard removes the card with the id from the snapshot.
//
// @created-by T017
func dropCard(snap *store.ExportSnapshot, id int64) {
	kept := make([]store.ExportCard, 0, len(snap.Cards))
	for _, c := range snap.Cards {
		if c.Card.ID != id {
			kept = append(kept, c)
		}
	}
	snap.Cards = kept
}

// linkCards adds one link between two cards of the snapshot, seen from both
// sides: outgoing at from, incoming at to.
//
// @created-by T017
func linkCards(t *testing.T, snap *store.ExportSnapshot, from, to int64, rel string) {
	t.Helper()
	f := findCard(t, snap, from)
	f.Links = append(f.Links, store.ExportLink{OtherID: to, Relation: rel, Outgoing: true})
	g := findCard(t, snap, to)
	g.Links = append(g.Links, store.ExportLink{OtherID: from, Relation: rel, Outgoing: false})
}

// cardRelPath returns the path of the note of a card in the snapshot.
//
// @created-by T017
func cardRelPath(t *testing.T, snap store.ExportSnapshot, id int64) string {
	t.Helper()
	c := findCard(t, &snap, id)
	folder := noProjectFolder
	if c.ProjectID != nil {
		for _, p := range snap.Projects {
			if p.ID == *c.ProjectID {
				folder = FolderName(p.Slug)
			}
		}
	}
	return "cards/" + folder + "/" + CardNoteName(c.Card.Title, id) + ".md"
}

// manySnapshot builds n cards over 4 projects and 5 entities. Card i is in
// project i%4+1 and has entity i%5+1. Card i links to card i+1 ("related").
//
// @created-by T017
func manySnapshot(t *testing.T, n int64) store.ExportSnapshot {
	t.Helper()
	snap := store.ExportSnapshot{}
	for k := int64(1); k <= 4; k++ {
		snap.Projects = append(snap.Projects, store.ExportProject{
			ID: k, Slug: fmt.Sprintf("p%d", k), Name: fmt.Sprintf("Project %d", k), Namespace: "personal",
		})
	}
	for k := int64(1); k <= 5; k++ {
		snap.Entities = append(snap.Entities, store.Entity{
			ID: k, Kind: "tech", Name: fmt.Sprintf("entity %d", k), DisplayName: fmt.Sprintf("Entity %d", k),
		})
	}
	for i := int64(1); i <= n; i++ {
		pid := i%4 + 1
		c := snapCard(i, fmt.Sprintf("Card %03d", i), &pid)
		c.EntityIDs = []int64{i%5 + 1}
		snap.Cards = append(snap.Cards, c)
	}
	for i := int64(1); i < n; i++ {
		linkCards(t, &snap, i, i+1, "related")
	}
	return snap
}

// smallSnapshot has 3 cards, 3 entities and 2 projects (8 notes):
// card 1 (project alpha, entities 1 and 3), card 2 (no project, entity 2),
// card 3 (project beta, entity 1). Card 1 links to card 2.
//
// @created-by T017
func smallSnapshot(t *testing.T) store.ExportSnapshot {
	t.Helper()
	alpha, beta := int64(1), int64(2)
	snap := store.ExportSnapshot{
		Cards: []store.ExportCard{
			snapCard(1, "First card", &alpha),
			snapCard(2, "Second card", nil),
			snapCard(3, "Third card", &beta),
		},
		Entities: []store.Entity{
			{ID: 1, Kind: "tech", Name: "one", DisplayName: "Entity One"},
			{ID: 2, Kind: "tech", Name: "two", DisplayName: "Entity Two"},
			{ID: 3, Kind: "tech", Name: "three", DisplayName: "Entity Three"},
		},
		Projects: []store.ExportProject{
			{ID: 1, Slug: "alpha", Name: "Alpha", Namespace: "personal"},
			{ID: 2, Slug: "beta", Name: "Beta", Namespace: "personal"},
		},
	}
	snap.Cards[0].EntityIDs = []int64{1, 3}
	snap.Cards[1].EntityIDs = []int64{2}
	snap.Cards[2].EntityIDs = []int64{1}
	linkCards(t, &snap, 1, 2, "related")
	return snap
}

// sectionLines returns the "- " lines of the section with the heading
// ("Related", "Entities") of a card note.
//
// @created-by T017
func sectionLines(body, heading string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(body, "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			in = line == "## "+heading
		case in && strings.HasPrefix(line, "- "):
			out = append(out, line)
		}
	}
	return out
}

// relatedLine is the expected Related line of a card note.
//
// @created-by T017
func relatedLine(title string, id int64, relation string, incoming bool) string {
	line := "- " + wikiLink(CardNoteName(title, id), title) + " — " + relation
	if incoming {
		line += " (incoming)"
	}
	return line
}

// sameLines fails the test when the two string lists differ.
//
// @created-by T017
func sameLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

// sortedStrings returns the arguments in sorted order.
//
// @created-by T017
func sortedStrings(s ...string) []string {
	sort.Strings(s)
	return s
}

// TestExportSecondRunWritesNothing checks that a second run with the same
// snapshot of 100 cards writes 0 files and keeps every modification time.
//
// @created-by T017
// @spec FR-010
func TestExportSecondRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	snap := manySnapshot(t, 100)
	total := len(snap.Cards) + len(snap.Entities) + len(snap.Projects)

	first := mustExport(t, snap, dir)
	wantCounts(t, first, total, 0, 0, 0, 0)
	setOldTimes(t, dir)

	second := mustExport(t, snap, dir)
	wantCounts(t, second, 0, 0, 0, total, 0)
	if got := rewrittenFiles(t, dir); len(got) != 0 {
		t.Errorf("second run rewrote %d files, first: %v", len(got), got[:min(3, len(got))])
	}
}

// TestExportNewLinkedCardUpdatesOnlyLinkedNote checks SC-003: a new card
// linked to card 5 writes its own note and changes only the note of card 5,
// and both notes hold the right links.
//
// @created-by T017
// @spec SC-003
// @spec FR-010
func TestExportNewLinkedCardUpdatesOnlyLinkedNote(t *testing.T) {
	dir := t.TempDir()
	snap := manySnapshot(t, 100)
	total := len(snap.Cards) + len(snap.Entities) + len(snap.Projects)
	mustExport(t, snap, dir)
	setOldTimes(t, dir)

	pid := int64(1)
	fresh := snapCard(101, "Card 101", &pid)
	fresh.EntityIDs = []int64{1}
	snap.Cards = append(snap.Cards, fresh)
	linkCards(t, &snap, 101, 5, "related")

	rep := mustExport(t, snap, dir)
	wantCounts(t, rep, 1, 1, 0, total-1, 0)

	newRel := cardRelPath(t, snap, 101)
	fiveRel := cardRelPath(t, snap, 5)
	sameLines(t, "rewritten files", rewrittenFiles(t, dir), sortedStrings(newRel, fiveRel))

	sameLines(t, "Related of card 5", sectionLines(readRel(t, dir, fiveRel), "Related"), []string{
		relatedLine("Card 004", 4, "related", true),
		relatedLine("Card 006", 6, "related", false),
		relatedLine("Card 101", 101, "related", true),
	})
	newBody := readRel(t, dir, newRel)
	sameLines(t, "Related of card 101", sectionLines(newBody, "Related"), []string{
		relatedLine("Card 005", 5, "related", false),
	})
	sameLines(t, "Entities of card 101", sectionLines(newBody, "Entities"), []string{
		"- " + wikiLink(EntityNoteName("Entity 1", "tech"), "Entity 1"),
	})
	if want := "Project: " + wikiLink(ProjectNoteName("Project 1"), "Project 1"); !strings.Contains(newBody, want) {
		t.Errorf("card 101 lacks the project line %q", want)
	}
}

// TestExportTitleChangeRenamesNote checks that a new title gives a new file,
// removes the old file and makes the linked cards use the new name.
//
// @created-by T017
// @spec FR-011
// @spec FR-009
func TestExportTitleChangeRenamesNote(t *testing.T) {
	dir := t.TempDir()
	snap := manySnapshot(t, 20)
	total := len(snap.Cards) + len(snap.Entities) + len(snap.Projects)
	oldRel := cardRelPath(t, snap, 10)
	mustExport(t, snap, dir)

	findCard(t, &snap, 10).Card.Title = "Renamed ten"
	newRel := cardRelPath(t, snap, 10)

	rep := mustExport(t, snap, dir)
	// New path written; old path removed; cards 9 and 11 link to it.
	wantCounts(t, rep, 1, 2, 1, total-3, 0)

	if exists(dir, oldRel) {
		t.Errorf("old note %q still exists", oldRel)
	}
	if !exists(dir, newRel) {
		t.Fatalf("new note %q missing", newRel)
	}
	m := LoadManifest(dir)
	if _, ok := m.Notes[oldRel]; ok {
		t.Errorf("manifest still lists the old path")
	}
	if e, ok := m.Notes[newRel]; !ok || e.State != StateDone {
		t.Errorf("manifest entry of the new path = %+v, ok = %v", e, ok)
	}
	oldName := CardNoteName("Card 010", 10)
	sameLines(t, "Related of card 9", sectionLines(readRel(t, dir, cardRelPath(t, snap, 9)), "Related"), []string{
		relatedLine("Card 008", 8, "related", true),
		relatedLine("Renamed ten", 10, "related", false),
	})
	sameLines(t, "Related of card 11", sectionLines(readRel(t, dir, cardRelPath(t, snap, 11)), "Related"), []string{
		relatedLine("Card 012", 12, "related", false),
		relatedLine("Renamed ten", 10, "related", true),
	})
	for _, id := range []int64{9, 11} {
		if strings.Contains(readRel(t, dir, cardRelPath(t, snap, id)), oldName) {
			t.Errorf("card %d still links to the old name", id)
		}
	}
}

// TestExportProjectMoveRemovesEmptyFolder checks that a card that moves to
// another project moves its note, and that the old project folder and the
// old project note go away when nothing is left in them.
//
// @created-by T017
// @spec FR-011
func TestExportProjectMoveRemovesEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	oldRel := cardRelPath(t, snap, 1)
	mustExport(t, snap, dir)

	// Card 1 moves to beta; alpha has no card left, so it leaves the snapshot.
	beta := int64(2)
	findCard(t, &snap, 1).ProjectID = &beta
	snap.Projects = snap.Projects[1:]
	newRel := cardRelPath(t, snap, 1)

	rep := mustExport(t, snap, dir)
	// New card path; old card path and alpha project note removed.
	wantCounts(t, rep, 1, 0, 2, 6, 0)

	if exists(dir, oldRel) {
		t.Errorf("old note %q still exists", oldRel)
	}
	if exists(dir, "cards/alpha") {
		t.Errorf("empty folder cards/alpha was not removed")
	}
	if exists(dir, "projects/"+ProjectNoteName("Alpha")+".md") {
		t.Errorf("note of the project without cards still exists")
	}
	body := readRel(t, dir, newRel)
	if want := "Project: " + wikiLink(ProjectNoteName("Beta"), "Beta"); !strings.Contains(body, want) {
		t.Errorf("moved note lacks the project line %q", want)
	}
	if !strings.Contains(body, `project: "beta"`) {
		t.Errorf("moved note lacks the project property")
	}
	if !exists(dir, "cards") {
		t.Errorf("the cards folder itself must stay")
	}
}

// TestExportKeepsFolderWithUserFile checks that an export folder that still
// holds a user file is not removed (FR-012).
//
// @created-by T017
// @spec FR-012
func TestExportKeepsFolderWithUserFile(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	oldRel := cardRelPath(t, snap, 1)
	mustExport(t, snap, dir)
	writeRel(t, dir, "cards/alpha/mine.md", "user text")

	beta := int64(2)
	findCard(t, &snap, 1).ProjectID = &beta
	snap.Projects = snap.Projects[1:]
	mustExport(t, snap, dir)

	if exists(dir, oldRel) {
		t.Errorf("old note %q still exists", oldRel)
	}
	if got := readRel(t, dir, "cards/alpha/mine.md"); got != "user text" {
		t.Errorf("user file changed: %q", got)
	}
}

// TestExportDeletedCardRemovesNotes checks FR-011: a deleted card removes its
// note, and an entity and a project that have no card any more lose their
// notes. The linked card drops the link.
//
// @created-by T017
// @spec FR-011
func TestExportDeletedCardRemovesNotes(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	cardRel := cardRelPath(t, snap, 1)
	entityRel := "entities/" + EntityNoteName("Entity Three", "tech") + ".md"
	projectRel := "projects/" + ProjectNoteName("Alpha") + ".md"
	mustExport(t, snap, dir)

	dropCard(&snap, 1)
	snap.Entities = snap.Entities[:2] // entity 3 only belonged to card 1
	snap.Projects = snap.Projects[1:] // alpha only had card 1
	// The card is gone, so card 2 loses the incoming link too.
	findCard(t, &snap, 2).Links = nil

	rep := mustExport(t, snap, dir)
	// Removed: card 1, entity 3, project alpha. Updated: card 2 loses its link.
	wantCounts(t, rep, 0, 1, 3, 4, 0)

	for _, rel := range []string{cardRel, entityRel, projectRel} {
		if exists(dir, rel) {
			t.Errorf("note %q still exists", rel)
		}
		if _, ok := LoadManifest(dir).Notes[rel]; ok {
			t.Errorf("manifest still lists %q", rel)
		}
	}
	body := readRel(t, dir, cardRelPath(t, snap, 2))
	if got := sectionLines(body, "Related"); len(got) != 0 {
		t.Errorf("card 2 still has Related lines: %q", got)
	}
	if strings.Contains(body, CardNoteName("First card", 1)) {
		t.Errorf("card 2 still links to the deleted card")
	}
}

// TestExportUserDeletedFileIsWrittenAgain checks that a note that the user
// deleted comes back and counts as Updated (the path is in the manifest).
//
// @created-by T017
// @spec FR-010
func TestExportUserDeletedFileIsWrittenAgain(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	rel := cardRelPath(t, snap, 3)
	mustExport(t, snap, dir)
	want := readRel(t, dir, rel)
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}

	rep := mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 1, 0, 7, 0)
	if got := readRel(t, dir, rel); got != want {
		t.Errorf("rewritten note differs from the first export")
	}
}

// TestExportUserFilesSurviveTenRuns checks SC-007: user files inside and next
// to the export stay unchanged over 10 runs that rename a note every time.
//
// @created-by T017
// @spec SC-007
// @spec FR-012
func TestExportUserFilesSurviveTenRuns(t *testing.T) {
	dir := t.TempDir()
	user := map[string]string{
		"cards/my-note.md":              "my cards note",
		"cards/_no-project/own.md":      "own text",
		"cards/alpha/side.md":           "side text",
		"projects/my-project.md":        "my project note",
		"entities/mine.md":              "my entity note",
		"top-level.md":                  "export root file",
		"Daily/2026-11-12.md":           "daily note",
		"cards/unrelated/.gitkeep":      "",
		"cards/_no-project/card (c2).x": "almost a card",
	}
	for rel, body := range user {
		writeRel(t, dir, rel, body)
	}

	snap := smallSnapshot(t)
	for run := range 10 {
		findCard(t, &snap, 2).Card.Title = fmt.Sprintf("Second card v%d", run%2)
		rep := mustExport(t, snap, dir)
		if rep.Failed != 0 {
			t.Fatalf("run %d: Failed = %d", run, rep.Failed)
		}
		for rel, body := range user {
			if got := readRel(t, dir, rel); got != body {
				t.Fatalf("run %d: user file %q changed to %q", run, rel, got)
			}
		}
	}
	// The title switched on every run: one note per name must not pile up.
	count := 0
	for _, f := range walkFiles(t, dir) {
		if strings.HasPrefix(f, "cards/_no-project/Second card") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("got %d notes of card 2, want 1", count)
	}
}

// TestExportUserEditIsOverwrittenOnlyOnChange checks FR-009b: a user edit in
// an exported note stays while the note content is the same, and the note is
// overwritten when its content changes.
//
// @created-by T017
// @spec FR-009b
func TestExportUserEditIsOverwrittenOnlyOnChange(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	relA := cardRelPath(t, snap, 1)
	relB := cardRelPath(t, snap, 3)
	mustExport(t, snap, dir)
	writeRel(t, dir, relA, readRel(t, dir, relA)+"\nuser edit A\n")
	writeRel(t, dir, relB, readRel(t, dir, relB)+"\nuser edit B\n")

	rep := mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 0, 0, 8, 0)
	if !strings.Contains(readRel(t, dir, relA), "user edit A") {
		t.Errorf("an unchanged note lost the user edit")
	}

	findCard(t, &snap, 1).Card.Summary = "A new summary"
	rep = mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 1, 0, 7, 0)
	bodyA := readRel(t, dir, relA)
	if strings.Contains(bodyA, "user edit A") || !strings.Contains(bodyA, "A new summary") {
		t.Errorf("the changed note was not overwritten: %q", bodyA)
	}
	if !strings.Contains(readRel(t, dir, relB), "user edit B") {
		t.Errorf("an unchanged note lost the user edit")
	}
}

// TestExportLostManifestGivesFullRewrite checks FR-019: with no manifest, or
// a manifest that does not parse, the next run writes every note again.
//
// @created-by T017
// @spec FR-019
func TestExportLostManifestGivesFullRewrite(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, dir string){
		"missing": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, ManifestFile)); err != nil {
				t.Fatal(err)
			}
		},
		"corrupt": func(t *testing.T, dir string) { writeRel(t, dir, ManifestFile, "{not json") },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			snap := smallSnapshot(t)
			rel := cardRelPath(t, snap, 1)
			mustExport(t, snap, dir)
			writeRel(t, dir, rel, readRel(t, dir, rel)+"\nuser edit\n")
			setOldTimes(t, dir)
			damage(t, dir)

			rep := mustExport(t, snap, dir)
			wantCounts(t, rep, 8, 0, 0, 0, 0)
			if got := rewrittenFiles(t, dir); len(got) != 8 {
				t.Errorf("rewrote %d files, want 8: %v", len(got), got)
			}
			if strings.Contains(readRel(t, dir, rel), "user edit") {
				t.Errorf("the edited note was not rewritten")
			}
			m := LoadManifest(dir)
			if len(m.Notes) != 8 {
				t.Errorf("manifest has %d notes, want 8", len(m.Notes))
			}
			for p, e := range m.Notes {
				if e.State != StateDone {
					t.Errorf("%q state = %q", p, e.State)
				}
			}
		})
	}
}

// TestExportRemovesStalePendingPath checks that a pending path from a crashed
// run, which is not planned any more, is removed with its file.
//
// @created-by T017
// @spec FR-011
// @spec FR-012
func TestExportRemovesStalePendingPath(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	mustExport(t, snap, dir)

	ghost := "cards/_no-project/Ghost (c99).md"
	writeRel(t, dir, ghost, "half of a crashed export")
	m := LoadManifest(dir)
	m.Notes[ghost] = ManifestEntry{Kind: "card", Key: "card:99", State: StatePending}
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}

	rep := mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 0, 1, 8, 0)
	if exists(dir, ghost) {
		t.Errorf("the stale pending file still exists")
	}
	if _, ok := LoadManifest(dir).Notes[ghost]; ok {
		t.Errorf("the manifest still lists the stale pending path")
	}
}

// TestExportWriteFailureKeepsOldHashAndRetries checks FR-016: a failed write
// counts as Failed, keeps the old hash in the manifest, does not stop the
// other notes, and the next run writes the note again.
//
// @created-by T017
// @spec FR-016
func TestExportWriteFailureKeepsOldHashAndRetries(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	failRel := cardRelPath(t, snap, 3)
	okRel := cardRelPath(t, snap, 2)
	mustExport(t, snap, dir)
	oldHash := LoadManifest(dir).Notes[failRel].Hash
	oldBody := readRel(t, dir, failRel)
	if oldHash == "" {
		t.Fatal("first run left no hash")
	}

	findCard(t, &snap, 3).Card.Summary = "Changed three"
	findCard(t, &snap, 2).Card.Summary = "Changed two"

	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	failPath := filepath.FromSlash(failRel)
	renameFile = func(from, to string) error {
		if strings.HasSuffix(to, failPath) {
			return errors.New("injected rename failure")
		}
		return orig(from, to)
	}

	rep := mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 1, 0, 6, 1)
	noTempFiles(t, dir)
	m := LoadManifest(dir)
	if got := m.Notes[failRel].Hash; got != oldHash {
		t.Errorf("failed note hash = %q, want the old hash %q", got, oldHash)
	}
	if got := readRel(t, dir, failRel); got != oldBody {
		t.Errorf("the failed note changed on disk")
	}
	if !strings.Contains(readRel(t, dir, okRel), "Changed two") {
		t.Errorf("the other note was not written after the failure")
	}
	if e := m.Notes[okRel]; e.State != StateDone || e.Hash == "" {
		t.Errorf("the written note entry = %+v", e)
	}

	renameFile = orig
	rep = mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 1, 0, 7, 0)
	if !strings.Contains(readRel(t, dir, failRel), "Changed three") {
		t.Errorf("the retry did not write the note")
	}
	if got := LoadManifest(dir).Notes[failRel]; got.State != StateDone || got.Hash == oldHash {
		t.Errorf("manifest entry after the retry = %+v", got)
	}
}

// diskNameHas reports whether the folder holding rel lists the exact name of
// every path element of rel. It checks the real casing on disk, because on a
// case-insensitive file system os.Stat accepts any casing.
//
// @created-by phase-5-review
func diskNameHas(t *testing.T, dir, rel string) bool {
	t.Helper()
	cur := dir
	for _, want := range strings.Split(rel, "/") {
		entries, err := os.ReadDir(cur)
		if err != nil {
			t.Fatalf("read dir: %v", err)
		}
		found := false
		for _, e := range entries {
			if e.Name() == want {
				found = true
			}
		}
		if !found {
			return false
		}
		cur = filepath.Join(cur, want)
	}
	return true
}

// TestExportCaseOnlyRenameKeepsNote checks that a case-only name change keeps
// the note. On a case-insensitive file system the old and the new path are one
// file; the run must not remove the note it just wrote, the note must have the
// new casing, and the next run must change nothing.
//
// @created-by phase-5-review
// @spec FR-008
// @spec FR-011
func TestExportCaseOnlyRenameKeepsNote(t *testing.T) {
	cases := []struct {
		name   string
		change func(t *testing.T, snap *store.ExportSnapshot)
		card   int64
	}{
		{"title", func(t *testing.T, snap *store.ExportSnapshot) {
			findCard(t, snap, 3).Card.Title = "THIRD CARD"
		}, 3},
		{"slug", func(_ *testing.T, snap *store.ExportSnapshot) {
			snap.Projects[1].Slug = "BETA"
		}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			snap := smallSnapshot(t)
			total := len(snap.Cards) + len(snap.Entities) + len(snap.Projects)
			oldRel := cardRelPath(t, snap, tc.card)
			mustExport(t, snap, dir)

			tc.change(t, &snap)
			newRel := cardRelPath(t, snap, tc.card)
			if newRel == oldRel {
				t.Fatalf("test bug: path did not change")
			}
			rep := mustExport(t, snap, dir)
			if rep.Failed != 0 {
				t.Errorf("Failed = %d, want 0", rep.Failed)
			}
			if !exists(dir, newRel) {
				t.Fatalf("note %q missing after a case-only rename", newRel)
			}
			if !strings.Contains(readRel(t, dir, newRel), "---") {
				t.Errorf("note %q is not readable", newRel)
			}
			if !diskNameHas(t, dir, newRel) {
				t.Errorf("note %q does not have the new casing on disk", newRel)
			}
			if m := LoadManifest(dir); m.Notes[newRel].State != StateDone {
				t.Errorf("manifest entry of %q = %+v, want done", newRel, m.Notes[newRel])
			}

			rep = mustExport(t, snap, dir)
			wantCounts(t, rep, 0, 0, 0, total, 0)
			if !exists(dir, newRel) || !diskNameHas(t, dir, newRel) {
				t.Errorf("note %q lost after the next run", newRel)
			}
		})
	}
}

// TestExportFailureReportHoldsKindAndIDOnly checks that a failed note gives
// one Failure with its kind, id and error class, and that the Failure holds
// no path, no title and no error text (R12, FR-016).
//
// @created-by phase-5-review
// @spec FR-016
func TestExportFailureReportHoldsKindAndIDOnly(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	mustExport(t, snap, dir)
	findCard(t, &snap, 3).Card.Summary = "Changed three"

	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	failPath := filepath.FromSlash(cardRelPath(t, snap, 3))
	renameFile = func(from, to string) error {
		if strings.HasSuffix(to, failPath) {
			return fmt.Errorf("rename %s: %w", to, fs.ErrPermission)
		}
		return orig(from, to)
	}

	rep := mustExport(t, snap, dir)
	if len(rep.Failures) != 1 {
		t.Fatalf("Failures = %+v, want 1", rep.Failures)
	}
	f := rep.Failures[0]
	if f.Kind != "card" || f.ID != 3 || f.Class != "permission" {
		t.Errorf("Failure = %+v, want kind card, id 3, class permission", f)
	}
	got := fmt.Sprintf("%+v", rep.Failures)
	for _, banned := range []string{"Third", "Changed", ".md", string(filepath.Separator), "cards"} {
		if strings.Contains(got, banned) {
			t.Errorf("Failures hold %q: %s", banned, got)
		}
	}
}

// TestErrorClass checks the stable classes and that a wrapped error gives the
// class of its cause, not of its wrapper.
//
// @created-by phase-5-review
// @spec FR-016
func TestErrorClass(t *testing.T) {
	type custom struct{ error }
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"permission", fmt.Errorf("a: %w", &fs.PathError{Op: "open", Path: "/x", Err: fs.ErrPermission}), "permission"},
		{"not_exist", fmt.Errorf("a: %w", fs.ErrNotExist), "not_exist"},
		{"canceled", fmt.Errorf("a: %w", context.Canceled), "canceled"},
		{"deadline", fmt.Errorf("a: %w", context.DeadlineExceeded), "canceled"},
		{"unsafe", fmt.Errorf("a: %w", errUnsafePath), "unsafe_path"},
		{"innermost", fmt.Errorf("a: %w", fmt.Errorf("b: %w", custom{errors.New("secret text")})), "obsidian.custom"},
	}
	for _, tc := range cases {
		if got := ErrorClass(tc.err); got != tc.want {
			t.Errorf("%s: class = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// guardSetup exports smallSnapshot into parent/export and plants user files
// outside the export folder. It returns the folder, the snapshot, the note
// count and the user folder.
//
// @created-by phase-5-review
func guardSetup(t *testing.T) (dir string, snap store.ExportSnapshot, total int, userDir string) {
	t.Helper()
	parent := t.TempDir()
	dir = filepath.Join(parent, "export")
	snap = smallSnapshot(t)
	total = len(snap.Cards) + len(snap.Entities) + len(snap.Projects)
	mustExport(t, snap, dir)
	userDir = filepath.Join(parent, "userfolder")
	for _, f := range []string{
		filepath.Join(parent, "outside.md"), filepath.Join(parent, "x.md"),
		filepath.Join(parent, "abs.md"), filepath.Join(userDir, "a.md"),
	} {
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("user data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, snap, total, userDir
}

// runGuards puts the bad manifest paths (rel -> file that must survive) into
// the manifest, runs Export and checks that every file survives, every entry
// counts as Failed and leaves the manifest.
//
// @created-by phase-5-review
func runGuards(t *testing.T, dir string, snap store.ExportSnapshot, total int, bad map[string]string) {
	t.Helper()
	m := LoadManifest(dir)
	for rel := range bad {
		m.Notes[rel] = ManifestEntry{Kind: "card", Key: "card:77", Hash: "h", State: StateDone}
	}
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	rep := mustExport(t, snap, dir)
	wantCounts(t, rep, 0, 0, 0, total, len(bad))
	if len(rep.Failures) != len(bad) {
		t.Errorf("Failures = %d, want %d", len(rep.Failures), len(bad))
	}
	after := LoadManifest(dir)
	for rel, target := range bad {
		if raw, err := os.ReadFile(target); err != nil || len(raw) == 0 {
			t.Errorf("target of %q changed or gone: %v", rel, err)
		}
		if _, ok := after.Notes[rel]; ok {
			t.Errorf("manifest still lists the unsafe path %q", rel)
		}
	}
}

// TestExportRemovalGuards checks that a hand-edited manifest cannot make the
// export remove a file outside its folder or a folder (FR-012, SC-007). Each
// bad entry counts as Failed and leaves the manifest.
//
// @created-by phase-5-review
// @spec FR-012
func TestExportRemovalGuards(t *testing.T) {
	dir, snap, total, _ := guardSetup(t)
	parent := filepath.Dir(dir)
	writeRel(t, dir, "cards/mine/user.md", "user file in a folder")
	bad := map[string]string{
		"../outside.md": filepath.Join(parent, "outside.md"),
		filepath.ToSlash(filepath.Join(parent, "abs.md")): filepath.Join(parent, "abs.md"),
		"cards/../../x.md": filepath.Join(parent, "x.md"),
		"cards/mine":       filepath.Join(dir, "cards", "mine", "user.md"),
		`cards\..\..\x.md`: filepath.Join(parent, "x.md"),
	}
	runGuards(t, dir, snap, total, bad)
}

// TestExportRemovalGuardsSymlink checks that a manifest path that is a link,
// or lies behind a link to a folder outside, is never removed. It skips when
// the machine cannot create symbolic links.
//
// @created-by phase-5-review
// @spec FR-012
func TestExportRemovalGuardsSymlink(t *testing.T) {
	dir, snap, total, userDir := guardSetup(t)
	parent := filepath.Dir(dir)
	if err := os.Symlink(filepath.Join(parent, "outside.md"), filepath.Join(dir, "cards", "link.md")); err != nil {
		t.Skipf("cannot create symbolic links here: %v", err)
	}
	if err := os.Symlink(userDir, filepath.Join(dir, "cards", "linkdir")); err != nil {
		t.Skipf("cannot create symbolic links here: %v", err)
	}
	runGuards(t, dir, snap, total, map[string]string{
		"cards/link.md":      filepath.Join(parent, "outside.md"),
		"cards/linkdir/a.md": filepath.Join(userDir, "a.md"),
	})
}

// TestExportRemovalGuardsJunction checks that a manifest path behind a
// Windows junction to a folder outside is never removed. A junction needs no
// privilege. It skips on other systems.
//
// @created-by phase-5-review
// @spec FR-012
func TestExportRemovalGuardsJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions exist only on Windows")
	}
	dir, snap, total, userDir := guardSetup(t)
	link := filepath.Join(dir, "cards", "junction")
	if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", link, userDir).CombinedOutput(); err != nil {
		t.Skipf("cannot create a junction here: %v: %s", err, out)
	}
	runGuards(t, dir, snap, total, map[string]string{
		"cards/junction/a.md": filepath.Join(userDir, "a.md"),
	})
}

// TestExportPlannedPathThatIsAFolderIsNotUnchanged checks that a folder in
// the place of a planned note is never counted as an unchanged note.
//
// @created-by phase-5-review
// @spec FR-010
func TestExportPlannedPathThatIsAFolderIsNotUnchanged(t *testing.T) {
	dir := t.TempDir()
	snap := smallSnapshot(t)
	total := len(snap.Cards) + len(snap.Entities) + len(snap.Projects)
	rel := cardRelPath(t, snap, 2)
	mustExport(t, snap, dir)

	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.Remove(full); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(full, 0o750); err != nil {
		t.Fatal(err)
	}
	writeRel(t, dir, rel+"/keep.md", "user file")

	rep := mustExport(t, snap, dir)
	if rep.Unchanged != total-1 {
		t.Errorf("Unchanged = %d, want %d (the folder is not a note)", rep.Unchanged, total-1)
	}
	if !exists(dir, rel+"/keep.md") {
		t.Errorf("the user file in the folder is gone")
	}
}
