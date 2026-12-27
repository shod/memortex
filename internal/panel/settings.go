package panel

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/shod/memortex/pkg/apiproto"
)

// Field messages of diff. They are fixed texts and never hold the input.
const (
	problemNotWhole   = "must be a whole number"
	problemNotNumber  = "must be a number"
	problemNotAllowed = "must be one of the allowed values"
)

// maxExactInt is the largest whole number that a float64 holds exactly.
const maxExactInt = 1 << 53

// shownPrefix starts the name of the hidden form field that holds the value
// the page showed for a key: "shown.<key>".
const shownPrefix = "shown."

// diff compares the submitted settings form with the values that the page
// showed. It returns the changed keys with typed values for PATCH /settings,
// and a message per key whose entered text does not parse (research R11).
//
// current is the fresh read of the settings: it gives the keys, the types,
// the defaults and the allowed values. The value the page showed comes from
// the hidden form field "shown.<key>", so a change made elsewhere after the
// page was read is not undone. A key without "shown.<key>" is unchanged
// (also a bool), because the page that sent the form did not show it.
//
// The form field name is the setting key. The field "reset" may repeat and
// names the keys to put back to their default; it wins over the entered text
// and is compared with the current value. A non-bool key missing from the
// form is unchanged; an absent checkbox of a shown bool means false. Values
// are typed: int64, float64, bool or string.
//
// @created-by T034
// @modified-by T036
// @spec FR-060, FR-061
func diff(current []apiproto.Setting, form url.Values) (map[string]any, map[string]string) {
	reset := map[string]bool{}
	for _, k := range form["reset"] {
		reset[k] = true
	}
	changes := map[string]any{}
	problems := map[string]string{}
	for _, s := range current {
		if reset[s.Key] {
			val, ok := typedValue(s.Type, s.Default)
			if cur, curOK := typedValue(s.Type, s.Value); ok && (!curOK || cur != val) {
				changes[s.Key] = val
			}
			continue
		}
		before, ok := shownValue(s, form)
		if !ok {
			continue
		}
		val, problem, ok := parseField(s, form)
		switch {
		case problem != "":
			problems[s.Key] = problem
		case ok && val != before:
			changes[s.Key] = val
		}
	}
	return changes, problems
}

// shownValue reads the hidden field "shown.<key>": the typed value that the
// page showed. ok is false when the field is missing or does not parse.
//
// @created-by T036
func shownValue(s apiproto.Setting, form url.Values) (any, bool) {
	raw, present := form[shownPrefix+s.Key]
	if !present || len(raw) == 0 {
		return nil, false
	}
	text := raw[0]
	switch s.Type {
	case "bool":
		switch text {
		case "on":
			return true, true
		case "off":
			return false, true
		}
		return nil, false
	case "int":
		n, ok := parseInt(text)
		return n, ok
	case "float":
		f, ok := parseFloat(text)
		return f, ok
	case "text", "enum":
		return text, true
	}
	return nil, false
}

// typedValue converts a value of the daemon to the type of the setting.
//
// @created-by T036
func typedValue(typ string, v any) (any, bool) {
	switch typ {
	case "int":
		f, ok := toFloat(v)
		return int64(f), ok
	case "float":
		f, ok := toFloat(v)
		return f, ok
	case "bool":
		b, ok := v.(bool)
		return b, ok
	case "text", "enum":
		str, ok := v.(string)
		return str, ok
	}
	return nil, false
}

// toFloat reads a number that JSON decoding gave as float64 (or an integer).
//
// @created-by T036
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// parseInt reads a whole number. It tries the exact integer form first; a
// form like "2.0" or "1e3" falls back to a float. A number that a float64
// cannot hold exactly is refused, because the daemon reads JSON numbers as
// float64.
//
// @created-by T036
func parseInt(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if n > maxExactInt || n < -maxExactInt {
			return 0, false
		}
		return n, true
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) >= maxExactInt {
		return 0, false
	}
	return int64(f), true
}

// parseFloat reads a finite number.
//
// @created-by T036
func parseFloat(raw string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// parseField reads the entered value of one setting. ok is false when the
// form says nothing about the key or the input is bad; problem is then the
// message for bad input.
//
// @created-by T036
func parseField(s apiproto.Setting, form url.Values) (val any, problem string, ok bool) {
	_, present := form[s.Key]
	if s.Type == "bool" {
		return present, "", true
	}
	if !present {
		return nil, "", false
	}
	raw := form.Get(s.Key)
	switch s.Type {
	case "int":
		n, good := parseInt(raw)
		if !good {
			return nil, problemNotWhole, false
		}
		return n, "", true
	case "float":
		f, good := parseFloat(raw)
		if !good {
			return nil, problemNotNumber, false
		}
		return f, "", true
	case "enum":
		for _, a := range s.Values {
			if str, isStr := a.(string); isStr && str == raw {
				return raw, "", true
			}
		}
		return nil, problemNotAllowed, false
	case "text":
		return raw, "", true
	}
	return nil, "", false
}

// formatSettingValue shows a setting value as text for an input, "Default"
// or "Range".
//
// @created-by T036
func formatSettingValue(typ string, v any) string {
	switch typ {
	case "int", "float":
		if f, ok := toFloat(v); ok {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
	case "bool":
		if b, ok := v.(bool); ok {
			if b {
				return "on"
			}
			return "off"
		}
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
