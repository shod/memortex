package queue

import (
	"strings"
	"unicode/utf8"
)

// Split cuts an oversize dialog text into parts of at most maxChars runes.
//
// The text is cut only before a line that starts with "USER:" or
// "ASSISTANT:". Packing is greedy: a part takes as many whole blocks (from one
// marker line up to the next) as fit. A block longer than maxChars is cut
// further at line boundaries, and a single line longer than maxChars is cut at
// maxChars runes. Text of at most maxChars runes gives one part. Joining the
// parts with an empty separator gives the input back; CRLF line ends are kept.
//
// @created-by T009
// @spec FR-002
func Split(text string, maxChars int) []string {
	if maxChars <= 0 || utf8.RuneCountInString(text) <= maxChars {
		return []string{text}
	}

	var (
		parts []string
		cur   strings.Builder
		curN  int
	)

	for _, unit := range splitUnits(text, maxChars) {
		n := utf8.RuneCountInString(unit)
		if curN+n > maxChars && curN > 0 {
			parts = append(parts, cur.String())
			cur.Reset()

			curN = 0
		}

		cur.WriteString(unit)

		curN += n
	}

	if curN > 0 {
		parts = append(parts, cur.String())
	}

	return parts
}

// splitUnits cuts the text into pieces that each fit maxChars: whole blocks
// when they fit, otherwise the lines of the block (long lines are chunked).
func splitUnits(text string, maxChars int) []string {
	var units []string

	for _, block := range splitBlocks(text) {
		if utf8.RuneCountInString(block) <= maxChars {
			units = append(units, block)
			continue
		}

		for _, line := range splitLines(block) {
			units = append(units, chunkRunes(line, maxChars)...)
		}
	}

	return units
}

// splitBlocks cuts the text before every line that starts with a speaker marker.
func splitBlocks(text string) []string {
	var (
		blocks []string
		cur    strings.Builder
	)

	for _, line := range splitLines(text) {
		if isMarkerLine(line) && cur.Len() > 0 {
			blocks = append(blocks, cur.String())
			cur.Reset()
		}

		cur.WriteString(line)
	}

	if cur.Len() > 0 {
		blocks = append(blocks, cur.String())
	}

	return blocks
}

// splitLines splits the text into lines, each keeping its line end (LF or CRLF).
func splitLines(text string) []string {
	var lines []string

	for text != "" {
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			lines = append(lines, text)
			break
		}

		lines = append(lines, text[:i+1])
		text = text[i+1:]
	}

	return lines
}

// isMarkerLine reports whether the line starts a new speaker block.
func isMarkerLine(line string) bool {
	return strings.HasPrefix(line, "USER:") || strings.HasPrefix(line, "ASSISTANT:")
}

// chunkRunes cuts s into chunks of at most maxChars runes.
func chunkRunes(s string, maxChars int) []string {
	if utf8.RuneCountInString(s) <= maxChars {
		return []string{s}
	}

	var chunks []string

	runes := []rune(s)
	for len(runes) > maxChars {
		chunks = append(chunks, string(runes[:maxChars]))
		runes = runes[maxChars:]
	}

	return append(chunks, string(runes))
}
