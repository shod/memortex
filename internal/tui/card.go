package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	keybind "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/shod/memortex/pkg/apiproto"
)

// cardMsg is the answer of one Backend.Card call (data-model.md, "Messages").
// A not_found error sets cardState.notFound. Update drops an answer for a card
// that is not the latest one asked for (research R7).
//
// @created-by T016
// @modified-by T019
type cardMsg struct {
	id   int64
	card apiproto.FullCard
	err  error
}

// cardBack is one back target of the card history (FR-015): the screen to
// return to, the card on it, the selection in the result list and the scroll
// position of the card.
//
// @created-by T016
// @modified-by review-phase-3
type cardBack struct {
	screen    screen
	cardID    int64
	selection int
	scroll    int
	related   int // selected related card, restored on back
}

// cardState is the card screen state (data-model.md, "CardState").
//
// @created-by T016
// @modified-by T019
// @modified-by review-phase-3
type cardState struct {
	card     *apiproto.FullCard // nil while the card loads; text fields are sanitized
	viewport viewport.Model     // scroll position (FR-014)
	related  int                // selected related card
	history  []cardBack         // back targets, newest last (FR-015)
	notFound bool               // set on a not_found answer

	// @created-by T019
	wantID      int64              // the card asked for last; older answers are dropped
	scroll      int                // scroll position to restore when the card arrives
	wantRelated int                // related selection to restore when the card arrives
	cancel      context.CancelFunc // cancels the request of the latest card
}

// cardCmd runs one Backend.Card call. The context belongs to the request;
// loadCard cancels it when a newer card is asked for.
//
// @created-by T019
func cardCmd(ctx context.Context, b Backend, id int64) tea.Cmd {
	return func() tea.Msg {
		c, err := b.Card(ctx, id)
		return cardMsg{id: id, card: c, err: err}
	}
}

// loadCard asks for a card. The card on the screen is dropped until the answer
// comes; scroll is the position to restore then.
//
// @created-by T019
// @modified-by review-phase-3
func (m Model) loadCard(id int64, scroll int) (Model, tea.Cmd) {
	if m.card.cancel != nil {
		m.card.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	m.card.cancel = cancel
	m.card.wantID = id
	m.card.scroll = scroll
	m.card.card = nil
	m.card.related, m.card.wantRelated = 0, 0
	m.card.notFound = false
	m.screen = screenCard
	return m, cardCmd(ctx, m.backend, id)
}

// reloadCard asks again for the open card by its id (FR-008). The scroll
// position and the related selection come back with the answer. It does
// nothing when no card was asked for.
//
// @created-by T024
// @spec FR-008
func (m *Model) reloadCard() tea.Cmd {
	id := m.card.wantID
	if id == 0 {
		return nil
	}
	scroll, related := 0, 0
	if m.card.card != nil {
		scroll, related = m.card.viewport.YOffset(), m.card.related
	}
	next, cmd := m.loadCard(id, scroll)
	next.card.wantRelated = related
	*m = next
	return cmd
}

// openSelectedHit opens the selected hit on the card screen. A card opened
// from the list starts a new history (FR-015).
//
// @created-by T018
// @modified-by T019
func (m Model) openSelectedHit() (Model, tea.Cmd) {
	if m.search.selected < 0 || m.search.selected >= len(m.search.hits) {
		return m, nil
	}
	m.card.history = nil
	return m.loadCard(m.search.hits[m.search.selected].ID, 0)
}

// openRelated opens the selected related card and pushes the current card on
// the history (FR-015).
//
// @created-by T019
// @modified-by review-phase-3
func (m Model) openRelated() (Model, tea.Cmd) {
	c := m.card.card
	if c == nil || m.card.related < 0 || m.card.related >= cardLinkCount(c) {
		return m, nil
	}
	back := cardBack{screen: screenCard, cardID: c.ID, selection: m.search.selected, scroll: m.card.viewport.YOffset(), related: m.card.related}
	m.card.history = append(append([]cardBack(nil), m.card.history...), back)
	return m.loadCard(cardLinkID(c, m.card.related), 0)
}

// markedIDs returns the ids of the cards that c is marked against: the newer
// cards first, then the conflicting ones. An id is listed once, and an id that
// is also in Related is left out, so the list has no duplicates.
//
// @created-by T029
// @spec FR-012
func markedIDs(c *apiproto.FullCard) []int64 {
	seen := make(map[int64]bool, len(c.Related))
	for _, r := range c.Related {
		seen[r.ID] = true
	}
	var ids []int64
	for _, id := range append(append([]int64(nil), c.SupersededBy...), c.ConflictsWith...) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// cardLinkCount is the number of cards that the related selection moves
// through: the related cards, then the marked cards.
//
// @created-by T029
func cardLinkCount(c *apiproto.FullCard) int { return len(c.Related) + len(markedIDs(c)) }

// cardLinkID returns the id of the i-th card of the selection list. i must be
// in 0..cardLinkCount-1.
//
// @created-by T029
func cardLinkID(c *apiproto.FullCard, i int) int64 {
	if i < len(c.Related) {
		return c.Related[i].ID
	}
	return markedIDs(c)[i-len(c.Related)]
}

// markIDsText joins ids as "#1, #2".
//
// @created-by T029
func markIDsText(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("#%d", id)
	}
	return strings.Join(parts, ", ")
}

// cardBackKey goes back to the previous card, or to the result list when the
// history is empty (FR-015). The selection of the list is kept.
//
// @created-by T019
// @modified-by review-phase-3
// @modified-by T028
func (m Model) cardBackKey() (Model, tea.Cmd) {
	n := len(m.card.history)
	if n == 0 {
		m.screen = screenSearch
		return m, nil
	}
	back := m.card.history[n-1]
	m.card.history = m.card.history[:n-1]
	if back.screen == screenFeed {
		m.restoreFeedSelection(back) // @modified-by review-phase-5
	} else {
		m.search.selected = back.selection
	}
	if back.screen != screenCard {
		m.screen = back.screen
		return m, nil
	}
	next, cmd := m.loadCard(back.cardID, back.scroll)
	next.card.wantRelated = back.related
	return next, cmd
}

// onCardMsg applies the answer of a card call. An answer for another card than
// the latest one asked for is dropped (research R7).
//
// @created-by T019
// @modified-by review-phase-3
// @modified-by T023
// @modified-by review-phase-5
func (m Model) onCardMsg(msg cardMsg) (tea.Model, tea.Cmd) {
	if m.card.wantID != 0 && msg.id != m.card.wantID {
		return m, nil
	}
	m.card.wantID = msg.id
	if m.card.cancel != nil {
		m.card.cancel()
		m.card.cancel = nil
	}
	if msg.err != nil {
		var apiErr *apiproto.APIError
		if errors.As(msg.err, &apiErr) && apiErr.Code == apiproto.CodeNotFound {
			// Return to the screen the card was opened from (spec edge case).
			m.screen = screenSearch
			if len(m.card.history) > 0 && m.card.history[0].screen == screenFeed {
				m.screen = screenFeed
				m.restoreFeedSelection(m.card.history[0])
			}
			m.card.notFound, m.card.card, m.card.history = true, nil, nil
			return m, nil
		}
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	c := cleanCard(msg.card)
	m.card.card, m.card.notFound = &c, false
	if w := m.card.wantRelated; w > 0 {
		m.card.related = w
	}
	m.card.wantRelated = 0
	if m.card.related >= cardLinkCount(&c) {
		m.card.related = 0
	}
	m.layoutCard()
	m.card.viewport.SetYOffset(m.card.scroll)
	m.card.scroll = 0
	return m, nil
}

// cleanCard returns a copy of c with every text field sanitized (research R10).
//
// @created-by T019
func cleanCard(c apiproto.FullCard) apiproto.FullCard {
	c.ShortCard = cleanShort(c.ShortCard)
	c.Atoms = append([]apiproto.Atom(nil), c.Atoms...)
	for i, a := range c.Atoms {
		c.Atoms[i] = apiproto.Atom{Type: sanitize(a.Type), Text: sanitize(a.Text)}
	}
	c.Keywords = append([]string(nil), c.Keywords...)
	for i, k := range c.Keywords {
		c.Keywords[i] = sanitize(k)
	}
	c.Entities = append([]apiproto.EntityRef(nil), c.Entities...)
	for i, e := range c.Entities {
		c.Entities[i] = apiproto.EntityRef{Kind: sanitize(e.Kind), Name: sanitize(e.Name)}
	}
	c.Related = append([]apiproto.ShortCard(nil), c.Related...)
	for i, r := range c.Related {
		c.Related[i] = cleanShort(r)
	}
	c.Origin.ID, c.Origin.Name = sanitize(c.Origin.ID), sanitize(c.Origin.Name)
	s := c.Source
	c.Source = apiproto.CardSource{
		Name: sanitize(s.Name), RecordKind: sanitize(s.RecordKind), ExternalID: sanitize(s.ExternalID),
		RecordTitle: sanitize(s.RecordTitle), PathOrURL: sanitize(s.PathOrURL),
	}
	return c
}

// cleanShort sanitizes the text fields of a short card.
//
// @created-by T019
func cleanShort(s apiproto.ShortCard) apiproto.ShortCard {
	s.Title, s.Summary = sanitize(s.Title), sanitize(s.Summary)
	s.Type, s.Project = sanitize(s.Type), sanitize(s.Project)
	return s
}

// cardWidth is the width of the card text: the window minus the frame and the
// one-cell margins of the body.
//
// @created-by T019
func (m Model) cardWidth() int { return max(1, m.width-4) }

// Layout of the card text (contracts/ui-visual.md, Card): the label column is
// 13 cells wide after a two-cell indent, so the values start at column 15.
//
// @created-by T023
const (
	cardLabelW  = 13
	cardIndent  = 2
	cardValueAt = cardIndent + cardLabelW
)

// layoutCard sizes the viewport and fills it with the card rows, keeping the
// scroll position. It does nothing while no card is loaded. Every row is
// already cut to the inner width, so nothing is wrapped here.
//
// @created-by T019
// @modified-by T023
// @spec FR-024
func (m *Model) layoutCard() {
	if m.card.card == nil {
		return
	}
	off := m.card.viewport.YOffset()
	m.card.viewport.SetWidth(max(1, m.width-2))   // the full inner width: list rows run to both edges
	m.card.viewport.SetHeight(max(1, m.height-2)) // the whole body height
	m.card.viewport.SetContent(m.cardText())
	m.card.viewport.SetYOffset(off)
}

// cardRow returns one card row: the marker, one margin space and content, cut
// or padded to the inner width, in the fg color.
//
// @created-by T023
func (m Model) cardRow(content string) string {
	// Cut to the layout width first, so a cut row keeps one space before the
	// right frame edge.
	return rowMark + m.fgRow(fitLine(" "+truncate(content, m.cardWidth()), max(0, m.width-2)))
}

// wrapPlain wraps plain text to w cells and returns its lines (at least one).
//
// @created-by T023
func wrapPlain(s string, w int) []string {
	if w < 1 {
		w = 1
	}
	return strings.Split(ansi.Wrap(s, w, ""), "\n")
}

// flowItems packs styled items, joined by sep, into lines of at most w cells.
// An item wider than w stays alone on its line.
//
// @created-by T023
func flowItems(items []string, sep string, w int) []string {
	var lines []string
	cur, curW := "", 0
	for _, it := range items {
		iw := lipgloss.Width(it)
		if cur != "" && curW+lipgloss.Width(sep)+iw > w {
			lines = append(lines, cur)
			cur, curW = "", 0
		}
		if cur != "" {
			cur += sep
			curW += lipgloss.Width(sep)
		}
		cur += it
		curW += iw
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// labelRows returns the rows of one labeled value: the dim label in the label
// column on the first row, the value lines after it, continuation rows
// indented to the value column.
//
// @created-by T023
// @spec FR-024 FR-025
func (m Model) labelRows(label string, values []string) []string {
	if len(values) == 0 {
		values = []string{""}
	}
	pad := strings.Repeat(" ", cardIndent)
	rows := make([]string, len(values))
	for i, v := range values {
		lead := strings.Repeat(" ", cardValueAt)
		if i == 0 {
			lead = pad + m.theme.dim.Render(fitLine(label, cardLabelW))
		}
		rows[i] = m.cardRow(lead + v)
	}
	return rows
}

// styleLines renders every line with st.
//
// @created-by T023
func styleLines(lines []string, st lipgloss.Style) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = st.Render(l)
	}
	return out
}

// cardText returns the card rows: title, meta line, contradiction marks, and
// the sections Summary, Atoms, Related and Source (research R5: every line of
// the old layout is kept, re-labeled and moved into a section).
//
// @created-by T019
// @modified-by T029
// @modified-by T007
// @modified-by T023
// @modified-by T050
// @spec FR-024 FR-025
func (m Model) cardText() string {
	c, th := m.card.card, m.theme
	cw := m.cardWidth()
	blank := rowMark
	var lines []string

	// Title (bold) with the pinned mark right-aligned on its first row.
	pinned := ""
	if c.Pinned {
		pinned = th.warn.Render(th.glyphs.decision + " pinned")
	}
	tw := cw
	if pinned != "" {
		tw = max(1, cw-lipgloss.Width(pinned)-1)
	}
	bold := th.fg.Inherit(th.title)
	for i, l := range wrapPlain(c.Title, tw) {
		row := bold.Render(l)
		if i == 0 && pinned != "" {
			row = rightAlign(row, pinned, cw)
		}
		lines = append(lines, m.cardRow(row))
	}

	// Meta line: type glyph and name, project, date, importance meter.
	day := c.Date.In(m.loc).Format("2006-01-02")
	glyph, glyphStyle := th.typeGlyph(c.Type)
	typ := th.fg.Render(c.Type)
	if glyph != "" {
		typ = glyphStyle.Render(glyph) + glyphStyle.Render(" "+c.Type)
	}
	project := th.project.Render(c.Project)
	if c.Project == "" {
		project = th.dim.Render("—")
	}
	on := min(max(c.Importance, 0), meterCells)
	imp := th.dim.Render("importance ") + th.accent.Render(strings.Repeat(th.glyphs.boxOn, on)) +
		th.line.Render(strings.Repeat(th.glyphs.boxOff, meterCells-on))
	dot := th.dim.Render(" · ")
	meta := typ + dot + project + dot + th.dim.Render(day) + dot + imp + th.dim.Render(m.staleMark())
	lines = append(lines, m.cardRow(meta))
	if len(c.SupersededBy) > 0 {
		lines = append(lines, m.cardRow(th.warn.Render("Superseded by "+markIDsText(c.SupersededBy))))
	}
	if len(c.ConflictsWith) > 0 {
		lines = append(lines, m.cardRow(th.warn.Render("Conflicts with "+markIDsText(c.ConflictsWith))))
	}

	if f := c.Feedback; f != nil && f.MarkedWrong { // @created-by T050 @spec FR-008
		lines = append(lines, m.cardRow(th.warn.Render(fmt.Sprintf("Marked wrong by feedback (useful %d, wrong %d).", f.Useful, f.Wrong))))
	}

	section := func(title string) {
		lines = append(lines, blank, m.cardRow(sectionTitle(title, cw, th)))
	}

	section("Summary")
	for _, l := range wrapPlain(c.Summary, cw) {
		lines = append(lines, m.cardRow(l))
	}

	if len(c.Atoms)+len(c.Keywords)+len(c.Entities) > 0 {
		section("Atoms")
		vw := max(1, cw-cardValueAt)
		for _, a := range c.Atoms {
			st := th.fg
			if a.Type == "command" {
				st = th.path
			}
			lines = append(lines, m.labelRows(a.Type, styleLines(wrapPlain(a.Text, vw), st))...)
		}
		if len(c.Keywords) > 0 {
			chips := make([]string, len(c.Keywords))
			for i, k := range c.Keywords {
				chips[i] = chip(k, th)
			}
			lines = append(lines, m.labelRows("keywords", flowItems(chips, " ", vw))...)
		}
		if len(c.Entities) > 0 {
			items := make([]string, len(c.Entities))
			for i, e := range c.Entities {
				items[i] = th.fg.Render(e.Name) + " " + th.dim.Render(e.Kind)
			}
			lines = append(lines, m.labelRows("entities", flowItems(items, th.dim.Render("  ·  "), vw))...)
		}
	}

	if cardLinkCount(c) > 0 {
		section("Related tab")
		for i, r := range c.Related {
			lines = append(lines, m.relatedRow(r, i == m.card.related))
		}
		for i, id := range markedIDs(c) {
			sel := len(c.Related)+i == m.card.related
			text := fmt.Sprintf("Card #%d", id)
			if sel {
				text = th.selText.Inherit(th.title).Render(text) // FR-015: bold when selected
			}
			lines = append(lines, m.listRow(sel, text))
		}
	}

	section("Source")
	s := c.Source
	vw := max(1, cw-cardValueAt)
	from := s.Name + " · " + s.RecordKind
	if s.RecordTitle != "" {
		from += " · " + s.RecordTitle
	}
	lines = append(lines, m.labelRows("from", wrapPlain(from, vw))...)
	lines = append(lines, m.labelRows("file", styleLines(wrapPlain(s.PathOrURL, vw), th.path))...)
	lines = append(lines, m.labelRows("id", wrapPlain(s.ExternalID, vw))...)
	if name := originName(c.Origin); name != "" {
		lines = append(lines, m.labelRows("origin", wrapPlain(name, vw))...)
	}
	return strings.Join(lines, "\n")
}

// relatedRow draws one related card as a list row: title, type, project and
// date in fixed columns. A selected row uses the selection styles.
//
// @created-by T023
// @spec FR-024
func (m Model) relatedRow(r apiproto.ShortCard, selected bool) string {
	th := m.theme
	fg, dim, projectStyle := th.fg, th.dim, th.project
	title := th.fg
	if selected {
		fg, dim, projectStyle = th.selText, th.selDim, th.selDim
		title = th.selText.Inherit(th.title) // FR-015: the selected title is bold
	}
	cw := max(0, m.width-2-3-2)
	titleW := max(8, cw-(colType+colProject+colDate+3))
	sp := fg.Render(" ")
	day := r.Date.In(m.loc).Format("2006-01-02")
	text := title.Render(fitLine(r.Title, titleW)) + sp + m.typeCell(r.Type, selected) + sp +
		projectStyle.Render(fitLine(r.Project, colProject)) + sp + dim.Render(fitLine(day, colDate))
	return m.listRow(selected, text)
}

// cardBody returns the body text of the card screen: the viewport only. The
// scroll position is in the help line (FR-050).
//
// @created-by T019
// @modified-by review-phase-3
// @modified-by T024
// @modified-by T007
// @modified-by T023
func (m Model) cardBody() string {
	if m.card.card == nil {
		return "Loading card…"
	}
	// The "(stale)" mark follows the connection, which can change after the
	// layout: draw the rows again on a copy of the viewport (same scroll).
	vp := m.card.viewport
	vp.SetContent(m.cardText())
	return vp.View()
}

// onCardKey handles the keys of the card screen. The bool result tells whether
// the key was used.
//
// @created-by T019
func (m Model) onCardKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	vp := &m.card.viewport
	switch {
	case keybind.Matches(msg, m.keys.Back):
		next, cmd := m.cardBackKey()
		return next, cmd, true
	case keybind.Matches(msg, m.keys.Up):
		vp.ScrollUp(1)
	case keybind.Matches(msg, m.keys.Down):
		vp.ScrollDown(1)
	case keybind.Matches(msg, m.keys.PageUp):
		vp.PageUp()
	case keybind.Matches(msg, m.keys.PageDown):
		vp.PageDown()
	case keybind.Matches(msg, m.keys.Top):
		vp.GotoTop()
	case keybind.Matches(msg, m.keys.Bottom):
		vp.GotoBottom()
	case keybind.Matches(msg, m.keys.Tab):
		if c := m.card.card; c != nil && cardLinkCount(c) > 0 {
			m.card.related = (m.card.related + 1) % cardLinkCount(c)
			m.layoutCard()
		}
	case msg.String() == "enter":
		next, cmd := m.openRelated()
		return next, cmd, true
	default:
		return m, nil, false
	}
	return m, nil, true
}

// originName is the name to show after "Origin:" for a card of another instance.
// It is empty for an own card (FR-017). It falls back to the instance id when the
// name is unknown.
//
// @created-by T044
// @spec FR-017
func originName(o apiproto.CardOrigin) string {
	if o.Own || o.ID == "" {
		return ""
	}
	if o.Name != "" {
		return o.Name
	}
	return o.ID
}
