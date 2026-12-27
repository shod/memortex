package obsidian

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxBaseRunes is the longest title part of a note name, in runes.
//
// @created-by T007
// @spec FR-009
const maxBaseRunes = 80

// untitled is the base name used when the sanitized text is empty.
//
// @created-by T007
// @spec FR-009
const untitled = "untitled"

// forbiddenChars are the characters that become a space in a file name.
//
// @created-by T007
// @spec FR-009
const forbiddenChars = `\/:*?"<>|#^[]%`

// reservedNames are the Windows reserved base names (upper case).
//
// @created-by T007
// @spec FR-009
var reservedNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// sanitize replaces forbidden and control characters with a space, joins
// runs of spaces into one, and removes leading spaces and trailing dots and
// spaces.
//
// @created-by T007
// @spec FR-009
func sanitize(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(forbiddenChars, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimRight(s, ". ")
}

// cutAtWord cuts s to at most maxBaseRunes runes, at a word end when possible.
//
// @created-by T007
// @spec FR-009
func cutAtWord(s string) string {
	if utf8.RuneCountInString(s) <= maxBaseRunes {
		return s
	}
	runes := []rune(s)
	cut := runes[:maxBaseRunes]
	if runes[maxBaseRunes] != ' ' {
		if i := strings.LastIndex(string(cut), " "); i > 0 {
			return strings.TrimRight(string(cut[:utf8.RuneCountInString(string(cut)[:i])]), ". ")
		}
	}
	return strings.TrimRight(string(cut), ". ")
}

// baseName applies all name rules: sanitize, cut, empty and reserved checks.
//
// @created-by T007
// @spec FR-009
func baseName(s string) string {
	s = cutAtWord(sanitize(s))
	if s == "" {
		return untitled
	}
	if _, ok := reservedNames[strings.ToUpper(s)]; ok {
		return "_" + s
	}
	return s
}

// CardNoteName returns the note name (without extension) of a card:
// "<title> (c<id>)".
//
// @created-by T006
// @modified-by T007
// @spec FR-009
func CardNoteName(title string, id int64) string {
	return baseName(title) + " (c" + strconv.FormatInt(id, 10) + ")"
}

// EntityNoteName returns the note name of an entity: "<display> (<kind>)".
//
// @created-by T006
// @modified-by T007
// @spec FR-009
func EntityNoteName(display, kind string) string {
	return baseName(display) + " (" + kind + ")"
}

// ProjectNoteName returns the note name of a project: "<name> (project)".
//
// @created-by T006
// @modified-by T007
// @spec FR-009
func ProjectNoteName(name string) string {
	return baseName(name) + " (project)"
}

// FolderName returns the folder name for a project slug.
//
// @created-by T006
// @modified-by T007
// @spec FR-009
func FolderName(slug string) string {
	return baseName(slug)
}

// Uniquer makes entity note names unique case-insensitively inside one run.
//
// @created-by T006
// @modified-by T007
// @spec FR-009
type Uniquer struct {
	seen map[string]struct{}
}

// NewUniquer returns an empty Uniquer.
//
// @created-by T006
// @modified-by T007
// @spec FR-009
func NewUniquer() *Uniquer {
	return &Uniquer{seen: make(map[string]struct{})}
}

// Claim returns the note name for an entity. The first claim of a name gets
// "<display> (<kind>)". A clash (ignoring case) gets "<display> (<kind> <id>)".
//
// @created-by T006
// @modified-by T007
// @spec FR-009
func (u *Uniquer) Claim(display, kind string, id int64) string {
	name := EntityNoteName(display, kind)
	if _, taken := u.seen[strings.ToLower(name)]; taken {
		name = fmt.Sprintf("%s (%s %d)", baseName(display), kind, id)
	}
	u.seen[strings.ToLower(name)] = struct{}{}
	return name
}

// ClaimProject returns the note name for a project. Project names are not
// unique in the database, so the first claim of a name gets
// "<name> (project)" and a clash (ignoring case) gets "<name> (project <id>)".
//
// @created-by T015
// @spec FR-009
func (u *Uniquer) ClaimProject(name string, id int64) string {
	note := ProjectNoteName(name)
	if _, taken := u.seen[strings.ToLower(note)]; taken {
		note = fmt.Sprintf("%s (project %d)", baseName(name), id)
	}
	u.seen[strings.ToLower(note)] = struct{}{}
	return note
}
