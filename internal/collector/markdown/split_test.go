package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// defaultThreshold is the default of markdown.max_segment_chars.
const defaultThreshold = 8000

// readTestdata reads a fixture file as it is stored (testdata/.gitattributes
// keeps the bytes exact on every platform).
//
// @created-by T012
func readTestdata(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read fixture %q: %v", rel, err)
	}
	return string(data)
}

// checkParts checks what every result must have: Index and Count are
// consistent, no part is blank and no part is above the threshold.
//
// @created-by T012
func checkParts(t *testing.T, parts []Part, threshold int) {
	t.Helper()
	for i, p := range parts {
		if p.Index != i || p.Count != len(parts) {
			t.Errorf("part %d: Index=%d Count=%d, want %d and %d", i, p.Index, p.Count, i, len(parts))
		}
		if strings.TrimSpace(p.Text) == "" {
			t.Errorf("part %d is blank", i)
		}
		if n := utf8.RuneCountInString(p.Text); n > threshold {
			t.Errorf("part %d has %d runes, above the threshold %d", i, n, threshold)
		}
	}
}

// headings returns the Heading of every part.
//
// @created-by T012
func headings(parts []Part) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.Heading
	}
	return out
}

// sameWords reports whether the parts hold the same words as the body in the
// same order, so a cut lost no text.
//
// @created-by T012
func sameWords(body string, parts []Part) bool {
	var sb strings.Builder
	for _, p := range parts {
		sb.WriteString(p.Text)
		sb.WriteString("\n")
	}
	return strings.Join(strings.Fields(body), " ") == strings.Join(strings.Fields(sb.String()), " ")
}

// TestSplitSmallBodyIsOnePart checks that a body of up to threshold runes is
// one part, even when it has headings.
//
// @created-by T012
func TestSplitSmallBodyIsOnePart(t *testing.T) {
	body := "Intro line.\n\n## One\n\ntext\n\n## Two\n\nmore text\n"
	for _, threshold := range []int{utf8.RuneCountInString(body), 1000} {
		parts := Split(body, threshold)
		if len(parts) != 1 {
			t.Fatalf("threshold %d: got %d parts, want 1", threshold, len(parts))
		}
		checkParts(t, parts, threshold)
		if parts[0].Heading != "" || !strings.Contains(parts[0].Text, "## Two") {
			t.Errorf("threshold %d: the part must hold the whole body, got %+v", threshold, parts[0])
		}
	}
}

// TestSplitBigFixture checks that big.md gives the text before the first
// heading and three sections.
//
// @created-by T012
func TestSplitBigFixture(t *testing.T) {
	body := readTestdata(t, "large/big.md")
	if n := utf8.RuneCountInString(body); n <= defaultThreshold {
		t.Fatalf("fixture big.md has %d runes, it must be above %d", n, defaultThreshold)
	}

	parts := Split(body, defaultThreshold)

	checkParts(t, parts, defaultThreshold)
	want := []string{"", "Section One", "Section Two", "Section Three"}
	got := headings(parts)
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("headings = %q, want %q", got, want)
	}
	if !strings.Contains(parts[0].Text, "# Big Document") || !strings.Contains(parts[0].Text, "before the first section") {
		t.Errorf("part 0 must hold the text before the first ## heading: %.80q", parts[0].Text)
	}
	if !strings.HasPrefix(parts[1].Text, "## Section One") {
		t.Errorf("a section part keeps its heading line: %.40q", parts[1].Text)
	}
	if !sameWords(body, parts) {
		t.Error("the parts lost or changed text")
	}
}

// TestSplitFencedHeadingIsNotSplitPoint checks that a ## line inside a
// backtick fence or a tilde fence is not a split point, and that # and ###
// lines are not split points.
//
// @created-by T012
func TestSplitFencedHeadingIsNotSplitPoint(t *testing.T) {
	body := readTestdata(t, "large/big.md")

	parts := Split(body, defaultThreshold)

	if len(parts) != 4 {
		t.Fatalf("got %d parts, want 4", len(parts))
	}
	one, two := parts[1].Text, parts[2].Text
	if !strings.Contains(one, "~~~text\n## Not a heading, inside a tilde fence\n~~~") {
		t.Error("the tilde fence must stay inside section One")
	}
	if !strings.Contains(two, "```text\n## Not a heading, inside a backtick fence\n```") {
		t.Error("the backtick fence must stay inside section Two")
	}
	if !strings.Contains(two, "### Subsection") {
		t.Error("a ### heading must stay inside its section")
	}
	if !strings.Contains(parts[0].Text, "# Big Document") {
		t.Error("a # heading is not a split point")
	}
	for _, h := range headings(parts) {
		if strings.Contains(h, "Not a heading") || strings.Contains(h, "Subsection") || strings.Contains(h, "Big Document") {
			t.Errorf("wrong heading %q", h)
		}
	}
}

// TestSplitNoHeadingsSplitsAtBlankLines checks that a long body without ##
// headings is cut at blank lines.
//
// @created-by T012
func TestSplitNoHeadingsSplitsAtBlankLines(t *testing.T) {
	body := readTestdata(t, "large/noheadings.md")
	if utf8.RuneCountInString(body) <= defaultThreshold {
		t.Fatal("fixture noheadings.md must be above the threshold")
	}

	parts := Split(body, defaultThreshold)

	if len(parts) < 2 {
		t.Fatalf("got %d parts, want at least 2", len(parts))
	}
	checkParts(t, parts, defaultThreshold)
	for i, p := range parts {
		if p.Heading != "" {
			t.Errorf("part %d: Heading = %q, want empty", i, p.Heading)
		}
		if !strings.HasSuffix(strings.TrimRight(p.Text, "\n"), ".") {
			t.Errorf("part %d does not end at a paragraph border", i)
		}
	}
	if !sameWords(body, parts) {
		t.Error("the parts lost or changed text")
	}
}

// TestSplitHugeSectionSplitsAtBlankLines checks that one section above the
// threshold is cut at blank lines and every part keeps the heading.
//
// @created-by T012
func TestSplitHugeSectionSplitsAtBlankLines(t *testing.T) {
	body := readTestdata(t, "large/hugesection.md")

	parts := Split(body, defaultThreshold)

	if len(parts) < 2 {
		t.Fatalf("got %d parts, want at least 2", len(parts))
	}
	checkParts(t, parts, defaultThreshold)
	for i, p := range parts {
		if p.Heading != "Huge Section" {
			t.Errorf("part %d: Heading = %q, want %q", i, p.Heading, "Huge Section")
		}
	}
	if !sameWords(body, parts) {
		t.Error("the parts lost or changed text")
	}
}

// TestSplitLongParagraphCutAtLastSpace checks that one paragraph above the
// threshold is cut at the last space before the limit, never inside a word.
//
// @created-by T012
func TestSplitLongParagraphCutAtLastSpace(t *testing.T) {
	words := make([]string, 0, 60)
	for range 60 {
		words = append(words, "alphabet")
	}
	body := strings.Join(words, " ") // one paragraph, 539 runes
	const threshold = 100

	parts := Split(body, threshold)

	if len(parts) < 6 {
		t.Fatalf("got %d parts, want at least 6", len(parts))
	}
	checkParts(t, parts, threshold)
	for i, p := range parts {
		for _, w := range strings.Fields(p.Text) {
			if w != "alphabet" {
				t.Errorf("part %d: a word was cut: %q", i, w)
			}
		}
	}
	if !sameWords(body, parts) {
		t.Error("the parts lost or changed text")
	}
}

// TestSplitHardCutWithoutSpace checks the last resort: a paragraph without a
// space is cut at the threshold and no text is lost.
//
// @created-by T012
func TestSplitHardCutWithoutSpace(t *testing.T) {
	body := strings.Repeat("x", 250)

	parts := Split(body, 100)

	if len(parts) != 3 {
		t.Fatalf("got %d parts, want 3", len(parts))
	}
	checkParts(t, parts, 100)
	if parts[0].Text+parts[1].Text+parts[2].Text != body {
		t.Error("a hard cut must keep all text")
	}
}

// TestSplitCountsRunesNotBytes checks that the threshold counts runes: a
// Cyrillic text with more bytes than the threshold but fewer runes is one
// part, and a cut never breaks a multi-byte rune.
//
// @created-by T012
func TestSplitCountsRunesNotBytes(t *testing.T) {
	small := strings.Repeat("привет ", 12) // 84 runes, 150 bytes
	if len(small) <= 100 || utf8.RuneCountInString(small) > 100 {
		t.Fatalf("bad test data: %d bytes, %d runes", len(small), utf8.RuneCountInString(small))
	}

	if parts := Split(small, 100); len(parts) != 1 {
		t.Errorf("got %d parts for a body of 84 runes and threshold 100, want 1", len(parts))
	}

	long := strings.Repeat("привет ", 60) // 420 runes
	parts := Split(long, 100)
	if len(parts) < 4 {
		t.Fatalf("got %d parts, want at least 4", len(parts))
	}
	checkParts(t, parts, 100)
	for i, p := range parts {
		if !utf8.ValidString(p.Text) {
			t.Errorf("part %d is not valid UTF-8", i)
		}
	}
	if !sameWords(long, parts) {
		t.Error("the parts lost or changed text")
	}
}

// TestSplitRemovesBOM checks that a BOM at the start is removed.
//
// @created-by T012
func TestSplitRemovesBOM(t *testing.T) {
	body := readTestdata(t, "format/bom.md")
	if !strings.HasPrefix(body, "\uFEFF") {
		t.Fatal("fixture bom.md must start with a BOM")
	}

	parts := Split(body, defaultThreshold)

	if len(parts) != 1 {
		t.Fatalf("got %d parts, want 1", len(parts))
	}
	if strings.Contains(parts[0].Text, "\uFEFF") {
		t.Error("the BOM must be removed")
	}
	if !strings.HasPrefix(parts[0].Text, "# BOM Note") {
		t.Errorf("text must start with the first heading: %.30q", parts[0].Text)
	}
}

// TestSplitNormalizesLineEnds checks that CRLF and mixed line ends become \n
// and that the result does not depend on the platform.
//
// @created-by T012
func TestSplitNormalizesLineEnds(t *testing.T) {
	for _, name := range []string{"format/crlf.md", "format/mixed.md"} {
		body := readTestdata(t, name)
		if !strings.Contains(body, "\r\n") {
			t.Fatalf("fixture %s must hold CRLF", name)
		}

		parts := Split(body, defaultThreshold)

		if len(parts) != 1 {
			t.Fatalf("%s: got %d parts, want 1", name, len(parts))
		}
		if strings.ContainsRune(parts[0].Text, '\r') {
			t.Errorf("%s: the text must not hold \\r: %q", name, parts[0].Text)
		}
		lf := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
		again := Split(lf, defaultThreshold)
		if len(again) != 1 || again[0].Text != parts[0].Text {
			t.Errorf("%s: CRLF and LF input must give the same text", name)
		}
	}

	// CRLF headings still split.
	body := "intro\r\n\r\n## One\r\n\r\ntext\r\n\r\n## Two\r\n\r\nmore\r\n"
	parts := Split(body, 20)
	if got := strings.Join(headings(parts), "|"); got != "|One|Two" {
		t.Errorf("headings = %q, want %q", got, "|One|Two")
	}
}

// TestSplitDropsBlankParts checks that blank parts are dropped and that an
// all-blank body gives no part.
//
// @created-by T012
func TestSplitDropsBlankParts(t *testing.T) {
	body := "\n\n   \n## B\ntext here\n"

	parts := Split(body, 10)

	if len(parts) != 1 {
		t.Fatalf("got %d parts, want 1: %+v", len(parts), parts)
	}
	if parts[0].Heading != "B" || parts[0].Index != 0 || parts[0].Count != 1 {
		t.Errorf("unexpected part %+v", parts[0])
	}

	for _, blank := range []string{"", "\n", " \r\n \t\n", "\uFEFF\n"} {
		if got := Split(blank, 10); len(got) != 0 {
			t.Errorf("Split(%q) = %+v, want no parts", blank, got)
		}
	}
}
