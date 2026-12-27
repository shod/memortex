package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// theme holds the color styles and the glyph set of the TUI. One style per
// color role; the selBg and chipBg styles carry a background, all others a
// foreground.
//
// @created-by T003
type theme struct {
	fg       lipgloss.Style
	dim      lipgloss.Style
	line     lipgloss.Style
	accent   lipgloss.Style
	onAccent lipgloss.Style
	selBg    lipgloss.Style
	selDim   lipgloss.Style
	chipBg   lipgloss.Style
	ok       lipgloss.Style
	warn     lipgloss.Style
	bad      lipgloss.Style
	project  lipgloss.Style
	path     lipgloss.Style

	tabActive    lipgloss.Style
	selRow       lipgloss.Style
	selText      lipgloss.Style // text of the selected row: fg on the selection background
	gutterSel    lipgloss.Style // the selection marker: accent, no reverse video on ANSI-16
	chip         lipgloss.Style
	title        lipgloss.Style
	sectionTitle lipgloss.Style
	key          lipgloss.Style

	glyphs glyphSet
}

// glyphSet is the set of glyphs of one mode (Unicode or ASCII).
//
// @created-by T003
type glyphSet struct {
	decision string
	note     string
	errorFix string
	task     string
	howto    string
	idea     string
	person   string
	run      string
	outcome  string
	on       string
	paused   string
	warning  string
	meterOn  string
	meterOff string
	boxOn    string
	boxOff   string
	selected string
}

// roleColors holds the three values of one color role (research R1).
type roleColors struct {
	truecolor, c256, c16 string
}

// color picks the value for a profile; "" means no color.
func (r roleColors) color(p colorprofile.Profile) color.Color {
	var v string
	switch p { //nolint:exhaustive // Ascii and NoTTY never reach this function.
	case colorprofile.TrueColor:
		v = r.truecolor
	case colorprofile.ANSI256:
		v = r.c256
	default:
		v = r.c16
	}
	if v == "" {
		return lipgloss.NoColor{}
	}
	return lipgloss.Complete(p)(lipgloss.Color(v), lipgloss.Color(v), lipgloss.Color(v))
}

// Color roles of docs/design/tui-visual.md "Color roles".
var (
	roleFg       = roleColors{"#D5D8DF", "253", ""}
	roleDim      = roleColors{"#7C8294", "245", "8"}
	roleLine     = roleColors{"#3B4150", "238", "8"}
	roleAccent   = roleColors{"#7AA2F7", "111", "12"}
	roleOnAccent = roleColors{"#16181D", "234", "0"}
	roleSelBg    = roleColors{"#26304A", "236", ""}
	roleSelDim   = roleColors{"#A9B0C2", "249", "7"}
	roleChipBg   = roleColors{"#222734", "235", ""}
	roleOk       = roleColors{"#9ECE6A", "149", "2"}
	roleWarn     = roleColors{"#E0AF68", "179", "3"}
	roleBad      = roleColors{"#F7768E", "210", "9"}
	roleProject  = roleColors{"#BB9AF7", "141", "5"}
	rolePath     = roleColors{"#7DCFFF", "117", "6"}
)

// newTheme builds the theme for a color profile. Profiles Ascii and NoTTY give
// empty styles (no-color mode, FR-005). The glyph set follows ascii.
//
// @created-by T005
// @spec FR-001 FR-002 FR-003 FR-033
func newTheme(p colorprofile.Profile, ascii bool) theme {
	t := theme{glyphs: glyphsFor(ascii)}
	if p == colorprofile.Ascii || p == colorprofile.NoTTY {
		return t
	}
	foreground := func(r roleColors) lipgloss.Style {
		c := r.color(p)
		if _, none := c.(lipgloss.NoColor); none {
			return lipgloss.NewStyle()
		}
		return lipgloss.NewStyle().Foreground(c)
	}
	t.fg = foreground(roleFg)
	t.dim = foreground(roleDim)
	t.line = foreground(roleLine)
	t.accent = foreground(roleAccent)
	t.onAccent = foreground(roleOnAccent)
	t.selDim = foreground(roleSelDim)
	t.ok = foreground(roleOk)
	t.warn = foreground(roleWarn)
	t.bad = foreground(roleBad)
	t.project = foreground(roleProject)
	t.path = foreground(rolePath)

	background := func(r roleColors) lipgloss.Style {
		c := r.color(p)
		if _, none := c.(lipgloss.NoColor); none {
			return lipgloss.NewStyle()
		}
		return lipgloss.NewStyle().Background(c)
	}
	t.selBg = background(roleSelBg)
	t.chipBg = background(roleChipBg)

	t.tabActive = lipgloss.NewStyle().
		Background(roleAccent.color(p)).Foreground(roleOnAccent.color(p)).Bold(true)
	t.selRow = t.selBg
	if p == colorprofile.ANSI {
		// ANSI-16 has no safe background: use reverse video (FR-043).
		t.selBg = lipgloss.NewStyle().Reverse(true)
		t.selRow = t.selBg
	}
	t.selText = t.fg.Inherit(t.selRow)
	t.gutterSel = t.accent.Inherit(t.selRow)
	if p == colorprofile.ANSI {
		// Reverse video would invert the half block: draw the marker in accent only.
		t.gutterSel = t.accent
	}
	t.chip = t.chipBg
	t.title = lipgloss.NewStyle().Bold(true)
	t.sectionTitle = t.accent.Bold(true)
	t.key = t.fg.Bold(true)
	return t
}

// glyphsFor returns the ASCII glyph set when ascii is true, else the Unicode
// set (data-model.md "Glyph set").
//
// @created-by T005
// @spec FR-033
func glyphsFor(ascii bool) glyphSet {
	if ascii {
		return glyphSet{
			decision: "*", note: "o", errorFix: "!", task: "+", howto: "?", idea: "~",
			person: "@", run: "=", outcome: "v",
			on: "*", paused: "-", warning: "!",
			meterOn: "#", meterOff: ".", boxOn: "#", boxOff: ".", selected: ">",
		}
	}
	return glyphSet{
		decision: "◆", note: "○", errorFix: "▲", task: "▣", howto: "◈", idea: "△",
		person: "◎", run: "►", outcome: "◉",
		on: "●", paused: "◇", warning: "▲",
		meterOn: "▮", meterOff: "▯", boxOn: "■", boxOff: "□", selected: "▌",
	}
}

// asciiMode reports whether the ASCII glyph set must be used: MEMORTEX_TUI_ASCII=1,
// or the first non-empty of LC_ALL, LC_CTYPE, LANG names a CJK locale (R4).
//
// @created-by T005
// @spec FR-033
func asciiMode(getenv func(string) string) bool {
	if getenv("MEMORTEX_TUI_ASCII") == "1" {
		return true
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(k); v != "" {
			for _, pre := range []string{"zh", "ja", "ko"} {
				if strings.HasPrefix(v, pre) {
					return true
				}
			}
			return false
		}
	}
	return false
}

// typeGlyph returns the glyph and style of a card type (data-model.md "Card
// type mapping"). Other types get no glyph and the fg style.
//
// @created-by T005
// @spec FR-002
func (t theme) typeGlyph(kind string) (string, lipgloss.Style) {
	switch kind {
	case "decision":
		return t.glyphs.decision, t.warn
	case "note":
		return t.glyphs.note, t.path
	case "error_fix":
		return t.glyphs.errorFix, t.bad
	case "task":
		return t.glyphs.task, t.accent
	case "howto":
		return t.glyphs.howto, t.path
	case "idea":
		return t.glyphs.idea, t.warn
	case "person":
		return t.glyphs.person, t.project
	case "run":
		return t.glyphs.run, t.ok
	case "outcome":
		return t.glyphs.outcome, t.ok
	default:
		return "", t.fg
	}
}
