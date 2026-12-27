package tui

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the recent feed (spec US3 scenarios 1-5, FR-020 to FR-022,
// data-model.md "FeedState", research R7 and R9).

// feedPage builds a page of n cards with ids first, first-1, ... and times one
// minute apart, newest first. The project is set on every card.
//
// @created-by T026
func feedPage(first int64, n int, project, cursor string) apiproto.CardPage {
	cards := make([]apiproto.ShortCard, n)
	for i := range cards {
		id := first - int64(i)
		cards[i] = apiproto.ShortCard{
			ID: id, Title: fmt.Sprintf("card %d", id), Type: "note", Project: project,
			Date: apiproto.Time{Time: testNow.Add(-time.Duration(first-id) * time.Minute)},
		}
	}
	return apiproto.CardPage{Cards: cards, NextCursor: cursor}
}

// feedCardsCalls returns the Cards parameters of the recorded calls.
//
// @created-by T026
func feedCardsCalls(fb *fakeBackend) []apiproto.CardParams {
	var out []apiproto.CardParams
	for _, c := range fb.CallsOf("Cards") {
		out = append(out, c.Params.(apiproto.CardParams))
	}
	return out
}

// openFeed presses 2 and returns the model after the first page arrived.
//
// @created-by T026
func openFeed(t *testing.T, fb *fakeBackend) Model {
	t.Helper()
	m, _ := send(newTestModel(t, fb), key("2"))
	if m.screen != screenFeed {
		t.Fatalf("screen = %v, want the feed", m.screen)
	}
	return m
}

// feedIDs returns the card ids of the feed in order.
//
// @created-by T026
func feedIDs(m Model) []int64 {
	ids := make([]int64, len(m.feed.cards))
	for i, c := range m.feed.cards {
		ids[i] = c.ID
	}
	return ids
}

// sameIDs reports whether two id lists are equal.
//
// @created-by T026
func sameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// createdEvent builds a card.created event as the daemon sends it.
//
// @created-by T026
func createdEvent(id int64, title, project string) eventMsg {
	data := fmt.Sprintf(`{"time":"2026-11-08T11:30:00Z","card_id":%d,"title":%q,"project":%q,"type":"decision"}`,
		id, title, project)
	return eventMsg{event: testEvent(9, apiproto.EventCardCreated, data)}
}

// TestFeedOpenLoadsFirstPage checks that 2 opens the feed and loads the first
// page: Limit 50, no cursor, no filter (US3 scenario 1, R9).
//
// @created-by T026
func TestFeedOpenLoadsFirstPage(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "alpha", "c1"), nil
	}
	m := openFeed(t, fb)

	calls := feedCardsCalls(fb)
	if len(calls) != 1 {
		t.Fatalf("Cards calls = %d, want 1: %+v", len(calls), calls)
	}
	if got, want := calls[0], (apiproto.CardParams{Limit: feedPageSize}); got != want {
		t.Fatalf("Cards params = %+v, want %+v", got, want)
	}
	if got, want := feedIDs(m), []int64{30, 29, 28}; !sameIDs(got, want) {
		t.Fatalf("feed ids = %v, want %v", got, want)
	}
	if m.feed.nextCursor != "c1" || m.feed.selected != 0 || m.feed.loading {
		t.Fatalf("cursor %q selected %d loading %v, want c1 0 false",
			m.feed.nextCursor, m.feed.selected, m.feed.loading)
	}
	for _, id := range []int64{30, 29, 28} {
		if !m.feed.seen[id] {
			t.Fatalf("card %d is not in seen", id)
		}
	}
}

// TestFeedProjectPickerReloadsWithProject checks that p opens the project
// picker and a choice reloads the feed from the first page with the project
// set (US3 scenario 2, FR-021).
//
// @created-by T026
func TestFeedProjectPickerReloadsWithProject(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(_ context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
		if p.Project == "beta" {
			return feedPage(20, 2, "beta", ""), nil
		}
		return feedPage(30, 3, "alpha", "c1"), nil
	}
	m := openFeed(t, fb)
	m.projects = []string{"alpha", "beta"}

	m, _ = send(m, key("p"))
	if m.feed.picker == nil || m.feed.picker.kind != pickProject {
		t.Fatalf("picker = %+v, want a project picker", m.feed.picker)
	}
	// Options: "all projects", alpha, beta.
	m, _ = send(m, key("down"), key("down"), key("enter"))

	if m.feed.picker != nil {
		t.Fatal("the picker is still open after a choice")
	}
	if m.feed.project != "beta" {
		t.Fatalf("feed project = %q, want beta", m.feed.project)
	}
	calls := feedCardsCalls(fb)
	if len(calls) != 2 {
		t.Fatalf("Cards calls = %d, want 2: %+v", len(calls), calls)
	}
	if got, want := calls[1], (apiproto.CardParams{Project: "beta", Limit: feedPageSize}); got != want {
		t.Fatalf("reload params = %+v, want %+v", got, want)
	}
	if got, want := feedIDs(m), []int64{20, 19}; !sameIDs(got, want) {
		t.Fatalf("feed ids = %v, want %v (the old cards are replaced)", got, want)
	}
	if m.feed.selected != 0 || m.feed.nextCursor != "" {
		t.Fatalf("selected %d cursor %q, want 0 and empty", m.feed.selected, m.feed.nextCursor)
	}

	// esc closes an open picker and changes nothing.
	m, _ = send(m, key("p"), key("esc"))
	if m.feed.picker != nil || m.feed.project != "beta" || len(feedCardsCalls(fb)) != 2 {
		t.Fatalf("esc: picker %v project %q calls %d", m.feed.picker, m.feed.project, len(feedCardsCalls(fb)))
	}
}

// TestFeedLoadsNextPageAtLastCard checks that moving the selection to the last
// card loads the page with the cursor and appends it (US3 scenario 3).
//
// @created-by T026
func TestFeedLoadsNextPageAtLastCard(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(_ context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
		if p.Cursor == "c1" {
			return feedPage(27, 2, "alpha", ""), nil
		}
		return feedPage(30, 3, "alpha", "c1"), nil
	}
	m := openFeed(t, fb)

	m, _ = send(m, key("down"))
	if n := len(feedCardsCalls(fb)); n != 1 || m.feed.selected != 1 {
		t.Fatalf("before the last card: calls %d selected %d, want 1 and 1", n, m.feed.selected)
	}
	m, _ = send(m, key("j"))
	calls := feedCardsCalls(fb)
	if len(calls) != 2 {
		t.Fatalf("Cards calls = %d, want 2: %+v", len(calls), calls)
	}
	if got, want := calls[1], (apiproto.CardParams{Limit: feedPageSize, Cursor: "c1"}); got != want {
		t.Fatalf("next page params = %+v, want %+v", got, want)
	}
	if got, want := feedIDs(m), []int64{30, 29, 28, 27, 26}; !sameIDs(got, want) {
		t.Fatalf("feed ids = %v, want %v", got, want)
	}
	if m.feed.selected != 2 || m.feed.nextCursor != "" {
		t.Fatalf("selected %d cursor %q, want 2 and empty", m.feed.selected, m.feed.nextCursor)
	}
}

// TestFeedEmptyCursorMakesNoCall checks that the last card with an empty
// NextCursor does not call the API (R9).
//
// @created-by T026
func TestFeedEmptyCursorMakesNoCall(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "alpha", ""), nil
	}
	m := openFeed(t, fb)

	m, _ = send(m, key("down"), key("down"), key("down"), key("down"))
	if n := len(feedCardsCalls(fb)); n != 1 {
		t.Fatalf("Cards calls = %d, want 1 (no cursor, no call)", n)
	}
	if m.feed.selected != 2 {
		t.Fatalf("selected = %d, want 2 (the last card)", m.feed.selected)
	}
}

// TestFeedDropsOldAnswer checks that an answer of an older feed load changes
// nothing (R7).
//
// @created-by T026
func TestFeedDropsOldAnswer(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(_ context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
		if p.Project == "beta" {
			return feedPage(20, 2, "beta", ""), nil
		}
		return feedPage(30, 3, "alpha", "c1"), nil
	}
	m := openFeed(t, fb)
	m.projects = []string{"alpha", "beta"}
	m, _ = send(m, key("p"), key("down"), key("down"), key("enter"))
	latest := m.feed.seq
	if latest < 2 {
		t.Fatalf("feed seq = %d, want at least 2 after two loads", latest)
	}

	old := feedMsg{seq: latest - 1, page: feedPage(99, 4, "alpha", "stale")}
	m, _ = send(m, old)
	if got, want := feedIDs(m), []int64{20, 19}; !sameIDs(got, want) {
		t.Fatalf("an old answer changed the feed: %v, want %v", got, want)
	}
	if m.feed.nextCursor != "" || m.feed.seq != latest {
		t.Fatalf("cursor %q seq %d, want empty and %d", m.feed.nextCursor, m.feed.seq, latest)
	}

	// An old failed answer is dropped too: it does not touch the connection.
	phase := m.conn.phase
	m, _ = send(m, feedMsg{seq: latest - 1, err: apiclient.ErrNotRunning})
	if m.conn.phase != phase {
		t.Fatalf("an old failed answer changed the connection phase to %v", m.conn.phase)
	}
}

// TestFeedCardCreatedAddsAtTop checks that a card.created event adds a short
// card from the event fields at the top, within the same Update (FR-022). It
// runs with no filter and with a filter that matches the event.
//
// @created-by T026
func TestFeedCardCreatedAddsAtTop(t *testing.T) {
	for _, filter := range []string{"", "alpha"} {
		t.Run("filter="+filter, func(t *testing.T) {
			fb := newFakeBackend()
			fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
				return feedPage(30, 3, "alpha", ""), nil
			}
			m := openFeed(t, fb)
			m.feed.project = filter

			next, _ := m.Update(createdEvent(77, "Fix WAL busy error", "alpha"))
			m = next.(Model)

			if len(m.feed.cards) != 4 {
				t.Fatalf("feed has %d cards, want 4", len(m.feed.cards))
			}
			top := m.feed.cards[0]
			wantDate := time.Date(2026, 11, 8, 11, 30, 0, 0, time.UTC)
			if top.ID != 77 || top.Title != "Fix WAL busy error" || top.Type != "decision" ||
				top.Project != "alpha" || !top.Date.Equal(wantDate) {
				t.Fatalf("top card = %+v, want id 77, the event title, type, project and time %s", top, wantDate)
			}
			if !m.feed.seen[77] {
				t.Fatal("card 77 is not in seen")
			}
		})
	}
}

// TestFeedCardCreatedOtherProjectIsNotAdded checks that an event for another
// project does not change a filtered feed (FR-022).
//
// @created-by T026
func TestFeedCardCreatedOtherProjectIsNotAdded(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "alpha", ""), nil
	}
	m := openFeed(t, fb)
	m.feed.project = "alpha"

	next, _ := m.Update(createdEvent(77, "Other", "beta"))
	m = next.(Model)

	if got, want := feedIDs(m), []int64{30, 29, 28}; !sameIDs(got, want) {
		t.Fatalf("feed ids = %v, want %v", got, want)
	}
	if m.feed.seen[77] {
		t.Fatal("a card of another project is in seen")
	}
}

// TestFeedCardIsNotAddedTwice checks that a card id in seen is not added again:
// not by a second event, and not by a later page that contains it
// (data-model.md, "seen").
//
// @created-by T026
func TestFeedCardIsNotAddedTwice(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(_ context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
		if p.Cursor == "c1" {
			// The page holds card 77, which an event already added, and older cards.
			page := feedPage(27, 2, "alpha", "")
			dup := apiproto.ShortCard{ID: 77, Title: "Fix WAL busy error", Project: "alpha"}
			page.Cards = append([]apiproto.ShortCard{dup}, page.Cards...)
			return page, nil
		}
		return feedPage(30, 3, "alpha", "c1"), nil
	}
	m := openFeed(t, fb)

	// A card that is already on the page: the event adds nothing.
	next, _ := m.Update(createdEvent(29, "again", "alpha"))
	m = next.(Model)
	if got, want := feedIDs(m), []int64{30, 29, 28}; !sameIDs(got, want) {
		t.Fatalf("event for a seen card changed the feed: %v, want %v", got, want)
	}

	// A new card, delivered twice: it shows once.
	next, _ = m.Update(createdEvent(77, "Fix WAL busy error", "alpha"))
	m = next.(Model)
	next, _ = m.Update(createdEvent(77, "Fix WAL busy error", "alpha"))
	m = next.(Model)
	if got, want := feedIDs(m), []int64{77, 30, 29, 28}; !sameIDs(got, want) {
		t.Fatalf("feed ids = %v, want %v", got, want)
	}

	// The next page contains card 77 again: it is skipped, the rest is appended.
	m, _ = send(m, key("down"), key("down"), key("down"))
	if got, want := feedIDs(m), []int64{77, 30, 29, 28, 27, 26}; !sameIDs(got, want) {
		t.Fatalf("after the next page: %v, want %v", got, want)
	}
}

// TestFeedEnterOpensCardAndEscReturns checks that enter opens the full card as
// in US1 and esc returns to the feed with the same selection (US3 scenario 5).
//
// @created-by T026
func TestFeedEnterOpensCardAndEscReturns(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "alpha", ""), nil
	}
	fb.OnCard = func(_ context.Context, id int64) (apiproto.FullCard, error) {
		return apiproto.FullCard{ShortCard: apiproto.ShortCard{ID: id, Title: fmt.Sprintf("full %d", id)}}, nil
	}
	m := openFeed(t, fb)
	m, _ = send(m, key("down"), key("enter"))

	cards := fb.CallsOf("Card")
	if len(cards) != 1 || cards[0].Params != int64(29) {
		t.Fatalf("Card calls = %+v, want one call for id 29", cards)
	}
	if m.screen != screenCard || m.card.card == nil || m.card.card.ID != 29 {
		t.Fatalf("screen %v card %+v, want the card 29 on the card screen", m.screen, m.card.card)
	}

	m, _ = send(m, key("esc"))
	if m.screen != screenFeed {
		t.Fatalf("screen after esc = %v, want the feed", m.screen)
	}
	if m.feed.selected != 1 {
		t.Fatalf("feed selection after esc = %d, want 1", m.feed.selected)
	}
	if got, want := feedIDs(m), []int64{30, 29, 28}; !sameIDs(got, want) {
		t.Fatalf("feed ids after esc = %v, want %v", got, want)
	}
}

// TestFeedPickerKeepsSelectedProjectMissingFromList checks that the project
// that is selected in the feed stays in the feed picker when the refreshed
// list does not hold it (US3 scenario 1, FR-006).
//
// @created-by T018
// @spec FR-006
func TestFeedPickerKeepsSelectedProjectMissingFromList(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(_ context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "ghost", ""), nil
	}
	m := openFeed(t, fb)
	m.feed.project = "ghost"
	m, _ = send(m, projectsMsg{list: apiproto.ProjectList{Projects: []string{"p02", "p01"}}})

	m, _ = send(m, key("p"))
	if m.feed.picker == nil || m.feed.picker.kind != pickProject {
		t.Fatalf("picker = %+v, want a project picker", m.feed.picker)
	}
	want := []string{"all projects", "ghost", "p01", "p02"}
	got := m.feed.picker.options
	if len(got) != len(want) {
		t.Fatalf("picker options = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("picker options = %v, want %v", got, want)
		}
	}
}
