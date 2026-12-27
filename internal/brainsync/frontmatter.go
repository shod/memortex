package brainsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// valueKind tells which value a frontmatter entry holds.
type valueKind int

const (
	valString valueKind = iota
	valInt
	valBool
	valList
)

// value is one parsed frontmatter value.
type value struct {
	kind valueKind
	str  string
	num  int64
	flag bool
	list []string
}

// Frontmatter holds the properties of a note, read by ParseFrontmatter.
// It keeps every key, also keys that this version does not know.
//
// @created-by T016
// @modified-by T017
// @spec FR-006
type Frontmatter struct {
	values map[string]value
}

// String returns the string value of key. The bool is false when the key is
// missing or does not hold a string. A plain word or date, such as
// "shodbrain: card" or "occurred: 2026-11-10", counts as a string.
//
// @created-by T016
// @modified-by T017
// @spec FR-006
func (f Frontmatter) String(key string) (string, bool) {
	v, ok := f.values[key]
	if !ok || v.kind != valString {
		return "", false
	}
	return v.str, true
}

// Int returns the integer value of key. The bool is false when the key is
// missing or does not hold an integer.
//
// @created-by T016
// @modified-by T017
// @spec FR-006
func (f Frontmatter) Int(key string) (int64, bool) {
	v, ok := f.values[key]
	if !ok || v.kind != valInt {
		return 0, false
	}
	return v.num, true
}

// Bool returns the boolean value of key. The bool is false when the key is
// missing or does not hold a boolean.
//
// @created-by T016
// @modified-by T017
// @spec FR-006
func (f Frontmatter) Bool(key string) (value, ok bool) {
	v, found := f.values[key]
	if !found || v.kind != valBool {
		return false, false
	}
	return v.flag, true
}

// List returns the list value of key. The bool is false when the key is
// missing or does not hold a list. The caller owns the returned slice.
//
// @created-by T016
// @modified-by T017
// @spec FR-006
func (f Frontmatter) List(key string) ([]string, bool) {
	v, ok := f.values[key]
	if !ok || v.kind != valList {
		return nil, false
	}
	return append([]string{}, v.list...), true
}

// errNoFrontmatter reports a note without a complete frontmatter block.
var errNoFrontmatter = errors.New("frontmatter block not found")

// ParseFrontmatter reads the frontmatter block that the 010 writer makes and
// returns it with the body, which is every byte after the closing --- line.
// The input comes from other machines, so the parser is strict and never
// panics: any unexpected line gives an error.
//
// @created-by T016
// @modified-by T017
// @spec FR-006
func ParseFrontmatter(raw []byte) (fm Frontmatter, body []byte, err error) {
	// A UTF-8 byte order mark that an editor added is not part of the note.
	rest := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	line, rest, ok := nextLine(rest)
	if !ok || line != "---" {
		return Frontmatter{}, nil, errNoFrontmatter
	}

	values := map[string]value{}
	var listKey string // key that waits for list items, or ""
	closed := false
	lineNo := 1
	for len(rest) > 0 {
		line, rest, _ = nextLine(rest)
		lineNo++
		if line == "---" {
			closed = true
			break
		}
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] == '\t' {
			return Frontmatter{}, nil, fmt.Errorf("line %d: tab indentation", lineNo)
		}
		if line[0] == ' ' {
			item, perr := parseListItem(line)
			if perr != nil {
				return Frontmatter{}, nil, fmt.Errorf("line %d: %w", lineNo, perr)
			}
			if listKey == "" {
				return Frontmatter{}, nil, fmt.Errorf("line %d: list item without a key", lineNo)
			}
			v := values[listKey]
			v.kind = valList
			v.list = append(v.list, item)
			values[listKey] = v
			continue
		}
		key, val, perr := parseProperty(line)
		if perr != nil {
			return Frontmatter{}, nil, fmt.Errorf("line %d: %w", lineNo, perr)
		}
		if _, dup := values[key]; dup {
			return Frontmatter{}, nil, fmt.Errorf("line %d: duplicate key", lineNo) // never the key: it is file text
		}
		listKey = ""
		if val == "" {
			// A key without a value: a block list follows, or the value is empty.
			values[key] = value{kind: valString}
			listKey = key
			continue
		}
		v, perr := parseScalar(val)
		if perr != nil {
			return Frontmatter{}, nil, fmt.Errorf("line %d: %w", lineNo, perr)
		}
		values[key] = v
	}
	if !closed {
		return Frontmatter{}, nil, errors.New("frontmatter closing --- line not found")
	}
	return Frontmatter{values: values}, rest, nil
}

// nextLine returns the first line of b without its line break (LF or CRLF)
// and the bytes after it. ok is false when b is empty.
func nextLine(b []byte) (line string, rest []byte, ok bool) {
	if len(b) == 0 {
		return "", b, false
	}
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return strings.TrimSuffix(string(b), "\r"), b[len(b):], true
	}
	return strings.TrimSuffix(string(b[:i]), "\r"), b[i+1:], true
}

// parseProperty splits a "key: value" line. The value is trimmed.
func parseProperty(line string) (key, val string, err error) {
	i := strings.IndexByte(line, ':')
	if i <= 0 {
		return "", "", errors.New("expected key: value")
	}
	key = line[:i]
	if strings.TrimSpace(key) != key {
		return "", "", errors.New("bad key")
	}
	return key, strings.TrimSpace(line[i+1:]), nil
}

// parseListItem reads a "  - "text"" line.
func parseListItem(line string) (string, error) {
	s := strings.TrimLeft(line, " ")
	if !strings.HasPrefix(s, "- ") {
		return "", errors.New("expected a list item")
	}
	s = strings.TrimSpace(s[2:])
	if s == "" || s[0] != '"' {
		return "", errors.New("list item is not a quoted string")
	}
	return unquote(s)
}

// parseScalar reads a value after "key:". A value in double quotes is a JSON
// string. Other values are an inline empty list, a boolean, an integer, or a
// plain word such as card or a date.
func parseScalar(s string) (value, error) {
	switch {
	case s[0] == '"':
		str, err := unquote(s)
		if err != nil {
			return value{}, err
		}
		return value{kind: valString, str: str}, nil
	case s == "[]":
		return value{kind: valList, list: []string{}}, nil
	case s == "true":
		return value{kind: valBool, flag: true}, nil
	case s == "false":
		return value{kind: valBool}, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return value{kind: valInt, num: n}, nil
	}
	return value{kind: valString, str: s}, nil
}

// unquote decodes one JSON string. Text after the closing quote is an error.
func unquote(s string) (string, error) {
	var out string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		// The json error holds a character of the file: return a fixed text.
		return "", errors.New("bad quoted string")
	}
	return out, nil
}
