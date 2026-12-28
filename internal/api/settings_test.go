package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/pkg/apiproto"
)

// settingSpec is one row of data-model.md §User settings registry, written out
// as literals so the test does not trust the registry it checks.
type settingSpec struct {
	key    string
	typ    string
	def    string
	min    string
	max    string
	values []string
}

var settingSpecs = []settingSpec{
	{key: "llm.provider", typ: "enum", def: "claude-cli", values: []string{"claude-cli", "anthropic-api", "codex-cli"}},
	{key: "llm.model", typ: "text", def: "haiku", min: "1", max: "100"},
	{key: "llm.timeout_s", typ: "int", def: "300", min: "30", max: "1800"},
	{key: "llm.max_card_chars", typ: "int", def: "12000", min: "2000", max: "100000"},
	{key: "llm.price_in_usd_per_mtok", typ: "float", def: "0.10", min: "0", max: "100"},
	{key: "llm.price_out_usd_per_mtok", typ: "float", def: "0.50", min: "0", max: "500"},
	{key: "budget.daily_cards", typ: "int", def: "300", min: "0", max: "100000"},
	{key: "budget.daily_usd", typ: "float", def: "1.00", min: "0", max: "1000"},
	{key: "search.top_k", typ: "int", def: "8", min: "1", max: "50"},
	{key: "search.half_life_days", typ: "int", def: "120", min: "1", max: "3650"},
	{key: "cc.idle_minutes", typ: "int", def: "30", min: "1", max: "10080"},
	{key: "cc.min_user_turns", typ: "int", def: "2", min: "0", max: "1000"},
	{key: "cc.min_chars", typ: "int", def: "500", min: "0", max: "1000000"},
	{key: "cc.run_min_tool_calls", typ: "int", def: "40", min: "1", max: "100000"},
	{key: "cc.run_min_minutes", typ: "int", def: "30", min: "1", max: "10080"},
	{key: "contradict.max_pairs", typ: "int", def: "3", min: "0", max: "10"},
	{key: "contradict.daily_usd", typ: "float", def: "0.20", min: "0", max: "100"},
	{key: "quality.thin_chars", typ: "int", def: "40", min: "0", max: "500"},
	{key: "quality.dup_threshold_pct", typ: "int", def: "80", min: "50", max: "100"},
	{key: "quality.unused_days", typ: "int", def: "30", min: "1", max: "3650"},
	{key: "quality.worst_limit", typ: "int", def: "20", min: "1", max: "200"},
	{key: "search.feedback_wrong_pct", typ: "int", def: "30", min: "0", max: "100"},
	{key: "search.feedback_useful_pct", typ: "int", def: "120", min: "100", max: "300"},
	{key: "feedback.reason_max", typ: "int", def: "500", min: "50", max: "2000"},
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// quoted returns s as a JSON string.
func quoted(t *testing.T, s string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal %q: %v", s, err)
	}

	return b
}

func fieldNames(fields []apiproto.FieldProblem) []string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	sort.Strings(names)

	return names
}

// checkNoLeak fails when a problem text holds the secret.
func checkNoLeak(t *testing.T, fields []apiproto.FieldProblem, secret string) {
	t.Helper()
	if secret == "" {
		return
	}
	for _, f := range fields {
		if strings.Contains(f.Problem, secret) {
			t.Errorf("problem of %s holds the input value", f.Name)
		}
		if f.Problem == "" {
			t.Errorf("problem of %s is empty", f.Name)
		}
	}
}

func TestSettingsRegistryMatchesDataModel(t *testing.T) {
	if len(settingsRegistry) != 24 {
		t.Fatalf("registry has %d keys, want 24", len(settingsRegistry))
	}
	for _, s := range settingSpecs {
		t.Run(s.key, func(t *testing.T) {
			d, ok := lookupSetting(s.key)
			if !ok {
				t.Fatalf("key %s is not in the registry", s.key)
			}
			if d.Type != s.typ {
				t.Errorf("type = %q, want %q", d.Type, s.typ)
			}
			if d.Default != s.def {
				t.Errorf("default = %q, want %q", d.Default, s.def)
			}
			if d.Label == "" {
				t.Error("label is empty")
			}
			if s.typ == "enum" {
				if strings.Join(d.Values, ",") != strings.Join(s.values, ",") {
					t.Errorf("values = %v, want %v", d.Values, s.values)
				}

				return
			}
			if got := strconv.FormatFloat(d.Min, 'f', -1, 64); got != s.min {
				t.Errorf("min = %s, want %s", got, s.min)
			}
			if got := strconv.FormatFloat(d.Max, 'f', -1, 64); got != s.max {
				t.Errorf("max = %s, want %s", got, s.max)
			}
		})
	}
}

func TestSettingsRegistryDefaultsAreValid(t *testing.T) {
	for _, d := range settingsRegistry {
		t.Run(d.Key, func(t *testing.T) {
			switch d.Type {
			case typeInt:
				n, err := strconv.Atoi(d.Default)
				if err != nil || float64(n) < d.Min || float64(n) > d.Max {
					t.Errorf("default %q is not an int in %v..%v", d.Default, d.Min, d.Max)
				}
			case typeFloat:
				f, ok := queue.ParseDecimal(d.Default)
				if !ok || f < d.Min || f > d.Max {
					t.Errorf("default %q is not a decimal in %v..%v", d.Default, d.Min, d.Max)
				}
			case typeEnum:
				found := false
				for _, v := range d.Values {
					found = found || v == d.Default
				}
				if !found {
					t.Errorf("default %q is not in %v", d.Default, d.Values)
				}
			case typeText:
				if n := len([]rune(d.Default)); float64(n) < d.Min || float64(n) > d.Max {
					t.Errorf("default length %d is not in %v..%v", n, d.Min, d.Max)
				}
			default:
				t.Errorf("unknown type %q", d.Type)
			}
		})
	}
}

// The budget keys come from internal/queue: one source for the carder and the API.
func TestSettingsRegistryBudgetUsesQueueLimits(t *testing.T) {
	cards, ok := lookupSetting(queue.KeyDailyCards)
	if !ok {
		t.Fatal("budget.daily_cards is not in the registry")
	}
	if cards.Min != float64(queue.MinDailyCards) || cards.Max != float64(queue.MaxDailyCards) ||
		cards.Default != strconv.Itoa(queue.DefaultDailyCards) {
		t.Errorf("budget.daily_cards differs from internal/queue: %+v", cards)
	}
	usd, ok := lookupSetting(queue.KeyDailyUSD)
	if !ok {
		t.Fatal("budget.daily_usd is not in the registry")
	}
	if usd.Min != queue.MinDailyUSD || usd.Max != queue.MaxDailyUSD {
		t.Errorf("budget.daily_usd range differs from internal/queue: %+v", usd)
	}
	if f, ok := queue.ParseDecimal(usd.Default); !ok || f != queue.DefaultDailyUSD {
		t.Errorf("budget.daily_usd default %q differs from internal/queue", usd.Default)
	}
}

func TestSettingsRegistryExcludesInternalKeys(t *testing.T) {
	for _, key := range []string{"daemon.paused", "profile.path"} {
		if _, ok := lookupSetting(key); ok {
			t.Errorf("%s must not be a user setting", key)
		}
	}
}

func TestValidateSettingsValidValues(t *testing.T) {
	cases := []struct {
		name string
		in   map[string]json.RawMessage
		want map[string]string
	}{
		{"int", map[string]json.RawMessage{"llm.timeout_s": raw(`45`)}, map[string]string{"llm.timeout_s": "45"}},
		{"float", map[string]json.RawMessage{"budget.daily_usd": raw(`0.25`)}, map[string]string{"budget.daily_usd": "0.25"}},
		{"float whole number", map[string]json.RawMessage{"budget.daily_usd": raw(`5`)}, map[string]string{"budget.daily_usd": "5"}},
		{"enum", map[string]json.RawMessage{"llm.provider": raw(`"anthropic-api"`)}, map[string]string{"llm.provider": "anthropic-api"}},
		{"text", map[string]json.RawMessage{"llm.model": raw(`"sonnet"`)}, map[string]string{"llm.model": "sonnet"}},
		{
			"several kinds",
			map[string]json.RawMessage{
				"search.top_k":     raw(`10`),
				"llm.model":        raw(`"opus"`),
				"budget.daily_usd": raw(`2`),
				"llm.provider":     raw(`"claude-cli"`),
			},
			map[string]string{"search.top_k": "10", "llm.model": "opus", "budget.daily_usd": "2", "llm.provider": "claude-cli"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, fields, err := validateSettings(tc.in)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if len(fields) != 0 {
				t.Fatalf("fields = %v, want none", fields)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("%s = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

// Every key accepts its minimum and its maximum (or each allowed value).
func TestValidateSettingsBoundaries(t *testing.T) {
	for _, s := range settingSpecs {
		var accepted []json.RawMessage
		switch s.typ {
		case "enum":
			for _, v := range s.values {
				accepted = append(accepted, quoted(t, v))
			}
		case "text":
			accepted = append(accepted, quoted(t, "a"), quoted(t, strings.Repeat("m", 100)))
		default:
			accepted = append(accepted, raw(s.min), raw(s.max))
		}
		for _, v := range accepted {
			t.Run(s.key+"="+string(v[:min(len(v), 12)]), func(t *testing.T) {
				got, fields, err := validateSettings(map[string]json.RawMessage{s.key: v})
				if err != nil || len(fields) != 0 {
					t.Fatalf("err = %v, fields = %v", err, fields)
				}
				if len(got) != 1 {
					t.Fatalf("got %v, want one entry", got)
				}
				stored := got[s.key]
				switch s.typ {
				case "enum", "text":
					if want := strings.Trim(string(v), `"`); stored != want {
						t.Errorf("stored %q, want %q", stored, want)
					}
				case "float":
					f, ok := queue.ParseDecimal(stored)
					want, _ := strconv.ParseFloat(string(v), 64)
					if !ok || f != want {
						t.Errorf("stored %q, want the decimal %s", stored, v)
					}
				default:
					if stored != string(v) {
						t.Errorf("stored %q, want %s", stored, v)
					}
				}
			})
		}
	}
}

// Out-of-range numbers, wrong types and bad enum or text values give exactly
// one problem for the key, and the problem never holds the value.
func TestValidateSettingsOneProblemPerBadField(t *testing.T) {
	type bad struct {
		key    string
		value  json.RawMessage
		leak   string // text that must not appear in the problem
		inText string // text that must appear in the problem, if set
	}
	cases := []bad{
		// out of range
		{"llm.timeout_s", raw(`29`), "29", "out of range"},
		{"llm.timeout_s", raw(`1801`), "1801", "out of range"},
		{"llm.timeout_s", raw(`987654321`), "987654321", "out of range"},
		{"llm.max_card_chars", raw(`1999`), "1999", "out of range"},
		{"llm.max_card_chars", raw(`100001`), "100001", "out of range"},
		{"llm.price_in_usd_per_mtok", raw(`100.5`), "100.5", "out of range"},
		{"llm.price_out_usd_per_mtok", raw(`500.01`), "500.01", "out of range"},
		{"budget.daily_cards", raw(`100001`), "100001", "out of range"},
		{"budget.daily_cards", raw(`-1`), "", "out of range"},
		{"budget.daily_usd", raw(`1000.01`), "1000.01", "out of range"},
		{"budget.daily_usd", raw(`-0.5`), "-0.5", ""},
		{"search.top_k", raw(`0`), "", "out of range"},
		{"search.top_k", raw(`51`), "51", "out of range"},
		{"search.half_life_days", raw(`0`), "", "out of range"},
		{"search.half_life_days", raw(`3651`), "3651", "out of range"},
		{"cc.idle_minutes", raw(`0`), "", "out of range"},
		{"cc.idle_minutes", raw(`10081`), "10081", "out of range"},
		{"cc.min_user_turns", raw(`1001`), "1001", "out of range"},
		{"cc.min_chars", raw(`1000001`), "1000001", "out of range"},
		{"cc.run_min_tool_calls", raw(`0`), "", "out of range"},
		{"cc.run_min_tool_calls", raw(`100001`), "100001", "out of range"},
		{"cc.run_min_minutes", raw(`10081`), "10081", "out of range"},
		{"contradict.max_pairs", raw(`11`), "11", "out of range"},
		{"contradict.max_pairs", raw(`-1`), "", "out of range"},
		{"contradict.daily_usd", raw(`100.01`), "100.01", "out of range"},
		// wrong type: int
		{"llm.timeout_s", raw(`"300"`), "300", ""},
		{"llm.timeout_s", raw(`300.5`), "300.5", ""},
		{"llm.timeout_s", raw(`true`), "", ""},
		{"llm.timeout_s", raw(`null`), "", ""},
		{"llm.timeout_s", raw(`[300]`), "", ""},
		{"llm.timeout_s", raw(`1e3`), "1e3", ""},
		{"cc.min_chars", raw(`{"a":1}`), "", ""},
		// wrong type: float
		{"budget.daily_usd", raw(`"1.00"`), "1.00", ""},
		{"budget.daily_usd", raw(`true`), "", ""},
		{"budget.daily_usd", raw(`null`), "", ""},
		{"budget.daily_usd", raw(`1e2`), "1e2", ""},
		{"llm.price_in_usd_per_mtok", raw(`"free"`), "free", ""},
		// wrong type or value: enum
		{"llm.provider", raw(`1`), "", ""},
		{"llm.provider", raw(`true`), "", ""},
		{"llm.provider", raw(`null`), "", ""},
		{"llm.provider", raw(`"gpt-secret-zq"`), "gpt-secret-zq", ""},
		{"llm.provider", raw(`""`), "", ""},
		// wrong type or value: text
		{"llm.model", raw(`12`), "", ""},
		{"llm.model", raw(`null`), "", ""},
		{"llm.model", raw(`true`), "", ""},
		{"llm.model", raw(`["haiku"]`), "", ""},
		{"llm.model", raw(`""`), "", ""},
		{"llm.model", quoted(t, strings.Repeat("x", 101)), "xxxxxxxxxx", ""},
		{"llm.model", quoted(t, "bad\x01model-zq"), "model-zq", ""},
		{"llm.model", quoted(t, "tab\tmodel-zq"), "model-zq", ""},
		{"llm.model", quoted(t, "line\nmodel-zq"), "model-zq", ""},
		{"llm.model", quoted(t, "del\x7fmodel-zq"), "model-zq", ""},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%02d %s %.20s", i, tc.key, tc.value), func(t *testing.T) {
			got, fields, err := validateSettings(map[string]json.RawMessage{tc.key: tc.value})
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if names := fieldNames(fields); len(names) != 1 || names[0] != tc.key {
				t.Fatalf("fields = %v, want one entry for %s", fields, tc.key)
			}
			if len(got) != 0 {
				t.Errorf("got %v, want no values when a field is wrong", got)
			}
			checkNoLeak(t, fields, tc.leak)
			if tc.inText != "" && !strings.Contains(fields[0].Problem, tc.inText) {
				t.Errorf("problem %q does not contain %q", fields[0].Problem, tc.inText)
			}
		})
	}
}

func TestValidateSettingsProblemTextForRange(t *testing.T) {
	_, fields, err := validateSettings(map[string]json.RawMessage{"budget.daily_usd": raw(`5000`)})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	want := []apiproto.FieldProblem{{Name: "budget.daily_usd", Problem: "out of range 0..1000"}}
	if len(fields) != 1 || fields[0] != want[0] {
		t.Errorf("fields = %v, want %v", fields, want)
	}
}

func TestValidateSettingsLlmModelLength(t *testing.T) {
	cases := []struct {
		name  string
		value string
		ok    bool
	}{
		{"one character", "a", true},
		{"100 characters", strings.Repeat("a", 100), true},
		{"100 multibyte characters", strings.Repeat("é", 100), true},
		{"101 characters", strings.Repeat("a", 101), false},
		{"101 multibyte characters", strings.Repeat("é", 101), false},
		{"empty", "", false},
		{"spaces and dashes", "claude-3.5 haiku", true},
		{"NUL", "a\x00b", false},
		{"escape", "a\x1bb", false},
		{"carriage return", "a\rb", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, fields, err := validateSettings(map[string]json.RawMessage{"llm.model": quoted(t, tc.value)})
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if tc.ok {
				if len(fields) != 0 || got["llm.model"] != tc.value {
					t.Errorf("fields = %v, got %v, want the value accepted", fields, got)
				}

				return
			}
			if len(fields) != 1 || fields[0].Name != "llm.model" {
				t.Errorf("fields = %v, want one entry for llm.model", fields)
			}
		})
	}
}

// A float is stored as a plain decimal that queue.ParseDecimal accepts: a
// negative zero loses its sign and extra zeros go away.
func TestValidateSettingsFloatStoredNormalized(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`-0`, "0"},
		{`-0.0`, "0"},
		{`-0.00`, "0"},
		{`0.0`, "0"},
		{`0.10`, "0.1"},
		{`1.50`, "1.5"},
		{`1000.00`, "1000"},
	}
	for _, key := range []string{"budget.daily_usd", "llm.price_in_usd_per_mtok", "llm.price_out_usd_per_mtok"} {
		for _, tc := range cases {
			if key != "budget.daily_usd" && tc.in == `1000.00` {
				continue // above the price maximum
			}
			t.Run(key+"="+tc.in, func(t *testing.T) {
				got, fields, err := validateSettings(map[string]json.RawMessage{key: raw(tc.in)})
				if err != nil || len(fields) != 0 {
					t.Fatalf("err = %v, fields = %v", err, fields)
				}
				if got[key] != tc.want {
					t.Errorf("stored %q, want %q", got[key], tc.want)
				}
				if _, ok := queue.ParseDecimal(got[key]); !ok {
					t.Errorf("stored %q is not accepted by queue.ParseDecimal", got[key])
				}
			})
		}
	}
}

// A text is trimmed before the length check and stored trimmed, as the
// carder reader trims it.
func TestValidateSettingsTextTrimmed(t *testing.T) {
	t.Run("only spaces is too short", func(t *testing.T) {
		for _, v := range []string{" ", "   ", strings.Repeat(" ", 100)} {
			got, fields, err := validateSettings(map[string]json.RawMessage{"llm.model": quoted(t, v)})
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if len(fields) != 1 || fields[0].Name != "llm.model" || len(got) != 0 {
				t.Errorf("len %d: fields = %v, got %v, want one problem and nothing stored", len(v), fields, got)
			}
		}
	})
	t.Run("outer spaces are removed", func(t *testing.T) {
		got, fields, err := validateSettings(map[string]json.RawMessage{"llm.model": quoted(t, " opus ")})
		if err != nil || len(fields) != 0 {
			t.Fatalf("err = %v, fields = %v", err, fields)
		}
		if got["llm.model"] != "opus" {
			t.Errorf("stored %q, want %q", got["llm.model"], "opus")
		}
	})
	t.Run("length counts the trimmed text", func(t *testing.T) {
		v := "  " + strings.Repeat("a", 100) + "  "
		got, fields, err := validateSettings(map[string]json.RawMessage{"llm.model": quoted(t, v)})
		if err != nil || len(fields) != 0 {
			t.Fatalf("err = %v, fields = %v", err, fields)
		}
		if got["llm.model"] != strings.Repeat("a", 100) {
			t.Errorf("stored %q, want 100 characters without spaces", got["llm.model"])
		}
	})
}

func TestNormalizeSetting(t *testing.T) {
	if got, err := NormalizeSetting("budget.daily_usd", raw(`-0.00`)); err != nil || got != "0" {
		t.Errorf("budget.daily_usd -0.00: got %q, err %v, want \"0\"", got, err)
	}
	if got, err := NormalizeSetting("llm.model", quoted(t, " x ")); err != nil || got != "x" {
		t.Errorf("llm.model \" x \": got %q, err %v, want \"x\"", got, err)
	}
	if _, err := NormalizeSetting("daemon.paused_since", raw(`"secret-value-zq"`)); err == nil {
		t.Error("unknown key: want an error")
	}
	_, err := NormalizeSetting("budget.daily_usd", raw(`5000`))
	if err == nil || strings.Contains(err.Error(), "5000") {
		t.Errorf("out of range: err = %v, want a value-free error", err)
	}
}

func TestValidateSettingsUnknownKeys(t *testing.T) {
	for _, key := range []string{"daemon.paused", "daemon.paused_since", "profile.path", "nope", "", "LLM.MODEL", "llm.model ", "budget"} {
		t.Run("key="+key, func(t *testing.T) {
			got, fields, err := validateSettings(map[string]json.RawMessage{key: raw(`"secret-value-zq"`)})
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if names := fieldNames(fields); len(names) != 1 || names[0] != key {
				t.Fatalf("fields = %v, want one entry for %q", fields, key)
			}
			if !strings.Contains(fields[0].Problem, "unknown") {
				t.Errorf("problem %q does not say unknown", fields[0].Problem)
			}
			if len(got) != 0 {
				t.Errorf("got %v, want none", got)
			}
			checkNoLeak(t, fields, "secret-value-zq")
		})
	}
}

// One entry per wrong field, none for the valid ones, nothing returned to write.
func TestValidateSettingsMixedBody(t *testing.T) {
	in := map[string]json.RawMessage{
		"llm.timeout_s":    raw(`60`),                  // valid
		"llm.model":        raw(`"haiku"`),             // valid
		"budget.daily_usd": raw(`5000`),                // out of range
		"search.top_k":     raw(`"eight"`),             // wrong type
		"daemon.paused":    raw(`1`),                   // unknown
		"llm.provider":     raw(`"anthropic-api"`),     // valid
		"cc.min_chars":     raw(`-3`),                  // out of range
		"profile.path":     raw(`"/home/user/secret"`), // unknown
	}
	got, fields, err := validateSettings(in)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	want := []string{"budget.daily_usd", "cc.min_chars", "daemon.paused", "profile.path", "search.top_k"}
	names := fieldNames(fields)
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("fields = %v, want %v", names, want)
	}
	if len(got) != 0 {
		t.Errorf("got %v, want no values to write", got)
	}
	for _, secret := range []string{"5000", "eight", "/home/user/secret"} {
		checkNoLeak(t, fields, secret)
	}
	if !sort.SliceIsSorted(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name }) {
		t.Errorf("fields are not sorted by name: %v", fields)
	}
}

func TestValidateSettingsKeyCount(t *testing.T) {
	t.Run("nil map", func(t *testing.T) {
		got, fields, err := validateSettings(nil)
		assertCountError(t, got, fields, err)
	})
	t.Run("0 keys", func(t *testing.T) {
		got, fields, err := validateSettings(map[string]json.RawMessage{})
		assertCountError(t, got, fields, err)
	})
	t.Run("21 keys", func(t *testing.T) {
		got, fields, err := validateSettings(bodyWithKeys(t, maxSettingsPerPatch+1))
		assertCountError(t, got, fields, err)
	})
	t.Run("100 keys", func(t *testing.T) {
		got, fields, err := validateSettings(bodyWithKeys(t, 100))
		assertCountError(t, got, fields, err)
	})
	t.Run("20 keys", func(t *testing.T) {
		// 20 valid registry keys: the count is fine, so every key is accepted.
		got, fields, err := validateSettings(bodyWithKeys(t, maxSettingsPerPatch))
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if len(fields) != 0 {
			t.Errorf("fields = %v, want none", fieldNames(fields))
		}
		if len(got) != maxSettingsPerPatch {
			t.Errorf("got %d keys, want %d", len(got), maxSettingsPerPatch)
		}
	})
	t.Run("1 key", func(t *testing.T) {
		if _, _, err := validateSettings(map[string]json.RawMessage{"search.top_k": raw(`8`)}); err != nil {
			t.Errorf("error: %v", err)
		}
	})
}

// bodyWithKeys builds a body of n keys: the 24 valid registry keys first, then unknown keys.
func bodyWithKeys(t *testing.T, n int) map[string]json.RawMessage {
	t.Helper()
	in := make(map[string]json.RawMessage, n)
	for _, s := range settingSpecs {
		if len(in) == n {
			break
		}
		switch s.typ {
		case "enum":
			in[s.key] = quoted(t, s.def)
		case "text":
			in[s.key] = quoted(t, s.def)
		default:
			in[s.key] = raw(s.min)
		}
	}
	for i := 0; len(in) < n; i++ {
		in[fmt.Sprintf("extra.key_%d", i)] = raw(`1`)
	}

	return in
}

func assertCountError(t *testing.T, got map[string]string, fields []apiproto.FieldProblem, err error) {
	t.Helper()
	if !errors.Is(err, errSettingsCount) {
		t.Errorf("error = %v, want errSettingsCount", err)
	}
	if len(fields) != 0 || len(got) != 0 {
		t.Errorf("got %v and fields %v, want none with a count error", got, fields)
	}
}

// TestPanelSettingsFixtureHasEveryKey keeps the panel fixture
// internal/panel/testdata/api/settings_all_keys.json in step with the settings
// registry. The panel may not import this package (.go-arch-lint.yml), so its
// group test reads that fixture; this test fails when a registry key is missing
// there or the fixture holds a key the registry does not have.
//
// @created-by T045
// @spec FR-037
func TestPanelSettingsFixtureHasEveryKey(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "panel", "testdata", "api", "settings_all_keys.json"))
	if err != nil {
		t.Fatalf("read the panel fixture: %v", err)
	}
	var doc struct {
		Settings []struct {
			Key string `json:"key"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse the panel fixture: %v", err)
	}
	got := make([]string, 0, len(doc.Settings))
	for _, s := range doc.Settings {
		got = append(got, s.Key)
	}
	want := make([]string, 0, len(settingsRegistry))
	for _, d := range settingsRegistry {
		want = append(want, d.Key)
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("panel fixture keys differ from the registry:\n got %v\nwant %v", got, want)
	}
}

// providerValues are the values of llm.provider in contracts/settings.md,
// written out as literals so the tests do not trust the registry they check.
var providerValues = []any{"claude-cli", "anthropic-api", "codex-cli"}

// @created-by T012
// @spec FR-010
func TestSettingsListShowsProviderValues(t *testing.T) {
	e := newControlEnv(t)

	got := settingsOf(t, doBody(t, e.h, http.MethodGet, "/settings", nil))
	if v := got["llm.provider"].Values; !slices.Equal(v, providerValues) {
		t.Errorf("llm.provider values = %v, want %v", v, providerValues)
	}
}

// The carder reads llm.provider from the same store (carder.ReadSettings), so
// the stored text is what it gets; this package may not import it.
//
// @created-by T012
// @spec FR-010
func TestPatchSettingsCodexProviderIsStored(t *testing.T) {
	e := newControlEnv(t)

	got := settingsOf(t, e.send(t, http.MethodPatch, "/settings", `{"llm.provider":"codex-cli"}`))
	if v := got["llm.provider"].Value; v != "codex-cli" {
		t.Errorf("PATCH answer: llm.provider value = %v, want codex-cli", v)
	}
	again := settingsOf(t, doBody(t, e.h, http.MethodGet, "/settings", nil))
	if v := again["llm.provider"].Value; v != "codex-cli" {
		t.Errorf("GET after PATCH: llm.provider value = %v, want codex-cli", v)
	}
	if v, ok := e.storedSetting(t, "llm.provider"); !ok || v != "codex-cli" {
		t.Errorf("stored llm.provider = %q (found %v), want codex-cli", v, ok)
	}
}

// @created-by T012
// @spec FR-010
func TestPatchSettingsUnknownProviderListsValues(t *testing.T) {
	e := newControlEnv(t)
	if err := e.st.SetSetting(t.Context(), "llm.provider", "anthropic-api"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	rec := e.send(t, http.MethodPatch, "/settings", `{"llm.provider":"codex"}`)
	apiErr := wantErrorCode(t, rec, http.StatusUnprocessableEntity, apiproto.CodeInvalidSettings)
	want := []apiproto.FieldProblem{{Name: "llm.provider", Problem: "must be one of: claude-cli, anthropic-api, codex-cli"}}
	if !slices.Equal(apiErr.Fields, want) {
		t.Errorf("fields = %+v, want %+v", apiErr.Fields, want)
	}
	if v, _ := e.storedSetting(t, "llm.provider"); v != "anthropic-api" {
		t.Errorf("stored llm.provider = %q, want the old anthropic-api", v)
	}
}
