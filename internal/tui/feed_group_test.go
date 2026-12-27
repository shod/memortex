package tui

import (
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// feedCard builds a short card with an id and a date.
//
// @created-by T025
func feedCard(id int64, at time.Time) apiproto.ShortCard {
	return apiproto.ShortCard{ID: id, Title: "card", Date: apiproto.Time{Time: at}}
}

// TestGroupByDay checks the day grouping of the feed (research R9, FR-020).
//
// @created-by T025
func TestGroupByDay(t *testing.T) {
	loc := testLocation()
	// "now" is Sunday 2026-11-08 12:00 in Warsaw.
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, loc)

	tests := []struct {
		name  string
		cards []apiproto.ShortCard
		want  []struct {
			heading string
			ids     []int64
		}
	}{
		{name: "empty list gives no groups", cards: nil},
		{
			name: "today alone",
			cards: []apiproto.ShortCard{
				feedCard(1, time.Date(2026, 11, 8, 9, 0, 0, 0, loc)),
			},
			want: []struct {
				heading string
				ids     []int64
			}{{"today", []int64{1}}},
		},
		{
			name: "today, yesterday and an older day, newest first",
			cards: []apiproto.ShortCard{
				feedCard(1, time.Date(2026, 11, 8, 9, 0, 0, 0, loc)),
				feedCard(2, time.Date(2026, 11, 7, 20, 0, 0, 0, loc)),
				feedCard(3, time.Date(2026, 11, 6, 8, 0, 0, 0, loc)),
			},
			want: []struct {
				heading string
				ids     []int64
			}{
				{"today", []int64{1}},
				{"yesterday", []int64{2}},
				{"2026-11-06 (Fri)", []int64{3}},
			},
		},
		{
			name: "unsorted input is ordered newest day and newest card first",
			cards: []apiproto.ShortCard{
				feedCard(1, time.Date(2026, 11, 6, 8, 0, 0, 0, loc)),
				feedCard(2, time.Date(2026, 11, 8, 7, 0, 0, 0, loc)),
				feedCard(3, time.Date(2026, 11, 8, 11, 0, 0, 0, loc)),
				feedCard(4, time.Date(2026, 11, 6, 18, 0, 0, 0, loc)),
			},
			want: []struct {
				heading string
				ids     []int64
			}{
				{"today", []int64{3, 2}},
				{"2026-11-06 (Fri)", []int64{4, 1}},
			},
		},
		{
			name: "a card at 23:30Z on the 7th is the 8th in Warsaw",
			cards: []apiproto.ShortCard{
				feedCard(1, time.Date(2026, 11, 7, 23, 30, 0, 0, time.UTC)),
				feedCard(2, time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)),
			},
			want: []struct {
				heading string
				ids     []int64
			}{
				{"today", []int64{1}},
				{"yesterday", []int64{2}},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := groupByDay(tc.cards, loc, now)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d groups, want %d: %+v", len(got), len(tc.want), got)
			}
			for i, w := range tc.want {
				if got[i].heading != w.heading {
					t.Errorf("group %d heading = %q, want %q", i, got[i].heading, w.heading)
				}
				if len(got[i].cards) != len(w.ids) {
					t.Fatalf("group %d has %d cards, want %d", i, len(got[i].cards), len(w.ids))
				}
				for j, id := range w.ids {
					if got[i].cards[j].ID != id {
						t.Errorf("group %d card %d id = %d, want %d", i, j, got[i].cards[j].ID, id)
					}
				}
			}
		})
	}
}

// TestGroupByDayLocalDay checks that the group day is the local midnight.
//
// @created-by T025
func TestGroupByDayLocalDay(t *testing.T) {
	loc := testLocation()
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, loc)
	cards := []apiproto.ShortCard{feedCard(1, time.Date(2026, 11, 5, 23, 30, 0, 0, time.UTC))}

	got := groupByDay(cards, loc, now)
	if len(got) != 1 {
		t.Fatalf("got %d groups, want 1", len(got))
	}
	if got[0].heading != "2026-11-06 (Fri)" {
		t.Errorf("heading = %q, want %q", got[0].heading, "2026-11-06 (Fri)")
	}
	want := time.Date(2026, 11, 6, 0, 0, 0, 0, loc)
	if !got[0].day.Equal(want) {
		t.Errorf("day = %v, want %v", got[0].day, want)
	}
}
