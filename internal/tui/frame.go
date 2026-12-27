package tui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// meterCells is the width of the score and box meters.
const meterCells = 5

// fitLine cuts s to w cells with a trailing "…" when it is too long (never
// splitting a wide character or an escape sequence) and pads it with spaces,
// so the result is exactly w cells wide.
//
// @created-by T004
// @modified-by T006
// @spec FR-030 FR-031 FR-032
func fitLine(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if pad := w - lipgloss.Width(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// meter returns the 5-cell score meter: round(clamp(score, 0, 1) × 5) cells
// of g.meterOn, then g.meterOff up to 5 cells (research R6).
//
// @created-by T004
// @modified-by T006
// @spec FR-030
func meter(score float64, g glyphSet) string {
	score = math.Max(0, math.Min(1, score))
	n := int(math.Round(score * meterCells))
	return strings.Repeat(g.meterOn, n) + strings.Repeat(g.meterOff, meterCells-n)
}

// boxes returns min(max(n, 0), 5) cells of g.boxOn followed by g.boxOff up to
// 5 cells (queue and importance meters, research R6).
//
// @created-by T004
// @modified-by T006
// @spec FR-030
func boxes(n int, g glyphSet) string {
	n = min(max(n, 0), meterCells)
	return strings.Repeat(g.boxOn, n) + strings.Repeat(g.boxOff, meterCells-n)
}

// filledBoxes returns min(max(n, 0), limit) cells of g.boxOn drawn with st, and
// no empty cells: the queue meter shows one cell per item and nothing for an
// empty group (FR-028).
//
// @created-by T025
// @spec FR-028
func filledBoxes(n, limit int, st lipgloss.Style, g glyphSet) string {
	n = min(max(n, 0), limit)
	if n == 0 {
		return ""
	}
	return st.Render(strings.Repeat(g.boxOn, n))
}

// sectionTitle returns title, a space and "─" up to width w, styled with the
// theme section-title and line styles.
//
// @created-by T004
// @modified-by T006
// @spec FR-031
func sectionTitle(title string, w int, th theme) string {
	fill := max(w-lipgloss.Width(title)-1, 0)
	return th.sectionTitle.Render(title) + " " + th.line.Render(strings.Repeat("─", fill))
}

// rowGutter returns the 2-cell row prefix: g.selected and a space for the
// selected row, two spaces otherwise.
//
// @created-by T004
// @modified-by T006
// @spec FR-031
func rowGutter(selected bool, g glyphSet) string {
	if selected {
		return g.selected + " "
	}
	return "  "
}

// chip returns s padded with one space on each side, drawn on the chip
// background of the theme (plain padded text without color).
//
// @created-by T004
// @modified-by T006
// @spec FR-031
func chip(s string, th theme) string {
	return th.chip.Render(" " + s + " ")
}

// scrollThumb returns the first row and the height of the scrollbar thumb for
// a viewport of h rows over total lines at offset (research R7). When
// total <= h the thumb is the full edge: (0, h). Otherwise
// size = max(1, round(h*h/total)) and
// top = round(offset*(h-size)/max(1, total-h)), clamped to [0, h-size].
//
// @created-by T004
// @modified-by T006
// @spec FR-032
func scrollThumb(h, total, offset int) (top, size int) {
	if total <= h {
		return 0, h
	}
	size = max(1, int(math.Round(float64(h*h)/float64(total))))
	top = int(math.Round(float64(offset*(h-size)) / float64(max(1, total-h))))
	top = min(max(top, 0), max(h-size, 0))
	return top, size
}

// rightAlign returns left and right in one line of exactly w cells, with
// spaces between them. When both do not fit, left is cut with "…" first and
// one space stays between the two parts.
//
// @created-by T004
// @modified-by T006
// @spec FR-030
func rightAlign(left, right string, w int) string {
	rw := lipgloss.Width(right)
	if lipgloss.Width(left)+rw+1 > w {
		left = ansi.Truncate(left, max(w-rw-1, 0), "…")
	}
	gap := max(w-lipgloss.Width(left)-rw, 0)
	return left + strings.Repeat(" ", gap) + right
}
