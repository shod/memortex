package queue

import (
	"regexp"
	"strconv"
	"strings"
)

// Budget setting keys, defaults and ranges. The carder enforces these limits
// and the local API shows them, so both read them here.
//
// @created-by T041
// @spec FR-018
// @spec FR-019
const (
	KeyDailyCards = "budget.daily_cards"
	KeyDailyUSD   = "budget.daily_usd"

	DefaultDailyCards = 300
	DefaultDailyUSD   = 1.00

	MinDailyCards = 0
	MaxDailyCards = 100000
	MinDailyUSD   = 0.0
	MaxDailyUSD   = 1000.0
)

// DefaultLimits returns the default daily limits.
//
// @created-by T041
// @spec FR-019
func DefaultLimits() Limits {
	return Limits{Cards: DefaultDailyCards, USD: DefaultDailyUSD}
}

// plainDecimal matches a non-negative decimal number with a dot: "1", "0.10".
var plainDecimal = regexp.MustCompile(`^\d+(\.\d+)?$`)

// ParseDecimal parses a non-negative decimal setting such as "1.00" or "0.5".
// It trims spaces around the value. It rejects a comma decimal ("1,5"), a sign,
// an exponent, hex, NaN and Inf, so a typo never becomes a surprising number.
//
// @created-by T041
// @spec FR-020
func ParseDecimal(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if !plainDecimal.MatchString(s) {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}

	return f, true
}

// ParseDailyUSD parses a budget.daily_usd value. ok is false for a value that
// is not a plain decimal or is out of the range MinDailyUSD..MaxDailyUSD.
//
// @created-by T041
// @spec FR-019
func ParseDailyUSD(s string) (float64, bool) {
	f, ok := ParseDecimal(s)
	if !ok || f < MinDailyUSD || f > MaxDailyUSD {
		return 0, false
	}

	return f, true
}

// ParseDailyCards parses a budget.daily_cards value. ok is false for a value
// that is not an integer or is out of the range MinDailyCards..MaxDailyCards.
//
// @created-by T041
// @spec FR-019
func ParseDailyCards(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < MinDailyCards || n > MaxDailyCards {
		return 0, false
	}

	return n, true
}

// ReadLimits reads the daily limits through get, which returns the stored
// value of a key and whether it exists. A missing or invalid value gives the
// default without an error. An error of get stops the read and is returned
// with the limits read so far.
//
// @created-by T041
// @spec FR-018
// @spec FR-019
func ReadLimits(get func(key string) (string, bool, error)) (Limits, error) {
	l := DefaultLimits()

	usd, ok, err := get(KeyDailyUSD)
	if err != nil {
		return l, err
	}
	if f, valid := ParseDailyUSD(usd); ok && valid {
		l.USD = f
	}

	cards, ok, err := get(KeyDailyCards)
	if err != nil {
		return l, err
	}
	if n, valid := ParseDailyCards(cards); ok && valid {
		l.Cards = n
	}

	return l, nil
}
