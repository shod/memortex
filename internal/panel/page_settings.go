package panel

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shod/memortex/pkg/apiproto"
)

// settingsKey is the cache key of the settings view.
const settingsKey = "settings"

// Fixed notices of the settings page. The page never prints daemon text.
const (
	noticeInvalid = "Some values are not valid. Check the marked fields."
	noticeFailed  = "The daemon could not store the settings. See the daemon log for the reason."
	// noticeUnshown is for a daemon field message whose key has no field on
	// the page. The daemon text itself is never shown outside a field.
	noticeUnshown = "The daemon refused a value that has no field on this page."
)

// settingOption is one allowed value of an enum setting.
//
// @created-by T036
type settingOption struct {
	Value    string
	Selected bool
}

// settingField is one setting as the form shows it.
//
// @created-by T036
// @spec FR-060
type settingField struct {
	Key     string
	Label   string
	Type    string
	Input   string // text for the input value
	Shown   string // value the page showed, for the hidden field "shown.<key>"
	Checked bool
	Options []settingOption
	Min     string // empty: no limit shown
	Max     string
	Default string
	Values  string // allowed values of an enum, comma separated
	Error   string // field message; empty shows none
	// Changed tells that the shown value differs from the default.
	// settingsFields computes it by type (research R9).
	//
	// @created-by T044
	// @modified-by T046
	// @spec FR-038
	Changed bool
	// ShowRange tells that the page prints "Range": false for text.
	// settingsFields computes it.
	//
	// @created-by T044
	// @modified-by T046
	// @spec FR-039
	ShowRange bool
}

// settingChanged tells whether the shown value of f differs from its default.
// An int or float compares by number, a bool by value, an enum and a text by
// exact string. A value that does not parse compares by exact string.
//
// @created-by T046
// @spec FR-038
func settingChanged(f settingField) bool {
	switch f.Type {
	case "bool":
		return f.Checked != (f.Default == "on")
	case "int", "float":
		a, errA := strconv.ParseFloat(strings.TrimSpace(f.Input), 64)
		b, errB := strconv.ParseFloat(strings.TrimSpace(f.Default), 64)
		if errA == nil && errB == nil {
			return a != b
		}
	}
	return f.Input != f.Default
}

// settingGroupDef is one row of the group table.
//
// @created-by T046
type settingGroupDef struct {
	title string
	keys  []string
}

// settingGroupTable is the group table of research R9: the group order and
// the key order inside a group. The panel may not import the daemon key table,
// so TestSettingGroupsCoverEveryDaemonKey guards it.
//
// @created-by T046
// @modified-by T006
// @spec FR-037
var settingGroupTable = []settingGroupDef{
	{"LLM", []string{"llm.provider", "llm.model", "llm.timeout_s", "llm.max_card_chars"}},
	{"Cost and limits", []string{
		"llm.price_in_usd_per_mtok", "llm.price_out_usd_per_mtok",
		"budget.daily_cards", "budget.daily_usd", "contradict.daily_usd",
	}},
	{"Search", []string{"search.top_k", "search.half_life_days"}},
	{"Sessions and cards", []string{
		"cc.idle_minutes", "cc.min_user_turns", "cc.min_chars",
		"cc.run_min_tool_calls", "cc.run_min_minutes", "contradict.max_pairs",
	}},
	{"Quality", []string{
		"quality.thin_chars", "quality.dup_threshold_pct", "quality.unused_days", "quality.worst_limit",
		"search.feedback_wrong_pct", "search.feedback_useful_pct", "feedback.reason_max",
	}},
}

// otherGroupTitle is the title of the last group, for keys not in the table.
const otherGroupTitle = "Other"

// settingGroup is one panel of the settings page.
//
// @created-by T044
// @spec FR-037
type settingGroup struct {
	Title  string
	Fields []settingField
}

// groupSettingFields splits fields into the ordered groups of research R9.
// An unknown key goes to a last group "Other", which is absent when empty.
//
// @created-by T044
// @modified-by T046
// @spec FR-037
func groupSettingFields(fields []settingField) []settingGroup {
	byKey := make(map[string]settingField, len(fields))
	for _, f := range fields {
		byKey[f.Key] = f
	}
	var out []settingGroup
	used := map[string]bool{}
	for _, def := range settingGroupTable {
		g := settingGroup{Title: def.title}
		for _, k := range def.keys {
			if f, ok := byKey[k]; ok {
				g.Fields = append(g.Fields, f)
				used[k] = true
			}
		}
		if len(g.Fields) > 0 {
			out = append(out, g)
		}
	}
	other := settingGroup{Title: otherGroupTitle}
	for _, f := range fields {
		if !used[f.Key] {
			other.Fields = append(other.Fields, f)
		}
	}
	if len(other.Fields) > 0 {
		out = append(out, other)
	}
	return out
}

// settingsPage is what the settings template gets.
//
// @created-by T036
// @modified-by T016
type settingsPage struct {
	Fields []settingField
	// Groups is Fields split into panels.
	//
	// @created-by T044
	// @modified-by T046
	// @spec FR-037
	Groups []settingGroup
	// ChangedCount is the number of fields whose Changed is true.
	//
	// @created-by T044
	// @modified-by T046
	// @spec FR-038
	ChangedCount int
	ReadAt       time.Time
	Stale        bool
	Saved        bool
	NoChanges    bool
	// Msg is a fixed notice text. Empty shows none.
	Msg string
	// Info is the "Files and locations" block. Nil while the daemon status is
	// not readable: the page then shows no block.
	//
	// @created-by T016
	Info *infoBlock
}

// infoLine is one line of the info block: a label and its value.
//
// @created-by T016
// @spec FR-013
type infoLine struct {
	Label string
	Value string
	// Code tells that Value is a path and the page wraps it in <code>.
	Code bool
	// Note is plain text that follows the value, such as "(not found)".
	Note string
}

// infoBlock is the view data of the "Files and locations" block.
//
// @created-by T016
// @spec FR-013, FR-014
type infoBlock struct {
	// Missing tells that the daemon sent no info object (an old daemon).
	Missing bool
	Lines   []infoLine
}

// plainText removes control characters from a value taken from the daemon.
//
// @created-by T016
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// infoBlockOf builds the info block of a status answer. The wording follows
// contracts/ui-info.md.
//
// @created-by T016
// @modified-by T005
// @spec FR-013, FR-014, FR-016
func infoBlockOf(st apiproto.Status) *infoBlock {
	in := st.Info
	if in == nil {
		return &infoBlock{Missing: true}
	}
	cfg := infoLine{Label: "config", Value: plainText(in.ConfigPath), Code: true}
	if !in.ConfigExists {
		cfg.Note = "(not found)"
	}
	port := strconv.Itoa(in.APIPort) + "  " + plainText(st.API.State)
	if st.API.State == apiproto.APIFailed && st.API.Reason != "" {
		port += "  (" + plainText(st.API.Reason) + ")"
	}
	ex := infoLine{Label: "exchange", Value: "off — set [sync] dir in the config file"}
	if in.SyncDir != "" {
		ex = infoLine{Label: "exchange", Value: plainText(in.SyncDir), Code: true, Note: "on, folder"}
	}
	lines := []infoLine{
		cfg,
		{Label: "data", Value: plainText(in.DataDir), Code: true},
		{Label: "log", Value: plainText(in.LogPath), Code: true},
		{Label: "token", Value: plainText(in.TokenPath), Code: true},
		{Label: "api port", Value: port},
		{Label: "instance", Value: plainText(in.InstanceName)},
		ex,
	}
	if d := daemonValue(st); d != "" {
		lines = append([]infoLine{{Label: "daemon", Value: d}}, lines...)
	}
	return &infoBlock{Lines: lines}
}

// daemonValue joins the daemon version and the edition label with " · ". It
// returns only the part that exists, and "" when both are empty.
//
// @created-by T005
func daemonValue(st apiproto.Status) string {
	var parts []string
	if v := plainText(st.Version); v != "" {
		parts = append(parts, v)
	}
	if l := apiproto.EditionLabel(st.Edition); l != "" {
		parts = append(parts, l)
	}
	return strings.Join(parts, " · ")
}

// infoOf reads the daemon status for the info block. Any error gives nil: the
// page shows no block while the daemon is not readable.
//
// @created-by T016
// @spec FR-013
func (v *views) infoOf(ctx context.Context) *infoBlock {
	st, err := fetchWithRetry(v, func() (apiproto.Status, error) { return v.be.Status(ctx) })
	if err != nil {
		return nil
	}
	return infoBlockOf(st)
}

// settingsView reads the settings.
//
// @created-by T036
// @spec FR-060, FR-072
func (v *views) settingsView(ctx context.Context) PageView {
	return loadView(v, settingsKey, func() ([]apiproto.Setting, error) {
		return v.be.Settings(ctx)
	})
}

// settingsFields builds the form fields. A non-nil form overlays the entered
// values and the value the page showed ("shown.<key>") over the read ones; a
// key without "shown.<key>" keeps the read value, as diff ignores its entry.
// problems holds the field messages by key.
//
// @created-by T036
func settingsFields(shown []apiproto.Setting, form map[string][]string, problems map[string]string) []settingField {
	out := make([]settingField, 0, len(shown))
	for _, s := range shown {
		f := settingField{
			Key: s.Key, Label: s.Label, Type: s.Type,
			Input:   formatSettingValue(s.Type, s.Value),
			Default: formatSettingValue(s.Type, s.Default),
			Error:   problems[s.Key],
		}
		f.Shown = f.Input
		overlay := false
		if before, ok := form[shownPrefix+s.Key]; ok && len(before) > 0 {
			f.Shown = before[0]
			overlay = true
		}
		if s.Min != nil {
			f.Min = formatSettingValue(s.Type, s.Min)
		}
		if s.Max != nil {
			f.Max = formatSettingValue(s.Type, s.Max)
		}
		entered, has := form[s.Key]
		has = has && overlay
		// A key named by "reset" shows its default, not the typed text, so
		// Reset always clears the row (also on a 422 or other re-render).
		// Shown keeps the value the page showed, so a later save compares
		// against it and sends the default when it differs.
		resetKey := slices.Contains(form["reset"], s.Key)
		if resetKey {
			has = false
			f.Input = f.Default
		}
		switch s.Type {
		case "bool":
			cur, _ := s.Value.(bool)
			f.Checked = cur
			if overlay {
				f.Checked = has
			}
			if resetKey {
				f.Checked = f.Default == "on"
			}
		case "enum":
			if has && len(entered) > 0 {
				f.Input = entered[0]
			}
			names := make([]string, 0, len(s.Values))
			for _, a := range s.Values {
				name := formatSettingValue("enum", a)
				names = append(names, name)
				f.Options = append(f.Options, settingOption{Value: name, Selected: name == f.Input})
			}
			f.Values = strings.Join(names, ", ")
		default:
			if has && len(entered) > 0 {
				f.Input = entered[0]
			}
		}
		f.Changed = settingChanged(f)
		f.ShowRange = f.Type != "text" && (f.Min != "" || f.Max != "")
		out = append(out, f)
	}
	return out
}

// settingsPageOf builds the template data of a view.
//
// @created-by T036
// @modified-by T046
func settingsPageOf(pv PageView, form map[string][]string, problems map[string]string) settingsPage {
	shown, _ := pv.Data.([]apiproto.Setting)
	fields := settingsFields(shown, form, problems)
	n := 0
	for _, f := range fields {
		if f.Changed {
			n++
		}
	}
	return settingsPage{
		Fields: fields, Groups: groupSettingFields(fields), ChangedCount: n,
		ReadAt: pv.ReadAt, Stale: pv.Stale,
	}
}

// withInfo adds the info block to the page data of a view whose settings read
// was fresh. A stale view means the daemon is not readable: no block.
//
// @created-by T016
func (v *views) withInfo(ctx context.Context, pv PageView, d settingsPage) settingsPage {
	if pv.Banner == bannerNone && !pv.Stale {
		d.Info = v.infoOf(ctx)
	}
	return d
}

// settingsHandler serves the settings page "GET /settings".
//
// @created-by T036
// @modified-by T016
// @spec FR-060, FR-013
func settingsHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pv := vs.settingsView(r.Context())
		d := vs.withInfo(r.Context(), pv, settingsPageOf(pv, nil, nil))
		d.Saved = r.URL.Query().Get("saved") == "1"
		rend.render(w, "settings.html", Page{
			Title: "Settings", Active: "settings", Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: d,
		})
	}
}

// settingsSaveHandler serves "POST /settings": it sends only the changed keys
// in one call. A bad input shows field messages with the entered values and
// the status 422. A good save answers 303 to the page (PRG).
//
// @created-by T036
// @modified-by T016
// @spec FR-061, FR-062
func settingsSaveHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		form := r.PostForm
		show := func(ctx context.Context, status int, pv PageView, d settingsPage) {
			d = vs.withInfo(ctx, pv, d)
			rend.renderStatus(w, status, "settings.html", Page{
				Title: "Settings", Active: "settings", Side: vs.side(ctx), Banner: pv.BannerText(), Data: d,
			})
		}
		ctx := r.Context()
		shown, err := fetchWithRetry(vs, func() ([]apiproto.Setting, error) { return vs.be.Settings(ctx) })
		if err != nil {
			// The daemon is not readable: show the page with the banner and
			// keep what the user typed.
			pv := vs.settingsView(r.Context())
			d := settingsPageOf(pv, form, nil)
			d.Msg = settingsFailure(&pv, err)
			show(r.Context(), failureStatus(err), pv, d)
			return
		}
		pv := PageView{Data: shown, ReadAt: vs.now(), Banner: bannerNone}
		changes, problems := diff(shown, form)
		if len(problems) > 0 {
			d := settingsPageOf(pv, form, problems)
			d.Msg = noticeInvalid
			show(r.Context(), http.StatusUnprocessableEntity, pv, d)
			return
		}
		if len(changes) == 0 {
			d := settingsPageOf(pv, form, nil)
			d.NoChanges = true
			show(r.Context(), http.StatusOK, pv, d)
			return
		}
		if _, err := vs.be.UpdateSettings(r.Context(), changes); err != nil {
			var ae *apiproto.APIError
			if errors.As(err, &ae) && ae.Code == apiproto.CodeInvalidSettings {
				fields, unshown := fieldProblems(shown, ae.Fields)
				d := settingsPageOf(pv, form, fields)
				d.Msg = invalidNotice(len(fields) > 0, unshown)
				show(r.Context(), http.StatusUnprocessableEntity, pv, d)
				return
			}
			d := settingsPageOf(pv, form, nil)
			d.Msg = settingsFailure(&pv, err)
			show(r.Context(), failureStatus(err), pv, d)
			return
		}
		http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
	}
}

// fieldProblems splits the field messages of a daemon 422 answer: the ones
// for a key the page shows go by key; unshown tells that at least one names
// a key without a field on the page.
//
// @created-by T036
func fieldProblems(shown []apiproto.Setting, fps []apiproto.FieldProblem) (fields map[string]string, unshown bool) {
	keys := make(map[string]bool, len(shown))
	for _, s := range shown {
		keys[s.Key] = true
	}
	fields = map[string]string{}
	for _, fp := range fps {
		if keys[fp.Name] {
			fields[fp.Name] = fp.Problem
		} else {
			unshown = true
		}
	}
	return fields, unshown
}

// invalidNotice is the fixed notice of a 422 page.
//
// @created-by T036
func invalidNotice(marked, unshown bool) string {
	switch {
	case marked && unshown:
		return noticeInvalid + " " + noticeUnshown
	case unshown:
		return noticeUnshown
	}
	return noticeInvalid
}

// settingsFailure is the fixed notice for a failed daemon call. When the
// daemon is down, the banner of pv tells it and the notice stays empty.
//
// @created-by T036
func settingsFailure(pv *PageView, err error) string {
	if isDown(err) {
		pv.Banner = bannerDaemonDown
		return ""
	}
	return noticeFailed
}

// failureStatus is the status of a page whose daemon call failed.
//
// @created-by T036
func failureStatus(err error) int {
	if isDown(err) {
		return http.StatusServiceUnavailable
	}
	return http.StatusBadGateway
}

// settingsRoutes registers the settings page "GET /settings" and its save
// action "POST /settings".
//
// @created-by T035
// @modified-by T036
// @spec FR-060, FR-061, FR-062
func settingsRoutes(mux *http.ServeMux, rend *renderer, vs *views) {
	mux.HandleFunc("GET /settings", settingsHandler(rend, vs))
	mux.HandleFunc("POST /settings", settingsSaveHandler(rend, vs))
}
