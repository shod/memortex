package contradict

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Verdicts of the model answer.
//
// @created-by T015
// @spec FR-002
const (
	VerdictSupersedes = "supersedes"
	VerdictConflicts  = "conflicts"
	VerdictNone       = "none"
)

// ReasonMax is the maximum length of a reason in characters.
//
// @created-by T015
const ReasonMax = 200

// Answer is a validated model answer.
//
// @created-by T015
// @spec FR-002
type Answer struct {
	Verdict string
	Reason  string // trimmed and cut to ReasonMax characters; not yet masked
}

// rawAnswer uses pointers so that a missing field differs from an empty one.
type rawAnswer struct {
	Verdict *string `json:"verdict"`
	Reason  *string `json:"reason"`
}

// ParseAnswer parses the model answer as one strict JSON object. Extra fields are ignored.
// Text around the object, an unknown verdict or a missing field gives an error whose text
// is safe to send back to the model in a <validation_error> block. The error never holds
// the answer text.
//
// @created-by T015
// @spec FR-002
func ParseAnswer(raw string) (Answer, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Answer{}, errors.New("the answer is empty; answer with one JSON object")
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	var a rawAnswer
	if err := dec.Decode(&a); err != nil {
		return Answer{}, errors.New("the answer is not one valid JSON object; answer with JSON only")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Answer{}, errors.New("there is text after the JSON object; answer with JSON only")
	}
	if !bytes.HasPrefix([]byte(trimmed), []byte("{")) {
		return Answer{}, errors.New("the answer is not a JSON object")
	}
	if a.Verdict == nil {
		return Answer{}, errors.New(`the field "verdict" is missing`)
	}
	switch *a.Verdict {
	case VerdictSupersedes, VerdictConflicts, VerdictNone:
	default:
		return Answer{}, fmt.Errorf(`the field "verdict" must be one of supersedes, conflicts, none`)
	}
	if a.Reason == nil {
		return Answer{}, errors.New(`the field "reason" is missing; it must be a string`)
	}
	return Answer{Verdict: *a.Verdict, Reason: cutRunes(strings.TrimSpace(*a.Reason), ReasonMax)}, nil
}

// cutRunes cuts s to at most n characters without splitting a character.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:n]))
}
