package panel

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"github.com/shod/memortex/internal/panel/web"
	"github.com/shod/memortex/pkg/apiproto"
)

// Values of Page.Header.
//
// @created-by T019
// @spec FR-010
const (
	headerQuickSearch   = "quick-search"
	headerProjectFilter = "project-filter"
)

// Page is the data every full page gets from the layout.
//
// @created-by T014
// @spec FR-080
type Page struct {
	// Title is the page heading and the browser title.
	Title string
	// Active names the nav link to mark: summary, search, feed, sources,
	// queue or settings. Empty marks none.
	Active string
	// Banner is the status banner text. Empty hides the banner.
	Banner string
	// Side is the side status block: daemon, sync and the panel address.
	//
	// @created-by T013
	// @spec FR-012
	Side SideStatus
	// Header names the form the page header shows: headerQuickSearch,
	// headerProjectFilter or empty for none. The layout picks the form
	// template by this name, so no HTML is built in Go.
	//
	// @created-by T013
	// @modified-by T019
	Header string
	// TitleID is the record id the header shows after the title as
	// "#<id>" (mono, faint). Zero shows nothing.
	//
	// @created-by T041
	// @spec FR-034
	TitleID int64
	// Data is the page specific value for the page template.
	Data any
}

// renderFuncs are the template helpers. Dates use the local zone.
var renderFuncs = template.FuncMap{
	"date":  formatDate,
	"money": formatMoney,
	"score": formatScore,
	// originName is a function and not a template field because the panel hides
	// the line for an own card and falls back to the id (T044).
	"originName": originName,
	// stateOf builds the state badge: a colored dot plus a word (T009).
	"stateOf": stateOf,
	// cardType builds the card type class, name and glyph (T010).
	"cardType": cardType,
	// hhmm and weekday build the time and day text of the panel (T025).
	"hhmm":    hhmm,
	"weekday": weekday,
}

// formatDate shows a time in the local zone as "2006-01-02 15:04". The zero
// time shows as "-".
//
// @created-by T014
func formatDate(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(time.Local).Format("2006-01-02 15:04")
}

// hhmm shows a time in the local zone as "15:04". The zero time shows as "-".
//
// @created-by T023
// @modified-by T025
func hhmm(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(time.Local).Format("15:04")
}

// weekday shows the English weekday name in the local zone. The zero time
// shows as "-".
//
// @created-by T023
// @modified-by T025
func weekday(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(time.Local).Weekday().String()
}

// formatMoney shows dollars with two decimals, for example $0.00.
//
// @created-by T014
func formatMoney(v float64) string { return fmt.Sprintf("$%.2f", v) }

// formatScore shows a search score with two decimals, for example 0.00.
//
// @created-by T014
func formatScore(v float64) string { return fmt.Sprintf("%.2f", v) }

// renderer builds pages from the embedded templates. A page file is parsed
// together with layout.html, so every page can define its own "content".
//
// @created-by T014
type renderer struct {
	base  *template.Template
	mu    sync.Mutex
	pages map[string]*template.Template
}

// newRenderer parses layout.html from the embedded files.
//
// @created-by T014
func newRenderer() (*renderer, error) {
	base, err := template.New("base").Funcs(renderFuncs).ParseFS(web.Files, "templates/layout.html")
	if err != nil {
		return nil, fmt.Errorf("parse layout: %w", err)
	}
	return &renderer{base: base, pages: map[string]*template.Template{}}, nil
}

// page returns the layout set for a page file ("" is the bare layout). Every
// set is a clone of r.base, which is never executed itself: a template cannot
// be cloned after it ran, and Execute and Clone would race.
//
// @modified-by T019
func (r *renderer) page(file string) (*template.Template, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t, ok := r.pages[file]; ok {
		return t, nil
	}
	if file != "" {
		if _, err := fs.Stat(web.Files, "templates/"+file); err != nil {
			return nil, err
		}
	}
	t, err := r.base.Clone()
	if err != nil {
		return nil, err
	}
	if file != "" {
		if t, err = t.ParseFS(web.Files, "templates/"+file); err != nil {
			return nil, err
		}
	}
	r.pages[file] = t
	return t, nil
}

// renderPart writes one named template of a page file (a part for live
// reload). The part is built first, so an error never leaves half a part.
//
// @created-by T019
// @spec FR-021
func (r *renderer) renderPart(w http.ResponseWriter, file, name string, data any) {
	t, err := r.page(file)
	if err == nil {
		var buf bytes.Buffer
		if err = t.ExecuteTemplate(&buf, name, data); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(buf.Bytes())
			return
		}
	}
	http.Error(w, "page error", http.StatusInternalServerError)
}

// render writes a full page with the status 200.
//
// @created-by T014
// @spec FR-080
func (r *renderer) render(w http.ResponseWriter, file string, p Page) {
	r.renderStatus(w, http.StatusOK, file, p)
}

// renderStatus writes a full page: the layout around the page file, with the
// given status. The body is built first, so an error never leaves a half page.
//
// @created-by T027
// @spec FR-080
func (r *renderer) renderStatus(w http.ResponseWriter, status int, file string, p Page) {
	t, err := r.page(file)
	if err == nil {
		var buf bytes.Buffer
		if err = t.ExecuteTemplate(&buf, "layout", p); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(status)
			_, _ = w.Write(buf.Bytes())
			return
		}
	}
	http.Error(w, "page error", http.StatusInternalServerError)
}

// isPartialRequest reports whether htmx wants only a fragment. A boosted link
// and a history restore (Back/Forward) swap the answer into <body>, so they
// need the full page.
//
// @spec FR-080
func isPartialRequest(r *http.Request) bool {
	h := r.Header
	return h.Get("HX-Request") == "true" && h.Get("HX-Boosted") != "true" &&
		h.Get("HX-History-Restore-Request") != "true"
}

// originName is the name to show after "Origin:" for a card of another instance.
// It is empty for an own card (FR-017). It falls back to the instance id when the
// name is unknown.
//
// @created-by T044
// @spec FR-017
func originName(o apiproto.CardOrigin) string {
	if o.Own || o.ID == "" {
		return ""
	}
	if o.Name != "" {
		return o.Name
	}
	return o.ID
}
