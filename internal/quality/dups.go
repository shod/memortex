package quality

import "sort"

// maxKeyCards is the largest number of cards of one project that may hold a word for the word
// to be an index key. A word held by more cards is too common to find near-duplicates.
//
// @created-by T011
// @spec FR-002
const maxKeyCards = 50

// DupResult is the duplicate group of one card.
//
// Group is the smallest card id of the group. Score is the group score in percent (0..100):
// the minimum pair score on the edges that built the group, rounded down.
//
// @created-by T011
// @spec FR-002
type DupResult struct {
	Group int64
	Score int
}

// Jaccard returns |A∩B| / |A∪B| in the range 0..1. It returns 0 when a set is empty.
//
// @created-by T011
// @created-by T016
// @spec FR-002
func Jaccard(a, b map[string]struct{}) float64 {
	inter, union := overlap(a, b)
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// overlap returns the size of the intersection and of the union of two word sets.
//
// @created-by T016
func overlap(a, b map[string]struct{}) (inter, union int) {
	if len(a) > len(b) {
		a, b = b, a
	}
	for w := range a {
		if _, ok := b[w]; ok {
			inter++
		}
	}
	return inter, len(a) + len(b) - inter
}

// unionFind is a disjoint-set forest with path compression.
//
// @created-by T016
type unionFind struct {
	parent []int
}

// newUnionFind returns a forest of n single-element sets.
//
// @created-by T016
func newUnionFind(n int) *unionFind {
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	return &unionFind{parent: p}
}

// find returns the root of the set of x.
//
// @created-by T016
func (u *unionFind) find(x int) int {
	for u.parent[x] != x {
		u.parent[x] = u.parent[u.parent[x]]
		x = u.parent[x]
	}
	return x
}

// union joins the sets of a and b.
//
// @created-by T016
func (u *unionFind) union(a, b int) {
	ra, rb := u.find(a), u.find(b)
	if ra != rb {
		u.parent[rb] = ra
	}
}

// dupEdge is a pair of similar cards (indexes in the input slice) with its score in percent.
//
// @created-by T016
type dupEdge struct {
	a, b  int
	score int
}

// Duplicates finds near-duplicate cards. Only cards inside one project and namespace are
// compared. A pair with a score at or above thresholdPct (percent, rounded down) is an edge;
// connected cards form one group. The result holds only cards that are in a group.
//
// The word set of a card is Words(title + " " + summary). An inverted index (word to cards)
// per project and namespace limits the pairs to cards that share a word. A word held by more
// than maxKeyCards cards of the group is not an index key.
//
// @created-by T011
// @created-by T016
// @spec FR-002
func Duplicates(cards []CardInput, thresholdPct int) map[int64]DupResult {
	type groupKey struct{ project, namespace string }
	buckets := make(map[groupKey][]int)
	sets := make([]map[string]struct{}, len(cards))
	for i, c := range cards {
		k := groupKey{c.Project, c.Namespace}
		buckets[k] = append(buckets[k], i)
		sets[i] = Words(c.Title + " " + c.Summary)
	}

	var edges []dupEdge
	stamp := make([]int, len(cards)) // stamp[j] == i+1: pair (i, j) is already checked
	for _, members := range buckets {
		if len(members) < 2 {
			continue
		}
		index := make(map[string][]int)
		for _, i := range members {
			for w := range sets[i] {
				index[w] = append(index[w], i)
			}
		}
		for _, i := range members {
			for w := range sets[i] {
				holders := index[w]
				if len(holders) > maxKeyCards {
					continue
				}
				for _, j := range holders {
					if j <= i || stamp[j] == i+1 {
						continue
					}
					stamp[j] = i + 1
					inter, union := overlap(sets[i], sets[j])
					if union == 0 {
						continue
					}
					if score := inter * 100 / union; score >= thresholdPct {
						edges = append(edges, dupEdge{a: i, b: j, score: score})
					}
				}
			}
		}
	}
	if len(edges) == 0 {
		return nil
	}

	uf := newUnionFind(len(cards))
	for _, e := range edges {
		uf.union(e.a, e.b)
	}
	groupMin := make(map[int]int) // root -> minimum edge score
	seen := make(map[int]bool)
	var inGroup []int
	for _, e := range edges {
		root := uf.find(e.a)
		if m, ok := groupMin[root]; !ok || e.score < m {
			groupMin[root] = e.score
		}
		for _, i := range [2]int{e.a, e.b} {
			if !seen[i] {
				seen[i] = true
				inGroup = append(inGroup, i)
			}
		}
	}
	sort.Ints(inGroup)
	groupID := make(map[int]int64) // root -> smallest card id
	for _, i := range inGroup {
		root := uf.find(i)
		if id, ok := groupID[root]; !ok || cards[i].ID < id {
			groupID[root] = cards[i].ID
		}
	}
	out := make(map[int64]DupResult, len(inGroup))
	for _, i := range inGroup {
		root := uf.find(i)
		out[cards[i].ID] = DupResult{Group: groupID[root], Score: groupMin[root]}
	}
	return out
}
