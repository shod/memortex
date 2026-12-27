package markdown

import (
	"reflect"
	"strings"
	"testing"
)

// frontmatterBlockLimit is the largest allowed frontmatter block (research R7).
const frontmatterBlockLimit = 64 * 1024

// TestFrontmatterFull checks that all five keys keep their YAML types and that
// the body has no block.
//
// @created-by T033
func TestFrontmatterFull(t *testing.T) {
	fm, body, problem := SplitFrontmatter(readTestdata(t, "frontmatter/full.md"))
	if problem != nil {
		t.Fatalf("problem = %+v, want nil", problem)
	}
	want := map[string]any{
		"title":            "Full Note",
		"tags":             []any{"alpha", "beta"},
		"owner":            "olga",
		"status":           "active",
		"next_action_date": "2026-12-01",
	}
	if !reflect.DeepEqual(fm, want) {
		t.Errorf("fm = %#v, want %#v", fm, want)
	}
	if got := strings.TrimSpace(body); got != "# Body\n\nBody text." {
		t.Errorf("body = %q, want the text after the block", body)
	}
}

// TestFrontmatterDotsCloser checks that a closing "..." line ends the block.
//
// @created-by T033
func TestFrontmatterDotsCloser(t *testing.T) {
	fm, body, problem := SplitFrontmatter("---\ntitle: Dots\n...\nBody text.\n")
	if problem != nil {
		t.Fatalf("problem = %+v, want nil", problem)
	}
	if !reflect.DeepEqual(fm, map[string]any{"title": "Dots"}) {
		t.Errorf("fm = %#v", fm)
	}
	if strings.TrimSpace(body) != "Body text." {
		t.Errorf("body = %q", body)
	}
}

// TestFrontmatterNone checks that a file without a block gives a nil map and
// the full body.
//
// @created-by T033
func TestFrontmatterNone(t *testing.T) {
	raw := readTestdata(t, "frontmatter/none.md")
	fm, body, problem := SplitFrontmatter(raw)
	if problem != nil {
		t.Fatalf("problem = %+v, want nil", problem)
	}
	if fm != nil {
		t.Errorf("fm = %#v, want nil", fm)
	}
	if body != raw {
		t.Errorf("body = %q, want the full file", body)
	}
}

// TestFrontmatterBroken checks that invalid YAML gives a problem on line 3
// with a column, and the body after the block stays.
//
// @created-by T033
func TestFrontmatterBroken(t *testing.T) {
	fm, body, problem := SplitFrontmatter(readTestdata(t, "frontmatter/broken.md"))
	if problem == nil {
		t.Fatal("problem = nil, want a problem")
	}
	if problem.Line != 3 {
		t.Errorf("problem.Line = %d, want 3", problem.Line)
	}
	if problem.Column < 1 {
		t.Errorf("problem.Column = %d, want 1 or more", problem.Column)
	}
	if problem.Message == "" {
		t.Error("problem.Message is empty")
	}
	if fm != nil {
		t.Errorf("fm = %#v, want nil", fm)
	}
	if strings.TrimSpace(body) != "Body text." {
		t.Errorf("body = %q, want the text after the block", body)
	}
}

// TestFrontmatterUnclosed checks that a block without a closer is a problem
// and the whole file is the body.
//
// @created-by T033
func TestFrontmatterUnclosed(t *testing.T) {
	raw := readTestdata(t, "frontmatter/unclosed.md")
	fm, body, problem := SplitFrontmatter(raw)
	if problem == nil {
		t.Fatal("problem = nil, want a problem")
	}
	if problem.Line < 1 || problem.Column < 1 {
		t.Errorf("problem position = %d:%d, want 1-based", problem.Line, problem.Column)
	}
	if fm != nil {
		t.Errorf("fm = %#v, want nil", fm)
	}
	if body != raw {
		t.Errorf("body = %q, want the whole file", body)
	}
}

// TestFrontmatterTooLarge checks that a block above 64 KB is a problem.
//
// @created-by T033
func TestFrontmatterTooLarge(t *testing.T) {
	raw := "---\nnote: " + strings.Repeat("a", frontmatterBlockLimit) + "\n---\nBody text.\n"
	fm, _, problem := SplitFrontmatter(raw)
	if problem == nil {
		t.Fatal("problem = nil, want a problem")
	}
	if fm != nil {
		t.Errorf("fm has %d keys, want nil", len(fm))
	}
}

// TestFrontmatterBOM checks that a BOM before the opening line is allowed.
//
// @created-by T033
func TestFrontmatterBOM(t *testing.T) {
	fm, body, problem := SplitFrontmatter(utf8BOM + "---\ntitle: Bom\n---\nBody text.\n")
	if problem != nil {
		t.Fatalf("problem = %+v, want nil", problem)
	}
	if !reflect.DeepEqual(fm, map[string]any{"title": "Bom"}) {
		t.Errorf("fm = %#v", fm)
	}
	if strings.TrimSpace(body) != "Body text." {
		t.Errorf("body = %q", body)
	}
}

// TestFrontmatterOnly checks that a file with only a block gives a map and an
// empty body.
//
// @created-by T033
func TestFrontmatterOnly(t *testing.T) {
	fm, body, problem := SplitFrontmatter(readTestdata(t, "frontmatter/only-fm.md"))
	if problem != nil {
		t.Fatalf("problem = %+v, want nil", problem)
	}
	want := map[string]any{"title": "Only Frontmatter", "tags": []any{"solo"}}
	if !reflect.DeepEqual(fm, want) {
		t.Errorf("fm = %#v, want %#v", fm, want)
	}
	if strings.TrimSpace(body) != "" {
		t.Errorf("body = %q, want empty", body)
	}
}
