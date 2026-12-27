package outcome

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Decision is one decision of an outcome.
//
// @created-by T028
type Decision struct {
	Text   string `json:"text"`
	Reason string `json:"reason,omitempty"`
}

// Rejected is one rejected option of an outcome.
//
// @created-by T028
type Rejected struct {
	Option string `json:"option"`
	Reason string `json:"reason,omitempty"`
}

// Problem is one problem of an outcome and its fix.
//
// @created-by T028
type Problem struct {
	Problem string `json:"problem"`
	Fix     string `json:"fix,omitempty"`
}

// Input is the outcome that an agent reports.
//
// @created-by T028
type Input struct {
	Project   string     `json:"project"`
	Summary   string     `json:"summary"`
	Decisions []Decision `json:"decisions,omitempty"`
	Rejected  []Rejected `json:"rejected,omitempty"`
	Problems  []Problem  `json:"problems,omitempty"`
	Tags      []string   `json:"tags,omitempty"`
}

// FieldProblem names one bad field and says what is wrong.
//
// @created-by T028
type FieldProblem struct {
	Name    string `json:"name"`
	Problem string `json:"problem"`
}

// isPlainString reports whether the JSON value is a string.
func isPlainString(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte(`"`))
}

// UnmarshalJSON reads an object or a plain string as the text.
//
// @created-by T028
func (d *Decision) UnmarshalJSON(data []byte) error {
	if isPlainString(data) {
		*d = Decision{}
		return json.Unmarshal(data, &d.Text)
	}
	type plain Decision
	return json.Unmarshal(data, (*plain)(d))
}

// UnmarshalJSON reads an object or a plain string as the option.
//
// @created-by T028
func (r *Rejected) UnmarshalJSON(data []byte) error {
	if isPlainString(data) {
		*r = Rejected{}
		return json.Unmarshal(data, &r.Option)
	}
	type plain Rejected
	return json.Unmarshal(data, (*plain)(r))
}

// UnmarshalJSON reads an object or a plain string as the problem text.
//
// @created-by T028
func (p *Problem) UnmarshalJSON(data []byte) error {
	if isPlainString(data) {
		*p = Problem{}
		return json.Unmarshal(data, &p.Problem)
	}
	type plain Problem
	return json.Unmarshal(data, (*plain)(p))
}

// Limits of the outcome rules (FR-040). Lengths count runes.
const (
	maxProjectRunes = 100
	maxSummaryRunes = 2000
	maxListItems    = 20
	maxTextRunes    = 500
	maxTagRunes     = 50
)

// runeLen returns the number of Unicode characters in s.
func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

// checkProject returns the problem text of a bad project, or "".
func checkProject(project string) string {
	p := strings.TrimSpace(project)
	switch {
	case p == "":
		return "is required"
	case runeLen(p) > maxProjectRunes:
		return "is longer than 100 characters"
	case strings.ContainsAny(p, `/\`):
		return "must not contain / or \\"
	case strings.ContainsFunc(p, unicode.IsControl):
		return "must not contain control characters"
	}
	return ""
}

// checkText returns the problem text of a bad list text, or "".
// A required text must not be empty. Every text has a maximum length.
func checkText(s string, required bool) string {
	switch {
	case required && strings.TrimSpace(s) == "":
		return "is required"
	case runeLen(s) > maxTextRunes:
		return "is longer than 500 characters"
	}
	return ""
}

// checkTag returns the problem text of a bad tag, or "".
func checkTag(tag string) string {
	switch {
	case tag == "":
		return "is required"
	case runeLen(tag) > maxTagRunes:
		return "is longer than 50 characters"
	case strings.ContainsFunc(tag, unicode.IsSpace):
		return "must not contain spaces"
	}
	return ""
}

// Validate checks the outcome rules. It returns one FieldProblem per bad
// field, sorted by name. An empty result means the input is valid.
//
// @created-by T036
func Validate(in Input) []FieldProblem {
	out := []FieldProblem{}
	add := func(name, problem string) {
		if problem != "" {
			out = append(out, FieldProblem{Name: name, Problem: problem})
		}
	}
	tooMany := func(name string, n int) {
		if n > maxListItems {
			add(name, "has more than 20 items")
		}
	}

	add("project", checkProject(in.Project))
	summary := strings.TrimSpace(in.Summary)
	switch {
	case summary == "":
		add("summary", "is required")
	case runeLen(summary) > maxSummaryRunes:
		add("summary", "is longer than 2000 characters")
	}

	tooMany("decisions", len(in.Decisions))
	for i, d := range in.Decisions {
		add(fmt.Sprintf("decisions[%d].text", i), checkText(d.Text, true))
		add(fmt.Sprintf("decisions[%d].reason", i), checkText(d.Reason, false))
	}
	tooMany("rejected", len(in.Rejected))
	for i, r := range in.Rejected {
		add(fmt.Sprintf("rejected[%d].option", i), checkText(r.Option, true))
		add(fmt.Sprintf("rejected[%d].reason", i), checkText(r.Reason, false))
	}
	tooMany("problems", len(in.Problems))
	for i, p := range in.Problems {
		add(fmt.Sprintf("problems[%d].problem", i), checkText(p.Problem, true))
		add(fmt.Sprintf("problems[%d].fix", i), checkText(p.Fix, false))
	}
	tooMany("tags", len(in.Tags))
	for i, t := range in.Tags {
		add(fmt.Sprintf("tags[%d]", i), checkTag(t))
	}

	sort.SliceStable(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out
}
