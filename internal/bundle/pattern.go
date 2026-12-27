package bundle

import "strings"

// minSegments is the least number of segments of a repository pattern:
// host, owner and repository.
//
// @created-by T010
const minSegments = 3

// checkPattern returns a message when the pattern is too wide or the wildcard
// is misplaced, and an empty string for an accepted pattern.
//
// @created-by T010
// @spec FR-008
func checkPattern(pattern string) string {
	segments := strings.Split(pattern, "/")
	if len(segments) < minSegments {
		return "pattern " + quote(pattern) + " is too wide: it needs at least 3 segments (host/owner/repository)"
	}
	for _, seg := range segments[:len(segments)-1] {
		if strings.Contains(seg, "*") {
			return "pattern " + quote(pattern) + " is not allowed: the wildcard may appear only in the last segment"
		}
	}
	for _, seg := range segments {
		if seg == "" {
			return "pattern " + quote(pattern) + " has an empty segment"
		}
	}
	return ""
}

// quote wraps s in double quotes without escaping.
//
// @created-by T010
func quote(s string) string {
	return `"` + s + `"`
}

// Match reports which allowlist pattern matches the normalized origin.
// Matching is case-insensitive. The stored pattern string is returned.
//
// @created-by T009
// @modified-by T010
func (s Snapshot) Match(origin string) (string, bool) {
	if origin == "" {
		return "", false
	}
	segments := strings.Split(strings.ToLower(origin), "/")
	for _, pattern := range s.Patterns {
		if matchPattern(strings.ToLower(pattern), segments) {
			return pattern, true
		}
	}
	return "", false
}

// matchPattern compares a lower-case pattern with the segments of an origin.
// Every segment must match as a whole; the wildcard matches inside one segment only.
//
// @created-by T010
func matchPattern(pattern string, origin []string) bool {
	parts := strings.Split(pattern, "/")
	if len(parts) != len(origin) {
		return false
	}
	for i, part := range parts {
		if !matchSegment(part, origin[i]) {
			return false
		}
	}
	return true
}

// matchSegment matches one segment against a part where the wildcard stands
// for any run of characters.
//
// @created-by T010
func matchSegment(part, seg string) bool {
	chunks := strings.Split(part, "*")
	if len(chunks) == 1 {
		return part == seg
	}
	if !strings.HasPrefix(seg, chunks[0]) {
		return false
	}
	rest := seg[len(chunks[0]):]
	last := chunks[len(chunks)-1]
	for _, mid := range chunks[1 : len(chunks)-1] {
		idx := strings.Index(rest, mid)
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(mid):]
	}
	return strings.HasSuffix(rest, last)
}
