package tui

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// View draws the frame of contracts/cli.md, "Screen layout": a header with the
// tabs and the connection line, the body and the bottom help line. A window
// below 80×24 shows only a message (FR-053).
//
// @created-by T008
// @modified-by T009
// @modified-by T010
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render builds the text of the view.
//
// @created-by T010
// @modified-by T007
// @modified-by T012
// @spec FR-031
func (m Model) render() string {
	if m.width < minWidth || m.height < minHeight {
		return fmt.Sprintf("Window too small: need at least %d×%d, now %d×%d.", minWidth, minHeight, m.width, m.height)
	}
	inner := m.width - 2
	var b strings.Builder
	b.WriteString(m.topLine(inner))
	b.WriteByte('\n')
	side := m.theme.line.Render("│")
	thumb := m.theme.accent.Render("┃")
	thumbTop, thumbSize := -1, 0 // no scrollbar: no row is in the thumb range
	if m.hasCardScrollbar() {
		thumbTop, thumbSize = scrollThumb(m.height-2, m.card.viewport.TotalLineCount(), m.card.viewport.YOffset())
	}
	for i, line := range m.bodyLines(inner, m.height-2) {
		right := side
		if i >= thumbTop && i < thumbTop+thumbSize {
			right = thumb // @modified-by T024
		}
		b.WriteString(side + fitLine(line, inner) + right + "\n")
	}
	b.WriteString(m.bottomLine(inner))
	return b.String()
}

// truncate cuts s to at most w cells, ending with "…" when it is cut.
//
// @created-by T010
// @modified-by T006
func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}

// topLine draws the header: title, tabs, and the connection line on the right.
// A long connection text (the retry time of FR-005) needs room: when it does not
// fit next to the full left part, the title goes first, then the inactive tab
// names shrink to their numbers. Only then the text itself is cut, at its head
// (a path), so the retry time stays visible.
//
// @created-by T010
// @modified-by review-phase-4
// @modified-by T007
// @modified-by T010
// @spec FR-011 FR-012 FR-017
func (m Model) topLine(inner int) string {
	st := m.theme
	total := inner + 2
	head, tail, connStyle := m.connParts()
	text := head + tail
	var left string
	for _, lay := range [...]struct{ title, short bool }{{true, false}, {false, false}, {false, true}} {
		left = m.headerLeft(lay.title, lay.short)
		// Total width is inner+2: left, one fill cell at least, " conn " and "─╮".
		if lipgloss.Width(text) <= total-lipgloss.Width(left)-5 {
			break
		}
	}
	avail := total - lipgloss.Width(left) - 5
	if lipgloss.Width(text) > avail {
		text = truncate(head, avail-lipgloss.Width(tail)) + tail
		text = truncate(text, avail)
	}
	right := " " + connStyle.Render(text) + " "
	fill := max(1, total-lipgloss.Width(left)-lipgloss.Width(right)-2)
	return left + st.line.Render(strings.Repeat("─", fill)) + right + st.line.Render("─╮")
}

// headerLeft draws the left part of the header: the corner, the title (when
// withTitle) and the tabs. Every tab is " N Name " with the same padding, so a
// tab switch moves no text. With short set, an inactive tab shows only its
// number.
//
// @created-by review-phase-4
// @modified-by T007
// @modified-by T010
// @spec FR-011 FR-012 FR-017
func (m Model) headerLeft(withTitle, short bool) string {
	st := m.theme
	tab := func(label string, active bool) string {
		if active {
			return st.tabActive.Render(" " + label + " ")
		}
		if short {
			label = strings.Fields(label)[0]
		}
		return st.dim.Render(" " + label + " ")
	}
	onSearch := m.screen == screenSearch || m.screen == screenCard
	tabs := tab("1 Search", onSearch) + tab("2 Recent", m.screen == screenFeed) + tab("3 Status", m.screen == screenStatus)
	left := st.line.Render("╭─") + " "
	if withTitle {
		left += st.title.Inherit(st.accent).Render("memortex-tui") + " "
	}
	return left + tabs + " "
}

// connParts returns the connection state text (FR-004) split into a head and a
// tail, and its style. The text is fixed or built from sanitized, non-secret
// values; it never holds a raw error text. The tail is the retry time and the
// key hint, built in one place for every phase that waits for a retry (FR-005);
// topLine cuts the head and keeps the tail.
//
// @created-by review-phase-4
// @spec FR-004 FR-005 FR-008
// @modified-by T007
func (m Model) connParts() (head, tail string, style lipgloss.Style) {
	tail = m.retryTail()
	if m.stale && (m.conn.phase == phaseNotRunning || m.conn.phase == phaseConnecting) {
		return "✕ connection lost, reconnecting", tail, m.theme.bad
	}
	switch m.conn.phase {
	case phaseConnected:
		return "● connected " + sanitize(m.conn.addr), "", m.theme.ok
	case phaseNotRunning:
		return "✕ daemon is not running", tail, m.theme.bad
	case phaseRefused:
		_, tok := m.backend.Paths()
		return "✕ access refused — check " + sanitize(tok), tail, m.theme.bad
	case phaseError:
		return "✕ API error" + m.errCodeSuffix(), tail, m.theme.bad
	}
	return "◌ connecting…", "", m.theme.dim
}

// retryTail returns the end of a "not connected" header: the time to the next
// retry (rounded up to whole seconds) and the retry key.
//
// @created-by review-phase-4
// @spec FR-005
func (m Model) retryTail() string {
	if m.conn.nextRetry.IsZero() {
		return " (r)"
	}
	left := m.conn.nextRetry.Sub(m.now())
	if left <= 0 {
		return " — retrying (r)"
	}
	return fmt.Sprintf(" — retry in %d s (r)", int((left+time.Second-1)/time.Second))
}

// nextRetryLine returns the body line with the next retry time, or "" when no
// retry is planned.
//
// @created-by review-phase-4
// @spec FR-005
func (m Model) nextRetryLine() string {
	if m.conn.nextRetry.IsZero() {
		return ""
	}
	left := m.conn.nextRetry.Sub(m.now())
	if left <= 0 {
		return "\nRetrying now."
	}
	return fmt.Sprintf("\nNext retry in %d s. Press r to retry now.", int((left+time.Second-1)/time.Second))
}

// staleMark returns the "(stale)" mark for the title of a screen that shows
// data of a lost connection, or "".
//
// @created-by T024
// @spec FR-008
func (m Model) staleMark() string {
	if m.stale {
		return " (stale)"
	}
	return ""
}

// errCodeSuffix returns " (code)" for an API error code, or "".
//
// @created-by T010
func (m Model) errCodeSuffix() string {
	if m.conn.errCode == "" {
		return ""
	}
	return " (" + m.conn.errCode + ")"
}

// bottomLine draws the help line: the rounded corner, hints "key label" (key in
// the key style, label dim) separated by two spaces, a fill, the optional
// position and the closing corner. Hints that do not fit are dropped from the
// end, so the line always has the window width.
//
// @created-by T010
// @modified-by review-phase-3
// @modified-by T028
// @modified-by T007
// @modified-by T011
// @spec FR-013
func (m Model) bottomLine(inner int) string {
	st := m.theme
	total := inner + 2
	pos := m.helpPosition()
	posW := 0
	if pos != "" {
		posW = lipgloss.Width(pos) + 2 // a space, the position and a space before the closing "─╯"
	}
	// Fixed cells: "╰─", a space, a space, one fill cell at least, the position, "─╯".
	avail := total - 2 - 1 - 1 - 1 - posW - 2
	var hints []string
	used := 0
	for _, bd := range m.keys.shortHelp(m.screen, m.search.input.Focused(), m.search.picker != nil || m.feed.picker != nil) {
		h := bd.Help()
		w := lipgloss.Width(h.Key) + 1 + lipgloss.Width(h.Desc)
		if len(hints) > 0 {
			w += 2
		}
		if used+w > avail {
			break
		}
		used += w
		hints = append(hints, st.key.Render(h.Key)+" "+st.dim.Render(h.Desc))
	}
	left := st.line.Render("╰─") + " " + strings.Join(hints, "  ") + " "
	right := ""
	if pos != "" {
		right = " " + st.dim.Render(pos) + " "
	}
	fill := max(1, total-lipgloss.Width(left)-lipgloss.Width(right)-2)
	return left + st.line.Render(strings.Repeat("─", fill)) + right + st.line.Render("─╯")
}

// helpPosition returns the scroll position shown at the right of the help line,
// such as "1/20". The Search screen shows the selected hit and the hit count;
// the other screens show none yet.
//
// @created-by T011
// @modified-by T021
// @modified-by T022
// @spec FR-013 FR-022 FR-023
func (m Model) helpPosition() string {
	if m.screen == screenSearch && !m.showHelp && m.search.picker == nil && len(m.search.hits) > 0 {
		return fmt.Sprintf("%d/%d", m.search.selected+1, len(m.search.hits))
	}
	if m.screen == screenFeed && !m.showHelp && m.feed.picker == nil && len(m.feed.cards) > 0 {
		return fmt.Sprintf("%d/%d", m.feed.selected+1, len(m.feed.cards)) // @modified-by T022
	}
	if m.hasCardScrollbar() {
		return m.cardPosition() // @modified-by T024
	}
	return ""
}

// hasCardScrollbar reports whether the right frame edge draws the Card
// scrollbar: the Card screen with the card shown (not loading, no connection
// message) and no help screen.
//
// @created-by T024
// @spec FR-026
func (m Model) hasCardScrollbar() bool {
	if m.screen != screenCard || m.showHelp || m.card.card == nil {
		return false
	}
	// A connection message replaces the card body (see bodyText).
	switch m.conn.phase {
	case phaseNotRunning, phaseRefused, phaseError:
		return m.stale
	}
	return true
}

// cardPosition returns the scroll position of the card for the help line:
// "top", "NN%", "end", or "" when the card fits the viewport (research R7).
//
// @created-by T024
// @spec FR-026
func (m Model) cardPosition() string {
	vp := m.card.viewport
	if vp.TotalLineCount() <= vp.Height() {
		return ""
	}
	switch {
	case vp.AtTop():
		return "top"
	case vp.AtBottom():
		return "end"
	}
	return fmt.Sprintf("%d%%", int(math.Round(vp.ScrollPercent()*100)))
}

// bodyLines returns exactly h body lines: the body text, then empty lines.
// Other lines are wrapped and get one space of left padding; a list row (marked
// with rowMark) is kept as it is, because it has its own two-cell gutter.
// render fits every line to the inner width with fitLine.
//
// @created-by T010
// @modified-by T007
// @modified-by T012
// @modified-by T013
// @modified-by T018
// @spec FR-031
func (m Model) bodyLines(w, h int) []string {
	return m.layoutBody(m.bodyText(), w, h)
}

// layoutBody lays out the body text as bodyLines describes. It takes the text
// as an argument, so a test can pass a line with an inner styled part.
//
// @created-by review-phase-4
func (m Model) layoutBody(text string, w, h int) []string {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if row, ok := strings.CutPrefix(l, rowMark); ok {
			lines = append(lines, row)
			continue
		}
		wrapped := m.theme.fg.Width(w - 2).Render(reapplyStyle(l, m.theme.fg))
		for _, part := range strings.Split(wrapped, "\n") {
			lines = append(lines, " "+part)
		}
	}
	out := make([]string, h)
	copy(out, lines)
	return out
}

// sgrReset matches an SGR sequence that starts with a reset: "\x1b[m",
// "\x1b[0m", and combined forms such as "\x1b[0;1m" or "\x1b[;1m".
// Lip Gloss emits only "\x1b[m"; the other forms are a safety net. A combined
// form that also sets a color is followed by the style opening, which wins.
var sgrReset = regexp.MustCompile(`\x1b\[0?(?:;[0-9;:]*)?m`)

// reapplyStyle puts the opening sequence of st after every SGR reset inside s,
// so text that follows an inner styled part keeps the style (fg color, or the
// selection background) instead of the terminal default. A style that renders
// no sequence adds nothing: the output is unchanged (no-color mode stays
// byte-identical).
//
// @created-by T018
// @modified-by review-phase-4
// @spec FR-004
func reapplyStyle(s string, st lipgloss.Style) string {
	open, _, ok := strings.Cut(st.Render("x"), "x")
	if !ok || open == "" {
		return s
	}
	return sgrReset.ReplaceAllStringFunc(s, func(reset string) string { return reset + open })
}

// helpBody returns the full help: a "Keys" section title, then one row per
// binding with the key (bold) and its dim label in a fixed key column. Every
// line carries rowMark, so bodyLines does not wrap it; render fits it to the
// frame. The title rule runs to the right frame edge (m.width-3 after the one
// margin space).
//
// @created-by T014
// @spec FR-014
func (m Model) helpBody() string {
	binds := m.keys.fullHelp()
	col := 0
	for _, bd := range binds {
		col = max(col, lipgloss.Width(bd.Help().Key))
	}
	col += 2
	lines := []string{
		rowMark + m.fgRow(" "+sectionTitle("Keys", m.width-3, m.theme)),
		rowMark,
	}
	for _, bd := range binds {
		h := bd.Help()
		pad := strings.Repeat(" ", col-lipgloss.Width(h.Key))
		lines = append(lines, rowMark+m.fgRow(" "+m.theme.key.Render(h.Key)+pad+m.theme.dim.Render(h.Desc)))
	}
	return strings.Join(lines, "\n")
}

// fgRow renders a pre-laid row in the fg color, with fg again after every inner
// reset, so its plain parts are not in the terminal default color.
//
// @created-by review-phase-4
// @spec FR-004
func (m Model) fgRow(s string) string {
	return m.theme.fg.Render(reapplyStyle(s, m.theme.fg))
}

// bodyText returns the text of the body. The screens are empty for now; the
// text shown is the connection message, the full help or the search screen.
//
// @created-by T010
// @modified-by T018
// @modified-by T019
// @modified-by T023
// @modified-by T024
// @modified-by review-phase-4
// @modified-by T028
// @modified-by T031
// @modified-by T014
// @spec FR-014
func (m Model) bodyText() string {
	if m.showHelp {
		return m.helpBody()
	}
	// Stale data stays on screen; the header holds the connection message (FR-008).
	switch phase := m.conn.phase; {
	case m.stale:
	case phase == phaseNotRunning:
		if m.conn.setup {
			run, tok := m.backend.Paths()
			return "The daemon is not running or not set up. Expected files: " + sanitize(run) + ", " + sanitize(tok) + m.nextRetryLine()
		}
		return "The daemon is not running. Start it with: memortex run" + m.nextRetryLine()
	case phase == phaseRefused:
		_, tok := m.backend.Paths()
		return "Access refused. The token in " + sanitize(tok) + " does not match the daemon. Restart the daemon or check the file."
	case phase == phaseError:
		return "API error" + m.errCodeSuffix()
	}
	switch m.screen {
	case screenSearch:
		if m.card.notFound {
			return "Card not found.\n" + m.searchBody()
		}
		return m.searchBody()
	case screenCard:
		return m.cardBody()
	case screenFeed:
		return m.feedBody()
	case screenStatus:
		return m.statusBody()
	}
	return ""
}
