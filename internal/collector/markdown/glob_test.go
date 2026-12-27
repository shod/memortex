package markdown

import "testing"

// globCase is one row of a glob table: a path and the expected result.
//
// @created-by T013
type globCase struct {
	rel   string
	isDir bool
	want  bool
}

// runGlobCases compiles one pattern and checks every case against it.
//
// @created-by T013
func runGlobCases(t *testing.T, pattern string, foldCase bool, cases []globCase) {
	t.Helper()
	g, problems := CompileGlobs([]string{pattern}, foldCase)
	if len(problems) != 0 {
		t.Fatalf("pattern %q: unexpected problems %+v", pattern, problems)
	}
	for _, c := range cases {
		if got := g.Match(c.rel, c.isDir); got != c.want {
			t.Errorf("pattern %q, Match(%q, isDir=%v) = %v, want %v", pattern, c.rel, c.isDir, got, c.want)
		}
	}
}

// @created-by T013
func TestGlobStarDoesNotCrossSlash(t *testing.T) {
	runGlobCases(t, "docs/*.md", false, []globCase{
		{"docs/a.md", false, true},
		{"docs/x/a.md", false, false},
		{"other/docs/a.md", false, false},
		{"docs/a.txt", false, false},
	})
}

// @created-by T013
func TestGlobDoubleStarMatchesZeroOrMoreSegments(t *testing.T) {
	runGlobCases(t, "drafts/**", false, []globCase{
		{"drafts/a.md", false, true},
		{"drafts/x/y.md", false, true},
		{"drafts", true, true},
		{"notdrafts/a.md", false, false},
		{"x/drafts/a.md", false, false},
	})
	runGlobCases(t, "a/**/b.md", false, []globCase{
		{"a/b.md", false, true},
		{"a/x/b.md", false, true},
		{"a/x/y/b.md", false, true},
		{"a/x/c.md", false, false},
		{"b.md", false, false},
	})
	runGlobCases(t, "**/notes.md", false, []globCase{
		{"notes.md", false, true},
		{"a/notes.md", false, true},
		{"a/b/notes.md", false, true},
		{"a/notes.txt", false, false},
	})
}

// @created-by T013
func TestGlobTrailingSlashMatchesFolder(t *testing.T) {
	for _, pattern := range []string{"private/", "private/**"} {
		runGlobCases(t, pattern, false, []globCase{
			{"private", true, true},
			{"private/a.md", false, true},
			{"private/x/y.md", false, true},
			{"public/a.md", false, false},
		})
	}
	// A trailing slash names a folder, so a file with that name is not matched.
	runGlobCases(t, "private/", false, []globCase{
		{"private", false, false},
	})
}

// @created-by T013
func TestGlobWithoutSlashMatchesNameAtAnyDepth(t *testing.T) {
	runGlobCases(t, "*.tmp.md", false, []globCase{
		{"a.tmp.md", false, true},
		{"x/y/a.tmp.md", false, true},
		{"a.md", false, false},
		{"a.tmp.md.bak", false, false},
	})
}

// @created-by T013
func TestGlobQuestionMarkAndClass(t *testing.T) {
	runGlobCases(t, "note?.md", false, []globCase{
		{"note1.md", false, true},
		{"note12.md", false, false},
		{"note.md", false, false},
		{"note/.md", false, false},
	})
	runGlobCases(t, "[abc].md", false, []globCase{
		{"a.md", false, true},
		{"c.md", false, true},
		{"d.md", false, false},
		{"x/b.md", false, true},
	})
}

// @created-by T013
func TestGlobCaseFold(t *testing.T) {
	cases := []globCase{
		{"Drafts/A.MD", false, true},
		{"drafts/a.md", false, true},
		{"DRAFTS", true, true},
	}
	runGlobCases(t, "drafts/**", true, []globCase{cases[0], cases[1], cases[2]})
	runGlobCases(t, "*.md", true, []globCase{{"NOTES.MD", false, true}})
	runGlobCases(t, "[a].md", true, []globCase{{"A.md", false, true}})

	// With foldCase false the case matters.
	runGlobCases(t, "drafts/**", false, []globCase{
		{"Drafts/a.md", false, false},
		{"drafts/a.md", false, true},
	})
}

// @created-by T013
func TestGlobBadPatternIsReportedAndDropped(t *testing.T) {
	g, problems := CompileGlobs([]string{"*.tmp.md", "[a", "drafts/**"}, false)
	if len(problems) != 1 {
		t.Fatalf("problems = %+v, want exactly one", problems)
	}
	p := problems[0]
	if p.Index != 1 || p.Pattern != "[a" || p.Message == "" {
		t.Errorf("problem = %+v, want Index 1, Pattern %q and a message", p, "[a")
	}
	// The other patterns still work.
	if !g.Match("x/a.tmp.md", false) {
		t.Error("pattern *.tmp.md must still match after a bad pattern")
	}
	if !g.Match("drafts/a.md", false) {
		t.Error("pattern drafts/** must still match after a bad pattern")
	}
	if g.Match("a.md", false) {
		t.Error("a.md must not match")
	}
}

// @created-by T013
func TestGlobEmptyListMatchesNothing(t *testing.T) {
	g, problems := CompileGlobs(nil, false)
	if len(problems) != 0 {
		t.Fatalf("problems = %+v, want none", problems)
	}
	if g.Match("a.md", false) {
		t.Error("an empty list must match nothing")
	}
}
