package carder

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Limits of the model answer. They mirror CardSchema; a drift test compares
// them with the embedded schema.
//
// @created-by T015
// @spec FR-006, FR-008
const (
	maxCards       = 5
	titleMin       = 5
	titleMax       = 90
	summaryMin     = 20
	summaryMax     = 500
	keywordsMin    = 5
	keywordsMax    = 25
	keywordLenMin  = 2
	keywordLenMax  = 40
	questionsMin   = 2
	questionsMax   = 6
	questionLenMin = 8
	questionLenMax = 160
	atomsMax       = 12
	atomTextMin    = 3
	atomTextMax    = 600
	entitiesMax    = 15
	entityNameMin  = 1
	entityNameMax  = 60
	importanceMin  = 1
	importanceMax  = 3
	projectHintMax = 60
	skipReasonMax  = 200
)

// Enum values of the schema.
//
// @created-by T015
var (
	cardTypes   = []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run"}
	atomTypes   = []string{"decision", "fact", "error", "fix", "command", "config", "todo", "link"}
	entityKinds = []string{"tech", "person", "topic", "org", "file"}
)

// Atom is one fact of a card.
//
// @created-by T015
type Atom struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// Entity is a named thing a card mentions.
//
// @created-by T015
type Entity struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// AnswerCard is one validated card of a model answer.
//
// @created-by T015
type AnswerCard struct {
	CardType    string   `json:"card_type"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Keywords    []string `json:"keywords"`
	Questions   []string `json:"questions"`
	Atoms       []Atom   `json:"atoms"`
	Entities    []Entity `json:"entities"`
	Importance  int      `json:"importance"`
	ProjectHint *string  `json:"project_hint"`
}

// Answer is the decoded and validated model answer.
//
// @created-by T015
type Answer struct {
	Skip       bool         `json:"skip"`
	SkipReason string       `json:"skip_reason"`
	Cards      []AnswerCard `json:"cards"`
}

// maxErrorRunes bounds the validation error text.
//
// @created-by T019
const maxErrorRunes = 1000

// rawAtom, rawEntity, rawCard and rawAnswer decode with pointers so that a
// missing required field can be told from a zero value.
//
// @created-by T019
type rawAtom struct {
	Type *string `json:"type"`
	Text *string `json:"text"`
}

// @created-by T019
type rawEntity struct {
	Kind *string `json:"kind"`
	Name *string `json:"name"`
}

// @created-by T019
type rawCard struct {
	CardType    *string      `json:"card_type"`
	Title       *string      `json:"title"`
	Summary     *string      `json:"summary"`
	Keywords    *[]string    `json:"keywords"`
	Questions   *[]string    `json:"questions"`
	Atoms       *[]rawAtom   `json:"atoms"`
	Entities    *[]rawEntity `json:"entities"`
	Importance  *int         `json:"importance"`
	ProjectHint *string      `json:"project_hint"`
}

// @created-by T019
type rawAnswer struct {
	Skip       *bool      `json:"skip"`
	SkipReason *string    `json:"skip_reason"`
	Cards      *[]rawCard `json:"cards"`
}

// Validate decodes text as the card schema and checks the rules of
// contracts/llm-io.md. mode is "dialog" or "run". allowed is the card_type list
// of the batch profile; empty means the built-in list, and run mode always
// allows "run". The error text lists all problems and is at most 1000
// characters. A skip answer with a blank skip_reason gets the reason
// "no_reason", so the store never sees a batch without cards and without a
// reason.
//
// @created-by T015
// @modified-by T019, T012, T013, REVIEW-FIX-032, T002
// @spec FR-006, FR-008
func Validate(text, mode string, allowed []string) (Answer, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	var raw rawAnswer
	if err := dec.Decode(&raw); err != nil {
		return Answer{}, boundedError([]string{"invalid JSON: " + err.Error()})
	}
	if dec.More() {
		return Answer{}, boundedError([]string{"invalid JSON: trailing data after the answer"})
	}

	// The same rule as ComposeSchema: an empty list means the built-in list, and
	// in run mode the run card is always allowed (FR-013).
	allowed = allowedTypes(allowed, mode)

	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if raw.Skip == nil {
		add("skip: required")
	}
	if raw.Cards == nil {
		add("cards: required")
	}
	if len(problems) > 0 {
		return Answer{}, boundedError(problems)
	}
	if raw.SkipReason != nil && utf8.RuneCountInString(*raw.SkipReason) > skipReasonMax {
		add("skip_reason: longer than %d characters", skipReasonMax)
	}
	if len(*raw.Cards) > maxCards {
		add("cards: %d items, at most %d", len(*raw.Cards), maxCards)
	}
	if *raw.Skip && len(*raw.Cards) > 0 {
		add("skip: true but cards is not empty")
	}

	out := Answer{Skip: *raw.Skip, Cards: []AnswerCard{}}
	if raw.SkipReason != nil {
		out.SkipReason = *raw.SkipReason
	}
	for i, rc := range *raw.Cards {
		out.Cards = append(out.Cards, validateCard(i+1, rc, allowed, add))
	}
	checkMode(out.Cards, mode, add)

	if len(problems) > 0 {
		return Answer{}, boundedError(problems)
	}
	if !out.Skip && len(out.Cards) == 0 {
		out.Skip = true
		out.SkipReason = "empty_answer"
	}
	if out.Skip && strings.TrimSpace(out.SkipReason) == "" {
		out.SkipReason = "no_reason"
	}
	return out, nil
}

// checkMode applies the per-mode rules about run cards.
//
// @created-by T019
func checkMode(cards []AnswerCard, mode string, add func(string, ...any)) {
	runs := 0
	for _, c := range cards {
		if c.CardType == "run" {
			runs++
		}
	}
	switch mode {
	case "run":
		if len(cards) == 0 {
			return
		}
		if runs != 1 {
			add("cards: mode run needs exactly one run card, got %d", runs)
		}
		if others := len(cards) - runs; others > 3 {
			add("cards: mode run allows at most 3 other cards, got %d", others)
		}
	default:
		if runs > 0 {
			add("cards: mode %s must not contain a run card", mode)
		}
	}
}

// validateCard checks one card and reports every problem through add.
//
// @created-by T019
// @modified-by T013
func validateCard(n int, rc rawCard, allowed []string, add func(string, ...any)) AnswerCard {
	var c AnswerCard
	field := func(name string) string { return fmt.Sprintf("cards[%d].%s", n, name) }
	str := func(name string, v *string, minLen, maxLen int) string {
		if v == nil {
			add("%s: required", field(name))
			return ""
		}
		if l := utf8.RuneCountInString(*v); l < minLen || l > maxLen {
			add("%s: length %d, want %d-%d", field(name), l, minLen, maxLen)
		}
		return *v
	}
	enum := func(name string, v *string, allowed []string) string {
		if v == nil {
			add("%s: required", field(name))
			return ""
		}
		if !slices.Contains(allowed, *v) {
			add("%s: value is not allowed", field(name))
		}
		return *v
	}
	cardType := func(v *string) string {
		if v == nil {
			add("%s: required", field("card_type"))
			return ""
		}
		if !slices.Contains(allowed, *v) {
			add("%s: %q is not allowed, allowed types: %s", field("card_type"), *v, strings.Join(allowed, ", "))
		}
		return *v
	}
	list := func(name string, v *[]string, minN, maxN, minLen, maxLen int) []string {
		if v == nil {
			add("%s: required", field(name))
			return nil
		}
		if len(*v) < minN || len(*v) > maxN {
			add("%s: %d items, want %d-%d", field(name), len(*v), minN, maxN)
		}
		for _, s := range *v {
			if l := utf8.RuneCountInString(s); l < minLen || l > maxLen {
				add("%s: item length %d, want %d-%d", field(name), l, minLen, maxLen)
				break
			}
		}
		return *v
	}

	c.CardType = cardType(rc.CardType)
	c.Title = str("title", rc.Title, titleMin, titleMax)
	c.Summary = str("summary", rc.Summary, summaryMin, summaryMax)
	c.Keywords = list("keywords", rc.Keywords, keywordsMin, keywordsMax, keywordLenMin, keywordLenMax)
	c.Questions = list("questions", rc.Questions, questionsMin, questionsMax, questionLenMin, questionLenMax)

	c.Atoms = []Atom{}
	if rc.Atoms == nil {
		add("%s: required", field("atoms"))
	} else {
		if len(*rc.Atoms) > atomsMax {
			add("%s: %d items, at most %d", field("atoms"), len(*rc.Atoms), atomsMax)
		}
		for _, a := range *rc.Atoms {
			c.Atoms = append(c.Atoms, Atom{
				Type: enum("atoms.type", a.Type, atomTypes),
				Text: str("atoms.text", a.Text, atomTextMin, atomTextMax),
			})
		}
	}

	c.Entities = []Entity{}
	if rc.Entities == nil {
		add("%s: required", field("entities"))
	} else {
		if len(*rc.Entities) > entitiesMax {
			add("%s: %d items, at most %d", field("entities"), len(*rc.Entities), entitiesMax)
		}
		for _, e := range *rc.Entities {
			c.Entities = append(c.Entities, Entity{
				Kind: enum("entities.kind", e.Kind, entityKinds),
				Name: str("entities.name", e.Name, entityNameMin, entityNameMax),
			})
		}
	}

	if rc.Importance == nil {
		add("%s: required", field("importance"))
	} else {
		c.Importance = *rc.Importance
		if c.Importance < importanceMin || c.Importance > importanceMax {
			add("%s: %d, want %d-%d", field("importance"), c.Importance, importanceMin, importanceMax)
		}
	}
	if rc.ProjectHint != nil {
		if utf8.RuneCountInString(*rc.ProjectHint) > projectHintMax {
			add("%s: longer than %d characters", field("project_hint"), projectHintMax)
		}
		c.ProjectHint = rc.ProjectHint
	}
	return c
}

// boundedError joins the problems and cuts the text to maxErrorRunes. It never
// quotes the answer beyond the field values the rules name.
//
// @created-by T019
func boundedError(problems []string) error {
	msg := strings.Join(problems, "; ")
	if utf8.RuneCountInString(msg) > maxErrorRunes {
		r := []rune(msg)
		msg = string(r[:maxErrorRunes-3]) + "..."
	}
	return errors.New(msg)
}
