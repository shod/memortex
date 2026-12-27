package quality

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
)

// dupCard builds a card whose word set comes from text.
func dupCard(id int64, project, namespace, text string) CardInput {
	return CardInput{ID: id, Project: project, Namespace: namespace, Title: text}
}

// wordList returns the words "zorb1a", "zorb2a", ... for the numbers from..to, joined by spaces.
func wordList(from, to int) string {
	parts := make([]string, 0, to-from+1)
	for i := from; i <= to; i++ {
		parts = append(parts, fmt.Sprintf("zorb%da", i))
	}
	return strings.Join(parts, " ")
}

func set(words ...string) map[string]struct{} {
	s := make(map[string]struct{}, len(words))
	for _, w := range words {
		s[w] = struct{}{}
	}
	return s
}

// TestJaccard covers the similarity of two word sets.
//
// @created-by T011
// @spec FR-002
func TestJaccard(t *testing.T) {
	tests := []struct {
		name string
		a, b map[string]struct{}
		want float64
	}{
		{"identical sets", set("aaa", "bbb"), set("aaa", "bbb"), 1},
		{"disjoint sets", set("aaa", "bbb"), set("ccc", "ddd"), 0},
		{"half overlap", set("aaa", "bbb", "ccc"), set("bbb", "ccc", "ddd"), 0.5},
		{"subset", set("aaa", "bbb"), set("aaa", "bbb", "ccc", "ddd"), 0.5},
		{"both empty", set(), set(), 0},
		{"one empty", set("aaa"), set(), 0},
		{"nil sets", nil, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Jaccard(tt.a, tt.b); got != tt.want {
				t.Errorf("Jaccard = %v, want %v", got, tt.want)
			}
			if got := Jaccard(tt.b, tt.a); got != tt.want {
				t.Errorf("Jaccard (swapped) = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestDuplicatesSameProjectAndNamespace checks that cards are compared only inside one
// project and one namespace.
//
// @created-by T011
// @spec FR-002
func TestDuplicatesSameProjectAndNamespace(t *testing.T) {
	text := wordList(1, 5)
	tests := []struct {
		name  string
		cards []CardInput
		want  bool
	}{
		{"same project and namespace", []CardInput{dupCard(1, "p", "ns", text), dupCard(2, "p", "ns", text)}, true},
		{"other project", []CardInput{dupCard(1, "p", "ns", text), dupCard(2, "q", "ns", text)}, false},
		{"other namespace", []CardInput{dupCard(1, "p", "a", text), dupCard(2, "p", "b", text)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Duplicates(tt.cards, 80)
			if tt.want {
				if len(got) != 2 || got[1].Group != 1 || got[2].Group != 1 {
					t.Fatalf("want cards 1 and 2 in group 1, got %+v", got)
				}
				if got[1].Score != 100 || got[2].Score != 100 {
					t.Errorf("want score 100, got %+v", got)
				}
				return
			}
			if len(got) != 0 {
				t.Errorf("want no groups, got %+v", got)
			}
		})
	}
}

// TestDuplicatesThreshold checks that a pair at or above the threshold joins a group
// and a pair below it does not. Four shared words of five give a score of 80.
//
// @created-by T011
// @spec FR-002
func TestDuplicatesThreshold(t *testing.T) {
	cards := []CardInput{
		dupCard(1, "p", "ns", wordList(1, 4)),
		dupCard(2, "p", "ns", wordList(1, 5)),
	}
	at := Duplicates(cards, 80)
	if len(at) != 2 || at[1].Group != 1 || at[2].Group != 1 || at[1].Score != 80 {
		t.Errorf("threshold 80: want both cards in group 1 with score 80, got %+v", at)
	}
	if above := Duplicates(cards, 81); len(above) != 0 {
		t.Errorf("threshold 81: want no groups, got %+v", above)
	}
}

// TestDuplicatesChain checks union-find: A-B and B-C put A, B and C in one group
// although A and C are not similar. The group id is the smallest card id and the group
// score is the minimum edge score (B-C: 5 of 7 words, rounded down to 71).
//
// @created-by T011
// @spec FR-002
func TestDuplicatesChain(t *testing.T) {
	cards := []CardInput{
		dupCard(7, "p", "ns", wordList(1, 5)),  // A
		dupCard(3, "p", "ns", wordList(1, 6)),  // B: A-B is 5/6 = 83
		dupCard(5, "p", "ns", wordList(2, 7)),  // C: B-C is 5/7 = 71, A-C is 4/8 = 50
		dupCard(9, "p", "ns", "unrelated qux"), // not similar to anyone
	}
	got := Duplicates(cards, 70)
	if len(got) != 3 {
		t.Fatalf("want 3 cards in a group, got %+v", got)
	}
	for _, id := range []int64{7, 3, 5} {
		r, ok := got[id]
		if !ok {
			t.Fatalf("card %d is not in a group: %+v", id, got)
		}
		if r.Group != 3 {
			t.Errorf("card %d: group = %d, want 3 (smallest card id)", id, r.Group)
		}
		if r.Score != 71 {
			t.Errorf("card %d: score = %d, want 71 (minimum edge score)", id, r.Score)
		}
	}
	if _, ok := got[9]; ok {
		t.Errorf("card 9 must not be in a group")
	}
}

// TestDuplicatesOneGroupPerCard checks that two separate sets of duplicates make two
// groups and that every card is in exactly one group.
//
// @created-by T011
// @spec FR-002
func TestDuplicatesOneGroupPerCard(t *testing.T) {
	cards := []CardInput{
		dupCard(4, "p", "ns", wordList(1, 5)),
		dupCard(2, "p", "ns", wordList(1, 5)),
		dupCard(8, "p", "ns", wordList(11, 15)),
		dupCard(6, "p", "ns", wordList(11, 15)),
		dupCard(1, "p", "ns", wordList(21, 25)),
	}
	got := Duplicates(cards, 80)
	if len(got) != 4 {
		t.Fatalf("want 4 cards in groups, got %+v", got)
	}
	want := map[int64]int64{4: 2, 2: 2, 8: 6, 6: 6}
	for id, group := range want {
		if got[id].Group != group {
			t.Errorf("card %d: group = %d, want %d", id, got[id].Group, group)
		}
	}
	if _, ok := got[1]; ok {
		t.Errorf("card 1 is alone and must not be in a group")
	}
}

// TestDuplicatesCommonWordIsNotIndexKey checks that a word held by more than maxKeyCards
// cards of a project does not make candidate pairs. Cards 1 and 2 hold only that word, so
// they would score 100 if they were compared.
//
// @created-by T011
// @spec FR-002
func TestDuplicatesCommonWordIsNotIndexKey(t *testing.T) {
	build := func(holders int) []CardInput {
		cards := []CardInput{
			dupCard(1, "p", "ns", "commonword"),
			dupCard(2, "p", "ns", "commonword"),
		}
		for i := 0; i < holders-2; i++ {
			cards = append(cards, dupCard(int64(100+i), "p", "ns",
				fmt.Sprintf("commonword own%dalpha own%dbeta", i, i)))
		}
		return cards
	}

	// Exactly maxKeyCards holders: the word is still a key, cards 1 and 2 are found.
	got := Duplicates(build(maxKeyCards), 50)
	if got[1].Group != 1 || got[2].Group != 1 {
		t.Errorf("%d holders: want cards 1 and 2 in group 1, got %+v", maxKeyCards, got)
	}

	// One more holder: the word is not a key, the pair is never compared.
	got = Duplicates(build(maxKeyCards+1), 50)
	if len(got) != 0 {
		t.Errorf("%d holders: want no groups, got %+v", maxKeyCards+1, got)
	}
}

// TestDuplicatesPerf checks that 3 000 cards of one project finish in under 2 s (research R2).
// Every 100th card repeats the text of the card before it.
//
// @created-by T011
// @spec FR-002
func TestDuplicatesPerf(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test is skipped in short mode")
	}
	const n = 3000
	textOf := func(i int) string {
		return fmt.Sprintf("topic%d area%d uniq%da uniq%db uniq%dc uniq%dd", i%100, i%37, i, i, i, i)
	}
	cards := make([]CardInput, 0, n)
	wantGroups := 0
	for i := 1; i <= n; i++ {
		text := textOf(i)
		if i%100 == 0 && i > 100 {
			text = textOf(i - 1)
			wantGroups++
		}
		cards = append(cards, dupCard(int64(i), "p", "ns", text))
	}

	start := time.Now()
	got := Duplicates(cards, 80)
	elapsed := time.Since(start)

	if limit := perfslack.Scale(2 * time.Second); elapsed > limit {
		t.Errorf("Duplicates took %v for %d cards, want under %v", elapsed, n, limit)
	}
	groups := map[int64]struct{}{}
	for _, r := range got {
		groups[r.Group] = struct{}{}
	}
	if len(groups) != wantGroups {
		t.Errorf("groups = %d, want %d", len(groups), wantGroups)
	}
}
