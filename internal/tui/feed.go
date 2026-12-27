package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	keybind "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// Recent feed (spec US3, FR-020 to FR-022, research R7 and R9).

// dayGroup is the cards of one local calendar day under one heading (research R9).
//
// @created-by T025
type dayGroup struct {
	heading string
	day     time.Time
	cards   []apiproto.ShortCard
}

// groupByDay groups cards by the local calendar day of their date in loc.
// Days and the cards inside a day are newest first. The heading is "today",
// "yesterday" or "2026-11-06 (Fri)".
//
// @created-by T025
// @modified-by T028
// @spec FR-020
func groupByDay(cards []apiproto.ShortCard, loc *time.Location, now time.Time) []dayGroup {
	if len(cards) == 0 {
		return nil
	}
	sorted := append([]apiproto.ShortCard(nil), cards...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Date.After(sorted[j].Date.Time) })

	y, mo, d := now.In(loc).Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, loc)
	yesterday := today.AddDate(0, 0, -1)

	var groups []dayGroup
	for _, c := range sorted {
		cy, cm, cd := c.Date.In(loc).Date()
		day := time.Date(cy, cm, cd, 0, 0, 0, 0, loc)
		if n := len(groups); n == 0 || !groups[n-1].day.Equal(day) {
			heading := day.Format("2006-01-02 (Mon)")
			switch {
			case day.Equal(today):
				heading = "today"
			case day.Equal(yesterday):
				heading = "yesterday"
			}
			groups = append(groups, dayGroup{heading: heading, day: day})
		}
		g := &groups[len(groups)-1]
		g.cards = append(g.cards, c)
	}
	return groups
}

// feedPageSize is the page size of the recent feed (research R9).
//
// @created-by T026
const feedPageSize = 50

// feedState is the recent feed screen state (data-model.md, "FeedState").
//
// @created-by T026
// @modified-by T028
type feedState struct {
	cards      []apiproto.ShortCard // newest first; grouped by local day only in the view (R9)
	seen       map[int64]bool       // card ids in cards, so an event and a page never add one card twice
	nextCursor string               // NextCursor of the last page; "" means no more pages
	project    string               // project filter, "" means all projects (FR-021)
	seq        int                  // number of the latest feed load (R7)
	selected   int                  // index in cards
	picker     *pickerState         // the open project picker, or nil
	loading    bool                 // true while a feed load runs

	// @created-by T028
	offset int                // first visible line of the list; follows the selection
	cancel context.CancelFunc // cancels the request of the latest feed load (R7)
}

// feedMsg is the answer of one feed load (data-model.md, "Messages"). Update
// drops it when seq is not the latest feed load (research R7). more is true for
// a next page, which is appended; any other page replaces the cards.
//
// @created-by T026
// @modified-by T028
type feedMsg struct {
	seq  int
	page apiproto.CardPage
	err  error
	more bool // @created-by T028
}

// feedCmd runs one feed load. The context belongs to the request; startFeedLoad
// cancels it when a newer load starts.
//
// @created-by T028
func feedCmd(ctx context.Context, b Backend, seq int, p apiproto.CardParams, more bool) tea.Cmd {
	return func() tea.Msg {
		page, err := b.Cards(ctx, p)
		return feedMsg{seq: seq, page: page, err: err, more: more}
	}
}

// startFeedLoad starts a feed load with a new sequence number and cancels the
// previous request. A load with a cursor is a next page.
//
// @created-by T028
func (m *Model) startFeedLoad(cursor string) tea.Cmd {
	if m.feed.cancel != nil {
		m.feed.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	m.feed.cancel = cancel
	m.feed.seq++
	m.feed.loading = true
	p := apiproto.CardParams{Project: m.feed.project, Limit: feedPageSize, Cursor: cursor}
	return feedCmd(ctx, m.backend, m.feed.seq, p, cursor != "")
}

// reloadFeed loads the first page again with the same project filter (FR-008,
// FR-021).
//
// @created-by T028
// @spec FR-008 FR-021
func (m *Model) reloadFeed() tea.Cmd { return m.startFeedLoad("") }

// openFeed shows the feed and loads its first page (US3 scenario 1).
//
// @created-by T028
func (m Model) openFeed() (Model, tea.Cmd) {
	m.screen = screenFeed
	cmd := m.startFeedLoad("")
	return m, cmd
}

// onFeedMsg applies the answer of a feed load. An answer of an older load is
// dropped without any change, an error too (research R7).
//
// @created-by T028
func (m Model) onFeedMsg(msg feedMsg) (tea.Model, tea.Cmd) {
	if msg.seq != m.feed.seq {
		return m, nil
	}
	if m.feed.cancel != nil {
		m.feed.cancel()
		m.feed.cancel = nil
	}
	m.feed.loading = false
	if msg.err != nil {
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	if !msg.more || m.feed.seen == nil {
		m.feed.cards, m.feed.seen = nil, map[int64]bool{}
		m.feed.selected, m.feed.offset = 0, 0
	}
	for _, c := range msg.page.Cards {
		if m.feed.seen[c.ID] {
			continue
		}
		m.feed.seen[c.ID] = true
		m.feed.cards = append(m.feed.cards, cleanShort(c))
	}
	m.feed.nextCursor = sanitize(msg.page.NextCursor)
	m.addProjects(m.feed.cards)
	m.feed.offset = m.feedScroll()
	return m, nil
}

// cardCreatedData is the data of a card.created event (contracts/cli.md).
//
// @created-by T028
type cardCreatedData struct {
	Time    time.Time `json:"time"`
	CardID  int64     `json:"card_id"`
	Title   string    `json:"title"`
	Project string    `json:"project"`
	Type    string    `json:"type"`
}

// onFeedCardCreated adds the card of a card.created event at the top of the
// feed, in the same Update (FR-022). The event is already sanitized. It adds
// nothing when the feed was never loaded, the project does not match the
// filter or the card is already in the feed.
//
// @created-by T028
// @spec FR-022
func (m *Model) onFeedCardCreated(ev apiproto.Event) {
	var d cardCreatedData
	if err := json.Unmarshal(ev.Data, &d); err != nil || d.CardID == 0 {
		return
	}
	if m.feed.seq == 0 || m.feed.seen[d.CardID] {
		return
	}
	if m.feed.project != "" && m.feed.project != d.Project {
		return
	}
	if d.Time.IsZero() {
		d.Time = m.now() // @modified-by review-phase-5: no zero date heading
	}
	c := apiproto.ShortCard{
		ID: d.CardID, Title: d.Title, Type: d.Type, Project: d.Project,
		Date: apiproto.Time{Time: d.Time},
	}
	if m.feed.seen == nil {
		m.feed.seen = map[int64]bool{}
	}
	m.feed.seen[c.ID] = true
	if len(m.feed.cards) > 0 {
		m.feed.selected++ // the selection stays on the same card
	}
	m.feed.cards = append([]apiproto.ShortCard{c}, m.feed.cards...)
	m.feed.offset = m.feedScroll() // @modified-by T019: the project list is updated in onEvent
}

// onFeedPickerKey handles a key while the feed project picker is open. A choice
// sets the project and loads the first page again (FR-021).
//
// @created-by T028
// @spec FR-021
func (m Model) onFeedPickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if keybind.Matches(msg, forceQuit) {
		return m.quit()
	}
	switch act, choice := m.pickerKey(m.feed.picker, msg); act {
	case pickerClose:
		m.feed.picker = nil
	case pickerChoose:
		m.feed.picker = nil
		m.feed.project = choice
		cmd := m.reloadFeed()
		return m, cmd
	}
	return m, nil
}

// onFeedKey handles the keys of the feed screen. The bool result tells whether
// the key was used.
//
// @created-by T028
func (m Model) onFeedKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	switch {
	case keybind.Matches(msg, m.keys.Project):
		m.feed.picker = m.newPicker(pickProject)
		return m, nil, true
	case keybind.Matches(msg, m.keys.Up):
		m.feed.selected = max(0, m.feed.selected-1)
		m.feed.offset = m.feedScroll()
		return m, nil, true
	case keybind.Matches(msg, m.keys.Down):
		last := len(m.feed.cards) - 1
		m.feed.selected = max(0, min(last, m.feed.selected+1))
		m.feed.offset = m.feedScroll()
		if last >= 0 && m.feed.selected == last && m.feed.nextCursor != "" && !m.feed.loading {
			cmd := m.startFeedLoad(m.feed.nextCursor)
			return m, cmd, true
		}
		return m, nil, true
	case msg.String() == "enter":
		next, cmd := m.openFeedCard()
		return next, cmd, true
	}
	return m, nil, false
}

// openFeedCard opens the selected feed card on the card screen. The feed is the
// back target (FR-015), with the selection kept.
//
// @created-by T028
func (m Model) openFeedCard() (Model, tea.Cmd) {
	if m.feed.selected < 0 || m.feed.selected >= len(m.feed.cards) {
		return m, nil
	}
	id := m.feed.cards[m.feed.selected].ID
	// The id lets esc find the card again when live cards shift the indexes.
	m.card.history = []cardBack{{screen: screenFeed, cardID: id, selection: m.feed.selected}} // @modified-by review-phase-5
	return m.loadCard(id, 0)
}

// restoreFeedSelection selects again the feed card that a back target holds.
// It finds the card by id, because live cards shift the indexes; when the id is
// gone it keeps the stored index inside the list.
//
// @created-by review-phase-5
func (m *Model) restoreFeedSelection(back cardBack) {
	sel := back.selection
	for i, c := range m.feed.cards {
		if back.cardID != 0 && c.ID == back.cardID {
			sel = i
			break
		}
	}
	m.feed.selected = max(0, min(sel, len(m.feed.cards)-1))
	m.feed.offset = m.feedScroll()
}

// feedEntry is one line of the feed list: a day heading (card is -1) or a card
// (an index in feed.cards).
//
// @created-by T028
type feedEntry struct {
	heading string
	card    int
}

// feedEntries returns the list lines in display order and the line of the
// selected card. When the selected card is the first of its day, the line is the
// heading, so the heading stays visible.
//
// @created-by T028
func (m Model) feedEntries() (entries []feedEntry, sel int) {
	index := make(map[int64]int, len(m.feed.cards))
	for i, c := range m.feed.cards {
		index[c.ID] = i
	}
	selID := int64(-1)
	if m.feed.selected >= 0 && m.feed.selected < len(m.feed.cards) {
		selID = m.feed.cards[m.feed.selected].ID
	}
	for _, g := range groupByDay(m.feed.cards, m.loc, m.now()) {
		entries = append(entries, feedEntry{heading: g.heading, card: -1})
		for i, c := range g.cards {
			if c.ID == selID {
				sel = len(entries)
				if i == 0 {
					sel--
				}
			}
			entries = append(entries, feedEntry{card: index[c.ID]})
		}
	}
	return entries, sel
}

// feedRoom returns how many lines the body has below the project line and the
// blank line of the feed screen.
//
// @created-by T028
func (m Model) feedRoom() int {
	room := m.height - 2 - 2
	if m.card.notFound {
		room-- // the "Card not found." line above the screen
	}
	return max(1, room)
}

// feedRows returns how many list lines are visible. When not every line fits,
// the last line of the room holds the position hint.
//
// @created-by T028
func (m Model) feedRows(total int) int {
	if room := m.feedRoom(); total > room {
		return max(1, room-1)
	}
	return max(1, total)
}

// feedScroll returns the first visible list line that keeps the selection visible.
//
// @created-by T028
func (m Model) feedScroll() int {
	entries, sel := m.feedEntries()
	return scrollOffset(m.feed.offset, sel, m.feedRows(len(entries)), len(entries))
}

// feedHeader draws the header line of the feed: the dim "project" label, the
// project chip and the "(stale)" mark on the left, "N cards" in dim on the right.
//
// @created-by T022
// @spec FR-021 FR-023
func (m Model) feedHeader() string {
	th := m.theme
	left := th.dim.Render("project") + " " +
		chip(sanitize(orAll(m.feed.project, allProjectsLabel))+" ▾", th) + m.staleMark()
	count := fmt.Sprintf("%d cards", len(m.feed.cards))
	if len(m.feed.cards) == 1 {
		count = "1 card"
	}
	line := rightAlign(left, count, max(0, m.width-4))
	if strings.HasSuffix(line, count) {
		line = strings.TrimSuffix(line, count) + th.dim.Render(count) + " "
	}
	return rowMark + " " + th.fg.Render(reapplyStyle(line, th.fg))
}

// dayHeading draws a day heading: the label in dim bold, a space and "╌" in the
// line color up to the right edge of the frame, with one space left free. The
// first rule cell is part of the label run.
//
// @created-by T022
// @spec FR-023
func (m Model) dayHeading(label string) string {
	th := m.theme
	w := max(0, m.width-2)
	label = sanitize(label)
	head := " " + rowGutter(false, th.glyphs) + th.dim.Inherit(th.title).Render(label) + " "
	fill := max(0, w-1-lipgloss.Width(head))
	return rowMark + m.fgRow(head) + th.line.Render(strings.Repeat("╌", fill))
}

// Column widths of the feed rows: the title takes the rest of the width, the
// project and type columns are the ones of the Search table.
//
// @created-by T022
const (
	colTime      = 5 // HH:MM
	feedColGaps  = 3 // one space between two columns
	feedColFixed = colProject + colType + colTime + feedColGaps
)

// feedRow draws one card row: gutter, title, project or a dim dash, type glyph
// and name, and the local time at the right. A selected row uses the selection
// styles for every part and a bold title. Every column is cut with fitLine.
//
// @created-by T022
// @spec FR-016 FR-023
func (m Model) feedRow(c apiproto.ShortCard, selected bool, titleW int) string {
	th := m.theme
	fg, dim, title := th.fg, th.dim, th.fg
	projectStyle := th.project
	if selected {
		fg, dim, title = th.selText, th.selDim, th.selText.Inherit(th.title)
		projectStyle = th.selDim
	}
	project := c.Project
	if project == "" {
		project, projectStyle = "—", dim
	}
	sp := fg.Render(" ")
	text := title.Render(fitLine(c.Title, titleW)) + sp +
		projectStyle.Render(fitLine(project, colProject)) + sp +
		m.typeCell(c.Type, selected) + sp +
		dim.Render(fitLine(c.Date.In(m.loc).Format("15:04"), colTime))
	return m.listRow(selected, text)
}

// feedBody returns the body text of the feed screen.
//
// @created-by T028
// @modified-by T022
// @spec FR-020 FR-021 FR-023
func (m Model) feedBody() string {
	f := m.feed
	lines := []string{}
	if m.card.notFound {
		lines = append(lines, "Card not found.") // @modified-by review-phase-5
	}
	lines = append(lines, m.feedHeader(), "")
	switch {
	case f.picker != nil:
		lines = append(lines, m.pickerLinesFor(f.picker, m.feedRoom()-1)...)
	case len(f.cards) == 0 && (f.loading || f.seq == 0):
		lines = append(lines, "Loading…")
	case len(f.cards) == 0:
		lines = append(lines, "No cards yet.")
	default:
		lines = append(lines, m.feedLines()...)
	}
	return strings.Join(lines, "\n")
}

// feedLines draws the day headings and one line per card: title, project, type
// and local time.
//
// @created-by T028
// @modified-by T007
// @modified-by T013
// @modified-by T022
// @spec FR-015 FR-023
func (m Model) feedLines() []string {
	entries, sel := m.feedEntries()
	rows := m.feedRows(len(entries))
	start := scrollOffset(m.feed.offset, sel, rows, len(entries))
	// Text width of a row, as in the Search table: the inner width minus the
	// margin and the gutter, minus two cells that stay empty at the right edge.
	cw := max(0, m.width-2-3-2)
	titleW := max(8, cw-feedColFixed)
	lines := make([]string, 0, rows+1)
	for i := start; i < len(entries) && i < start+rows; i++ {
		e := entries[i]
		if e.card < 0 {
			lines = append(lines, m.dayHeading(e.heading))
			continue
		}
		lines = append(lines, m.feedRow(m.feed.cards[e.card], e.card == m.feed.selected, titleW))
	}
	if len(entries) > rows {
		more := ""
		if m.feed.nextCursor != "" {
			more = "+"
		}
		lines = append(lines, fmt.Sprintf("  card %d of %d%s", m.feed.selected+1, len(m.feed.cards), more))
	}
	return lines
}
