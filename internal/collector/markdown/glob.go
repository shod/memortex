package markdown

import (
	"errors"
	"path"
	"strings"
)

// compiledGlob is one parsed pattern.
//
// segs are the pattern segments. When folder is true the pattern names a
// folder: it matches that folder and everything under it, and segs hold only
// the folder part.
//
// @created-by T016
type compiledGlob struct {
	segs   []string
	folder bool
}

// Globs is a compiled list of exclude patterns. The zero value matches
// nothing.
//
// @created-by T013
// @modified-by T016
type Globs struct {
	patterns []compiledGlob
	foldCase bool
}

// GlobProblem describes one pattern that CompileGlobs dropped.
//
// Index is the zero-based position of the pattern in the input list, Pattern
// is the pattern text and Message says what is wrong.
//
// @created-by T013
type GlobProblem struct {
	Index   int
	Pattern string
	Message string
}

// CompileGlobs compiles slash-style glob patterns.
//
// The syntax is in specs/031-markdown-source/contracts/config-markdown.md
// ("Glob syntax"). A bad pattern is dropped and reported in the problems; the
// other patterns still work. When foldCase is true, case is ignored.
//
// A pattern that has no slash, or only a trailing one, matches at any depth;
// any other pattern is anchored at the source root.
//
// @created-by T013
// @modified-by T016
func CompileGlobs(patterns []string, foldCase bool) (Globs, []GlobProblem) {
	g := Globs{foldCase: foldCase}

	var problems []GlobProblem

	for i, p := range patterns {
		cg, err := compileGlob(p, foldCase)
		if err != nil {
			problems = append(problems, GlobProblem{Index: i, Pattern: p, Message: err.Error()})

			continue
		}

		g.patterns = append(g.patterns, cg)
	}

	return g, problems
}

// compileGlob parses one pattern.
//
// @created-by T016
func compileGlob(pattern string, foldCase bool) (compiledGlob, error) {
	p := strings.TrimSpace(pattern)
	if foldCase {
		p = strings.ToLower(p)
	}

	anchored := strings.HasPrefix(p, "/")
	p = strings.TrimPrefix(p, "/")

	folder := strings.HasSuffix(p, "/")
	p = strings.TrimSuffix(p, "/")

	if !anchored && strings.Contains(p, "/") {
		anchored = true
	}

	segs := splitSegments(p)
	if len(segs) == 0 {
		return compiledGlob{}, errors.New("empty pattern")
	}

	if segs[len(segs)-1] == "**" {
		folder = true
		segs = segs[:len(segs)-1]
	}

	for _, s := range segs {
		if _, err := path.Match(s, "x"); err != nil {
			return compiledGlob{}, errors.New("bad pattern syntax")
		}
	}

	if !anchored && len(segs) > 0 {
		segs = append([]string{"**"}, segs...)
	}

	return compiledGlob{segs: segs, folder: folder}, nil
}

// splitSegments splits a slash path into its non-empty segments.
//
// @created-by T016
func splitSegments(p string) []string {
	var out []string

	for s := range strings.SplitSeq(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}

	return out
}

// Match reports whether rel (a slash path relative to the source root)
// matches any pattern. isDir tells whether rel is a folder.
//
// @created-by T013
// @modified-by T016
func (g Globs) Match(rel string, isDir bool) bool {
	if len(g.patterns) == 0 {
		return false
	}

	if g.foldCase {
		rel = strings.ToLower(rel)
	}

	segs := splitSegments(rel)
	for _, p := range g.patterns {
		if p.matches(segs, isDir) {
			return true
		}
	}

	return false
}

// matches reports whether the path segments match the pattern. A folder
// pattern matches when a folder on the path matches; the path itself counts
// only when it is a folder.
//
// @created-by T016
func (c compiledGlob) matches(segs []string, isDir bool) bool {
	if !c.folder {
		return matchSegments(c.segs, segs)
	}

	for k := 0; k <= len(segs); k++ {
		if k == len(segs) && !isDir {
			return false
		}

		if matchSegments(c.segs, segs[:k]) {
			return true
		}
	}

	return false
}

// matchSegments matches pattern segments against path segments. The segment
// "**" matches zero or more path segments; any other segment goes to
// path.Match.
//
// @created-by T016
func matchSegments(pat, segs []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			return matchStar(pat[1:], segs)
		}

		if len(segs) == 0 {
			return false
		}

		if ok, _ := path.Match(pat[0], segs[0]); !ok {
			return false
		}

		pat, segs = pat[1:], segs[1:]
	}

	return len(segs) == 0
}

// matchStar tries the rest of the pattern after a "**" at every position.
//
// @created-by T016
func matchStar(rest, segs []string) bool {
	if len(rest) == 0 {
		return true
	}

	for i := 0; i <= len(segs); i++ {
		if matchSegments(rest, segs[i:]) {
			return true
		}
	}

	return false
}
