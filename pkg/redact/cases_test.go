package redact_test

import (
	"encoding/binary"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// posCase is a positive case: in must become want, with the given counts.
type posCase struct {
	in, want string
	types    map[string]int
}

// typeCases holds all cases of one secret type.
type typeCases struct {
	pos []posCase
	neg []string
}

// cases maps a type name to its cases. Case files fill it from init().
var cases = map[string]typeCases{}

// register adds the cases of one type. It panics on a duplicate type name.
func register(typeName string, c typeCases) {
	if _, ok := cases[typeName]; ok {
		panic("redact: duplicate case type " + typeName)
	}
	cases[typeName] = c
}

// token returns a deterministic pseudo-random string of n characters from
// alphabet. The same seed always gives the same token (research R9).
func token(seed uint64, n int, alphabet string) string {
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:8], seed)
	rng := rand.New(rand.NewChaCha8(key))

	chars := []rune(alphabet)
	var b strings.Builder
	for range n {
		b.WriteRune(chars[rng.IntN(len(chars))])
	}
	return b.String()
}

// marker returns the redaction marker for a type name.
func marker(name string) string {
	return "[REDACTED:" + name + "]"
}

// runTypeCases runs all positive and negative cases of one type.
func runTypeCases(t *testing.T, typeName string) {
	t.Helper()
	c := cases[typeName]

	for i, pc := range c.pos {
		t.Run(fmt.Sprintf("pos_%d", i), func(t *testing.T) {
			got := redact.Redact(pc.in)
			if got.Text != pc.want {
				t.Errorf("Text = %q, want %q", got.Text, pc.want)
			}
			total := 0
			for _, n := range pc.types {
				total += n
			}
			if got.Total != total {
				t.Errorf("Total = %d, want %d", got.Total, total)
			}
			if len(pc.types) == 0 {
				if got.ByType != nil {
					t.Errorf("ByType = %v, want nil", got.ByType)
				}
			} else if !maps.Equal(got.ByType, pc.types) {
				t.Errorf("ByType = %v, want %v", got.ByType, pc.types)
			}
		})
	}

	for i, in := range c.neg {
		t.Run(fmt.Sprintf("neg_%d", i), func(t *testing.T) {
			got := redact.Redact(in)
			if got.Text != in {
				t.Errorf("Text = %q, want unchanged %q", got.Text, in)
			}
			if got.Total != 0 {
				t.Errorf("Total = %d, want 0", got.Total)
			}
			if got.ByType != nil {
				t.Errorf("ByType = %v, want nil", got.ByType)
			}
		})
	}
}

// TestHelpers checks the helpers themselves.
func TestHelpers(t *testing.T) {
	const alphabet = "abcdef0123456789"

	a, b := token(1, 32, alphabet), token(1, 32, alphabet)
	if a != b {
		t.Errorf("token is not deterministic: %q vs %q", a, b)
	}
	if len([]rune(a)) != 32 {
		t.Errorf("token length = %d, want 32", len([]rune(a)))
	}
	if a == token(2, 32, alphabet) {
		t.Error("different seeds gave the same token")
	}
	if got, want := marker("jwt"), "[REDACTED:jwt]"; got != want {
		t.Errorf("marker = %q, want %q", got, want)
	}

	register("helpers_only", typeCases{neg: []string{"plain text", ""}})
	defer delete(cases, "helpers_only")
	runTypeCases(t, "helpers_only")
}

// minCases is the least number of positive and of negative cases per type
// (research R10, FR-014).
const minCases = 3

// coverageProblems returns one sorted message for each type in types that has
// fewer than minCases positive or negative cases, and for each type in the
// case map that is not in types.
func coverageProblems(types []string, cases map[string]typeCases) []string {
	var problems []string

	for _, name := range types {
		c := cases[name] // a missing entry is the zero value: no cases at all
		if len(c.pos) < minCases {
			problems = append(problems, fmt.Sprintf("type %q has %d positive cases, want at least %d", name, len(c.pos), minCases))
		}
		if len(c.neg) < minCases {
			problems = append(problems, fmt.Sprintf("type %q has %d negative cases, want at least %d", name, len(c.neg), minCases))
		}
	}

	for name := range cases {
		if !slices.Contains(types, name) {
			problems = append(problems, fmt.Sprintf("cases exist for unknown type %q", name))
		}
	}

	slices.Sort(problems)
	return problems
}

// TestTypeCoverage fails when a built-in type has too few cases, or when the
// case map has a type that the default rule set does not have (FR-014).
func TestTypeCoverage(t *testing.T) {
	for _, problem := range coverageProblems(redact.Default().Types(), cases) {
		t.Error(problem)
	}
}

// TestCoverageProblems checks coverageProblems with a fake type list and a
// fake case map. A type without cases must be reported (US4 scenario 2).
func TestCoverageProblems(t *testing.T) {
	three := []posCase{{}, {}, {}}
	negs := []string{"a", "b", "c"}

	types := []string{"covered", "no_cases", "few_pos", "few_neg"}
	fake := map[string]typeCases{
		"covered": {pos: three, neg: negs},
		"few_pos": {pos: three[:2], neg: negs},
		"few_neg": {pos: three, neg: negs[:1]},
		"orphan":  {pos: three, neg: negs},
	}

	got := coverageProblems(types, fake)
	want := []string{
		`cases exist for unknown type "orphan"`,
		`type "few_neg" has 1 negative cases, want at least 3`,
		`type "few_pos" has 2 positive cases, want at least 3`,
		`type "no_cases" has 0 negative cases, want at least 3`,
		`type "no_cases" has 0 positive cases, want at least 3`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("coverageProblems = %q, want %q", got, want)
	}

	if got := coverageProblems([]string{"covered"}, map[string]typeCases{"covered": fake["covered"]}); len(got) != 0 {
		t.Errorf("fully covered type gave messages: %q", got)
	}
}
