package panel

import (
	"context"
	"net/http"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Cache keys of the queue and cost views.
const (
	queueKey = "queue"
	costKey  = "cost"
)

// queueData is the view model of the part "queue-counts".
//
// @created-by T033
// @spec FR-053
type queueData struct {
	Counts apiproto.QueueCounts
	Failed []apiproto.FailedSegment
}

// costData is the view model of the part "cost".
//
// @created-by T033
// @spec FR-053, FR-054
type costData struct {
	Cost apiproto.CostSummary
	// Max is the largest spend of the days. It is the max of every bar. It is
	// never 0, so a <meter> stays valid when no day has spend.
	Max float64
	// PausedUntil is set while the carder waits for the budget to reset.
	PausedUntil *time.Time
	// MaxDaySpend is the largest daily spend of the days, formatted with
	// money. It is "$0.00" when every day is zero.
	//
	// @created-by T032
	MaxDaySpend string
	// DayRows are the day rows, in the order of Cost.Days.
	//
	// @created-by T032
	DayRows []costDayRow
}

// costDayRow is the extra view data of one day row.
//
// @created-by T032
type costDayRow struct {
	// Zero is true when the day has no spend. The template adds the faint class.
	Zero bool
}

// queueView reads the segment counts and the failed segments.
//
// @created-by T033
// @spec FR-053, FR-072
func (v *views) queueView(ctx context.Context) PageView {
	return loadView(v, queueKey, func() (queueData, error) {
		q, err := v.be.Queue(ctx)
		if err != nil {
			return queueData{}, err
		}
		return queueData{Counts: q.Counts, Failed: q.Failed}, nil
	})
}

// costView reads the spend and the carder state. One failed call fails the
// whole view.
//
// @created-by T033
// @spec FR-053, FR-054, FR-072
func (v *views) costView(ctx context.Context) PageView {
	return loadView(v, costKey, func() (costData, error) {
		var d costData
		c, err := v.be.Costs(ctx)
		if err != nil {
			return d, err
		}
		st, err := v.be.Status(ctx)
		if err != nil {
			return d, err
		}
		d.Cost = c
		d.DayRows = make([]costDayRow, len(c.Days))
		d.Max = 1
		var largest float64
		for i, day := range c.Days {
			largest = max(largest, day.USD)
			d.DayRows[i].Zero = day.USD == 0
		}
		d.MaxDaySpend = formatMoney(largest)
		if largest > 0 {
			d.Max = largest
		}
		if st.Carder.State == apiproto.CarderPausedBudget && st.Carder.ResumeAt != nil {
			t := st.Carder.ResumeAt.Time
			d.PausedUntil = &t
		}
		return d, nil
	})
}

// queuePartData unpacks the view data for one part template. Each part has
// its own read time and "possibly old" state (FR-072).
//
// @created-by T033
type queuePartData struct {
	Queue  queueData
	Cost   costData
	ReadAt time.Time
	Stale  bool
}

// queuePageData is the data of the full queue page: one entry per part.
type queuePageData struct {
	Counts queuePartData
	Cost   queuePartData
}

// queueCountsOf builds the data of the part "queue-counts" from its view.
func queueCountsOf(pv PageView) queuePartData {
	d, _ := pv.Data.(queueData)
	return queuePartData{Queue: d, ReadAt: pv.ReadAt, Stale: pv.Stale}
}

// costOf builds the data of the part "cost" from its view.
func costOf(pv PageView) queuePartData {
	d, _ := pv.Data.(costData)
	return queuePartData{Cost: d, ReadAt: pv.ReadAt, Stale: pv.Stale}
}

// queuePartOf builds the data of the full page. Each part keeps the freshness
// of its own view.
//
// @created-by T033
func queuePartOf(q, c PageView) queuePageData {
	return queuePageData{Counts: queueCountsOf(q), Cost: costOf(c)}
}

// queueCountsPart renders the live part "queue-counts".
//
// @created-by T033
// @spec FR-053, FR-021
func queueCountsPart(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views) {
	rend.renderPart(w, "queue.html", "queue-counts", queueCountsOf(vs.queueView(r.Context())))
}

// costPart renders the live part "cost".
//
// @created-by T033
// @spec FR-053, FR-054, FR-021
func costPart(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views) {
	rend.renderPart(w, "queue.html", "cost", costOf(vs.costView(r.Context())))
}

// queueHandler serves the queue and cost page "GET /queue".
//
// @created-by T033
// @spec FR-053
func queueHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := vs.queueView(r.Context())
		c := vs.costView(r.Context())
		banner := q.BannerText()
		if banner == "" {
			banner = c.BannerText()
		}
		rend.render(w, "queue.html", Page{
			Title: "Queue and cost", Active: "queue", Header: headerQuickSearch, Side: vs.side(r.Context()), Banner: banner, Data: queuePartOf(q, c),
		})
	}
}

// queueRoutes registers the queue and cost page "GET /queue". The live parts
// "queue-counts" and "cost" are served by partsHandler.
//
// @created-by T031
// @modified-by T033
// @spec FR-053
func queueRoutes(mux *http.ServeMux, rend *renderer, vs *views) {
	mux.HandleFunc("GET /queue", queueHandler(rend, vs))
}
