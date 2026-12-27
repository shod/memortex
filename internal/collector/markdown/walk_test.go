package markdown

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// walkRels runs Walk and returns the Rel values, failing on an error.
//
// @created-by T014
func walkRels(t *testing.T, root string, rules Rules) []string {
	t.Helper()
	got, err := Walk(context.Background(), root, rules)
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	rels := make([]string, 0, len(got))
	for _, c := range got {
		rels = append(rels, c.Rel)
	}
	return rels
}

// writeFile creates a file with the slash path rel under root.
//
// @created-by T014
func writeFile(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// compileExclude builds Globs through CompileGlobs and fails on a problem.
//
// @created-by T014
func compileExclude(t *testing.T, patterns ...string) Globs {
	t.Helper()
	g, problems := CompileGlobs(patterns, false)
	if len(problems) != 0 {
		t.Fatalf("CompileGlobs problems: %+v", problems)
	}
	return g
}

// assertRels compares two Rel lists.
//
// @created-by T014
func assertRels(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("Rel list = %v, want %v", got, want)
	}
}

// TestWalkBasicKeepsOnlyMarkdownAndText checks the extension rule and the
// .git rule on the basic fixture.
//
// @created-by T014
func TestWalkBasicKeepsOnlyMarkdownAndText(t *testing.T) {
	root := copyFixture(t, "basic")
	got := walkRels(t, root, Rules{})
	assertRels(t, got, []string{"a.md", "b.txt", "drafts/d.md", "x.tmp.md"})
}

// TestWalkExtensionInAnyCase checks that .MD and .TXT in upper case count.
//
// @created-by T014
func TestWalkExtensionInAnyCase(t *testing.T) {
	root := copyFixture(t, "basic")
	writeFile(t, root, "NOTE.MD", "x")
	writeFile(t, root, "LIST.Txt", "x")
	got := walkRels(t, root, Rules{})
	for _, want := range []string{"NOTE.MD", "LIST.Txt"} {
		if !slices.Contains(got, want) {
			t.Errorf("Rel list %v misses %q", got, want)
		}
	}
	if slices.Contains(got, "c.pdf") {
		t.Errorf("Rel list %v holds c.pdf", got)
	}
}

// TestWalkSkipsGitFolderAtAnyDepth checks that every .git folder is skipped.
//
// @created-by T014
func TestWalkSkipsGitFolderAtAnyDepth(t *testing.T) {
	root := copyFixture(t, "basic")
	writeFile(t, root, "sub/deep/.git/inner.md", "x")
	writeFile(t, root, "sub/deep/keep.md", "x")
	got := walkRels(t, root, Rules{})
	for _, rel := range got {
		if strings.Contains(rel, ".git/") {
			t.Errorf("Rel %q is inside a .git folder", rel)
		}
	}
	if !slices.Contains(got, "sub/deep/keep.md") {
		t.Errorf("Rel list %v misses sub/deep/keep.md", got)
	}
}

// TestWalkSkipRootsAtAnyDepth checks that a SkipRoots folder is skipped where
// it sits.
//
// @created-by T014
func TestWalkSkipRootsAtAnyDepth(t *testing.T) {
	root := copyFixture(t, "basic")
	writeFile(t, root, "bundle/card.md", "x")
	writeFile(t, root, "deep/obsidian/card.md", "x")
	writeFile(t, root, "deep/obsidian/inner/card.md", "x")
	writeFile(t, root, "deep/keep.md", "x")
	rules := Rules{SkipRoots: []string{
		filepath.Join(root, "bundle"),
		filepath.Join(root, "deep", "obsidian"),
	}}
	got := walkRels(t, root, rules)
	for _, rel := range got {
		if strings.HasPrefix(rel, "bundle/") || strings.HasPrefix(rel, "deep/obsidian/") {
			t.Errorf("Rel %q is inside a skipped root", rel)
		}
	}
	if !slices.Contains(got, "deep/keep.md") {
		t.Errorf("Rel list %v misses deep/keep.md", got)
	}
}

// TestWalkSkipsOtherSourceRoots checks FR-006: a path inside a root of
// another source is skipped.
//
// @created-by T014
func TestWalkSkipsOtherSourceRoots(t *testing.T) {
	root := copyFixture(t, "basic")
	got := walkRels(t, root, Rules{OtherSources: []string{filepath.Join(root, "drafts")}})
	assertRels(t, got, []string{"a.md", "b.txt", "x.tmp.md"})
}

// TestWalkNestedSourceOverlap checks that a source nested in another source
// keeps its own subfolders, and the parent skips the nested folder.
func TestWalkNestedSourceOverlap(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "team")
	writeFile(t, parent, "top.md", "x")
	writeFile(t, parent, "team/a.md", "x")
	writeFile(t, parent, "team/sub/b.md", "x")

	gotChild := walkRels(t, child, Rules{OtherSources: []string{parent}})
	assertRels(t, gotChild, []string{"a.md", "sub/b.md"})

	gotParent := walkRels(t, parent, Rules{OtherSources: []string{child}})
	assertRels(t, gotParent, []string{"top.md"})
}

// TestWalkExcludeGlobs checks that exclude globs apply to slash paths
// relative to the root.
//
// @created-by T014
func TestWalkExcludeGlobs(t *testing.T) {
	root := copyFixture(t, "basic")
	rules := Rules{Exclude: compileExclude(t, "*.tmp.md", "drafts/")}
	got := walkRels(t, root, rules)
	assertRels(t, got, []string{"a.md", "b.txt"})
}

// TestWalkSkipsSymlinks checks that a symbolic link to a file or a folder is
// skipped without an error.
//
// @created-by T014
func TestWalkSkipsSymlinks(t *testing.T) {
	root := copyFixture(t, "basic")
	if err := os.Symlink(filepath.Join(root, "a.md"), filepath.Join(root, "link.md")); err != nil {
		t.Skipf("the OS refuses symbolic links: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "drafts"), filepath.Join(root, "linkdir")); err != nil {
		t.Skipf("the OS refuses symbolic links: %v", err)
	}
	got := walkRels(t, root, Rules{})
	assertRels(t, got, []string{"a.md", "b.txt", "drafts/d.md", "x.tmp.md"})
}

// TestWalkSkipsJunction checks that a Windows directory junction is skipped
// without an error. A junction needs no privilege, unlike a symbolic link.
//
// @created-by T017
func TestWalkSkipsJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions exist only on Windows")
	}
	root := copyFixture(t, "basic")
	link := filepath.Join(root, "junc")
	out, err := exec.CommandContext(
		context.Background(), "cmd", "/c", "mklink", "/J", link, filepath.Join(root, "drafts"),
	).CombinedOutput()
	if err != nil {
		t.Skipf("mklink /J failed: %v: %s", err, out)
	}
	got := walkRels(t, root, Rules{})
	assertRels(t, got, []string{"a.md", "b.txt", "drafts/d.md", "x.tmp.md"})
}

// TestWalkRelUsesSlashAndIsSorted checks the Rel form and the order.
//
// @created-by T014
func TestWalkRelUsesSlashAndIsSorted(t *testing.T) {
	root := copyFixture(t, "basic")
	writeFile(t, root, "z/y/x.md", "x")
	writeFile(t, root, "B.md", "x")
	got := walkRels(t, root, Rules{})
	for _, rel := range got {
		if strings.Contains(rel, `\`) {
			t.Errorf("Rel %q holds a backslash", rel)
		}
	}
	if !slices.IsSorted(got) {
		t.Errorf("Rel list %v is not sorted", got)
	}
	if !slices.Contains(got, "z/y/x.md") {
		t.Errorf("Rel list %v misses z/y/x.md", got)
	}
}

// TestWalkCandidateFields checks Size, MTime and Masked without a Mask.
//
// @created-by T014
func TestWalkCandidateFields(t *testing.T) {
	root := copyFixture(t, "basic")
	got, err := Walk(context.Background(), root, Rules{})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("no candidates")
	}
	for _, c := range got {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(c.Rel)))
		if err != nil {
			t.Fatal(err)
		}
		if c.Size != info.Size() {
			t.Errorf("%s: Size = %d, want %d", c.Rel, c.Size, info.Size())
		}
		if !c.MTime.Equal(info.ModTime()) {
			t.Errorf("%s: MTime = %v, want %v", c.Rel, c.MTime, info.ModTime())
		}
		if c.Masked != c.Rel {
			t.Errorf("%s: Masked = %q, want the same as Rel", c.Rel, c.Masked)
		}
		if c.Conflict {
			t.Errorf("%s: Conflict is set", c.Rel)
		}
	}
}

// TestWalkMaskedUsesRealRedactor checks that Masked is the Rel after the
// real redactor and that Rel stays raw.
//
// @created-by T014
func TestWalkMaskedUsesRealRedactor(t *testing.T) {
	root := copyFixture(t, "basic")
	secretName := "notes-ghp_" + strings.Repeat("a1B2", 9) + ".md"
	mask := func(s string) string { return redact.Default().Redact(s).Text }
	if mask(secretName) == secretName {
		t.Skip("the built-in rules do not mask this file name shape")
	}
	writeFile(t, root, secretName, "x")
	got, err := Walk(context.Background(), root, Rules{Mask: mask})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	found := false
	for _, c := range got {
		if c.Rel == secretName {
			found = true
			if c.Masked != mask(secretName) {
				t.Errorf("Masked = %q, want %q", c.Masked, mask(secretName))
			}
		}
	}
	if !found {
		t.Errorf("candidate %q not found", secretName)
	}
}

// suffixedMasked returns the stored path of a conflict group member: the masked
// text, "#" and the first 8 hex digits of the SHA-256 of the raw relative path.
//
// @created-by T001
func suffixedMasked(rel, masked string) string {
	sum := sha256.Sum256([]byte(rel))

	return masked + "#" + hex.EncodeToString(sum[:])[:8]
}

// TestWalkConflictAfterMasking checks that two files that mask to the same text
// both get the hash suffix, none has Conflict set and a file outside the group
// keeps its path.
//
// @created-by T014
// @modified-by T001
func TestWalkConflictAfterMasking(t *testing.T) {
	root := copyFixture(t, "basic")
	first, second := "AKIAIOSFODNN7EXAMPLE-note.md", "AKIAIOSFODNN7EXAMPLF-note.md"
	writeFile(t, root, first, "x")
	writeFile(t, root, second, "x")
	c := &Collector{opts: Options{PathRedactor: redact.Secrets()}}
	got, err := Walk(context.Background(), root, Rules{Mask: c.maskPath})
	if err != nil {
		t.Fatalf("Walk: %v", err)
	}
	byRel := map[string]Candidate{}
	for _, cand := range got {
		byRel[cand.Rel] = cand
	}
	for _, rel := range []string{first, second} {
		cand, ok := byRel[rel]
		if !ok {
			t.Fatalf("candidate %q not found", rel)
		}
		plain := c.maskDirPath(rel)
		if plain == rel {
			t.Fatalf("%s: the redactor kept the name, the test needs a masked name", rel)
		}
		if want := suffixedMasked(rel, plain); cand.Masked != want {
			t.Errorf("%s: Masked = %q, want %q", rel, cand.Masked, want)
		}
		if cand.Conflict {
			t.Errorf("%s: Conflict is set, want none", rel)
		}
	}
	if byRel[first].Masked == byRel[second].Masked {
		t.Errorf("both files have the masked path %q", byRel[first].Masked)
	}
	if a := byRel["a.md"]; a.Masked != "a.md" || a.Conflict {
		t.Errorf("a.md: Masked = %q, Conflict = %v, want the plain path and no conflict", a.Masked, a.Conflict)
	}
}

// TestMarkConflictsSameMaskedAfterSuffix checks that two candidates with the
// same Rel and the same Masked text (a hash collision) keep the conflict: it is
// set on the second candidate only.
//
// @created-by T001
func TestMarkConflictsSameMaskedAfterSuffix(t *testing.T) {
	list := []Candidate{
		{Rel: "key-one.md", Masked: "key-[MASKED].md"},
		{Rel: "key-one.md", Masked: "key-[MASKED].md"},
	}
	markConflicts(list)
	if list[0].Conflict {
		t.Error("first candidate: Conflict is set")
	}
	if !list[1].Conflict {
		t.Error("second candidate: Conflict is not set")
	}
}

// TestWalkStopsOnCanceledContext checks that a canceled context ends the walk
// with an error.
//
// @created-by T014
func TestWalkStopsOnCanceledContext(t *testing.T) {
	root := copyFixture(t, "basic")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Walk(ctx, root, Rules{}); err == nil {
		t.Error("Walk with a canceled context returned no error")
	}
}
