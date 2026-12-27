package mcpserver

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// Input limits from research R4.
const (
	maxQueryRunes = 1000
	minLimit      = 1
	maxLimit      = 50
	minDays       = 1
	maxDays       = 365
)

// cardTypes lists the core card types in the order shown to the agent.
// The store keeps its own private copy; mcpserver may not import carder.
// Modules add their derived card types with WithDerivedCardTypes.
//
// @created-by T011
// @modified-by T005
// @modified-by T060
var cardTypes = []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run", "outcome"}

// checkQuery trims the query and checks its length. It returns the trimmed query.
//
// @created-by T011
// @spec FR-005
func checkQuery(q string) (string, error) {
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 1 || n > maxQueryRunes {
		return "", userError("invalid query: must be 1–1000 characters")
	}
	return q, nil
}

// checkLimit returns def when limit is absent (nil) and checks the range
// otherwise. An explicit 0 is an error.
//
// @created-by T011
// @spec FR-005
func checkLimit(limit *int, def int) (int, error) {
	if limit == nil {
		return def, nil
	}
	if *limit < minLimit || *limit > maxLimit {
		return 0, userError("invalid limit: must be 1–50")
	}
	return *limit, nil
}

// checkDays returns def when days is absent (nil) and checks the range
// otherwise. An explicit 0 is an error.
//
// @created-by T011
// @spec FR-005
func checkDays(days *int, def int) (int, error) {
	if days == nil {
		return def, nil
	}
	if *days < minDays || *days > maxDays {
		return 0, userError("invalid days: must be 1–365")
	}
	return *days, nil
}

// reservedTypeIDs lists the card type ids that the system writes itself. A custom type may not
// use them, so the filter refuses them unless a module registers them. It repeats the list
// reservedTypeIDs of internal/bundle: the layer rules do not let mcpserver import bundle.
//
// @created-by T060
var reservedTypeIDs = []string{"case"}

// checkType accepts an empty type (no filter), a core card type, a card type that a module
// registered and a well-formed custom type id (store.ValidCardType). A reserved id that no module
// registered is refused, so the core build does not answer for a derived type it does not have.
//
// @created-by T011
// @modified-by T030
// @modified-by T060
// @spec FR-005
func checkType(t string, derived []string) error {
	switch {
	case t == "", slices.Contains(derived, t):
		return nil
	case slices.Contains(reservedTypeIDs, t):
		// Fall through to the error below.
	case store.ValidCardType(t):
		return nil
	}
	return userError("invalid type: must be a built-in type (" + strings.Join(append(slices.Clone(cardTypes), derived...), ", ") +
		") or a custom id like incident")
}

// checkID checks that a card id is at least 1.
//
// @created-by T011
// @spec FR-005
func checkID(id int64) error {
	if id < 1 {
		return userError("invalid id: must be at least 1")
	}
	return nil
}

// maxRateReasonRunes is the longest reason of a rate_card mark.
//
// @created-by T031
const maxRateReasonRunes = 500

// rateVerdicts lists the allowed verdicts of rate_card.
//
// @created-by T031
var rateVerdicts = []string{"useful", "wrong"}

// checkRateInput checks the rate_card arguments and returns the list of
// problems, each one naming its field. An empty list means the input is valid.
// A nil id means the field is missing.
//
// @created-by T031
// @spec FR-006
func checkRateInput(id *int64, verdict, reason string) []string {
	var problems []string
	if id == nil || *id < 1 {
		problems = append(problems, "id: required, an integer of at least 1")
	}
	if verdict != rateVerdicts[0] && verdict != rateVerdicts[1] {
		problems = append(problems, "verdict: required, one of "+strings.Join(rateVerdicts, ", "))
	}
	if utf8.RuneCountInString(reason) > maxRateReasonRunes {
		problems = append(problems, "reason: at most 500 characters")
	}
	return problems
}
