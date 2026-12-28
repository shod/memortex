package api

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/pkg/apiproto"
)

// Types of a user setting (the Type of apiproto.Setting).
//
// @created-by T046
// @spec FR-022
const (
	typeInt   = "int"
	typeFloat = "float"
	typeEnum  = "enum"
	typeText  = "text"
)

// maxSettingsPerPatch is the largest number of keys in one PATCH /settings.
//
// @created-by T046
// @spec FR-023
const maxSettingsPerPatch = 20

// errSettingsCount means a PATCH holds no key or more than maxSettingsPerPatch
// keys. The handler answers it with 400 bad_request, not 422.
//
// @created-by T046
// @spec FR-023
var errSettingsCount = errors.New("settings: a request holds 1 to 20 keys")

// settingDef describes one user setting of the registry (data-model.md, R10).
//
// Min and Max are the inclusive range of an int or float value. For a text
// setting they are the length range in characters. Values lists the allowed
// strings of an enum. Default is the stored text form of the default value.
//
// @created-by T046
// @spec FR-022
type settingDef struct {
	Key     string
	Type    string
	Default string
	Min     float64
	Max     float64
	Values  []string
	Label   string
}

// settingsRegistry lists the 24 user settings in the order of data-model.md.
//
// The budget keys, defaults and ranges come from internal/queue: the carder
// enforces them and the API shows the same numbers. The other defaults and
// ranges are written here because internal/api may not import carder, search
// or collector (.go-arch-lint.yml); the drift test T049 compares them with the
// real readers.
//
// @created-by T046
// @modified-by T008
// @modified-by T006
// @spec FR-022
// @spec FR-023
var settingsRegistry = []settingDef{
	{Key: "llm.provider", Type: typeEnum, Default: "claude-cli", Values: []string{"claude-cli", "anthropic-api", "codex-cli"}, Label: "LLM provider"},
	{Key: "llm.model", Type: typeText, Default: "haiku", Min: 1, Max: 100, Label: "LLM model name"},
	{Key: "llm.timeout_s", Type: typeInt, Default: "300", Min: 30, Max: 1800, Label: "LLM call timeout, seconds"},
	{Key: "llm.max_card_chars", Type: typeInt, Default: "12000", Min: 2000, Max: 100000, Label: "Largest card input, characters"},
	{Key: "llm.price_in_usd_per_mtok", Type: typeFloat, Default: "0.10", Min: 0, Max: 100, Label: "Input price, USD per million tokens"},
	{Key: "llm.price_out_usd_per_mtok", Type: typeFloat, Default: "0.50", Min: 0, Max: 500, Label: "Output price, USD per million tokens"},
	{
		Key: queue.KeyDailyCards, Type: typeInt, Default: strconv.Itoa(queue.DefaultDailyCards),
		Min: queue.MinDailyCards, Max: queue.MaxDailyCards, Label: "Daily card limit",
	},
	{
		Key: queue.KeyDailyUSD, Type: typeFloat, Default: strconv.FormatFloat(queue.DefaultDailyUSD, 'f', 2, 64),
		Min: queue.MinDailyUSD, Max: queue.MaxDailyUSD, Label: "Daily cost limit, USD",
	},
	{Key: "search.top_k", Type: typeInt, Default: "8", Min: 1, Max: 50, Label: "Default number of search results"},
	{Key: "search.half_life_days", Type: typeInt, Default: "120", Min: 1, Max: 3650, Label: "Search age half-life, days"},
	{Key: "cc.idle_minutes", Type: typeInt, Default: "30", Min: 1, Max: 10080, Label: "Idle minutes that end a session"},
	{Key: "cc.min_user_turns", Type: typeInt, Default: "2", Min: 0, Max: 1000, Label: "Fewest user turns for a card"},
	{Key: "cc.min_chars", Type: typeInt, Default: "500", Min: 0, Max: 1000000, Label: "Fewest characters for a card"},
	{Key: "cc.run_min_tool_calls", Type: typeInt, Default: "40", Min: 1, Max: 100000, Label: "Tool calls that make a run"},
	{Key: "cc.run_min_minutes", Type: typeInt, Default: "30", Min: 1, Max: 10080, Label: "Minutes that make a run"},
	{Key: "contradict.max_pairs", Type: typeInt, Default: "3", Min: 0, Max: 10, Label: "Card pairs checked for contradictions per card (0 = off)"},
	{Key: "contradict.daily_usd", Type: typeFloat, Default: "0.20", Min: 0, Max: 100, Label: "Daily contradiction check cost limit, USD"},
	{Key: "quality.thin_chars", Type: typeInt, Default: "40", Min: 0, Max: 500, Label: "Fewest summary characters for a non-thin card"},
	{Key: "quality.dup_threshold_pct", Type: typeInt, Default: "80", Min: 50, Max: 100, Label: "Duplicate card similarity, percent"},
	{Key: "quality.unused_days", Type: typeInt, Default: "30", Min: 1, Max: 3650, Label: "Days without use that make a card unused"},
	{Key: "quality.worst_limit", Type: typeInt, Default: "20", Min: 1, Max: 200, Label: "Cards in the worst-cards report"},
	{Key: "search.feedback_wrong_pct", Type: typeInt, Default: "30", Min: 0, Max: 100, Label: "Search score kept for a card marked wrong, percent"},
	{Key: "search.feedback_useful_pct", Type: typeInt, Default: "120", Min: 100, Max: 300, Label: "Search score for a card marked useful, percent"},
	{Key: "feedback.reason_max", Type: typeInt, Default: "500", Min: 50, Max: 2000, Label: "Longest feedback reason, characters"},
}

// SettingSpec is the read-only view of one registry entry for tests outside
// this package (the drift test of internal/app).
//
// @created-by T049
// @spec FR-022
type SettingSpec struct {
	Key     string
	Type    string
	Default string
	Min     float64
	Max     float64
	Values  []string
}

// SettingSpecs returns a copy of the registry in registry order.
//
// @created-by T049
// @spec FR-022
func SettingSpecs() []SettingSpec {
	out := make([]SettingSpec, 0, len(settingsRegistry))
	for _, d := range settingsRegistry {
		out = append(out, SettingSpec{
			Key: d.Key, Type: d.Type, Default: d.Default, Min: d.Min, Max: d.Max,
			Values: append([]string(nil), d.Values...),
		})
	}

	return out
}

// lookupSetting returns the registry entry of key.
//
// @created-by T046
// @spec FR-022
func lookupSetting(key string) (settingDef, bool) {
	for _, d := range settingsRegistry {
		if d.Key == key {
			return d, true
		}
	}

	return settingDef{}, false
}

// validateSettings checks every field of one PATCH /settings body before any
// write. On success it returns the new stored text of each key. Int values
// are plain digits and float values are plain decimals checked with
// queue.ParseDecimal.
//
// A body with 0 keys or more than maxSettingsPerPatch keys returns
// errSettingsCount. Otherwise each unknown key, wrong type or out-of-range
// value gives one apiproto.FieldProblem (sorted by name) and the returned map
// is nil. A problem text never holds the value.
//
// @created-by T046
// @modified-by T055
// @spec FR-023
func validateSettings(in map[string]json.RawMessage) (map[string]string, []apiproto.FieldProblem, error) {
	if len(in) == 0 || len(in) > maxSettingsPerPatch {
		return nil, nil, errSettingsCount
	}

	var problems []apiproto.FieldProblem
	values := make(map[string]string, len(in))
	for key, raw := range in {
		def, ok := lookupSetting(key)
		if !ok {
			problems = append(problems, apiproto.FieldProblem{Name: key, Problem: "unknown setting"})

			continue
		}
		stored, problem := validateSettingValue(def, raw)
		if problem != "" {
			problems = append(problems, apiproto.FieldProblem{Name: key, Problem: problem})

			continue
		}
		values[key] = stored
	}
	if len(problems) > 0 {
		sort.Slice(problems, func(i, j int) bool { return problems[i].Name < problems[j].Name })

		return nil, problems, nil
	}

	return values, nil, nil
}

// NormalizeSetting validates one JSON value of a registry key and returns the
// text that PATCH /settings stores for it. The error is the problem text and
// never holds the value. The drift test of internal/app feeds its output to
// the real readers.
//
// @created-by T049
// @spec FR-022, FR-023
func NormalizeSetting(key string, raw json.RawMessage) (string, error) {
	def, ok := lookupSetting(key)
	if !ok {
		return "", errors.New("unknown setting")
	}
	stored, problem := validateSettingValue(def, raw)
	if problem != "" {
		return "", errors.New(problem)
	}

	return stored, nil
}

// validateSettingValue checks one JSON value against def. It returns the
// normalized text to store, or a problem text that never holds the value.
// A float is stored as the shortest plain decimal without a sign; a text is
// stored trimmed, as the readers trim it.
//
// @created-by T055
// @modified-by T055
// @spec FR-023
func validateSettingValue(def settingDef, raw json.RawMessage) (string, string) {
	text := strings.TrimSpace(string(raw))
	isString := strings.HasPrefix(text, `"`)
	isNumber := text != "" && (text[0] == '-' || (text[0] >= '0' && text[0] <= '9'))

	switch def.Type {
	case typeInt:
		if !isNumber || !wholeNumber.MatchString(text) {
			return "", "must be a whole number"
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || float64(n) < def.Min || float64(n) > def.Max {
			return "", rangeProblem(def)
		}

		return strconv.FormatInt(n, 10), ""
	case typeFloat:
		if !isNumber {
			return "", "must be a number"
		}
		negative := strings.HasPrefix(text, "-")
		f, ok := queue.ParseDecimal(strings.TrimPrefix(text, "-"))
		if !ok {
			return "", "must be a plain decimal number"
		}
		if negative {
			f = -f
		}
		if f < def.Min || f > def.Max {
			return "", rangeProblem(def)
		}
		if f == 0 {
			f = 0 // drop the sign of -0 so the stored text has no "-"
		}

		// Store the shortest plain decimal, never the raw JSON text: the
		// readers parse with queue.ParseDecimal, which rejects a sign.
		return strconv.FormatFloat(f, 'f', -1, 64), ""
	case typeEnum:
		var s string
		if !isString || json.Unmarshal(raw, &s) != nil {
			return "", "must be a string"
		}
		for _, v := range def.Values {
			if v == s {
				return s, ""
			}
		}

		return "", "must be one of: " + strings.Join(def.Values, ", ")
	case typeText:
		var s string
		if !isString || json.Unmarshal(raw, &s) != nil {
			return "", "must be a string"
		}
		// Trim like the reader (carder trims with strings.TrimSpace), then
		// check and store the trimmed text.
		s = strings.TrimSpace(s)
		n := utf8.RuneCountInString(s)
		if float64(n) < def.Min || float64(n) > def.Max {
			return "", "length out of range " + formatBound(def.Min) + ".." + formatBound(def.Max)
		}
		if strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return "", "must not contain control characters"
		}

		return s, ""
	}

	return "", "unsupported setting type"
}

// wholeNumber matches a JSON integer: no fraction and no exponent.
//
// @created-by T055
var wholeNumber = regexp.MustCompile(`^-?\d+$`)

// rangeProblem is the problem text of a number outside Min..Max.
//
// @created-by T055
// @spec FR-023
func rangeProblem(def settingDef) string {
	return "out of range " + formatBound(def.Min) + ".." + formatBound(def.Max)
}

// formatBound writes a range bound as a plain number.
//
// @created-by T055
func formatBound(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}
