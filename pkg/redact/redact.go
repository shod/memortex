package redact

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Result is the output of one redaction call. It never contains a secret.
type Result struct {
	Text   string         // masked text
	Total  int            // number of replaced secrets
	ByType map[string]int // replacements per type name; nil when Total == 0
}

// Rule is one secret type. Priority is the position in the rule set.
type Rule struct {
	Name   string                     // ^[a-z0-9_]+$, unique in a rule set
	Marker string                     // name in [REDACTED:<Marker>]; "" means Name
	Find   func(text string) [][2]int // byte spans [start, end) of secrets
}

// nameRe is the allowed form of a rule name and of a marker name.
var nameRe = regexp.MustCompile(`^[a-z0-9_]+$`)

// existingMarkerRe finds markers that are already in the input (research R4, rule 0).
var existingMarkerRe = regexp.MustCompile(`\[REDACTED:[a-z0-9_]+\]`)

// compiledRule is a validated rule with its ready marker text.
type compiledRule struct {
	name   string
	marker string // full replacement text, [REDACTED:<name>]
	find   func(text string) [][2]int
}

// Redactor is an immutable ordered rule set. Safe for concurrent use.
type Redactor struct {
	rules []compiledRule
}

// span is a candidate match in the original text before the overlap step (research R2).
type span struct {
	start, end int
	prio       int // 0 = protected existing marker; rule index + 1 otherwise
}

// New validates the rules and builds a Redactor. The order of rules is their priority.
func New(rules ...Rule) (*Redactor, error) {
	seen := make(map[string]struct{}, len(rules))
	compiled := make([]compiledRule, 0, len(rules))
	for i, rule := range rules {
		if !nameRe.MatchString(rule.Name) {
			return nil, fmt.Errorf("redact: rule %d: invalid name %q", i, rule.Name)
		}
		if _, dup := seen[rule.Name]; dup {
			return nil, fmt.Errorf("redact: rule %d: duplicate name %q", i, rule.Name)
		}
		seen[rule.Name] = struct{}{}
		if rule.Marker != "" && !nameRe.MatchString(rule.Marker) {
			return nil, fmt.Errorf("redact: rule %q: invalid marker %q", rule.Name, rule.Marker)
		}
		if rule.Find == nil {
			return nil, errors.New("redact: rule " + rule.Name + ": Find is nil")
		}
		shown := rule.Marker
		if shown == "" {
			shown = rule.Name
		}
		compiled = append(compiled, compiledRule{
			name:   rule.Name,
			marker: "[REDACTED:" + shown + "]",
			find:   rule.Find,
		})
	}
	return &Redactor{rules: compiled}, nil
}

// Redact masks all secrets in text.
func (r *Redactor) Redact(text string) Result {
	if text == "" || len(r.rules) == 0 {
		return Result{Text: text}
	}

	// Collect candidate spans from the original text.
	var cands []span
	for _, loc := range existingMarkerRe.FindAllStringIndex(text, -1) {
		cands = append(cands, span{start: loc[0], end: loc[1], prio: 0})
	}
	for i, rule := range r.rules {
		for _, sp := range rule.find(text) {
			if sp[0] < 0 || sp[0] >= sp[1] || sp[1] > len(text) {
				continue
			}
			cands = append(cands, span{start: sp[0], end: sp[1], prio: i + 1})
		}
	}
	if len(cands) == 0 {
		return Result{Text: text}
	}

	// Priority first, then earlier start, then longer span.
	slices.SortStableFunc(cands, func(a, b span) int {
		switch {
		case a.prio != b.prio:
			return a.prio - b.prio
		case a.start != b.start:
			return a.start - b.start
		default:
			return (b.end - b.start) - (a.end - a.start)
		}
	})

	// Accept spans that do not overlap an accepted span.
	// accepted stays sorted by start, so one binary search finds the neighbors.
	accepted := make([]span, 0, len(cands))
	for _, c := range cands {
		i, _ := slices.BinarySearchFunc(accepted, c.start, func(a span, start int) int {
			return a.start - start
		})
		if i > 0 && accepted[i-1].end > c.start {
			continue
		}
		if i < len(accepted) && accepted[i].start < c.end {
			continue
		}
		accepted = slices.Insert(accepted, i, c)
	}

	// Build the output in one left-to-right pass.
	var (
		b      strings.Builder
		last   int
		total  int
		byType map[string]int
	)
	b.Grow(len(text))
	for _, sp := range accepted {
		if sp.prio == 0 {
			continue // protected marker: kept as is, not counted
		}
		rule := r.rules[sp.prio-1]
		b.WriteString(text[last:sp.start])
		b.WriteString(rule.marker)
		last = sp.end
		total++
		if byType == nil {
			byType = make(map[string]int)
		}
		byType[rule.name]++
	}
	if total == 0 {
		return Result{Text: text}
	}
	b.WriteString(text[last:])
	return Result{Text: b.String(), Total: total, ByType: byType}
}

// Types returns the type names in priority order.
func (r *Redactor) Types() []string {
	names := make([]string, len(r.rules))
	for i, rule := range r.rules {
		names[i] = rule.name
	}
	return names
}
