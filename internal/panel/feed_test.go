package panel

import (
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the day grouping of the feed (spec US3 scenario 1; FR-040;
// data-model.md Feed; research R9).
//
// @created-by T028
// @spec FR-040

// warsaw returns the Europe/Warsaw zone (CET, UTC+1 in March), or a fixed
// zone with the same offset when the zone database is missing.
func warsaw(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return loc
}

// feedCard makes a short card with an id, a title and a UTC time.
func feedCard(id int64, title string, at time.Time) apiproto.ShortCard {
	return apiproto.ShortCard{ID: id, Title: title, Type: "note", Project: "alpha", Date: apiproto.Time{Time: at}}
}

func TestGroupByDayLocalDaysNewestFirst(t *testing.T) {
	loc := warsaw(t)
	cards := []apiproto.ShortCard{
		feedCard(5, "e", time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)),
		// 23:30 UTC is 00:30 on the next day in Warsaw: it joins 2026-03-10.
		feedCard(4, "d", time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC)),
		feedCard(3, "c", time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)),
		feedCard(2, "b", time.Date(2026, 3, 9, 8, 0, 0, 0, time.UTC)),
		feedCard(1, "a", time.Date(2026, 3, 7, 21, 0, 0, 0, time.UTC)),
	}
	got := groupByDay(cards, loc)
	want := []struct {
		day, weekday string
		ids          []int64
	}{
		{"2026-03-10", "Tuesday", []int64{5, 4}},
		{"2026-03-09", "Monday", []int64{3, 2}},
		{"2026-03-07", "Saturday", []int64{1}},
	}
	if len(got) != len(want) {
		t.Fatalf("groupByDay returned %d days, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Day != w.day || g.Weekday != w.weekday {
			t.Errorf("day %d = %s %s, want %s %s", i, g.Day, g.Weekday, w.day, w.weekday)
		}
		var ids []int64
		for _, c := range g.Cards {
			ids = append(ids, c.ID)
		}
		if len(ids) != len(w.ids) {
			t.Errorf("day %s has cards %v, want %v", w.day, ids, w.ids)
			continue
		}
		for j := range ids {
			if ids[j] != w.ids[j] {
				t.Errorf("day %s has cards %v, want %v (newest first)", w.day, ids, w.ids)
				break
			}
		}
	}
}

func TestGroupByDayUsesGivenZone(t *testing.T) {
	cards := []apiproto.ShortCard{feedCard(1, "a", time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC))}
	if got := groupByDay(cards, time.UTC); len(got) != 1 || got[0].Day != "2026-03-09" {
		t.Errorf("UTC grouping = %+v, want one day 2026-03-09", got)
	}
	if got := groupByDay(cards, warsaw(t)); len(got) != 1 || got[0].Day != "2026-03-10" {
		t.Errorf("Warsaw grouping = %+v, want one day 2026-03-10", got)
	}
}

func TestGroupByDayEmpty(t *testing.T) {
	if got := groupByDay(nil, warsaw(t)); len(got) != 0 {
		t.Errorf("groupByDay(nil) = %+v, want no days", got)
	}
}
