package obsidian

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
	"time"
)

// propKind tells which value a Prop holds.
//
// @created-by T008
// @spec FR-003
type propKind int

// Property value kinds.
//
// @created-by T008
// @spec FR-003
const (
	kindString propKind = iota
	kindInt
	kindBool
	kindDate
	kindList
	kindWord
)

// Prop is one frontmatter property: a key and one typed value.
//
// @created-by T008
// @spec FR-003
type Prop struct {
	key  string
	kind propKind
	str  string
	num  int64
	flag bool
	date time.Time
	list []string
}

// Str returns a string property. The writer JSON-quotes the value.
//
// @created-by T008
// @spec FR-003
func Str(key, value string) Prop { return Prop{key: key, kind: kindString, str: value} }

// Int returns an integer property. The writer prints it plain.
//
// @created-by T008
// @spec FR-003
func Int(key string, value int64) Prop { return Prop{key: key, kind: kindInt, num: value} }

// Bool returns a boolean property. The writer prints true or false.
//
// @created-by T008
// @spec FR-003
func Bool(key string, value bool) Prop { return Prop{key: key, kind: kindBool, flag: value} }

// Date returns a date property. The writer prints the UTC date as YYYY-MM-DD.
//
// @created-by T008
// @spec FR-003
func Date(key string, value time.Time) Prop { return Prop{key: key, kind: kindDate, date: value} }

// List returns a string list property. The writer prints a YAML block list
// of JSON strings, or [] when the list is empty.
//
// @created-by T008
// @spec FR-003
func List(key string, values []string) Prop { return Prop{key: key, kind: kindList, list: values} }

// safeWord matches the only values Word writes unquoted.
var safeWord = regexp.MustCompile(`^[a-z]+$`)

// Word returns a string property written without quotes, as in
// "shodbrain: card". Use it only for constant words from code, never for
// card text. A value that does not match [a-z]+ falls back to a quoted string.
//
// @created-by T009
// @spec FR-003
func Word(key, value string) Prop {
	if !safeWord.MatchString(value) {
		return Str(key, value)
	}
	return Prop{key: key, kind: kindWord, str: value}
}

// quote returns s as a JSON string, which is a valid YAML double-quoted scalar.
// HTML characters stay plain.
//
// @created-by T009
// @spec FR-003
func quote(s string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return "", err
	}
	out := buf.String()
	return out[:len(out)-1], nil // drop the trailing newline of Encode
}

// WriteFrontmatter writes the property block, from the opening --- line to
// the closing --- line, to w.
//
// @created-by T008
// @modified-by T009
// @spec FR-003
func WriteFrontmatter(w io.Writer, props []Prop) error {
	var out bytes.Buffer
	out.WriteString("---\n")
	for _, p := range props {
		out.WriteString(p.key)
		out.WriteString(":")
		switch p.kind {
		case kindString:
			q, err := quote(p.str)
			if err != nil {
				return err
			}
			out.WriteString(" " + q)
		case kindWord:
			out.WriteString(" " + p.str)
		case kindInt:
			out.WriteString(" " + strconv.FormatInt(p.num, 10))
		case kindBool:
			out.WriteString(" " + strconv.FormatBool(p.flag))
		case kindDate:
			out.WriteString(" " + p.date.UTC().Format("2006-01-02"))
		case kindList:
			if len(p.list) == 0 {
				out.WriteString(" []")
				break
			}
			for _, v := range p.list {
				q, err := quote(v)
				if err != nil {
					return err
				}
				out.WriteString("\n  - " + q)
			}
		}
		out.WriteString("\n")
	}
	out.WriteString("---\n")
	_, err := w.Write(out.Bytes())
	return err
}
