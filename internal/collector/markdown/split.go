package markdown

import (
	"strings"
	"unicode/utf8"
)

// Part is one piece of a document body. The collector turns each part into
// one segment.
//
// Heading is the text of the level-2 heading of the section without the
// leading "## ", or empty for text before the first heading and for a body
// without sections. Text keeps the heading line. Index is the zero-based
// position of the part and Count is the number of parts of the body.
//
// @created-by T012
type Part struct {
	Heading string
	Text    string
	Index   int
	Count   int
}

// utf8BOM is the UTF-8 byte order mark.
const utf8BOM = "\xef\xbb\xbf"

// section is the text between two level-2 headings. The heading line, when
// there is one, is the first line of lines.
//
// @created-by T016
type section struct {
	heading string
	lines   []string
}

// Split cuts a document body into parts of at most threshold runes.
//
// The rules are in specs/031-markdown-source/research.md (R6): a BOM is
// removed, line ends become "\n", a body of up to threshold runes is one
// part, a longer body is cut at level-2 headings outside fenced code, a part
// above the threshold is cut at blank lines, and one paragraph above the
// threshold is cut at the last space. Blank parts are dropped.
//
// A section is kept whole when its text without the heading line fits in the
// threshold; the heading line is context, not content.
//
// @created-by T012
// @modified-by T016
func Split(body string, threshold int) []Part {
	body = strings.TrimPrefix(body, utf8BOM)
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")

	if strings.TrimSpace(body) == "" {
		return nil
	}

	if threshold < 1 {
		threshold = 1
	}

	var parts []Part

	if utf8.RuneCountInString(body) <= threshold {
		parts = []Part{{Text: body}}
	} else {
		for _, s := range splitSections(body) {
			parts = append(parts, sectionParts(s, threshold)...)
		}
	}

	for i := range parts {
		parts[i].Index = i
		parts[i].Count = len(parts)
	}

	return parts
}

// splitSections cuts a body at level-2 headings that are outside fenced code.
//
// @created-by T016
func splitSections(body string) []section {
	sections := []section{{}}

	var fence string

	for line := range strings.SplitSeq(body, "\n") {
		fence = nextFence(fence, line)
		if fence == "" && strings.HasPrefix(line, "## ") {
			sections = append(sections, section{heading: strings.TrimSpace(line[3:])})
		}

		last := &sections[len(sections)-1]
		last.lines = append(last.lines, line)
	}

	return sections
}

// nextFence returns the fence state after a line. fence is the fence marker
// ("```" or "~~~") that is open, or empty when no fence is open. A fence is
// closed by a line that starts with the same marker. The line that opens a
// fence counts as inside it.
//
// @created-by T016
func nextFence(fence, line string) string {
	trimmed := strings.TrimLeft(line, " ")

	for _, marker := range []string{"```", "~~~"} {
		if !strings.HasPrefix(trimmed, marker) {
			continue
		}

		switch fence {
		case "":
			return marker
		case marker:
			return ""
		}
	}

	return fence
}

// sectionParts turns one section into parts. It returns nothing for a blank
// section.
//
// @created-by T016
func sectionParts(s section, threshold int) []Part {
	text := strings.TrimRight(strings.Join(s.lines, "\n"), " \t\n")
	text = strings.TrimLeft(text, "\n")

	if strings.TrimSpace(text) == "" {
		return nil
	}

	content := text
	if s.heading != "" {
		_, content, _ = strings.Cut(text, "\n")
	}

	if utf8.RuneCountInString(content) <= threshold {
		return []Part{{Heading: s.heading, Text: text}}
	}

	var parts []Part

	for _, chunk := range chunkText(text, threshold) {
		parts = append(parts, Part{Heading: s.heading, Text: chunk})
	}

	return parts
}

// chunkText cuts a text into chunks of at most limit runes. It packs whole
// paragraphs (text between blank lines) into a chunk; a paragraph above the
// limit is cut at spaces. Blank chunks are dropped.
//
// @created-by T016
func chunkText(text string, limit int) []string {
	var (
		chunks  []string
		current string
	)

	flush := func() {
		if strings.TrimSpace(current) != "" {
			chunks = append(chunks, current)
		}

		current = ""
	}

	for _, para := range splitParagraphs(text) {
		if utf8.RuneCountInString(para) > limit {
			flush()

			pieces := cutParagraph(para, limit)
			chunks = append(chunks, pieces[:len(pieces)-1]...)
			current = pieces[len(pieces)-1]

			continue
		}

		if current != "" && utf8.RuneCountInString(current)+2+utf8.RuneCountInString(para) > limit {
			flush()
		}

		if current != "" {
			current += "\n\n"
		}

		current += para
	}

	flush()

	return chunks
}

// splitParagraphs returns the groups of consecutive non-blank lines.
//
// @created-by T016
func splitParagraphs(text string) []string {
	var (
		paras []string
		cur   []string
	)

	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				paras = append(paras, strings.Join(cur, "\n"))
				cur = nil
			}

			continue
		}

		cur = append(cur, line)
	}

	if len(cur) > 0 {
		paras = append(paras, strings.Join(cur, "\n"))
	}

	return paras
}

// cutParagraph cuts one paragraph into pieces of at most limit runes. It cuts
// at the last white space before the limit and drops that white space. When
// the text has no white space in reach, it cuts at the limit. It always
// returns at least one piece.
//
// @created-by T016
func cutParagraph(para string, limit int) []string {
	runes := []rune(para)

	var pieces []string

	for len(runes) > limit {
		cut := lastSpace(runes[:limit+1])
		if cut <= 0 {
			pieces = append(pieces, string(runes[:limit]))
			runes = runes[limit:]

			continue
		}

		pieces = append(pieces, string(runes[:cut]))
		runes = runes[cut+1:]
	}

	return append(pieces, string(runes))
}

// lastSpace returns the index of the last white space rune, or -1.
//
// @created-by T016
func lastSpace(runes []rune) int {
	for i := len(runes) - 1; i >= 0; i-- {
		switch runes[i] {
		case ' ', '\t', '\n':
			return i
		}
	}

	return -1
}
