package brainsync

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/shod/memortex/internal/store/storetest"
)

// badFilesLayout lists the notes of the foreign folder in TestBadFilesDoNotStopTheRun:
// the fixture, the path inside the instance folder, and the warning kind (empty
// for a good file).
var badFilesLayout = []struct {
	fixture string
	rel     string
	kind    string
}{
	{"good/card_full.note", "cards/scribe/good_full.md", ""},
	{"good/card_no_project.note", "cards/good_no_project.md", ""},
	{"partial/body_cut.note", "cards/scribe/partial_cut.md", WarnPartial},
	{"partial/body_changed.note", "cards/scribe/partial_changed.md", WarnPartial},
	{"badfm/bad_uid.note", "cards/scribe/badfm_uid.md", WarnBadFrontmatter},
	{"badfm/no_frontmatter.note", "cards/scribe/badfm_none.md", WarnBadFrontmatter},
	{"unknownformat/format_2.note", "cards/scribe/unknown_format.md", WarnUnknownFormat},
}

// badFilesPlaceholderRel is the note that the test treats as a cloud placeholder.
const badFilesPlaceholderRel = "cards/scribe/placeholder.md"

// TestBadFilesDoNotStopTheRun runs the exchange on a foreign folder with good,
// partial, placeholder, bad frontmatter and unknown format files (SC-006). The
// run imports every good file, shows one warning for each bad file and never
// returns an error. A second run imports nothing new and returns no error.
//
// @created-by T060
// @spec FR-015
func TestBadFilesDoNotStopTheRun(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	foreign := scanTestForeign()
	self := Instance{ID: instanceBID, Name: "beta"}
	s := storetest.NewWithInstance(t, self.ID)

	dir := writeScanHeader(t, syncDir, foreign)
	for _, f := range badFilesLayout {
		copyScanFixture(t, f.fixture, filepath.Join(dir, filepath.FromSlash(f.rel)), scanTestMTime)
	}
	// A cloud placeholder has no content on disk; the scan must never open it.
	placeholder := filepath.Join(dir, filepath.FromSlash(badFilesPlaceholderRel))
	writeScanFile(t, placeholder, nil)
	old := isPlaceholder
	isPlaceholder = func(path string) (bool, error) { return path == placeholder, nil }
	t.Cleanup(func() { isPlaceholder = old })

	wantKinds := map[string][]string{}
	wantGood := 0
	for _, f := range badFilesLayout {
		if f.kind == "" {
			wantGood++
			continue
		}
		wantKinds[f.kind] = append(wantKinds[f.kind], f.rel)
	}
	wantKinds[WarnPlaceholder] = []string{badFilesPlaceholderRel}
	wantTotal := 0
	for _, rels := range wantKinds {
		wantTotal += len(rels)
	}

	check := func(label string, wantCreated, wantUnchanged int) {
		t.Helper()
		rep, err := Run(ctx, exchangeDeps(s, self, syncDir))
		if err != nil {
			t.Fatalf("%s: Run returned an error: %v", label, err)
		}
		if rep.Import.Created != wantCreated || rep.Import.Updated != 0 || rep.Import.Unchanged != wantUnchanged {
			t.Errorf("%s: import = %+v, want created %d, unchanged %d and updated 0", label, rep.Import, wantCreated, wantUnchanged)
		}
		// Every bad file is skipped with a warning and counted (FR-020, FR-021).
		if rep.SkippedBad != wantTotal {
			t.Errorf("%s: SkippedBad = %d, want %d", label, rep.SkippedBad, wantTotal)
		}
		if len(rep.Warnings) != wantTotal {
			t.Errorf("%s: %d warnings, want %d: %+v", label, len(rep.Warnings), wantTotal, rep.Warnings)
		}
		for kind, rels := range wantKinds {
			var got []string
			for _, w := range rep.Warnings {
				if w.Kind == kind {
					got = append(got, w.RelPath)
				}
			}
			want := slices.Clone(rels)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s warnings for %v, want %v", label, kind, got, want)
			}
		}
	}

	check("first run", wantGood, 0)
	if got := len(importedCards(t, s, foreign.ID)); got != wantGood {
		t.Errorf("store holds %d cards of the foreign instance, want %d", got, wantGood)
	}
	check("second run", 0, wantGood)
	if got := len(importedCards(t, s, foreign.ID)); got != wantGood {
		t.Errorf("store holds %d cards of the foreign instance after the second run, want %d", got, wantGood)
	}
}
