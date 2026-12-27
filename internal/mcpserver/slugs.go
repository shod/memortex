package mcpserver

import (
	"sort"
	"strings"
)

// closestSlugs returns up to n slugs nearest to input by Levenshtein distance
// on lower-case runes. Equal distances are ordered by slug. The input slice is
// not modified.
//
// @created-by T017
func closestSlugs(input string, slugs []string, n int) []string {
	if n <= 0 || len(slugs) == 0 {
		return []string{}
	}
	in := []rune(strings.ToLower(input))
	type scored struct {
		slug string
		dist int
	}
	items := make([]scored, len(slugs))
	for i, s := range slugs {
		items[i] = scored{s, levenshtein(in, []rune(strings.ToLower(s)))}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].dist != items[j].dist {
			return items[i].dist < items[j].dist
		}
		return items[i].slug < items[j].slug
	})
	if n > len(items) {
		n = len(items)
	}
	out := make([]string, n)
	for i := range out {
		out[i] = items[i].slug
	}
	return out
}

// levenshtein returns the edit distance between two rune slices.
//
// @created-by T017
func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
