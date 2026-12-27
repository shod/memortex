package bundle

import (
	"path/filepath"
	"testing"
)

// exampleBundle is the Spec Kit example bundle of feature 032. The test keeps it valid when the
// file format changes.
var exampleBundle = filepath.Join("..", "..", "specs", "032-bundles-and-profiles", "example")

// TestSpecKitExampleBundleLoads checks that the example bundle loads with no problems, that every
// profile is active, and that the rules pick the expected profile for typical Spec Kit paths.
//
// @created-by EXAMPLE-032
func TestSpecKitExampleBundleLoads(t *testing.T) {
	snap := Load(exampleBundle, map[string]string{"team-notes": t.TempDir()})
	if snap.State != StateOK || len(snap.Problems) > 0 {
		t.Fatalf("snapshot state = %q, problems = %v", snap.State, snap.Problems)
	}

	c := LoadCatalog(exampleBundle)
	if len(c.Problems) > 0 {
		t.Fatalf("catalog problems: %v", c.Problems)
	}
	for _, id := range []string{"spec", "plan", "tasks", "contract", "review", "quickstart", "product"} {
		p, ok := c.Profiles[id]
		if !ok || p.State != ProfileActive {
			t.Errorf("profile %q: present = %v, state = %q", id, ok, p.State)
		}
	}
	if p := c.Profiles["spec"]; p.Layer != LayerBundle || p.Version != 2 {
		t.Errorf("spec: layer = %q, version = %d, want the bundle override v2", p.Layer, p.Version)
	}
	if d := c.Types["decision"]; d.Layer != LayerBundle {
		t.Errorf("decision type layer = %q, want the bundle override", d.Layer)
	}

	cases := map[string]string{
		"specs/032-bundles-and-profiles/spec.md":                   "spec",
		"specs/032-bundles-and-profiles/research.md":               "plan",
		"specs/032-bundles-and-profiles/tasks.md":                  "tasks",
		"specs/032-bundles-and-profiles/contracts/bundle-files.md": "contract",
		"specs/032-bundles-and-profiles/reviews/phase-7-review.md": "review",
		"specs/032-bundles-and-profiles/checklists/manual.md":      "quickstart",
		"docs/prd.md":            "product",
		"docs/adr/0001-store.md": "plan",
		"README.md":              DefaultProfileID,
	}
	for path, want := range cases {
		got, _ := c.Resolve(path)
		if got.ID != want {
			t.Errorf("Resolve(%q) = %q, want %q", path, got.ID, want)
		}
	}
}
