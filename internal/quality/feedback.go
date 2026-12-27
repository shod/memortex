package quality

import (
	"unicode/utf8"

	"github.com/shod/memortex/pkg/redact"
)

// clientMax is the longest allowed client name in runes.
const clientMax = 64

// Mark is one feedback mark on a card (feature 028).
//
// @created-by T022
// @spec FR-010
type Mark struct {
	CardID  int64
	Verdict string
	Reason  string
	Source  string
	Client  string
}

// FieldProblem names one invalid field of a Mark and says what is wrong.
//
// @created-by T022
// @spec FR-010
type FieldProblem struct {
	Field   string
	Problem string
}

// ValidateFeedback checks a Mark and returns one problem for each invalid field.
// reasonMax is the longest allowed reason in runes.
//
// @created-by T022
// @modified-by T027
// @spec FR-010
func ValidateFeedback(m Mark, reasonMax int) []FieldProblem {
	var ps []FieldProblem
	if m.CardID <= 0 {
		ps = append(ps, FieldProblem{Field: "card_id", Problem: "must be greater than 0"})
	}
	if m.Verdict != "useful" && m.Verdict != "wrong" {
		ps = append(ps, FieldProblem{Field: "verdict", Problem: "must be useful or wrong"})
	}
	if utf8.RuneCountInString(m.Reason) > reasonMax {
		ps = append(ps, FieldProblem{Field: "reason", Problem: "must be at most the allowed number of characters"})
	}
	if m.Source != "agent" && m.Source != "user" {
		ps = append(ps, FieldProblem{Field: "source", Problem: "must be agent or user"})
	}
	if utf8.RuneCountInString(m.Client) > clientMax {
		ps = append(ps, FieldProblem{Field: "client", Problem: "must be at most 64 characters"})
	}
	return ps
}

// MaskFeedback returns the Mark with secrets masked in its text fields.
//
// @created-by T022
// @modified-by T027
// @spec FR-010
func MaskFeedback(m Mark) Mark {
	m.Reason = redact.Default().Redact(m.Reason).Text
	m.Client = redact.Default().Redact(m.Client).Text
	return m
}
