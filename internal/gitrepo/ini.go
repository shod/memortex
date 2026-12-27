package gitrepo

import (
	"errors"
	"fmt"
	"strings"
)

// parseOriginURL reads git config text and returns the "url" of the section
// [remote "origin"]. Section names and keys are case-insensitive, the
// subsection is case-sensitive. Other sections (include, url, ...) are
// skipped, so "include" and "insteadOf" are never followed. The last "url"
// value wins. A malformed line gives an error.
//
// @created-by T008
// @spec FR-010
func parseOriginURL(text string) (url string, ok bool, err error) {
	inOrigin := false
	inSection := false
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			origin, perr := parseSectionHeader(line)
			if perr != nil {
				return "", false, fmt.Errorf("line %d: %w", i+1, perr)
			}
			inSection = true
			inOrigin = origin
			continue
		}
		if !inSection {
			return "", false, fmt.Errorf("line %d: entry outside a section", i+1)
		}
		key, value, hasValue := strings.Cut(line, "=")
		if !inOrigin || !hasValue || !strings.EqualFold(strings.TrimSpace(key), "url") {
			continue
		}
		url, ok = unquote(strings.TrimSpace(value)), true
	}
	return url, ok && url != "", nil
}

// parseSectionHeader parses a "[name]" or a `[name "sub"]` line and reports
// whether it is [remote "origin"].
func parseSectionHeader(line string) (isOrigin bool, err error) {
	end := strings.IndexByte(line, ']')
	if end < 0 {
		return false, errors.New("section header without a closing bracket")
	}
	if rest := strings.TrimSpace(line[end+1:]); rest != "" && rest[0] != '#' && rest[0] != ';' {
		return false, errors.New("text after section header")
	}
	name, sub, hasSub := strings.Cut(strings.TrimSpace(line[1:end]), " ")
	if name == "" {
		return false, errors.New("empty section name")
	}
	if !hasSub {
		return false, nil
	}
	sub = strings.TrimSpace(sub)
	if len(sub) < 2 || sub[0] != '"' || sub[len(sub)-1] != '"' {
		return false, errors.New("unterminated subsection name")
	}
	return strings.EqualFold(name, "remote") && sub[1:len(sub)-1] == "origin", nil
}

// unquote removes one pair of double quotes around a value, or a trailing
// comment after an unquoted value.
func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' {
		if end := strings.LastIndexByte(v, '"'); end > 0 {
			return v[1:end]
		}
	}
	for i := 1; i < len(v); i++ {
		if (v[i] == '#' || v[i] == ';') && (v[i-1] == ' ' || v[i-1] == '\t') {
			return strings.TrimSpace(v[:i])
		}
	}
	return v
}
