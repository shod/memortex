package panel

import (
	"net/url"
	"reflect"
	"strconv"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Table tests of diff, the settings form comparison (data-model.md
// SettingsDiff; research R11; spec US5; FR-060, FR-061).
//
// The contract the tests fix:
//   - The form field name is the setting key. Reset buttons send the field
//     "reset" with the key of the setting to reset (it may repeat).
//   - The page puts the value it showed in the hidden field "shown.<key>".
//     A key is in the result only when its parsed value differs from that
//     shown value, not from the current value: a change made elsewhere after
//     the page was read is not undone. A key without "shown.<key>" is
//     unchanged, also a bool. A key missing from the form is unchanged,
//     except a shown bool setting: a checkbox that is absent means false.
//   - The result values are typed: int -> int64, float -> float64,
//     bool -> bool, text and enum -> string.
//   - A text that does not parse (an int or a float), or an enum value that
//     is not in "values", gives a message for the key and no entry in the
//     result. The tests check that a message exists, not its words.
//   - "reset" puts the default value of the setting in the result when it
//     differs from the current value. It wins over the entered text.
//
// @created-by T034
// @spec FR-060, FR-061

// shownSettings is one setting of every type, as the daemon sends them. The
// numbers are float64, as JSON decoding gives them.
func shownSettings() []apiproto.Setting {
	return []apiproto.Setting{
		{Key: "budget.daily_usd", Type: "float", Value: 1.0, Default: 1.0, Min: 0.0, Max: 100.0, Label: "Daily budget (USD)"},
		{Key: "carder.workers", Type: "int", Value: 2.0, Default: 2.0, Min: 1.0, Max: 16.0, Label: "Card workers"},
		{Key: "carder.model", Type: "enum", Value: "haiku", Default: "haiku", Values: []any{"haiku", "sonnet"}, Label: "Card model"},
		{Key: "panel.note", Type: "text", Value: "hello", Default: "hello", Label: "Note"},
		{Key: "sync.auto", Type: "bool", Value: true, Default: true, Label: "Sync by itself"},
	}
}

// formOfShown returns a form that repeats the shown values: nothing changed.
// Like the page, it holds the shown value of every key in "shown.<key>".
func formOfShown(shown []apiproto.Setting) url.Values {
	f := url.Values{}
	for _, s := range shown {
		switch v := s.Value.(type) {
		case float64:
			f.Set(s.Key, strconv.FormatFloat(v, 'f', -1, 64))
			f.Set("shown."+s.Key, strconv.FormatFloat(v, 'f', -1, 64))
		case string:
			f.Set(s.Key, v)
			f.Set("shown."+s.Key, v)
		case bool:
			f.Set("shown."+s.Key, "off")
			if v {
				f.Set(s.Key, "on")
				f.Set("shown."+s.Key, "on")
			}
		}
	}
	return f
}

// diffCase is one row of the table.
type diffCase struct {
	name    string
	shown   []apiproto.Setting
	edit    func(f url.Values)
	want    map[string]any
	problem []string // keys that must have a message
}

func runDiffCases(t *testing.T, cases []diffCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shown := tc.shown
			if shown == nil {
				shown = shownSettings()
			}
			form := formOfShown(shown)
			if tc.edit != nil {
				tc.edit(form)
			}
			got, problems := diff(shown, form)
			if len(got) != len(tc.want) || (len(tc.want) > 0 && !reflect.DeepEqual(got, tc.want)) {
				t.Errorf("changes = %#v, want %#v", got, tc.want)
			}
			if len(problems) != len(tc.problem) {
				t.Errorf("problems = %v, want messages for exactly %v", problems, tc.problem)
			}
			for _, k := range tc.problem {
				if problems[k] == "" {
					t.Errorf("no message for %q (problems = %v)", k, problems)
				}
			}
		})
	}
}

func TestDiffUnchangedFormIsEmpty(t *testing.T) {
	runDiffCases(t, []diffCase{{name: "same values"}})
}

func TestDiffChangedValuesAreTyped(t *testing.T) {
	runDiffCases(t, []diffCase{
		{
			name: "one int and one float",
			edit: func(f url.Values) { f.Set("carder.workers", "4"); f.Set("budget.daily_usd", "2.5") },
			want: map[string]any{"carder.workers": int64(4), "budget.daily_usd": 2.5},
		},
		{
			name: "only the changed key is sent",
			edit: func(f url.Values) { f.Set("carder.workers", "3") },
			want: map[string]any{"carder.workers": int64(3)},
		},
		{
			name: "enum",
			edit: func(f url.Values) { f.Set("carder.model", "sonnet") },
			want: map[string]any{"carder.model": "sonnet"},
		},
		{
			name: "text",
			edit: func(f url.Values) { f.Set("panel.note", "other text") },
			want: map[string]any{"panel.note": "other text"},
		},
		{
			name: "same number written another way is no change",
			edit: func(f url.Values) { f.Set("carder.workers", "2.0"); f.Set("budget.daily_usd", "1.00") },
		},
		{
			name: "largest exact whole number",
			edit: func(f url.Values) { f.Set("carder.workers", "9007199254740992") },
			want: map[string]any{"carder.workers": int64(1 << 53)},
		},
		{
			name: "whole number in float form",
			edit: func(f url.Values) { f.Set("carder.workers", "1e3") },
			want: map[string]any{"carder.workers": int64(1000)},
		},
	})
}

func TestDiffBadNumberIsAFieldMessage(t *testing.T) {
	runDiffCases(t, []diffCase{
		{
			name:    "text for an int",
			edit:    func(f url.Values) { f.Set("carder.workers", "abc") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "text for a float",
			edit:    func(f url.Values) { f.Set("budget.daily_usd", "1,5x") },
			problem: []string{"budget.daily_usd"},
		},
		{
			name:    "empty int",
			edit:    func(f url.Values) { f.Set("carder.workers", "") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "fraction for an int",
			edit:    func(f url.Values) { f.Set("carder.workers", "2.5") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "negative fraction for an int",
			edit:    func(f url.Values) { f.Set("carder.workers", "-0.5") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "int above 2^53 that a float64 rounds",
			edit:    func(f url.Values) { f.Set("carder.workers", "9007199254740993") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "int too large in float form",
			edit:    func(f url.Values) { f.Set("carder.workers", "1e20") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "int that overflows a float64",
			edit:    func(f url.Values) { f.Set("carder.workers", "1e400") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "NaN for an int",
			edit:    func(f url.Values) { f.Set("carder.workers", "NaN") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "Inf for an int",
			edit:    func(f url.Values) { f.Set("carder.workers", "Inf") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "-Inf for an int",
			edit:    func(f url.Values) { f.Set("carder.workers", "-Inf") },
			problem: []string{"carder.workers"},
		},
		{
			name:    "NaN for a float",
			edit:    func(f url.Values) { f.Set("budget.daily_usd", "NaN") },
			problem: []string{"budget.daily_usd"},
		},
		{
			name:    "Inf for a float",
			edit:    func(f url.Values) { f.Set("budget.daily_usd", "+Inf") },
			problem: []string{"budget.daily_usd"},
		},
		{
			name:    "float that overflows a float64",
			edit:    func(f url.Values) { f.Set("budget.daily_usd", "1e400") },
			problem: []string{"budget.daily_usd"},
		},
		{
			name:    "a bad value does not stop the good ones from being reported",
			edit:    func(f url.Values) { f.Set("carder.workers", "abc"); f.Set("budget.daily_usd", "3") },
			want:    map[string]any{"budget.daily_usd": 3.0},
			problem: []string{"carder.workers"},
		},
	})
}

func TestDiffEnumOutsideValuesIsAFieldMessage(t *testing.T) {
	runDiffCases(t, []diffCase{{
		name:    "unknown model",
		edit:    func(f url.Values) { f.Set("carder.model", "gpt-9") },
		problem: []string{"carder.model"},
	}})
}

func TestDiffCheckbox(t *testing.T) {
	off := []apiproto.Setting{
		{Key: "sync.auto", Type: "bool", Value: false, Default: true, Label: "Sync by itself"},
	}
	runDiffCases(t, []diffCase{
		{
			name: "absent checkbox means false",
			edit: func(f url.Values) { f.Del("sync.auto") },
			want: map[string]any{"sync.auto": false},
		},
		{
			name:  "checked box that was off means true",
			shown: off,
			edit:  func(f url.Values) { f.Set("sync.auto", "on") },
			want:  map[string]any{"sync.auto": true},
		},
		{
			name:  "absent box that was already off is no change",
			shown: off,
		},
	})
}

func TestDiffAbsentNonBoolKeyIsUnchanged(t *testing.T) {
	runDiffCases(t, []diffCase{{
		name: "key missing from the form",
		edit: func(f url.Values) { f.Del("carder.workers"); f.Del("panel.note") },
	}})
}

func TestDiffResetUsesTheDefault(t *testing.T) {
	changed := shownSettings()
	changed[0].Value = 5.0      // budget.daily_usd, default 1
	changed[1].Value = 8.0      // carder.workers, default 2
	changed[2].Value = "sonnet" // carder.model, default haiku
	changed[4].Value = false    // sync.auto, default true
	runDiffCases(t, []diffCase{
		{
			name:  "reset a float",
			shown: changed,
			edit:  func(f url.Values) { f.Add("reset", "budget.daily_usd") },
			want:  map[string]any{"budget.daily_usd": 1.0},
		},
		{
			name:  "reset wins over the entered text",
			shown: changed,
			edit:  func(f url.Values) { f.Set("carder.workers", "abc"); f.Add("reset", "carder.workers") },
			want:  map[string]any{"carder.workers": int64(2)},
		},
		{
			name:  "reset an enum and a bool together",
			shown: changed,
			edit:  func(f url.Values) { f.Add("reset", "carder.model"); f.Add("reset", "sync.auto") },
			want:  map[string]any{"carder.model": "haiku", "sync.auto": true},
		},
		{
			name: "reset of a setting that already has its default is no change",
			edit: func(f url.Values) { f.Add("reset", "carder.workers") },
		},
		{
			name: "reset of an unknown key is ignored",
			edit: func(f url.Values) { f.Add("reset", "no.such.key") },
		},
	})
}

func TestDiffComparesWithTheShownValue(t *testing.T) {
	// The page showed carder.workers=2 and sync.auto=off. Later another
	// client stored workers=4 and turned sync.auto on.
	current := shownSettings()
	current[1].Value = 4.0  // carder.workers
	current[4].Value = true // sync.auto
	runDiffCases(t, []diffCase{
		{
			name:  "a concurrent change is not undone",
			shown: current,
			edit: func(f url.Values) {
				f.Set("carder.workers", "2")
				f.Set("shown.carder.workers", "2")
				f.Del("sync.auto")
				f.Set("shown.sync.auto", "off")
				f.Set("carder.model", "sonnet")
			},
			want: map[string]any{"carder.model": "sonnet"},
		},
		{
			name:  "an edit is compared with the shown value, not the current one",
			shown: current,
			edit: func(f url.Values) {
				f.Set("carder.workers", "3")
				f.Set("shown.carder.workers", "2")
			},
			want: map[string]any{"carder.workers": int64(3)},
		},
	})
}

func TestDiffKeyWithoutShownValueIsUnchanged(t *testing.T) {
	runDiffCases(t, []diffCase{
		{
			name: "bool missing from an old form is not set to false",
			edit: func(f url.Values) { f.Del("sync.auto"); f.Del("shown.sync.auto") },
		},
		{
			name: "entered value without a shown value is ignored",
			edit: func(f url.Values) { f.Set("carder.workers", "9"); f.Del("shown.carder.workers") },
		},
		{
			name: "shown value that does not parse is ignored",
			edit: func(f url.Values) { f.Set("carder.workers", "9"); f.Set("shown.carder.workers", "abc") },
		},
	})
}
