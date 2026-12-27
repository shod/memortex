package tui

import (
	"reflect"
	"strings"
	"testing"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// roleCase is one row of the "Color roles" table of docs/design/tui-visual.md.
// An empty value means "no color" for that profile.
type roleCase struct {
	name                 string
	truecolor, c256, c16 string
	background           bool // the role holds a background
	get                  func(theme) lipgloss.Style
}

// roleTable lists the 13 roles with their three values (FR-043, SC-002).
var roleTable = []roleCase{
	{name: "fg", truecolor: "#D5D8DF", c256: "253", c16: "", get: func(t theme) lipgloss.Style { return t.fg }},
	{name: "dim", truecolor: "#7C8294", c256: "245", c16: "8", get: func(t theme) lipgloss.Style { return t.dim }},
	{name: "line", truecolor: "#3B4150", c256: "238", c16: "8", get: func(t theme) lipgloss.Style { return t.line }},
	{name: "accent", truecolor: "#7AA2F7", c256: "111", c16: "12", get: func(t theme) lipgloss.Style { return t.accent }},
	{name: "onAccent", truecolor: "#16181D", c256: "234", c16: "0", get: func(t theme) lipgloss.Style { return t.onAccent }},
	{name: "selBg", truecolor: "#26304A", c256: "236", c16: "", background: true, get: func(t theme) lipgloss.Style { return t.selBg }},
	{name: "selDim", truecolor: "#A9B0C2", c256: "249", c16: "7", get: func(t theme) lipgloss.Style { return t.selDim }},
	{name: "chipBg", truecolor: "#222734", c256: "235", c16: "", background: true, get: func(t theme) lipgloss.Style { return t.chipBg }},
	{name: "ok", truecolor: "#9ECE6A", c256: "149", c16: "2", get: func(t theme) lipgloss.Style { return t.ok }},
	{name: "warn", truecolor: "#E0AF68", c256: "179", c16: "3", get: func(t theme) lipgloss.Style { return t.warn }},
	{name: "bad", truecolor: "#F7768E", c256: "210", c16: "9", get: func(t theme) lipgloss.Style { return t.bad }},
	{name: "project", truecolor: "#BB9AF7", c256: "141", c16: "5", get: func(t theme) lipgloss.Style { return t.project }},
	{name: "path", truecolor: "#7DCFFF", c256: "117", c16: "6", get: func(t theme) lipgloss.Style { return t.path }},
}

// wantColor turns a table value into the color.Color that the style must hold.
// Lip Gloss v2 does not downsample inside Style.Render, so the test compares
// the stored color values, not escape sequences; the profile choice is made by
// newTheme. An empty value means "no color".
func wantColor(v string) any {
	if v == "" {
		return lipgloss.NoColor{}
	}
	return lipgloss.Color(v)
}

// styleColor returns the foreground or the background color of a role style.
func styleColor(s lipgloss.Style, background bool) any {
	if background {
		return s.GetBackground()
	}
	return s.GetForeground()
}

// TestThemeRoleValues checks 13 roles x 3 profiles = 39 cases.
//
// @created-by T003
// @spec FR-043, SC-002
func TestThemeRoleValues(t *testing.T) {
	profiles := []struct {
		name string
		p    colorprofile.Profile
		pick func(roleCase) string
	}{
		{"TrueColor", colorprofile.TrueColor, func(r roleCase) string { return r.truecolor }},
		{"ANSI256", colorprofile.ANSI256, func(r roleCase) string { return r.c256 }},
		{"ANSI", colorprofile.ANSI, func(r roleCase) string { return r.c16 }},
	}
	for _, pr := range profiles {
		th := newTheme(pr.p, false)
		for _, rc := range roleTable {
			t.Run(pr.name+"/"+rc.name, func(t *testing.T) {
				s := rc.get(th)
				got := styleColor(s, rc.background)
				want := wantColor(pr.pick(rc))
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s on %s: got %#v, want %#v", rc.name, pr.name, got, want)
				}
			})
		}
	}
}

// TestThemeANSIFallbacks checks the special ANSI-16 rules.
//
// @created-by T003
// @spec FR-043
func TestThemeANSIFallbacks(t *testing.T) {
	th := newTheme(colorprofile.ANSI, false)

	if !th.selBg.GetReverse() {
		t.Error("selBg on ANSI must use reverse video")
	}
	if _, ok := th.selBg.GetBackground().(lipgloss.NoColor); !ok {
		t.Errorf("selBg on ANSI must have no background, got %#v", th.selBg.GetBackground())
	}
	if _, ok := th.chipBg.GetBackground().(lipgloss.NoColor); !ok {
		t.Errorf("chipBg on ANSI must have no background, got %#v", th.chipBg.GetBackground())
	}
	if _, ok := th.fg.GetForeground().(lipgloss.NoColor); !ok {
		t.Errorf("fg on ANSI must have no foreground, got %#v", th.fg.GetForeground())
	}
}

// TestThemeNoColorProfiles checks that Ascii and NoTTY give empty styles.
//
// @created-by T003
// @spec FR-005
func TestThemeNoColorProfiles(t *testing.T) {
	for _, p := range []colorprofile.Profile{colorprofile.Ascii, colorprofile.NoTTY} {
		th := newTheme(p, false)
		for _, rc := range roleTable {
			t.Run(p.String()+"/"+rc.name, func(t *testing.T) {
				s := rc.get(th)
				if out := s.Render("sample"); strings.Contains(out, "\x1b") || out != "sample" {
					t.Errorf("%s on %s: rendered %q, want plain text", rc.name, p, out)
				}
				if _, ok := styleColor(s, rc.background).(lipgloss.NoColor); !ok {
					t.Errorf("%s on %s: want no color, got %#v", rc.name, p, styleColor(s, rc.background))
				}
				if s.GetReverse() {
					t.Errorf("%s on %s: reverse video must be off", rc.name, p)
				}
			})
		}
		derived := map[string]lipgloss.Style{
			"tabActive": th.tabActive, "selRow": th.selRow, "chip": th.chip,
			"title": th.title, "sectionTitle": th.sectionTitle, "key": th.key,
		}
		for name, s := range derived {
			if out := s.Render("sample"); strings.Contains(out, "\x1b") || out != "sample" {
				t.Errorf("%s on %s: rendered %q, want plain text", name, p, out)
			}
		}
	}
}

// TestThemeDerivedStyles checks the derived styles on a truecolor theme.
//
// @created-by T003
func TestThemeDerivedStyles(t *testing.T) {
	th := newTheme(colorprofile.TrueColor, false)
	if got, want := th.tabActive.GetBackground(), lipgloss.Color("#7AA2F7"); !reflect.DeepEqual(got, want) {
		t.Errorf("tabActive bg: got %#v, want %#v", got, want)
	}
	if got, want := th.tabActive.GetForeground(), lipgloss.Color("#16181D"); !reflect.DeepEqual(got, want) {
		t.Errorf("tabActive fg: got %#v, want %#v", got, want)
	}
	if !th.tabActive.GetBold() {
		t.Error("tabActive must be bold")
	}
	if got, want := th.selRow.GetBackground(), lipgloss.Color("#26304A"); !reflect.DeepEqual(got, want) {
		t.Errorf("selRow bg: got %#v, want %#v", got, want)
	}
	if got, want := th.chip.GetBackground(), lipgloss.Color("#222734"); !reflect.DeepEqual(got, want) {
		t.Errorf("chip bg: got %#v, want %#v", got, want)
	}
	if !th.title.GetBold() || !th.sectionTitle.GetBold() || !th.key.GetBold() {
		t.Error("title, sectionTitle and key must be bold")
	}
	if got, want := th.sectionTitle.GetForeground(), lipgloss.Color("#7AA2F7"); !reflect.DeepEqual(got, want) {
		t.Errorf("sectionTitle fg: got %#v, want %#v", got, want)
	}
	if got, want := th.key.GetForeground(), lipgloss.Color("#D5D8DF"); !reflect.DeepEqual(got, want) {
		t.Errorf("key fg: got %#v, want %#v", got, want)
	}
}

// TestGlyphSets checks both glyph sets of data-model.md "Glyph set".
//
// @created-by T003
func TestGlyphSets(t *testing.T) {
	unicode := glyphSet{
		decision: "◆", note: "○", errorFix: "▲", task: "▣", howto: "◈", idea: "△",
		person: "◎", run: "►", outcome: "◉",
		on: "●", paused: "◇", warning: "▲",
		meterOn: "▮", meterOff: "▯", boxOn: "■", boxOff: "□", selected: "▌",
	}
	ascii := glyphSet{
		decision: "*", note: "o", errorFix: "!", task: "+", howto: "?", idea: "~",
		person: "@", run: "=", outcome: "v",
		on: "*", paused: "-", warning: "!",
		meterOn: "#", meterOff: ".", boxOn: "#", boxOff: ".", selected: ">",
	}
	if got := glyphsFor(false); got != unicode {
		t.Errorf("glyphsFor(false) = %+v, want %+v", got, unicode)
	}
	if got := glyphsFor(true); got != ascii {
		t.Errorf("glyphsFor(true) = %+v, want %+v", got, ascii)
	}
	if got := newTheme(colorprofile.TrueColor, true).glyphs; got != ascii {
		t.Errorf("newTheme(ascii=true).glyphs = %+v, want the ASCII set", got)
	}
	if got := newTheme(colorprofile.TrueColor, false).glyphs; got != unicode {
		t.Errorf("newTheme(ascii=false).glyphs = %+v, want the Unicode set", got)
	}
}

// TestASCIIMode checks the environment rule of research R4.
//
// @created-by T003
func TestASCIIMode(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"MEMORTEX_TUI_ASCII=1", map[string]string{"MEMORTEX_TUI_ASCII": "1"}, true},
		{"LC_ALL ja", map[string]string{"LC_ALL": "ja_JP.UTF-8"}, true},
		{"LANG zh without LC_ALL and LC_CTYPE", map[string]string{"LANG": "zh_CN"}, true},
		{"LC_CTYPE ko", map[string]string{"LC_CTYPE": "ko_KR"}, true},
		{"LANG en", map[string]string{"LANG": "en_US.UTF-8"}, false},
		{"LANG ru", map[string]string{"LANG": "ru_RU.UTF-8"}, false},
		{"empty env", map[string]string{}, false},
		{"LC_ALL en wins over LANG zh", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "zh_CN"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(k string) string { return c.env[k] }
			if got := asciiMode(getenv); got != c.want {
				t.Errorf("asciiMode(%v) = %v, want %v", c.env, got, c.want)
			}
		})
	}
}

// TestTypeGlyph checks the card type mapping of data-model.md.
//
// @created-by T005
func TestTypeGlyph(t *testing.T) {
	th := newTheme(colorprofile.TrueColor, false)
	cases := []struct {
		kind  string
		glyph string
		style lipgloss.Style
	}{
		{"decision", "◆", th.warn},
		{"note", "○", th.path},
		{"error_fix", "▲", th.bad},
		{"task", "▣", th.accent},
		{"howto", "◈", th.path},
		{"idea", "△", th.warn},
		{"person", "◎", th.project},
		{"run", "►", th.ok},
		{"outcome", "◉", th.ok},
		{"fix", "", th.fg},
		{"other", "", th.fg},
		{"incident", "", th.fg}, // custom type from a card-types file: no glyph, default color
		{"", "", th.fg},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			g, s := th.typeGlyph(c.kind)
			if g != c.glyph {
				t.Errorf("glyph = %q, want %q", g, c.glyph)
			}
			if !reflect.DeepEqual(s.GetForeground(), c.style.GetForeground()) {
				t.Errorf("style fg = %#v, want %#v", s.GetForeground(), c.style.GetForeground())
			}
		})
	}
	if g, _ := newTheme(colorprofile.TrueColor, true).typeGlyph("error_fix"); g != "!" {
		t.Errorf("ASCII error_fix glyph = %q, want !", g)
	}
}

// TestEveryCardTypeHasGlyph checks that every card type the TUI can show has a
// glyph in both sets. The list is the type list of the store (FR-002).
func TestEveryCardTypeHasGlyph(t *testing.T) {
	types := append([]string{"outcome"}, cardTypes...)
	for _, ascii := range []bool{false, true} {
		th := newTheme(colorprofile.TrueColor, ascii)
		for _, kind := range types {
			if g, _ := th.typeGlyph(kind); g == "" {
				t.Errorf("type %q (ascii=%v) has no glyph", kind, ascii)
			}
		}
	}
}

// TestThemeBackgroundOnlyOnAllowedStyles checks that no style sets a
// background except the active tab, the selected row, chips and the two
// background roles they derive from. The check walks the struct fields, so a
// new style is covered without a change here.
//
// @created-by T018
// @spec FR-004
func TestThemeBackgroundOnlyOnAllowedStyles(t *testing.T) {
	allowed := map[string]bool{
		"tabActive": true, "selRow": true, "chip": true, "selBg": true, "chipBg": true,
		"selText": true, "gutterSel": true,
	}
	profiles := []colorprofile.Profile{
		colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.NoTTY,
	}
	styleType := reflect.TypeOf(lipgloss.Style{})
	for _, p := range profiles {
		th := newTheme(p, false)
		// Copy to an addressable value: the fields are unexported.
		v := reflect.New(reflect.TypeOf(th)).Elem()
		v.Set(reflect.ValueOf(th))
		for i := 0; i < v.NumField(); i++ {
			name := v.Type().Field(i).Name
			if v.Field(i).Type() != styleType || allowed[name] {
				continue
			}
			f := reflect.NewAt(styleType, unsafe.Pointer(v.Field(i).UnsafeAddr())).Elem()
			style := f.Interface().(lipgloss.Style)
			if _, none := style.GetBackground().(lipgloss.NoColor); !none {
				t.Errorf("profile %v: style %q sets a background", p, name)
			}
		}
	}
}

// TestReapplyStyleAfterInnerReset checks that plain text after an inner styled
// part keeps the fg color (TrueColor fg is #D5D8DF = 213;216;223).
//
// @created-by T018
// @spec FR-004
func TestReapplyStyleAfterInnerReset(t *testing.T) {
	th := newTheme(colorprofile.TrueColor, false)
	line := "head " + th.accent.Render("mid") + " tail"
	got := reapplyStyle(line, th.fg)
	_, after, ok := strings.Cut(got, "mid")
	if !ok {
		t.Fatalf("inner text lost: %q", got)
	}
	const fgOpen = "\x1b[38;2;213;216;223m"
	if !strings.Contains(after, fgOpen+" tail") {
		t.Errorf("text after the inner reset is not in fg: %q", after)
	}
	// A style without color changes nothing.
	plain := newTheme(colorprofile.NoTTY, false)
	if reapplyStyle(line, plain.fg) != line {
		t.Error("no-color fg must not change the line")
	}
}

// TestReapplyStyleCombinedReset checks that "\x1b[0m" and combined forms that
// start with a reset (for example "\x1b[0;1m") also get the style opening.
//
// @created-by review-phase-4
// @spec FR-004
func TestReapplyStyleCombinedReset(t *testing.T) {
	th := newTheme(colorprofile.TrueColor, false)
	const fgOpen = "\x1b[38;2;213;216;223m"
	for _, reset := range []string{"\x1b[m", "\x1b[0m", "\x1b[0;1m", "\x1b[;1m"} {
		got := reapplyStyle("a"+reset+"b", th.fg)
		if want := "a" + reset + fgOpen + "b"; got != want {
			t.Errorf("reset %q: got %q, want %q", reset, got, want)
		}
	}
	// A sequence that does not start with a reset is left as it is.
	for _, keep := range []string{"\x1b[1m", "\x1b[10m", "\x1b[38;2;1;2;3m"} {
		if got := reapplyStyle("a"+keep+"b", th.fg); got != "a"+keep+"b" {
			t.Errorf("sequence %q must not change: %q", keep, got)
		}
	}
}

// TestBodyLinesKeepFgAfterInnerStyle checks at view level that plain text after
// an inner styled part of a body line is in the fg color (TrueColor).
//
// @created-by review-phase-4
// @spec FR-004
func TestBodyLinesKeepFgAfterInnerStyle(t *testing.T) {
	m := sc0SearchModel(t)
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	lines := m.layoutBody("head "+m.theme.accent.Render("mid")+" tail", 78, 3)
	_, after, ok := strings.Cut(lines[0], "mid")
	if !ok {
		t.Fatalf("inner text lost: %q", lines[0])
	}
	if !strings.Contains(after, "\x1b[m\x1b[38;2;213;216;223m tail") {
		t.Errorf("text after the inner reset is not in fg: %q", after)
	}
}

// TestSelectedRowKeepsBackgroundAfterInnerStyle checks that the selection
// background and the fg color continue after an inner styled part of the text:
// every reset in the row is followed by an opening that has selBg, up to the
// end of the row.
//
// @created-by review-phase-4
// @spec FR-015
func TestSelectedRowKeepsBackgroundAfterInnerStyle(t *testing.T) {
	const selBg = "48;2;38;48;74"
	m := sc0SearchModel(t)
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	row := m.listRow(true, "a "+m.theme.accent.Render("x")+" b")
	if !strings.Contains(row, "x\x1b[m") {
		t.Fatalf("test setup: no inner styled part in %q", row)
	}
	const reset = "\x1b[m"
	for pos := 0; ; {
		i := strings.Index(row[pos:], reset)
		if i < 0 {
			break
		}
		rest := row[pos+i+len(reset):]
		pos += i + len(reset)
		if rest == "" {
			break // the last reset closes the row
		}
		end := strings.Index(rest, "m")
		if !strings.HasPrefix(rest, "\x1b[") || end < 0 || !strings.Contains(rest[:end], selBg) {
			t.Errorf("selBg is not active after a reset: %q", rest)
		}
	}
	if !strings.Contains(row, "\x1b[38;2;213;216;223;"+selBg+"m") {
		t.Errorf("selected text has no fg with selBg: %q", row)
	}
}
