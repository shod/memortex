package panel

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/shod/memortex/pkg/apiproto"
)

// summaryKey is the cache key of the summary view.
const summaryKey = "summary"

// summaryCards is the number of newest cards on the summary page (FR-020).
const summaryCards = 10

// summarySource is one source of the source list.
//
// @created-by T024
// @spec 042-agent-collector-switch/FR-009
type summarySource struct {
	apiproto.Source
	// Stored has the counts of an off kind, only on the last source of the kind.
	Stored *apiproto.CollectorOff
}

// summarySources builds the source list and the off kinds that have no source.
//
// @created-by T024
// @spec 042-agent-collector-switch/FR-009
func summarySources(list apiproto.SourceList) ([]summarySource, []apiproto.CollectorOff) {
	stored, noSource := placeOffKinds(list)
	var rows []summarySource
	for i, s := range list.Sources {
		rows = append(rows, summarySource{Source: s, Stored: stored[i]})
	}
	return rows, noSource
}

// summaryData is the summary view model (data-model.md, Summary).
//
// @created-by T019
// @modified-by T024
// @spec FR-020
type summaryData struct {
	Sources []summarySource
	// OffNoSource are the off kinds that have no source row.
	//
	// @created-by T024
	// @spec 042-agent-collector-switch/FR-009
	OffNoSource []apiproto.CollectorOff
	Cards       []apiproto.ShortCard
	Cost        apiproto.CostSummary
	Paused      bool
	// MCPFailures is the ready MCP failures line (T058).
	MCPFailures string
	// MCPCount is the number of MCP failures in the last 24 h, for the tile.
	//
	// @created-by T034
	// @spec FR-030
	MCPCount int
	// Exchange is the ready exchange block; nil when the daemon sends none.
	//
	// @created-by T058
	// @spec FR-017
	Exchange *exchangeBlock
}

// exchangeBlock is the exchange block of the summary page: a header line and
// the detail lines (the last run, the counts, the warnings).
//
// @created-by T058
// @spec FR-017
type exchangeBlock struct {
	Head    string
	Details []string
	// State is the badge of the Exchange row on the Sources panel (T035).
	State StateBadge
}

// newExchangeBlock turns the exchange object of GET /status into the block of
// the page. It returns nil without an object. The wording matches the status
// command and the TUI. The template escapes the text.
//
// @created-by T058
// @spec FR-017
func newExchangeBlock(ex *apiproto.ExchangeStatus) *exchangeBlock {
	if ex == nil {
		return nil
	}
	if !ex.Enabled {
		return &exchangeBlock{Head: "Exchange: off (sync.dir is not set)", State: stateOf("off")}
	}
	b := &exchangeBlock{Head: "Exchange: on", State: StateBadge{Kind: "ok", Word: "on"}}
	if in := ex.Instance; in != nil {
		id := []rune(oneLineText(in.ID))
		short := ""
		if len(id) > 0 {
			short = ", " + string(id[:min(8, len(id))]) + "…"
		}
		b.Head += " (" + oneLineText(in.Name) + short + ")"
	}
	b.Details = append(b.Details, exportFilterText(ex.ExportProjects)) // @modified-by T021 @spec FR-011
	if lr := ex.LastRun; lr != nil {
		if k := stateOf(lr.Status).Kind; k == "warn" || k == "fail" {
			b.State.Kind = k // the last run was partial or failed
		}
		b.Details = append(b.Details,
			"last run: "+formatDate(lr.FinishedAt.Time)+" ("+oneLineText(lr.Trigger)+"), "+oneLineText(lr.Status),
			"export: written "+strconv.Itoa(lr.Export.Written)+", updated "+strconv.Itoa(lr.Export.Updated)+
				", tombstones "+strconv.Itoa(lr.Export.Tombstones),
			"import: imported "+strconv.Itoa(lr.Import.Imported)+", updated "+strconv.Itoa(lr.Import.Updated)+
				", deleted "+strconv.Itoa(lr.Import.Deleted)+", unchanged "+strconv.Itoa(lr.Import.Unchanged)+
				", skipped "+strconv.Itoa(lr.Import.Skipped)+", failed "+strconv.Itoa(lr.Import.Failed))
	}
	for _, w := range ex.Warnings {
		b.Details = append(b.Details, "warning: "+oneLineText(w.Location())+": "+oneLineText(w.Message))
	}
	if n := ex.MoreWarnings(); n > 0 {
		b.Details = append(b.Details, "... and "+strconv.Itoa(n)+" more warnings")
	}
	return b
}

// exportFilterText returns the export filter line: the sanitized slugs joined
// by a comma, or "all projects" for an empty list. The template escapes it.
//
// @created-by T021
// @spec FR-011
func exportFilterText(slugs []string) string {
	if len(slugs) == 0 {
		return "Export filter: all projects"
	}
	clean := make([]string, len(slugs))
	for i, s := range slugs {
		clean[i] = oneLineText(s)
	}
	return "Export filter: " + strings.Join(clean, ", ")
}

// summaryView reads the sources, the newest cards, the costs and the pause
// state. One failed call fails the whole view, so the page is never half new.
//
// @created-by T019
// @modified-by T024
// @spec FR-020
func (v *views) summaryView(ctx context.Context) PageView {
	return loadView(v, summaryKey, func() (summaryData, error) {
		var d summaryData
		src, err := v.be.Sources(ctx)
		if err != nil {
			return d, err
		}
		cards, err := v.be.Cards(ctx, apiproto.CardParams{Limit: summaryCards})
		if err != nil {
			return d, err
		}
		cost, err := v.be.Costs(ctx)
		if err != nil {
			return d, err
		}
		st, err := v.be.Status(ctx)
		if err != nil {
			return d, err
		}
		rows, noSource := summarySources(src)
		return summaryData{
			Sources: rows, OffNoSource: noSource, Cards: cards.Cards, Cost: cost, Paused: st.Paused, MCPFailures: mcpFailuresText(st.MCPFailures),
			MCPCount: st.MCPFailures.Count24h, // @modified-by T034 @spec FR-030
			Exchange: newExchangeBlock(st.Exchange),
		}, nil
	})
}

// mcpFailuresText describes the MCP failures for the overview: the count, and
// the last failure (tool, local time, error) when the count is above 0. The
// wording matches the CLI, TUI and tray. The template escapes the text.
//
// @created-by T058
// @spec FR-052
func mcpFailuresText(f apiproto.MCPFailures) string {
	text := "MCP failures (24 h): " + strconv.Itoa(f.Count24h)
	if f.Count24h > 0 && f.Last != nil {
		text += " · last: " + oneLineText(f.Last.Tool) + " at " + formatDate(f.Last.At.Time) +
			" — " + oneLineText(f.Last.Error)
	}
	return text
}

// oneLineText joins the words of s with single spaces.
//
// @created-by T058
func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }

// summaryHandler serves the summary page "/".
//
// @created-by T015
// @modified-by T019
// @spec FR-020, FR-072
func summaryHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pv := vs.summaryView(r.Context())
		rend.render(w, "summary.html", Page{
			Title: "Summary", Active: "summary", Header: headerQuickSearch, Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: pv,
		})
	}
}

// partsHandler serves GET /parts/{name}: the parts that live updates reload.
// Later tasks add the parts of the other pages.
//
// @created-by T019
// @spec FR-021
func partsHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch name := r.PathValue("name"); name {
		case "summary-sources", "summary-cards", "summary-cost":
			rend.renderPart(w, "summary.html", name, vs.summaryView(r.Context()))
		case "feed-top":
			feedTopPart(w, r, rend, vs)
		case "sources-list":
			sourcesListPart(w, r, rend, vs)
		case "queue-counts":
			queueCountsPart(w, r, rend, vs)
		case "cost":
			costPart(w, r, rend, vs)
		case "quality":
			qualityPart(w, r, rend, vs)
		case "side-status":
			rend.renderPart(w, "", name, vs.side(r.Context()))
		case "status-banner":
			rend.renderPart(w, "", name, Page{Banner: vs.summaryView(r.Context()).BannerText()})
		default:
			http.NotFound(w, r)
		}
	}
}
