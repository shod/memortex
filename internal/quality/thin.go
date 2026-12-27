package quality

import (
	"strings"
	"unicode/utf8"
)

// Reasons why a card is thin.
const (
	// ReasonShort marks a card with a short summary and no atoms.
	//
	// @created-by T009
	ReasonShort = "short"
	// ReasonRepeatsTitle marks a card whose summary words all appear in the title.
	//
	// @created-by T009
	ReasonRepeatsTitle = "repeats_title"
)

// CardInput is the card data that the quality build reads.
//
// @created-by T009
type CardInput struct {
	ID        int64
	Project   string
	Namespace string
	Title     string
	Summary   string
	Atoms     int
	Pinned    bool
}

// Thin reports whether the card is thin and gives the reason ("" when not thin).
// A thinChars of 0 turns the short rule off.
//
// Pinned cards are never thin. The short rule comes first: a trimmed summary
// shorter than thinChars runes with no atoms. The repeats_title rule follows and
// also applies to cards with atoms: the summary has words, and all of them are in
// the title. An empty word set is not a repeat.
//
// @created-by T009
// @created-by T015
// @spec FR-001
func Thin(c CardInput, thinChars int) (bool, string) {
	if c.Pinned {
		return false, ""
	}
	summary := strings.TrimSpace(c.Summary)
	if thinChars > 0 && c.Atoms == 0 && utf8.RuneCountInString(summary) < thinChars {
		return true, ReasonShort
	}
	sw := Words(summary)
	if len(sw) == 0 {
		return false, ""
	}
	tw := Words(c.Title)
	for w := range sw {
		if _, ok := tw[w]; !ok {
			return false, ""
		}
	}
	return true, ReasonRepeatsTitle
}
