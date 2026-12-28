package panel

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/api/apitest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the settings page "GET /settings" and its save action
// "POST /settings" (spec US5 scenarios 1-5; FR-060, FR-061, FR-062;
// research R11; contracts/routes.md).
//
// The tests rely on this markup:
//   - One <form method="post" action="/settings"> holds all settings and a
//     <button> with the text "Save".
//   - Every setting sits in an element with id="setting-<key>" (for example
//     id="setting-carder.workers"). Its block runs up to the next such
//     element or the end of the form. The block holds the label text, the
//     input, the texts below and the field message.
//   - The input name is the setting key. int: <input type="number"
//     step="1" min max value>. float: <input type="number" step="any" min
//     max value>. text: <input type="text" value>. bool: <input
//     type="checkbox"> with the attribute "checked" when the value is true.
//     enum: <select> with one <option value> per allowed value and the
//     attribute "selected" on the current one. min and max attributes appear
//     only when the setting has them.
//   - The block shows the text "Default" followed by the default value
//     (a bool shows "on" or "off"), and the text "Range" followed by the min
//     and the max (int and float), or the text "Values" followed by the
//     allowed values (enum), when the setting has them.
//   - The block has <input type="hidden" name="shown.<key>" value> with the
//     value the page showed (a bool: "on" or "off"). The save compares the
//     entered value with it, so a change made elsewhere is not undone.
//   - The block has <button type="submit" name="reset" value="<key>"> with
//     the text "Reset to default". The attributes come in this order.
//   - A field message is shown in the block of its key, after the input.
//   - The page text "Saved" shows only for the query "?saved=1". The page
//     text "No changes" shows only after a save with no change.
//
// The save action reads the shown settings, runs diff and sends only the
// changed keys in one UpdateSettings call. A text that does not parse never
// reaches the API. The 422 page keeps the entered values.
//
// @created-by T035
// @spec FR-060, FR-061, FR-062

// settingsBackend returns a fake with the settings of shownSettings.
func settingsBackend() *fakeBackend {
	fb := newFakeBackend()
	fb.OnSettings.V = shownSettings()
	fb.OnStatus.V = apiproto.Status{State: "running"}
	return fb
}

// settingBlock returns the part of the page that belongs to one setting.
func settingBlock(t *testing.T, body, key string) string {
	t.Helper()
	start := strings.Index(body, `id="setting-`+key+`"`)
	if start < 0 {
		t.Fatalf("page has no block for setting %q", key)
	}
	rest := body[start+1:]
	end := len(rest)
	if i := strings.Index(rest, `id="setting-`); i >= 0 {
		end = i
	}
	if i := strings.Index(rest, "</form>"); i >= 0 && i < end {
		end = i
	}
	return rest[:end]
}

// gapRe is what may lie between a word and its value: tags, spaces, a colon.
const gapRe = `(?:<[^>]*>|\s|:)*`

// valuesSent returns the values of the last UpdateSettings call.
func valuesSent(fb *fakeBackend) map[string]any {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	return fb.lastUpdate
}

// tagOf returns the first tag that matches pattern in s.
func tagOf(t *testing.T, s, pattern string) string {
	t.Helper()
	m := regexp.MustCompile(`(?is)` + pattern).FindString(s)
	if m == "" {
		t.Fatalf("no tag matches %s in:\n%s", pattern, s)
	}
	return m
}

func TestSettingsShowsLabelValueDefaultAndRange(t *testing.T) {
	srv, client := newTestPanel(t, settingsBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/settings")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustMatch(t, body, `(?is)<form[^>]*method="post"[^>]*action="/settings"|<form[^>]*action="/settings"[^>]*method="post"`,
		`(?is)<button[^>]*>\s*Save\s*</button>`)

	f := settingBlock(t, body, "budget.daily_usd")
	mustContain(t, f, "Daily budget (USD)")
	in := tagOf(t, f, `<input[^>]*name="budget.daily_usd"[^>]*>`)
	mustMatch(t, in, `type="number"`, `step="any"`, `min="0"`, `max="100"`, `value="1"`)
	mustMatch(t, f, `(?is)\bDefault\b`+gapRe+`1\b`, `(?is)\bRange\b`+gapRe+`0\b(?:<[^>]*>|\s|[-–:]|to)*100\b`)

	w := settingBlock(t, body, "carder.workers")
	mustContain(t, w, "Card workers")
	in = tagOf(t, w, `<input[^>]*name="carder.workers"[^>]*>`)
	mustMatch(t, in, `type="number"`, `step="1"`, `min="1"`, `max="16"`, `value="2"`)
	mustMatch(t, w, `(?is)\bDefault\b`+gapRe+`2\b`, `(?is)\bRange\b`+gapRe+`1\b(?:<[^>]*>|\s|[-–:]|to)*16\b`)

	m := settingBlock(t, body, "carder.model")
	mustContain(t, m, "Card model")
	tagOf(t, m, `<select[^>]*name="carder.model"[^>]*>`)
	mustMatch(t, m, `(?is)<option[^>]*value="haiku"[^>]*selected`, `(?is)<option[^>]*value="sonnet"`,
		`(?is)\bDefault\b`+gapRe+`haiku\b`, `(?is)\bValues\b`+gapRe+`haiku\b(?:<[^>]*>|\s|[,:])*sonnet\b`)
	if regexp.MustCompile(`(?is)<option[^>]*value="sonnet"[^>]*selected`).MatchString(m) {
		t.Error("the option sonnet is selected, but the current value is haiku")
	}

	n := settingBlock(t, body, "panel.note")
	mustContain(t, n, "Note")
	in = tagOf(t, n, `<input[^>]*name="panel.note"[^>]*>`)
	mustMatch(t, in, `type="text"`, `value="hello"`)
	mustMatch(t, n, `(?is)\bDefault\b`+gapRe+`hello\b`)

	b := settingBlock(t, body, "sync.auto")
	mustContain(t, b, "Sync by itself")
	in = tagOf(t, b, `<input[^>]*name="sync.auto"[^>]*>`)
	mustMatch(t, in, `type="checkbox"`, `\bchecked\b`)
	mustMatch(t, b, `(?is)\bDefault\b`+gapRe+`on\b`)
}

func TestSettingsEveryFieldHasAResetButton(t *testing.T) {
	srv, client := newTestPanel(t, settingsBackend())
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/settings")
	for _, s := range shownSettings() {
		mustMatch(t, settingBlock(t, body, s.Key),
			`(?is)<button[^>]*type="submit"[^>]*name="reset"[^>]*value="`+regexp.QuoteMeta(s.Key)+`"[^>]*>\s*Reset to default`)
	}
}

func TestSettingsUncheckedBoxIsNotChecked(t *testing.T) {
	fb := settingsBackend()
	fb.OnSettings.V[4].Value = false
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/settings")
	in := tagOf(t, settingBlock(t, body, "sync.auto"), `<input[^>]*name="sync.auto"[^>]*>`)
	if regexp.MustCompile(`(?i)\bchecked\b`).MatchString(in) {
		t.Errorf("the box is checked, but the value is false: %s", in)
	}
}

func TestSettingsPlainPageHasNoSavedOrNoChangesText(t *testing.T) {
	srv, client := newTestPanel(t, settingsBackend())
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/settings")
	for _, s := range []string{"Saved", "No changes"} {
		if strings.Contains(body, s) {
			t.Errorf("a plain page shows %q", s)
		}
	}
}

func TestSettingsEscapesValues(t *testing.T) {
	fb := settingsBackend()
	fb.OnSettings.V[3].Value = `"><script>alert(1)</script>`
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/settings")
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("a setting value is not escaped")
	}
}

func TestSettingsSaveTwoChanges(t *testing.T) {
	fb := settingsBackend()
	updated := shownSettings()
	updated[0].Value, updated[1].Value = 2.5, 4.0
	fb.OnUpdate.V = updated

	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "4")
	form.Set("budget.daily_usd", "2.5")
	r, srv, client := postForm(t, fb, "/settings", form, nil)

	if n := fb.Count("UpdateSettings"); n != 1 {
		t.Fatalf("UpdateSettings called %d times, want 1", n)
	}
	want := map[string]any{"carder.workers": int64(4), "budget.daily_usd": 2.5}
	if got := valuesSent(fb); !reflect.DeepEqual(got, want) {
		t.Errorf("values sent = %#v, want only the two changed keys %#v", got, want)
	}
	if r.Status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", r.Status)
	}
	if r.Location != "/settings?saved=1" {
		t.Fatalf("Location = %q, want /settings?saved=1", r.Location)
	}

	fb.OnSettings.V = updated // the daemon now reports the new values
	status, body := getBody(t, srv, client, r.Location)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", r.Location, status)
	}
	mustContain(t, body, "Saved")
	mustMatch(t, tagOf(t, settingBlock(t, body, "carder.workers"), `<input[^>]*name="carder.workers"[^>]*>`), `value="4"`)
}

func TestSettingsNoChangeSendsNothing(t *testing.T) {
	fb := settingsBackend()
	r, _, _ := postForm(t, fb, "/settings", formOfShown(fb.OnSettings.V), nil)
	if r.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.Status)
	}
	mustContain(t, r.Body, "No changes")
	if strings.Contains(r.Body, "Saved") {
		t.Error("page says Saved, but nothing was saved")
	}
	if n := fb.Count("UpdateSettings"); n != 0 {
		t.Errorf("UpdateSettings called %d times, want 0", n)
	}
}

func TestSettingsInvalidAnswerShowsMessagesAndKeepsValues(t *testing.T) {
	fb := settingsBackend()
	fb.OnUpdate.Err = &apiproto.APIError{
		Code:    apiproto.CodeInvalidSettings,
		Message: "some settings are not valid",
		Fields: []apiproto.FieldProblem{
			{Name: "budget.daily_usd", Problem: "must be at most 100"},
			{Name: "carder.workers", Problem: "must be at least 1"},
		},
	}
	form := formOfShown(fb.OnSettings.V)
	form.Set("budget.daily_usd", "250")
	form.Set("carder.workers", "0")
	form.Set("carder.model", "sonnet")
	r, _, _ := postForm(t, fb, "/settings", form, nil)

	if r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", r.Status)
	}
	if r.Location != "" {
		t.Errorf("Location = %q, want none", r.Location)
	}
	if strings.Contains(r.Body, "Saved") {
		t.Error("page says Saved, but nothing was saved")
	}
	budget := settingBlock(t, r.Body, "budget.daily_usd")
	workers := settingBlock(t, r.Body, "carder.workers")
	mustContain(t, budget, "must be at most 100")
	mustContain(t, workers, "must be at least 1")
	if strings.Contains(budget, "must be at least 1") || strings.Contains(workers, "must be at most 100") {
		t.Error("a message is shown under the wrong field")
	}
	// A message comes after the input of its field.
	for _, c := range []struct{ block, name, msg string }{
		{budget, "budget.daily_usd", "must be at most 100"},
		{workers, "carder.workers", "must be at least 1"},
	} {
		in := strings.Index(c.block, `name="`+c.name+`"`)
		if in < 0 || strings.Index(c.block, c.msg) < in {
			t.Errorf("the message %q is not after the input %s", c.msg, c.name)
		}
	}
	// The entered values stay in the form.
	mustMatch(t, tagOf(t, budget, `<input[^>]*name="budget.daily_usd"[^>]*>`), `value="250"`)
	mustMatch(t, tagOf(t, workers, `<input[^>]*name="carder.workers"[^>]*>`), `value="0"`)
	mustMatch(t, settingBlock(t, r.Body, "carder.model"), `(?is)<option[^>]*value="sonnet"[^>]*selected`)
	if strings.Contains(settingBlock(t, r.Body, "panel.note"), "must be") {
		t.Error("a field with no problem shows a message")
	}
}

func TestSettingsUnparsableNumberNeverReachesTheAPI(t *testing.T) {
	fb := settingsBackend()
	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "abc")
	form.Set("budget.daily_usd", "3")
	r, _, _ := postForm(t, fb, "/settings", form, nil)

	if r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", r.Status)
	}
	if n := fb.Count("UpdateSettings"); n != 0 {
		t.Errorf("UpdateSettings called %d times, want 0", n)
	}
	w := settingBlock(t, r.Body, "carder.workers")
	mustMatch(t, tagOf(t, w, `<input[^>]*name="carder.workers"[^>]*>`), `value="abc"`)
	if !regexp.MustCompile(`(?is)(?:class|role)="[^"]*(?:error|alert)[^"]*"`).MatchString(w) {
		t.Errorf("the block of carder.workers has no field message element (class or role with error or alert):\n%s", w)
	}
	mustMatch(t, tagOf(t, settingBlock(t, r.Body, "budget.daily_usd"), `<input[^>]*name="budget.daily_usd"[^>]*>`), `value="3"`)
}

func TestSettingsResetSendsTheDefault(t *testing.T) {
	fb := settingsBackend()
	fb.OnSettings.V[1].Value = 8.0 // carder.workers, default 2
	form := formOfShown(fb.OnSettings.V)
	form.Set("reset", "carder.workers")
	r, _, _ := postForm(t, fb, "/settings", form, nil)

	if n := fb.Count("UpdateSettings"); n != 1 {
		t.Fatalf("UpdateSettings called %d times, want 1", n)
	}
	want := map[string]any{"carder.workers": int64(2)}
	if got := valuesSent(fb); !reflect.DeepEqual(got, want) {
		t.Errorf("values sent = %#v, want %#v", got, want)
	}
	if r.Status != http.StatusSeeOther || r.Location != "/settings?saved=1" {
		t.Errorf("answer = %d %q, want 303 /settings?saved=1", r.Status, r.Location)
	}
}

func TestSettingsForeignOriginChangesNothing(t *testing.T) {
	fb := settingsBackend()
	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "4")
	r, _, _ := postForm(t, fb, "/settings", form, map[string]string{"Origin": "http://evil.example"})
	if r.Status != http.StatusForbidden {
		t.Errorf("status = %d, want 403", r.Status)
	}
	if calls := fb.Calls(); len(calls) != 0 {
		t.Errorf("foreign POST reached the backend: %v", calls)
	}
}

func TestSettingsDaemonDownShowsBanner(t *testing.T) {
	fb := settingsBackend()
	fb.OnSettings.Err = apiclient.ErrNotRunning
	fb.OnStatus.Err = fb.OnSettings.Err
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/settings")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if strings.Contains(body, "Card workers") {
		t.Error("page shows settings that were never read")
	}
	if !strings.Contains(html.UnescapeString(body), bannerText) {
		t.Errorf("page has no daemon banner %q", bannerText)
	}
}

func TestSettingsSaveFailureOtherThanInvalidIsNotLost(t *testing.T) {
	fb := settingsBackend()
	fb.OnUpdate.Err = fmt.Errorf("boom: %w", apiclient.ErrNotRunning)
	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "4")
	r, _, _ := postForm(t, fb, "/settings", form, nil)
	if r.Status == http.StatusSeeOther {
		t.Errorf("a failed save answers 303 to %q, as if it was saved", r.Location)
	}
	if r.Status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", r.Status)
	}
	if strings.Contains(r.Body, "Saved") {
		t.Error("page says Saved, but the save failed")
	}
	if n := strings.Count(html.UnescapeString(r.Body), bannerText); n != 1 {
		t.Errorf("the daemon banner shows %d times, want 1", n)
	}
	mustMatch(t, tagOf(t, settingBlock(t, r.Body, "carder.workers"), `<input[^>]*name="carder.workers"[^>]*>`), `value="4"`)
}

func TestSettingsSaveWhenReadFails(t *testing.T) {
	fb := settingsBackend()
	fb.OnSettings.Err = apiclient.ErrNotRunning
	fb.OnStatus.Err = fb.OnSettings.Err
	form := formOfShown(shownSettings())
	form.Set("carder.workers", "4")
	r, _, _ := postForm(t, fb, "/settings", form, nil)
	if r.Status != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", r.Status)
	}
	if n := fb.Count("UpdateSettings"); n != 0 {
		t.Errorf("UpdateSettings called %d times, want 0", n)
	}
	if n := strings.Count(html.UnescapeString(r.Body), bannerText); n != 1 {
		t.Errorf("the daemon banner shows %d times, want 1", n)
	}
}

func TestSettingsSaveRefusedIs502AndHidesDaemonText(t *testing.T) {
	fb := settingsBackend()
	fb.OnUpdate.Err = &apiproto.APIError{Code: "internal", Message: "secret detail"}
	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "4")
	r, _, _ := postForm(t, fb, "/settings", form, nil)
	if r.Status != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", r.Status)
	}
	if strings.Contains(r.Body, "secret detail") {
		t.Error("page shows the daemon message")
	}
	if strings.Contains(r.Body, "Saved") {
		t.Error("page says Saved, but the save failed")
	}
	mustMatch(t, tagOf(t, settingBlock(t, r.Body, "carder.workers"), `<input[^>]*name="carder.workers"[^>]*>`), `value="4"`)
}

func TestSettingsUnknownFieldMessageGivesAFormNotice(t *testing.T) {
	fb := settingsBackend()
	fb.OnUpdate.Err = &apiproto.APIError{
		Code:    apiproto.CodeInvalidSettings,
		Message: "secret detail",
		Fields:  []apiproto.FieldProblem{{Name: "other", Problem: "hidden problem text"}},
	}
	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "4")
	r, _, _ := postForm(t, fb, "/settings", form, nil)
	if r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", r.Status)
	}
	mustContain(t, r.Body, noticeUnshown)
	for _, s := range []string{"hidden problem text", "secret detail", "Check the marked fields"} {
		if strings.Contains(r.Body, s) {
			t.Errorf("page shows %q", s)
		}
	}
	mustMatch(t, tagOf(t, settingBlock(t, r.Body, "carder.workers"), `<input[^>]*name="carder.workers"[^>]*>`), `value="4"`)
}

func TestSettingsSaveDoesNotUndoAConcurrentChange(t *testing.T) {
	fb := settingsBackend()
	form := formOfShown(fb.OnSettings.V) // the page showed workers=2, sync on
	form.Set("carder.model", "sonnet")
	fb.OnSettings.V[1].Value = 4.0   // another client stored workers=4
	fb.OnSettings.V[4].Value = false // and turned sync off
	r, _, _ := postForm(t, fb, "/settings", form, nil)

	if r.Status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", r.Status)
	}
	want := map[string]any{"carder.model": "sonnet"}
	if got := valuesSent(fb); !reflect.DeepEqual(got, want) {
		t.Errorf("values sent = %#v, want only %#v", got, want)
	}
}

func TestSettingsOldFormWithoutABoolDoesNotTurnItOff(t *testing.T) {
	fb := settingsBackend()
	form := formOfShown(fb.OnSettings.V)
	form.Del("sync.auto") // a page that did not show sync.auto
	form.Del("shown.sync.auto")
	form.Set("carder.workers", "3")
	r, _, _ := postForm(t, fb, "/settings", form, nil)

	if r.Status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", r.Status)
	}
	want := map[string]any{"carder.workers": int64(3)}
	if got := valuesSent(fb); !reflect.DeepEqual(got, want) {
		t.Errorf("values sent = %#v, want only %#v", got, want)
	}
}

func TestSettingsPageHasShownValues(t *testing.T) {
	srv, client := newTestPanel(t, settingsBackend())
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/settings")
	for key, val := range map[string]string{
		"budget.daily_usd": "1", "carder.workers": "2", "carder.model": "haiku",
		"panel.note": "hello", "sync.auto": "on",
	} {
		mustMatch(t, tagOf(t, settingBlock(t, body, key), `<input[^>]*name="shown\.`+regexp.QuoteMeta(key)+`"[^>]*>`),
			`type="hidden"`, `value="`+regexp.QuoteMeta(val)+`"`)
	}
}

func TestSettingsGolden(t *testing.T) {
	srv, client := newTestPanel(t, settingsBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/settings")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	// The golden file is created with -update by T036, when the page exists;
	// until then this test fails because the file is missing.
	golden(t, "settings", body)
}

// Tests of the setting groups and the changed flag (spec US5; FR-037, FR-038,
// FR-039; research R9).

// groupKeys lists the keys of the fields of every group, by group title.
func groupKeys(gs []settingGroup) (titles []string, keys map[string][]string) {
	keys = map[string][]string{}
	for _, g := range gs {
		titles = append(titles, g.Title)
		for _, f := range g.Fields {
			keys[g.Title] = append(keys[g.Title], f.Key)
		}
	}
	return titles, keys
}

// textFields builds plain text fields for the given keys.
func textFields(keys ...string) []settingField {
	out := make([]settingField, 0, len(keys))
	for _, k := range keys {
		out = append(out, settingField{Key: k, Label: k, Type: "text"})
	}
	return out
}

// @created-by T044
// @spec FR-037
func TestSettingGroupsOrderAndKeys(t *testing.T) {
	// The keys are given in a scrambled order; each group keeps the table order.
	in := textFields(
		"cc.idle_minutes", "search.half_life_days", "budget.daily_usd", "llm.max_card_chars",
		"contradict.max_pairs", "llm.provider", "search.top_k", "llm.price_in_usd_per_mtok",
		"llm.model", "cc.min_user_turns", "llm.timeout_s", "budget.daily_cards",
		"llm.price_out_usd_per_mtok", "contradict.daily_usd", "cc.min_chars",
		"cc.run_min_tool_calls", "cc.run_min_minutes",
	)
	titles, keys := groupKeys(groupSettingFields(in))
	wantTitles := []string{"LLM", "Cost and limits", "Search", "Sessions and cards"}
	if !reflect.DeepEqual(titles, wantTitles) {
		t.Fatalf("group titles = %v, want %v", titles, wantTitles)
	}
	want := map[string][]string{
		"LLM":             {"llm.provider", "llm.model", "llm.timeout_s", "llm.max_card_chars"},
		"Cost and limits": {"llm.price_in_usd_per_mtok", "llm.price_out_usd_per_mtok", "budget.daily_cards", "budget.daily_usd", "contradict.daily_usd"},
		"Search":          {"search.top_k", "search.half_life_days"},
		"Sessions and cards": {
			"cc.idle_minutes", "cc.min_user_turns", "cc.min_chars",
			"cc.run_min_tool_calls", "cc.run_min_minutes", "contradict.max_pairs",
		},
	}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("group keys = %v, want %v", keys, want)
	}
}

// @created-by T044
// @spec FR-037
func TestSettingGroupsUnknownKeyGoesToOther(t *testing.T) {
	titles, keys := groupKeys(groupSettingFields(textFields("search.top_k", "future.new_key", "llm.model")))
	want := []string{"LLM", "Search", "Other"}
	if !reflect.DeepEqual(titles, want) {
		t.Fatalf("group titles = %v, want %v (Other is last)", titles, want)
	}
	if !reflect.DeepEqual(keys["Other"], []string{"future.new_key"}) {
		t.Errorf("Other = %v, want [future.new_key]", keys["Other"])
	}
}

// @created-by T044
// @spec FR-037
func TestSettingGroupsOtherAbsentWhenEmpty(t *testing.T) {
	titles, _ := groupKeys(groupSettingFields(textFields("llm.model", "search.top_k")))
	if !reflect.DeepEqual(titles, []string{"LLM", "Search"}) {
		t.Errorf("group titles = %v, want [LLM Search] and no Other", titles)
	}
	if got := groupSettingFields(nil); len(got) != 0 {
		t.Errorf("no fields gave %d groups, want none", len(got))
	}
}

// @created-by T044
// @spec FR-038
func TestSettingFieldChangedComparesByType(t *testing.T) {
	cases := []struct {
		name string
		s    apiproto.Setting
		want bool
	}{
		{"float equals default by number", apiproto.Setting{Key: "a", Type: "float", Value: 0.1, Default: 0.10}, false},
		{"float differs", apiproto.Setting{Key: "a", Type: "float", Value: 0.2, Default: 0.10}, true},
		{"int equals", apiproto.Setting{Key: "a", Type: "int", Value: float64(4), Default: 4}, false},
		{"int differs", apiproto.Setting{Key: "a", Type: "int", Value: 5, Default: 4}, true},
		{"bool equals", apiproto.Setting{Key: "a", Type: "bool", Value: true, Default: true}, false},
		{"bool differs", apiproto.Setting{Key: "a", Type: "bool", Value: false, Default: true}, true},
		{"enum equals", apiproto.Setting{Key: "a", Type: "enum", Value: "haiku", Default: "haiku", Values: []any{"haiku", "sonnet"}}, false},
		{"enum differs", apiproto.Setting{Key: "a", Type: "enum", Value: "sonnet", Default: "haiku", Values: []any{"haiku", "sonnet"}}, true},
		{"text equals", apiproto.Setting{Key: "a", Type: "text", Value: "x", Default: "x"}, false},
		{"text differs by case", apiproto.Setting{Key: "a", Type: "text", Value: "X", Default: "x"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := settingsFields([]apiproto.Setting{c.s}, nil, nil)
			if len(got) != 1 {
				t.Fatalf("got %d fields, want 1", len(got))
			}
			if got[0].Changed != c.want {
				t.Errorf("Changed = %v, want %v", got[0].Changed, c.want)
			}
		})
	}
}

// @spec FR-038
func TestSettingFieldChangedWithTypedFormValues(t *testing.T) {
	intS := apiproto.Setting{Key: "n", Type: "int", Value: 100.0, Default: 100.0}
	zeroS := apiproto.Setting{Key: "n", Type: "int", Value: 0.0, Default: 0.0}
	boolOff := apiproto.Setting{Key: "b", Type: "bool", Value: false, Default: false}
	boolOn := apiproto.Setting{Key: "b", Type: "bool", Value: true, Default: true}
	enumS := apiproto.Setting{Key: "e", Type: "enum", Value: "haiku", Default: "haiku", Values: []any{"haiku", "sonnet"}}
	cases := []struct {
		name string
		s    apiproto.Setting
		form map[string][]string
		want bool
	}{
		{"empty input counts as changed", intS, map[string][]string{"shown.n": {"100"}, "n": {""}}, true},
		{"spaces around the default are not a change", intS, map[string][]string{"shown.n": {"100"}, "n": {" 100 "}}, false},
		{"1e2 equals 100", intS, map[string][]string{"shown.n": {"100"}, "n": {"1e2"}}, false},
		{"-0 equals 0", zeroS, map[string][]string{"shown.n": {"0"}, "n": {"-0"}}, false},
		{"abc in an int field counts as changed", intS, map[string][]string{"shown.n": {"100"}, "n": {"abc"}}, true},
		{"bool checked while the default is off", boolOff, map[string][]string{"shown.b": {"off"}, "b": {"on"}}, true},
		{"bool checkbox missing while the default is on", boolOn, map[string][]string{"shown.b": {"on"}}, true},
		{"bool checkbox missing while the default is off", boolOff, map[string][]string{"shown.b": {"off"}}, false},
		{"enum changed by the form", enumS, map[string][]string{"shown.e": {"haiku"}, "e": {"sonnet"}}, true},
		{"enum set back to the default by the form", enumS, map[string][]string{"shown.e": {"haiku"}, "e": {"haiku"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := settingsFields([]apiproto.Setting{c.s}, c.form, nil)
			if len(got) != 1 {
				t.Fatalf("got %d fields, want 1", len(got))
			}
			if got[0].Changed != c.want {
				t.Errorf("Changed = %v, want %v", got[0].Changed, c.want)
			}
			d := settingsPageOf(PageView{Data: []apiproto.Setting{c.s}}, c.form, nil)
			wantCount := 0
			if c.want {
				wantCount = 1
			}
			if d.ChangedCount != wantCount {
				t.Errorf("ChangedCount = %d, want %d", d.ChangedCount, wantCount)
			}
		})
	}
}

// A key in "reset" shows its default whatever the form holds.
//
// @spec FR-038
func TestSettingFieldResetKeyShowsTheDefault(t *testing.T) {
	s := apiproto.Setting{Key: "n", Type: "int", Value: 100.0, Default: 100.0}
	form := map[string][]string{"shown.n": {"100"}, "n": {"500"}, "reset": {"n"}}
	got := settingsFields([]apiproto.Setting{s}, form, nil)
	if got[0].Input != "100" || got[0].Changed {
		t.Errorf("Input = %q, Changed = %v, want 100 and false", got[0].Input, got[0].Changed)
	}
	b := apiproto.Setting{Key: "b", Type: "bool", Value: true, Default: true}
	got = settingsFields([]apiproto.Setting{b}, map[string][]string{"shown.b": {"on"}, "reset": {"b"}}, nil)
	if !got[0].Checked || got[0].Changed {
		t.Errorf("Checked = %v, Changed = %v, want true and false", got[0].Checked, got[0].Changed)
	}
}

// @spec FR-038
func TestSettingsResetClearsTheRowOnA422Page(t *testing.T) {
	fb := settingsBackend() // carder.workers: stored = default = 2
	form := formOfShown(fb.OnSettings.V)
	form.Set("carder.workers", "5")
	form.Set("budget.daily_usd", "abc")
	form.Set("reset", "carder.workers")
	r, _, _ := postForm(t, fb, "/settings", form, nil)

	if r.Status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", r.Status)
	}
	if n := fb.Count("UpdateSettings"); n != 0 {
		t.Errorf("UpdateSettings called %d times, want 0", n)
	}
	w := settingBlock(t, r.Body, "carder.workers")
	in := tagOf(t, w, `<input[^>]*name="carder.workers"[^>]*>`)
	mustMatch(t, in, `value="2"`)
	if strings.Contains(w, `state-changed`) || strings.Contains(in, `class="changed"`) {
		t.Errorf("the reset row still shows the changed mark:\n%s", w)
	}
	btn := tagOf(t, w, `<button[^>]*name="reset"[^>]*>`)
	mustMatch(t, btn, `disabled`)
	mustContain(t, settingBlock(t, r.Body, "budget.daily_usd"), "must be a number")
}

// @created-by T044
// @spec FR-038
func TestSettingsPageChangedCount(t *testing.T) {
	shown := []apiproto.Setting{
		{Key: "llm.model", Type: "text", Value: "a", Default: "b"},
		{Key: "search.top_k", Type: "int", Value: 5, Default: 5},
		{Key: "llm.price_in_usd_per_mtok", Type: "float", Value: 0.1, Default: 0.10},
		{Key: "budget.daily_usd", Type: "float", Value: 2.0, Default: 1.0},
		{Key: "future.flag", Type: "bool", Value: true, Default: false},
	}
	d := settingsPageOf(PageView{Data: shown}, nil, nil)
	if d.ChangedCount != 3 {
		t.Errorf("ChangedCount = %d, want 3", d.ChangedCount)
	}
	n := 0
	for _, g := range d.Groups {
		for _, f := range g.Fields {
			if f.Changed {
				n++
			}
		}
	}
	if n != d.ChangedCount {
		t.Errorf("changed fields in groups = %d, ChangedCount = %d, want equal", n, d.ChangedCount)
	}
}

// @created-by T044
// @spec FR-039
func TestSettingFieldShowRange(t *testing.T) {
	min, max := 1, 10
	cases := []struct {
		name string
		s    apiproto.Setting
		want bool
	}{
		{"int with range", apiproto.Setting{Key: "a", Type: "int", Value: 2, Default: 2, Min: min, Max: max}, true},
		{"float with min only", apiproto.Setting{Key: "a", Type: "float", Value: 2.0, Default: 2.0, Min: min}, true},
		{"text with length limit", apiproto.Setting{Key: "a", Type: "text", Value: "x", Default: "x", Min: min, Max: max}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := settingsFields([]apiproto.Setting{c.s}, nil, nil)
			if len(got) != 1 || got[0].ShowRange != c.want {
				t.Errorf("ShowRange = %+v, want %v", got, c.want)
			}
		})
	}
}

// TestSettingGroupsCoverEveryDaemonKey checks that every key of the daemon
// settings table has a group in the panel table, so a renamed or new daemon key
// fails here and does not land in "Other" (research R9).
//
// It reads the fixture testdata/api/settings_all_keys.json and not the daemon
// table, because .go-arch-lint.yml does not let the panel import internal/api.
// The fixture must follow the key table in internal/api/settings.go: add,
// rename or remove a key there and in the fixture together.
//
// @created-by T045
// @spec FR-037
func TestSettingGroupsCoverEveryDaemonKey(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "api", "settings_all_keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Settings []struct {
			Key string `json:"key"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Settings) == 0 {
		t.Fatal("the fixture holds no setting")
	}
	keys := make([]string, 0, len(fx.Settings))
	for _, s := range fx.Settings {
		keys = append(keys, s.Key)
	}

	titles, byGroup := groupKeys(groupSettingFields(textFields(keys...)))
	grouped := map[string]string{}
	for _, title := range titles {
		for _, k := range byGroup[title] {
			grouped[k] = title
		}
	}
	for _, k := range keys {
		g, ok := grouped[k]
		if !ok {
			t.Errorf("key %q is in no group", k)
		} else if g == "Other" {
			t.Errorf("key %q has no group in the panel table (it fell to %q)", k, g)
		}
	}
}

// TestSettingsGroupsGolden renders the settings page from the full-key
// fixture with two real changes. The float 0.1 against the default 0.10 is
// not a change. The golden file shows every group, the count row and the
// changed marks.
//
// @created-by T049
// @spec FR-037 FR-038 FR-039
func TestSettingsGroupsGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "api", "settings_all_keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Settings []apiproto.Setting `json:"settings"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	changes := map[string]any{"llm.model": "sonnet", "search.top_k": 12.0}
	seen := 0
	for i := range fx.Settings {
		if v, ok := changes[fx.Settings[i].Key]; ok {
			fx.Settings[i].Value = v
			seen++
		}
	}
	if seen != len(changes) {
		t.Fatalf("the fixture lacks some of the changed keys: found %d of %d", seen, len(changes))
	}

	fb := newFakeBackend()
	fb.OnSettings.V = fx.Settings
	fb.OnStatus.V = apiproto.Status{State: "running"}
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/settings")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "2 settings differ from their defaults.")
	golden(t, "settings-groups", body)
}

// TestSettingsOffersCodexProvider renders the settings page over the real API,
// so the options come from the daemon's settings table and not from a fixture.
//
// @created-by T012
// @spec FR-010
func TestSettingsOffersCodexProvider(t *testing.T) {
	daemon := apitest.Start(t, 0)
	be := newAPIBackend(writeDiscovery(t, daemon.Addr, daemon.Token), func(string) string { return "" })
	srv, client := newTestPanel(t, be)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/settings")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}

	f := settingBlock(t, body, "llm.provider")
	tagOf(t, f, `<select[^>]*name="llm.provider"[^>]*>`)
	tagOf(t, f, `<option[^>]*value="codex-cli"[^>]*>`)
}
