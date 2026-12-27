package bundle

import (
	"errors"
	"strings"
)

// Match reports whether the slash path matches the glob. `*` matches inside
// one segment, `?` matches one character except `/`, and `**` matches zero or
// more segments. The match ignores case. An empty path never matches.
//
// @created-by T016
// @modified-by T019
// @spec FR-008
func Match(glob, path string) bool {
	if path == "" {
		return false
	}
	g := strings.Split(strings.ToLower(glob), "/")
	p := strings.Split(strings.ToLower(path), "/")
	return globSegments(g, p)
}

// ValidGlob returns an error when the glob is not allowed: a leading `/`, a
// `..` segment or a `\` character.
//
// @created-by T016
// @modified-by T019
// @spec FR-008
func ValidGlob(glob string) error {
	if strings.HasPrefix(glob, "/") {
		return errors.New("glob must not start with '/'")
	}
	if strings.Contains(glob, `\`) {
		return errors.New(`glob must use '/' and must not contain '\'`)
	}
	for _, seg := range strings.Split(glob, "/") {
		if seg == ".." {
			return errors.New("glob must not contain a '..' segment")
		}
	}
	return nil
}

// globSegments matches glob segments against path segments. A `**` segment
// matches zero or more path segments.
//
// @created-by T019
// @spec FR-008
func globSegments(g, p []string) bool {
	for len(g) > 0 {
		if g[0] == "**" {
			rest := g[1:]
			if len(rest) == 0 {
				return true
			}
			for i := 0; i <= len(p); i++ {
				if globSegments(rest, p[i:]) {
					return true
				}
			}
			return false
		}
		if len(p) == 0 || !globSegment(g[0], p[0]) {
			return false
		}
		g, p = g[1:], p[1:]
	}
	return len(p) == 0
}

// globSegment matches one glob segment against one path segment. `*` matches
// any run of characters and `?` matches exactly one character.
//
// @created-by T019
// @spec FR-008
func globSegment(glob, name string) bool {
	gr, nr := []rune(glob), []rune(name)
	gi, ni := 0, 0
	star, mark := -1, 0
	for ni < len(nr) {
		switch {
		case gi < len(gr) && gr[gi] == '*':
			star, mark = gi, ni
			gi++
		case gi < len(gr) && (gr[gi] == '?' || gr[gi] == nr[ni]):
			gi++
			ni++
		case star >= 0:
			mark++
			ni = mark
			gi = star + 1
		default:
			return false
		}
	}
	for gi < len(gr) && gr[gi] == '*' {
		gi++
	}
	return gi == len(gr)
}
