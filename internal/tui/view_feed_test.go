package tui

import (
	"context"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T027
//
// Golden view test of the recent feed at 80×24 with plain styles (research R2,
// R9). The file lives in testdata/feed.golden. It is created by T028 with
// `go test ./internal/tui/ -run Golden -update`; review it by hand.

// feedDayCards builds cards on three local days of the test clock
// (2026-11-08 12:00 in Europe/Warsaw): today, yesterday and 2026-11-06 (Fri).
// The cards are newest first, as the daemon returns them.
//
// @created-by T027
func feedDayCards() []apiproto.ShortCard {
	at := func(day, hour, min int) apiproto.Time {
		return apiproto.Time{Time: time.Date(2026, 11, day, hour, min, 0, 0, time.UTC)}
	}
	return []apiproto.ShortCard{
		{ID: 6, Title: "Fix WAL busy error", Type: "decision", Project: "acme-store", Date: at(8, 10, 30)},
		{ID: 5, Title: "Plan the TUI feed", Type: "note", Project: "acme-store", Date: at(8, 8, 15)},
		{ID: 4, Title: "Review the redact package", Type: "note", Project: "acme-store", Date: at(7, 15, 0)},
		{ID: 3, Title: "Choose SQLite FTS5 ranking", Type: "decision", Project: "alpha", Date: at(7, 9, 45)},
		{ID: 2, Title: "Write the first spec", Type: "note", Project: "alpha", Date: at(6, 14, 20)},
		{ID: 1, Title: "Set up the repository", Type: "note", Project: "", Date: at(6, 8, 5)},
	}
}

// TestGoldenFeed checks the feed at 80×24 with cards on three days: the
// headings "today", "yesterday" and "2026-11-06 (Fri)" (US3 scenario 4).
//
// @created-by T027
func TestGoldenFeed(t *testing.T) {
	fb := runningBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return apiproto.CardPage{Cards: feedDayCards()}, nil
	}
	m := connectedModel(t, fb)
	m, _ = send(m, key("2"))
	if m.screen != screenFeed {
		t.Fatalf("screen = %v, want the feed", m.screen)
	}
	m = goldenWindow(m)
	if m.feed.loading {
		t.Fatal("the feed is still loading; the view would show loading text")
	}
	assertGolden(t, "feed.golden", viewText(m))
}
