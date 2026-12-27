package store

import (
	"slices"
	"testing"
)

// TestFrontmatterErrors checks that only active files with a frontmatter_error
// are listed, ordered by path.
//
// @created-by T037
// @spec FR-034
func TestFrontmatterErrors(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	add := func(path, meta, state string) {
		t.Helper()

		u := testDocUpdate(src, "text of "+path)
		u.Path, u.File.Path, u.MetaJSON, u.File.State = path, path, meta, state
		applyDoc(ctx, t, s, u)
	}

	add("b.md", `{"frontmatter_error":"3:1"}`, "active")
	add("a.md", `{"frontmatter_error":"2:5"}`, "active")
	add("ok.md", `{"frontmatter":{"title":"T"}}`, "active")
	add("none.md", `{}`, "active")
	add("gone.md", `{"frontmatter_error":"1:1"}`, "gone")

	got, err := s.FrontmatterErrors(ctx, src)
	if err != nil {
		t.Fatalf("FrontmatterErrors: %v", err)
	}

	if want := []string{"a.md:2:5", "b.md:3:1"}; !slices.Equal(got, want) {
		t.Errorf("FrontmatterErrors = %v, want %v", got, want)
	}
}
