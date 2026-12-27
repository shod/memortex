package bundle

import "testing"

// TestLoadCatalogProfileKeepsSourceFileAndVersionPos checks that a profile keeps the
// bundle-relative path of its file and the position of its profile_version value, also when the
// file name differs from the id and when the profile comes from a pack.
//
// @created-by REVIEW-FIX-032
func TestLoadCatalogProfileKeepsSourceFileAndVersionPos(t *testing.T) {
	root := writeCatalogBundle(t, map[string]string{
		"profiles/ops-runbook.yaml":         profileYAML("runbook", "4", "", "Runbook.", "[note]"),
		"packs/base/profiles/meetings.yaml": "version: 1\nid: meeting\ntitle: Meetings\nprofile_version: 2\ninstructions: Meet.\ncard_types: [note]\n",
	})
	writePacksList(t, root, "base")
	c := LoadCatalog(root)
	if len(c.Problems) != 0 {
		t.Fatalf("problems = %v, want none", c.Problems)
	}
	cases := []struct {
		id, file  string
		line, col int
	}{
		{"runbook", "profiles/ops-runbook.yaml", 3, 18},
		{"meeting", "packs/base/profiles/meetings.yaml", 4, 18},
	}
	for _, w := range cases {
		p, ok := c.Profiles[w.id]
		if !ok {
			t.Fatalf("no profile %q in %v", w.id, c.Profiles)
		}
		if p.File != w.file || p.VersionLine != w.line || p.VersionColumn != w.col {
			t.Errorf("%s: source = %s:%d:%d, want %s:%d:%d",
				w.id, p.File, p.VersionLine, p.VersionColumn, w.file, w.line, w.col)
		}
	}
}
