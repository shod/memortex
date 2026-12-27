package profile

import (
	"strings"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

const (
	maxTitleRunes    = 120
	maxSummaryRunes  = 1500
	maxKeywordsRunes = 4000
	preambleTitle    = "Profile"
	ellipsis         = "…"
)

// Parse splits the profile text into sections and maps each one to the card
// fields (contracts/profile-file.md, Format and Mapping).
//
// A section starts at a line that begins with "## " outside a fenced code
// block. Text before the first section becomes the section "Profile" when it
// is not empty; a leading "# " title line is ignored.
//
// @created-by T015
// @modified-by T018
// @spec FR-062, FR-064
func Parse(text string) []store.ProfileSection {
	bom := string(rune(0xFEFF))
	text = strings.TrimPrefix(text, bom)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var (
		sections []store.ProfileSection
		title    = preambleTitle
		body     []string
		fence    string // opening marker of the current fenced block, "" outside
		started  bool   // a "## " heading was seen
	)
	flush := func() {
		if s, ok := buildSection(title, strings.Join(body, "\n"), started); ok {
			sections = append(sections, s)
		}
		body = nil
	}

	for _, line := range strings.Split(text, "\n") {
		if marker := fenceMarker(line); marker != "" {
			switch fence {
			case "":
				fence = marker
			case marker:
				fence = ""
			}
		} else if fence == "" && strings.HasPrefix(line, "## ") {
			flush()
			title = strings.TrimSpace(line[3:])
			started = true
			continue
		} else if fence == "" && !started && len(body) == 0 &&
			strings.HasPrefix(line, "# ") {
			continue // optional level-1 title before the preamble
		}
		body = append(body, line)
	}
	flush()
	return sections
}

// buildSection maps one raw section to a card. The preamble (no heading) and
// empty headings follow the contract: an empty preamble gives no section, an
// empty text uses the title as summary.
//
// @created-by T018
// @modified-by T028
// @spec FR-062, FR-064
func buildSection(title, rawBody string, hasHeading bool) (store.ProfileSection, bool) {
	body := strings.TrimSpace(rawBody)
	if !hasHeading && body == "" {
		return store.ProfileSection{}, false
	}
	if strings.TrimSpace(title) == "" {
		title = preambleTitle
	}
	title = cutRunes(title, maxTitleRunes, true)
	summary := body
	if summary == "" {
		summary = title
	}
	keywords := title
	if body != "" {
		keywords = title + " " + body
	}
	return store.ProfileSection{
		Title:    title,
		Summary:  cutRunes(summary, maxSummaryRunes, true),
		Keywords: cutRunes(keywords, maxKeywordsRunes, false),
	}, true
}

// fenceMarker returns "```" or "~~~" when the line opens or closes a fenced
// code block, otherwise "".
//
// @created-by T018
func fenceMarker(line string) string {
	t := strings.TrimLeft(line, " \t")
	for _, m := range []string{"```", "~~~"} {
		if strings.HasPrefix(t, m) {
			return m
		}
	}
	return ""
}

// cutRunes limits s to max runes. With mark, a cut value keeps max-1 runes and
// ends with "…", so the result has exactly max runes.
//
// @created-by T018
func cutRunes(s string, max int, mark bool) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	keep := max
	if mark {
		keep = max - 1
	}
	r := []rune(s)[:keep]
	if mark {
		return string(r) + ellipsis
	}
	return string(r)
}
