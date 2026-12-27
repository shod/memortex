package tui

import (
	"strings"
	"unicode"
)

// tabWidth is the number of spaces that replace one tab character.
//
// @created-by T005
const tabWidth = 4

// escState is the state of the escape sequence scanner in sanitize.
//
// @created-by T005
type escState int

const (
	// stateText means the scanner reads normal text.
	stateText escState = iota
	// stateEsc means the scanner has just read an ESC character.
	stateEsc
	// stateCSI means the scanner is inside a CSI sequence (ESC [ ... final byte).
	stateCSI
	// stateOSC means the scanner is inside an OSC string (ESC ] ... BEL or ESC \).
	stateOSC
	// stateOSCEsc means the scanner read an ESC inside an OSC string.
	stateOSCEsc
)

// sanitize removes terminal control characters from API text (research R10).
//
// It drops C0 and C1 control characters, DEL and whole CSI and OSC escape
// sequences. It keeps "\n", turns "\t" into spaces and keeps all other text.
// Invalid UTF-8 bytes become U+FFFD.
//
// @created-by T005
func sanitize(s string) string {
	var b strings.Builder
	b.Grow(len(s))

	state := stateText

	for _, r := range s {
		switch state {
		case stateText:
			state = scanText(&b, r)
		case stateEsc:
			state = scanEsc(&b, r)
		case stateCSI:
			// Parameter and intermediate bytes are 0x20-0x3F; a final byte ends the sequence.
			if r >= 0x40 && r <= 0x7e {
				state = stateText
			} else if r < 0x20 || r > 0x3f {
				// Not a valid CSI byte: the sequence is broken, read r as text again.
				state = scanText(&b, r)
			}
		case stateOSC:
			switch r {
			case '\a':
				state = stateText
			case '\x1b':
				state = stateOSCEsc
			case '\n':
				// An OSC string never holds a newline; stop so text is not swallowed.
				state = scanText(&b, r)
			}
		case stateOSCEsc:
			// ESC \ (string terminator) ends the OSC string.
			state = stateText
			if r != rune(0x5c) { // 0x5c is the backslash
				state = scanEsc(&b, r)
			}
		}
	}

	return b.String()
}

// scanText handles one rune in normal text and returns the next state.
//
// @created-by T005
func scanText(b *strings.Builder, r rune) escState {
	switch {
	case r == '\x1b':
		return stateEsc
	case r == '\n':
		b.WriteRune(r)
	case r == '\t':
		b.WriteString(strings.Repeat(" ", tabWidth))
	case unicode.IsControl(r), r == 0x2063:
		// Dropped: C0, DEL and C1 controls, and U+2063 (invisible separator).
		// U+2063 is rowMark: API data must never carry it.
	default:
		b.WriteRune(r)
	}

	return stateText
}

// scanEsc handles the rune that follows an ESC and returns the next state.
//
// @created-by T005
func scanEsc(b *strings.Builder, r rune) escState {
	switch r {
	case '[':
		return stateCSI
	case ']':
		return stateOSC
	default:
		// A lone ESC is dropped; the next rune is normal text.
		return scanText(b, r)
	}
}
