package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by review-phase-5
//
// Tests of the Phase 5 review fixes: a dropped event reloads the open feed
// (FR-040, research R6), esc keeps the feed selection when live cards arrive
// (US3 scenario 5), and a missing card opened from the feed returns to the
// feed (spec edge case).

// droppedEvent builds a dropped marker event.
func droppedEvent() eventMsg {
	return eventMsg{event: testEvent(10, apiproto.EventDropped, `{}`)}
}

func feedBackend() *fakeBackend {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "alpha", ""), nil
	}
	fb.OnCard = func(_ context.Context, id int64) (apiproto.FullCard, error) {
		return apiproto.FullCard{ShortCard: apiproto.ShortCard{ID: id, Title: fmt.Sprintf("full %d", id)}}, nil
	}
	return fb
}

// TestFeedDroppedEventReloadsFirstPage checks that a dropped marker reloads the
// open feed from the first page with the same project, and marks the status
// dirty (FR-040).
func TestFeedDroppedEventReloadsFirstPage(t *testing.T) {
	fb := feedBackend()
	m := openFeed(t, fb)
	m.feed.project = "alpha"

	m, _ = send(m, droppedEvent())

	calls := feedCardsCalls(fb)
	if len(calls) != 2 {
		t.Fatalf("Cards calls = %d, want 2: %+v", len(calls), calls)
	}
	if got, want := calls[1], (apiproto.CardParams{Project: "alpha", Limit: feedPageSize}); got != want {
		t.Fatalf("reload params = %+v, want %+v", got, want)
	}
	if !m.statusDirty {
		t.Fatal("a dropped event did not mark the status dirty")
	}
}

// TestFeedDroppedEventWithoutFeedMakesNoCall checks that a dropped marker makes
// no feed call when the feed was never loaded.
func TestFeedDroppedEventWithoutFeedMakesNoCall(t *testing.T) {
	fb := feedBackend()
	m := newTestModel(t, fb)
	send(m, droppedEvent())
	if n := len(fb.CallsOf("Cards")); n != 0 {
		t.Fatalf("Cards calls = %d, want 0", n)
	}
}

// TestFeedEscKeepsSelectedCardWhenLiveCardArrives checks that a card.created
// event while a feed card is open does not move the selection after esc.
func TestFeedEscKeepsSelectedCardWhenLiveCardArrives(t *testing.T) {
	fb := feedBackend()
	m := openFeed(t, fb)
	m, _ = send(m, key("down"), key("enter")) // opens card 29
	m, _ = send(m, createdEvent(77, "Live", "alpha"), createdEvent(78, "Live 2", "alpha"))
	m, _ = send(m, key("esc"))

	if m.screen != screenFeed {
		t.Fatalf("screen = %v, want the feed", m.screen)
	}
	if m.feed.selected < 0 || m.feed.selected >= len(m.feed.cards) || m.feed.cards[m.feed.selected].ID != 29 {
		t.Fatalf("selected %d of %v, want card 29", m.feed.selected, feedIDs(m))
	}
}

// TestFeedCardNotFoundReturnsToFeed checks that a not_found answer for a card
// opened from the feed returns to the feed with the same selection and shows
// "Card not found." there.
func TestFeedCardNotFoundReturnsToFeed(t *testing.T) {
	fb := feedBackend()
	fb.OnCard = func(context.Context, int64) (apiproto.FullCard, error) {
		return apiproto.FullCard{}, &apiproto.APIError{Code: apiproto.CodeNotFound, Message: "no such card"}
	}
	m := openFeed(t, fb)
	m, _ = send(m, key("down"), key("enter"))

	if m.screen != screenFeed {
		t.Fatalf("screen = %v, want the feed after not_found", m.screen)
	}
	if m.feed.selected != 1 || m.feed.cards[m.feed.selected].ID != 29 {
		t.Fatalf("selected %d, want card 29 at index 1", m.feed.selected)
	}
	v := viewText(m)
	if !strings.Contains(v, "Card not found.") || !strings.Contains(v, "card 30") {
		t.Fatalf("view lacks the message or the feed:\n%s", v)
	}
	fitsWindow(t, at80(m))

	m, _ = send(m, key("down"))
	if strings.Contains(viewText(m), "Card not found.") {
		t.Fatal("a key did not dismiss the message")
	}
}

// TestFeedLiveCardWithoutTimeUsesNow checks that an event without time gets the
// current time, so the card is not drawn under a year 1 heading.
func TestFeedLiveCardWithoutTimeUsesNow(t *testing.T) {
	fb := feedBackend()
	m := openFeed(t, fb)
	ev := eventMsg{event: testEvent(9, apiproto.EventCardCreated, `{"card_id":77,"title":"No time","project":"alpha","type":"note"}`)}
	m, _ = send(m, ev)
	if got := m.feed.cards[0].Date.Time; got.Year() < 2000 || got.After(m.now().Add(time.Second)) {
		t.Fatalf("live card date = %v, want about now", got)
	}
}
