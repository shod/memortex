package obsidian

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadManifestFallsBackToEmpty checks that a missing file, bad JSON and
// another version all give an empty manifest.
//
// @created-by T013
// @spec FR-019
func TestLoadManifestFallsBackToEmpty(t *testing.T) {
	cases := []struct {
		name    string
		content string // empty means no file
	}{
		{"missing", ""},
		{"bad json", "{not json"},
		{"other version", `{"version": 99, "notes": {"a.md": {"kind":"card","key":"card:1","hash":"x","state":"done"}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.content != "" {
				if err := os.WriteFile(filepath.Join(dir, ManifestFile), []byte(tc.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			m := LoadManifest(dir)
			if m.Version != ManifestVersion || m.Notes == nil || len(m.Notes) != 0 {
				t.Errorf("got %+v, want an empty manifest", m)
			}
		})
	}
}

// TestSaveLoadManifestRoundTrip checks save then load and that no temp file stays.
//
// @created-by T013
// @spec FR-012
func TestSaveLoadManifestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m := newManifest()
	const path = "cards/x/A (c1).md"
	m.Notes[path] = ManifestEntry{Kind: "card", Key: "card:1", Hash: "h", State: StateDone}
	if err := SaveManifest(dir, m); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	got := LoadManifest(dir)
	if got.Notes[path] != m.Notes[path] {
		t.Errorf("round trip: got %+v", got.Notes[path])
	}
	noTempFiles(t, dir)
}
