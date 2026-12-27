package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	keybind "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// Search limits and filter names (FR-010, FR-012, research R8).
//
// @created-by T018
const (
	defaultLimit     = 8
	maxLimit         = 50 // the API maximum
	allProjectsLabel = "all projects"
	allTypesLabel    = "all types"
)

// cardTypes is the fixed type list of the type picker (research R8).
//
// @created-by T018
var cardTypes = []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run"}

// searchMsg is the answer of one search command (data-model.md, "Messages").
// Update drops it when seq is not the latest search (research R7).
//
// @created-by T015
// @modified-by T018
type searchMsg struct {
	seq    int
	answer apiproto.SearchAnswer
	err    error
}

// pickerKind says which filter a picker sets.
//
// @created-by T018
type pickerKind int

// The picker kinds.
//
// @created-by T018
const (
	pickProject pickerKind = iota
	pickType
)

// pickerState is an open filter picker: the options and the cursor in them
// (research R8). The first option is always the "all ..." entry.
//
// @created-by T015
// @modified-by T018
// @modified-by review-phase-3
type pickerState struct {
	kind    pickerKind
	options []string
	cursor  int
	offset  int // first visible option; follows the cursor
}

// searchCmd runs one search. The context belongs to the request; Update
// cancels it when a newer search starts (research R7).
//
// @created-by T018
func searchCmd(ctx context.Context, b Backend, seq int, p apiproto.SearchParams) tea.Cmd {
	return func() tea.Msg {
		ans, err := b.Search(ctx, p)
		return searchMsg{seq: seq, answer: ans, err: err}
	}
}

// runSearch starts a search with the current query, filters and limit. It
// cancels the previous request and takes the next sequence number.
//
// @created-by T018
func (m Model) runSearch() (Model, tea.Cmd) {
	q := strings.TrimSpace(m.search.input.Value())
	if q == "" {
		return m, nil
	}
	if m.search.cancel != nil {
		m.search.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	m.search.cancel = cancel
	m.search.seq++
	m.search.searching = true
	p := apiproto.SearchParams{Query: q, Project: m.search.project, Type: m.search.typ, Limit: m.search.limit}
	m.search.last = p
	return m, searchCmd(ctx, m.backend, m.search.seq, p)
}

// reloadSearch runs the latest search again with the same query, filters and
// limit (FR-008). It does nothing when no search ran yet.
//
// @created-by T024
// @spec FR-008
func (m *Model) reloadSearch() tea.Cmd {
	p := m.search.last
	if p.Query == "" {
		return nil
	}
	if m.search.cancel != nil {
		m.search.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	m.search.cancel = cancel
	m.search.seq++
	m.search.searching = true
	return searchCmd(ctx, m.backend, m.search.seq, p)
}

// onSearchMsg applies the answer of a search. An answer of an older search is
// dropped without any change (research R7).
//
// @created-by T018
// @modified-by review-phase-3
// @modified-by T023
func (m Model) onSearchMsg(msg searchMsg) (tea.Model, tea.Cmd) {
	if msg.seq != m.search.seq {
		return m, nil
	}
	if m.search.cancel != nil {
		m.search.cancel()
		m.search.cancel = nil
	}
	m.search.searching = false
	m.search.selected, m.search.offset = 0, 0
	if msg.err != nil {
		var apiErr *apiproto.APIError
		if errors.As(msg.err, &apiErr) && apiErr.Code == apiproto.CodeBadRequest {
			// A query the API cannot parse is an empty result, not an error (FR-013).
			m.search.hits, m.search.searched = nil, true
			return m, nil
		}
		cmd := m.onConnLost(msg.err)
		return m, cmd
	}
	hits := msg.answer.Hits
	if m.search.limit > 0 && len(hits) > m.search.limit {
		hits = hits[:m.search.limit]
	}
	clean := make([]apiproto.SearchHit, len(hits))
	for i, h := range hits {
		h.Title, h.Project, h.Type = sanitize(h.Title), sanitize(h.Project), sanitize(h.Type)
		clean[i] = h
	}
	m.search.hits, m.search.searched = clean, true
	m.addProjects(shortCards(clean))
	return m, nil
}

// shortCards returns the short cards of hits, to feed the project list.
//
// @created-by T018
func shortCards(hits []apiproto.SearchHit) []apiproto.ShortCard {
	out := make([]apiproto.ShortCard, len(hits))
	for i, h := range hits {
		out[i] = h.ShortCard
	}
	return out
}

// newPicker builds the project or type picker (research R8).
//
// The project picker also lists the selected project of the current screen when
// the list lacks it. The list of the model is not changed.
//
// @created-by T028
// @modified-by T019
// @spec FR-006 FR-007
func (m Model) newPicker(kind pickerKind) *pickerState {
	var opts []string
	if kind == pickProject {
		list := append([]string(nil), m.projects...)
		sel := m.search.project
		if m.screen == screenFeed {
			sel = m.feed.project
		}
		if sel != "" && !slices.Contains(list, sel) {
			list = append(list, sel)
			sort.Strings(list)
		}
		opts = append([]string{allProjectsLabel}, list...)
	} else {
		opts = append([]string{allTypesLabel}, cardTypes...)
	}
	return &pickerState{kind: kind, options: opts}
}

// openPicker opens the project or type picker of the search screen (research R8).
//
// @created-by T018
// @modified-by T028
func (m *Model) openPicker(kind pickerKind) {
	m.search.picker = m.newPicker(kind)
}

// pickerAct is the result of a key in an open picker.
//
// @created-by T028
type pickerAct int

// The results of pickerKey.
//
// @created-by T028
const (
	pickerStay   pickerAct = iota // the picker stays open
	pickerClose                   // esc: close without a choice
	pickerChoose                  // enter: the choice is set
)

// pickerKey moves the cursor of an open picker or closes it. It is shared by
// the search and the feed screens. For pickerChoose the second result is the
// chosen value, "" for the "all ..." entry. ctrl+c is the caller's job.
//
// @created-by T028
func (m Model) pickerKey(p *pickerState, msg tea.KeyPressMsg) (pickerAct, string) {
	switch {
	case keybind.Matches(msg, m.keys.Up):
		p.cursor = max(0, p.cursor-1)
	case keybind.Matches(msg, m.keys.Down):
		p.cursor = min(len(p.options)-1, p.cursor+1)
	case msg.String() == "esc":
		return pickerClose, ""
	case msg.String() == "enter":
		if p.cursor == 0 {
			return pickerChoose, ""
		}
		return pickerChoose, p.options[p.cursor]
	}
	p.offset = scrollOffset(p.offset, p.cursor, m.pickerRows(), len(p.options))
	return pickerStay, ""
}

// onPickerKey handles a key while a picker is open. A choice only sets the
// filter; the next enter in the query field searches.
//
// @created-by T018
// @modified-by review-phase-3
// @modified-by T028
func (m Model) onPickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.search.picker
	if keybind.Matches(msg, forceQuit) {
		return m.quit()
	}
	switch act, choice := m.pickerKey(p, msg); act {
	case pickerClose:
		m.search.picker = nil
	case pickerChoose:
		if p.kind == pickProject {
			m.search.project = choice
		} else {
			m.search.typ = choice
		}
		m.search.picker = nil
	}
	return m, nil
}

// onSearchKey handles the keys of the search screen when the query field has
// no focus. The bool result tells whether the key was used.
//
// @created-by T018
// @modified-by review-phase-3
func (m Model) onSearchKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	switch {
	case keybind.Matches(msg, m.keys.Tab):
		return m, m.search.input.Focus(), true
	case keybind.Matches(msg, m.keys.Project):
		m.openPicker(pickProject)
		return m, nil, true
	case keybind.Matches(msg, m.keys.Type):
		m.openPicker(pickType)
		return m, nil, true
	case keybind.Matches(msg, m.keys.More):
		switch {
		case m.search.limit < 20:
			m.search.limit = 20
		case m.search.limit < maxLimit:
			m.search.limit = maxLimit
		}
		next, cmd := m.runSearch()
		return next, cmd, true
	case keybind.Matches(msg, m.keys.Up):
		m.search.selected = max(0, m.search.selected-1)
		m.search.offset = scrollOffset(m.search.offset, m.search.selected, m.hitRows(), len(m.search.hits))
		return m, nil, true
	case keybind.Matches(msg, m.keys.Down):
		m.search.selected = max(0, min(len(m.search.hits)-1, m.search.selected+1))
		m.search.offset = scrollOffset(m.search.offset, m.search.selected, m.hitRows(), len(m.search.hits))
		return m, nil, true
	case msg.String() == "enter":
		next, cmd := m.openSelectedHit()
		return next, cmd, true
	}
	return m, nil, false
}

// searchBody returns the body text of the search screen.
//
// It is the query box, the chips line, a blank line, then the picker, the
// state text or the result table.
//
// @created-by T018
// @modified-by T024
// @modified-by T021
// @spec FR-020 FR-021 FR-022
func (m Model) searchBody() string {
	s := m.search
	lines := append(m.queryBox(), m.chipsLine(), "")
	switch {
	case s.picker != nil:
		lines = append(lines, m.pickerLines()...)
	case s.searching:
		lines = append(lines, "Searching…")
	case s.searched && len(s.hits) == 0:
		lines = append(lines, "No cards found.") // the box and the chips keep the query and the filters
	default:
		lines = append(lines, m.hitLines()...)
	}
	return strings.Join(lines, "\n")
}

// orAll returns v, or the "all ..." text when v is empty.
//
// @created-by T018
func orAll(v, all string) string {
	if v == "" {
		return all
	}
	return v
}

// pickerLines draws the open picker.
//
// @created-by T018
// @modified-by review-phase-3
func (m Model) pickerLines() []string {
	return m.pickerLinesFor(m.search.picker, m.pickerRows())
}

// pickerLinesFor draws a picker that shows at most rows options. It is shared
// by the search and the feed screens.
//
// @created-by T028
func (m Model) pickerLinesFor(p *pickerState, rows int) []string {
	title := "Choose a project"
	if p.kind == pickType {
		title = "Choose a type"
	}
	lines := []string{title + " (up/down, enter, esc)"}
	rows = max(1, rows)
	start := scrollOffset(p.offset, p.cursor, rows, len(p.options))
	for i := start; i < len(p.options) && i < start+rows; i++ {
		lines = append(lines, m.listRow(i == p.cursor, sanitize(p.options[i])))
	}
	return lines
}

// listRoom returns how many lines the body has below the query box (3 lines),
// the chips line and the blank line of the search screen.
//
// @created-by review-phase-3
// @modified-by T021
func (m Model) listRoom() int {
	room := m.height - 2 - 5
	if m.card.notFound {
		room-- // the "Card not found." line above the screen
	}
	return max(1, room)
}

// pickerRows returns how many options the open picker shows: the room minus
// the title line.
//
// @created-by review-phase-3
// @modified-by T028
func (m Model) pickerRows() int {
	if m.screen == screenFeed {
		return max(1, m.feedRoom()-1)
	}
	return max(1, m.listRoom()-1)
}

// hitRows returns how many hits the result list shows. The column header takes
// one line of the room. When not every hit fits, a blank line and the
// "+ N more" line take two more.
//
// @created-by review-phase-3
// @modified-by T021
func (m Model) hitRows() int {
	room := m.listRoom() - 1
	if len(m.search.hits) <= room {
		return max(1, len(m.search.hits))
	}
	return max(1, room-2)
}

// scrollOffset returns the first visible row of a list of total rows that shows
// rows rows. It keeps selected visible and moves the window as little as possible.
//
// @created-by review-phase-3
func scrollOffset(offset, selected, rows, total int) int {
	rows = max(1, rows)
	if selected < offset {
		offset = selected
	}
	if selected >= offset+rows {
		offset = selected - rows + 1
	}
	return max(0, min(offset, total-rows))
}

// rowMark is a zero-width mark at the start of a list row. bodyLines removes it
// and adds no margin: the row carries its own margin space.
//
// @created-by T013
var rowMark = string(rune(0x2063))

// listRow returns one list row: one margin space, the two-cell gutter, then text.
// Every row is cut or padded to the full inner width, so selection never changes
// the line count. The selected row gets theme.selRow over the full width, and
// its gutter glyph is drawn in the accent color on the same background.
// Without color only the gutter shows the selection.
//
// @created-by T013
// @modified-by review-phase-3
// @spec FR-015
func (m Model) listRow(selected bool, text string) string {
	w := max(0, m.width-2)
	if !selected {
		// Cut one cell early, so a cut row keeps a space before the right edge.
		return rowMark + m.fgRow(fitLine(truncate(" "+rowGutter(false, m.theme.glyphs)+text, w-1), w))
	}
	glyph := m.theme.glyphs.selected
	lead := " "
	head := m.theme.selRow.Render(lead) + m.theme.gutterSel.Render(glyph) + m.theme.selRow.Render(" ")
	used := lipgloss.Width(lead) + lipgloss.Width(glyph) + 1
	body := reapplyStyle(fitLine(truncate(text, max(0, w-used-1)), max(0, w-used)), m.theme.selText)
	return rowMark + head + m.theme.selText.Render(body)
}

// Column widths of the result table (contracts/ui-visual.md, Search). The title
// takes the rest of the width.
//
// @created-by T021
const (
	colProject = 10
	colType    = 11 // glyph, a space and the longest type name, "error_fix"
	colDate    = 10
	colScore   = meterCells + 1 + 4 // meter, a space, "0.00"
	colGaps    = 4                  // one space between two columns
	colsFixed  = colProject + colType + colDate + colScore + colGaps
)

// hitLines draws the result table: the dim column header, one row per visible
// hit (gutter, title, project, type, date, score meter and number), and the
// "+ N more" line when hits are left below the visible rows.
//
// @created-by T018
// @modified-by review-phase-3
// @modified-by T013
// @modified-by T021
// @spec FR-015 FR-016 FR-020 FR-021 FR-022
func (m Model) hitLines() []string {
	th := m.theme
	// Text width of a row: the inner width minus the margin and the gutter,
	// minus two cells that stay empty at the right edge.
	cw := max(0, m.width-2-3-2)
	titleW := max(8, cw-colsFixed)
	total, rows := len(m.search.hits), m.hitRows()
	start := scrollOffset(m.search.offset, m.search.selected, rows, total)
	header := " " + rowGutter(false, th.glyphs) +
		fitLine("TITLE", titleW) + " " + fitLine("PROJECT", colProject) + " " +
		fitLine("TYPE", colType) + " " + fitLine("DATE", colDate) + " " + fitLine("SCORE", colScore)
	lines := make([]string, 0, rows+3)
	lines = append(lines, rowMark+th.dim.Render(fitLine(header, max(0, m.width-2))))
	for i := start; i < total && i < start+rows; i++ {
		lines = append(lines, m.hitRow(m.search.hits[i], i == m.search.selected, titleW))
	}
	if left := total - (start + rows); left > 0 {
		lines = append(lines, "", rowMark+" "+rowGutter(false, th.glyphs)+
			th.key.Render("+")+th.dim.Render(fmt.Sprintf(" %d more", left)))
	}
	return lines
}

// hitRow draws one result row. A selected row uses the selection styles for
// every part, so the selection background stays unbroken; its title is bold.
// Every fixed column is cut with fitLine, which counts cells (FR-016).
//
// @created-by T021
// @spec FR-016 FR-020 FR-021
func (m Model) hitRow(h apiproto.SearchHit, selected bool, titleW int) string {
	th := m.theme
	fg, dim, title := th.fg, th.dim, th.fg
	projectStyle := th.project
	if selected {
		fg, dim, title = th.selText, th.selDim, th.selText.Inherit(th.title)
		projectStyle = th.selDim
	}
	typeCol := m.typeCell(h.Type, selected)
	day := h.Date.In(m.loc).Format("2006-01-02")
	score := meter(h.Score, th.glyphs) + fmt.Sprintf(" %.2f", h.Score)
	sp := fg.Render(" ")
	text := title.Render(fitLine(h.Title, titleW)) + sp +
		projectStyle.Render(fitLine(h.Project, colProject)) + sp +
		typeCol + sp +
		dim.Render(fitLine(day, colDate)) + sp +
		dim.Render(fitLine(score, colScore))
	return m.listRow(selected, text)
}

// typeCell draws the type column of a row: the type glyph in its color, a
// space and the type name, cut to colType cells. A type without a glyph shows
// the name only. A selected row uses the selection styles. It is shared by the
// Search and the Recent screens.
//
// @created-by T022
// @spec FR-016 FR-023
func (m Model) typeCell(kind string, selected bool) string {
	th := m.theme
	glyph, glyphStyle := th.typeGlyph(kind)
	typeStyle := th.fg
	if selected {
		// The glyph keeps its type color on the selection background (FR-016).
		typeStyle, glyphStyle = th.selDim, glyphStyle.Inherit(th.selRow)
	}
	if glyph == "" {
		return typeStyle.Render(fitLine(kind, colType))
	}
	rest := fitLine(kind, colType-lipgloss.Width(glyph)-1)
	return glyphStyle.Render(glyph) + typeStyle.Render(" "+rest)
}

// queryBox draws the rounded query box: three lines with the query text on the
// left and "N results" on the right. The border is accent while the input has
// focus, line otherwise. The text input draws its own colors and cursor, so the
// field is drawn here: plain text, with a bar at the cursor while it has focus.
//
// @created-by T021
// @spec FR-020
func (m Model) queryBox() []string {
	th := m.theme
	w := max(8, m.width-2)
	bw := w - 2 // the box, with one margin space on each side
	border := th.line
	if m.search.input.Focused() {
		border = th.accent
	}
	r := []rune(sanitize(m.search.input.Value()))
	text := string(r)
	if m.search.input.Focused() {
		pos := min(max(m.search.input.Position(), 0), len(r))
		text = string(r[:pos]) + "▏" + string(r[pos:])
	}
	right := ""
	if m.search.searched && !m.search.searching {
		right = fmt.Sprintf("%d results", len(m.search.hits))
		if len(m.search.hits) == 1 {
			right = "1 result"
		}
	}
	inner := rightAlign("/ "+text, right, bw-4)
	if right != "" {
		inner = th.fg.Render(strings.TrimSuffix(inner, right)) + th.dim.Render(right)
	} else {
		inner = th.fg.Render(inner)
	}
	bar := border.Render("│")
	return []string{
		rowMark + " " + border.Render("╭"+strings.Repeat("─", bw-2)+"╮"),
		rowMark + " " + bar + " " + inner + " " + bar,
		rowMark + " " + border.Render("╰"+strings.Repeat("─", bw-2)+"╯"),
	}
}

// chipsLine draws the filter chips "project: <v> ▾" and "type: <v> ▾" with the
// key hint "p / t filter" on the right.
//
// @created-by T021
// @spec FR-021
func (m Model) chipsLine() string {
	th := m.theme
	s := m.search
	left := " " + chip("project: "+orAll(sanitize(s.project), "all")+" ▾", th) + " " +
		chip("type: "+orAll(sanitize(s.typ), "all")+" ▾", th) + m.staleMark()
	hint := "p / t filter"
	line := rightAlign(left, hint+" ", max(0, m.width-4))
	if strings.HasSuffix(line, hint+" ") {
		line = strings.TrimSuffix(line, hint+" ") + th.dim.Render(hint) + " "
	}
	return rowMark + " " + th.fg.Render(reapplyStyle(line, th.fg))
}
