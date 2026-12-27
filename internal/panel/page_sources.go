package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// sourcesKey is the cache key of the sources view.
const sourcesKey = "sources"

// Message keys of the sources page. The 303 answer carries a key in "?msg=";
// the page maps it to a fixed text and never prints the value itself.
const (
	msgKeyBusy   = "busy"
	msgKeyPaused = "paused"
	msgKeyFailed = "failed"
	msgKeyDown   = "down"
	// msgKeyOff: a requested source did not sync, its collector is off.
	//
	// @created-by T013
	// @spec FR-008
	msgKeyOff = "off"
)

// sourcesMessages are the fixed texts by message key.
var sourcesMessages = map[string]string{
	msgKeyBusy:   "The sync is already running.",
	msgKeyPaused: "The daemon is paused. Resume first.",
	msgKeyFailed: "The daemon could not do this. See the daemon log for the reason.",
	// A stopped daemon has no log to read; the text names the start command.
	msgKeyDown: bannerTexts[bannerDaemonDown],
	msgKeyOff:  "The collector is off in the config. It did not sync.",
}

// sourceRow is one source with the text the page shows for it.
//
// @created-by T032
// @spec FR-050
type sourceRow struct {
	apiproto.Source
	// Interval is the sync interval in minutes or in seconds.
	Interval string
	// Syncing is true while the last run has no finish time. A source of an off
	// collector never syncs.
	Syncing bool
	// Stored has the counts of an off kind. Only the last source of the kind
	// carries it, because the counts are per kind.
	//
	// @created-by T024
	// @spec 042-agent-collector-switch/FR-009
	Stored *apiproto.CollectorOff
}

// sourcesData is the sources view model.
//
// @created-by T032
// @modified-by T024, T003
// @spec FR-050, FR-052
type sourcesData struct {
	// Rows are the collector sources: the ones that sync on an interval.
	Rows []sourceRow
	// Internal are the internal sources: they have no sync and no interval.
	//
	// @created-by T003
	// @spec tiny/261207-internal-sources
	Internal []sourceRow
	Paused   bool
	// OffNoSource are the off kinds that have no source row.
	//
	// @created-by T024
	// @spec 042-agent-collector-switch/FR-009
	OffNoSource []apiproto.CollectorOff
}

// placeOffKinds finds the place of each off kind in a source list. stored has
// one entry per source: the last source of an off kind gets the counts of the
// kind, every other source gets nil. noSource are the off kinds with no source.
//
// @created-by T024
// @spec 042-agent-collector-switch/FR-009
func placeOffKinds(list apiproto.SourceList) (stored []*apiproto.CollectorOff, noSource []apiproto.CollectorOff) {
	lastOfKind := make(map[string]int, len(list.Sources))
	for i, s := range list.Sources {
		lastOfKind[s.Kind] = i
	}
	stored = make([]*apiproto.CollectorOff, len(list.Sources))
	for _, c := range list.CollectorsOff {
		if i, ok := lastOfKind[c.Kind]; ok {
			stored[i] = &c
		} else {
			noSource = append(noSource, c)
		}
	}
	return stored, noSource
}

// sourcesPage is what the sources templates get: the view with its state and
// the notice of the last action.
//
// @created-by T032
type sourcesPage struct {
	Data   sourcesData
	ReadAt time.Time
	Stale  bool
	// Msg is a fixed text from sourcesMessages. Empty shows no notice.
	Msg string
}

// formatInterval shows 300 as "5 min" and 45 as "45 s".
//
// @created-by T032
func formatInterval(s int) string {
	if s > 0 && s%60 == 0 {
		return fmt.Sprintf("%d min", s/60)
	}
	return fmt.Sprintf("%d s", s)
}

// sourcesView reads the sources and the pause state. One failed call fails
// the whole view.
//
// @created-by T032
// @modified-by T024, T003
// @spec FR-050, FR-072, tiny/261207-internal-sources
func (v *views) sourcesView(ctx context.Context) PageView {
	return loadView(v, sourcesKey, func() (sourcesData, error) {
		var d sourcesData
		src, err := v.be.Sources(ctx)
		if err != nil {
			return d, err
		}
		st, err := v.be.Status(ctx)
		if err != nil {
			return d, err
		}
		d.Paused = st.Paused
		stored, noSource := placeOffKinds(src)
		d.OffNoSource = noSource
		for i, s := range src.Sources {
			if s.Internal {
				// An internal source never syncs: it has no interval and no sync state.
				d.Internal = append(d.Internal, sourceRow{Source: s})
				continue
			}
			d.Rows = append(d.Rows, sourceRow{
				Source:   s,
				Interval: formatInterval(s.IntervalS),
				Syncing:  !s.DisabledByConfig && s.LastSync != nil && s.LastSync.FinishedAt == nil,
				Stored:   stored[i],
			})
		}
		return d, nil
	})
}

// sourcesPageOf builds the template data of a view. msgKey picks a fixed
// notice text; an unknown key gives none.
//
// @created-by T032
func sourcesPageOf(pv PageView, msgKey string) sourcesPage {
	d, _ := pv.Data.(sourcesData)
	return sourcesPage{Data: d, ReadAt: pv.ReadAt, Stale: pv.Stale, Msg: sourcesMessages[msgKey]}
}

// sourcesListPart renders the live part "sources-list".
//
// @created-by T032
// @spec FR-050, FR-021
func sourcesListPart(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views) {
	rend.renderPart(w, "sources.html", "sources-list", sourcesPageOf(vs.sourcesView(r.Context()), ""))
}

// sourcesHandler serves the sources page "GET /sources".
//
// @created-by T032
// @spec FR-050
func sourcesHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pv := vs.sourcesView(r.Context())
		rend.render(w, "sources.html", Page{
			Title: "Sources", Active: "sources", Header: headerQuickSearch, Side: vs.side(r.Context()), Banner: pv.BannerText(),
			Data: sourcesPageOf(pv, r.URL.Query().Get("msg")),
		})
	}
}

// errKey maps a failed daemon call to a message key. A daemon that is not
// reachable gets the start command, not the daemon log.
func errKey(err error) string {
	var ae *apiproto.APIError
	switch {
	case errors.As(err, &ae) && ae.Code == "paused":
		return msgKeyPaused
	case isDown(err):
		return msgKeyDown
	}
	return msgKeyFailed
}

// actionAnswer finishes an action. A partial htmx request gets the sources
// list with the notice; everything else gets the 303 to the page (PRG).
//
// @created-by T032
// @spec FR-051
func actionAnswer(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views, msgKey string) {
	// The answer depends on these headers, so caches must keep them apart.
	w.Header().Set("Vary", "HX-Request, HX-Boosted, HX-History-Restore-Request")
	if isPartialRequest(r) {
		rend.renderPart(w, "sources.html", "sources-list", sourcesPageOf(vs.sourcesView(r.Context()), msgKey))
		return
	}
	target := "/sources"
	if msgKey != "" {
		target += "?msg=" + msgKey
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// syncHandler serves "POST /sync": the form field "source" names one source,
// empty means all. A busy or an off source is a notice, not an error. The page
// has one notice, so an off source wins over a busy one.
//
// @created-by T032
// @modified-by T013
// @spec FR-051, FR-008
func syncHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ans, err := vs.be.Sync(r.Context(), r.PostFormValue("source"))
		key := ""
		switch {
		case err != nil:
			key = errKey(err)
		case len(ans.Off) > 0:
			key = msgKeyOff
		case len(ans.Busy) > 0:
			key = msgKeyBusy
		}
		actionAnswer(w, r, rend, vs, key)
	}
}

// pauseHandler serves "POST /pause" and "POST /resume" with the given call.
//
// @created-by T032
// @spec FR-052
func pauseHandler(rend *renderer, vs *views, call func(context.Context) (apiproto.SyncAnswer, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := ""
		if _, err := call(r.Context()); err != nil {
			key = errKey(err)
		}
		actionAnswer(w, r, rend, vs, key)
	}
}

// sourcesRoutes registers the sources page and its actions: "GET /sources",
// "POST /sync", "POST /pause" and "POST /resume". The live part
// "sources-list" is served by partsHandler.
//
// @created-by T030
// @modified-by T032
// @spec FR-050, FR-051, FR-052
func sourcesRoutes(mux *http.ServeMux, rend *renderer, vs *views) {
	mux.HandleFunc("GET /sources", sourcesHandler(rend, vs))
	mux.HandleFunc("POST /sync", syncHandler(rend, vs))
	// The calls are wrapped: a method value of a nil Backend would panic here.
	mux.HandleFunc("POST /pause", pauseHandler(rend, vs, func(ctx context.Context) (apiproto.SyncAnswer, error) {
		return vs.be.Pause(ctx)
	}))
	mux.HandleFunc("POST /resume", pauseHandler(rend, vs, func(ctx context.Context) (apiproto.SyncAnswer, error) {
		return vs.be.Resume(ctx)
	}))
}
