package panel

import (
	"sort"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// projectsFrom returns the sorted, distinct, non-empty project slugs of the
// complete project list, of the loaded cards and of the extra slugs (for
// example the project that is selected).
//
// @created-by T026
// @modified-by T011
// @spec FR-073, FR-002, FR-003, FR-005
func projectsFrom(list []string, cards []apiproto.ShortCard, extra ...string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range list {
		add(p)
	}
	for _, c := range cards {
		add(c.Project)
	}
	for _, p := range extra {
		add(p)
	}
	sort.Strings(out)
	return out
}

// dayGroup is the cards of one local day in the feed (data-model.md, Feed).
//
// @created-by T028
// @spec FR-040
type dayGroup struct {
	// Day is the local date as YYYY-MM-DD.
	Day string
	// Weekday is the English weekday name of Day, for example "Tuesday".
	Weekday string
	// Cards are the short cards of the day, newest first.
	Cards []apiproto.ShortCard
}

// groupByDay groups cards (newest first) under local-day headings, newest day
// first, in the zone loc.
//
// @created-by T028
// @modified-by T029
// @spec FR-040
func groupByDay(cards []apiproto.ShortCard, loc *time.Location) []dayGroup {
	var out []dayGroup
	for _, c := range cards {
		t := c.Date.In(loc)
		day := t.Format("2006-01-02")
		if n := len(out); n == 0 || out[n-1].Day != day {
			out = append(out, dayGroup{Day: day, Weekday: t.Weekday().String()})
		}
		g := &out[len(out)-1]
		g.Cards = append(g.Cards, c)
	}
	return out
}
