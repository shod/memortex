package tui

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// @created-by T017
// @spec FR-002 FR-003 FR-004
//
// Color profile tests of the visual refresh: the Search screen with hits is
// rendered at 80x24 for every terminal color profile and checked for the
// profile-specific color codes.

// sgrPattern matches one SGR escape sequence and captures its parameters.
var sgrPattern = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// sgrFlags reports whether a line sets reverse video (parameter 7) and whether
// it sets any background (40-47, 100-107, 48;5;n, 48;2;r;g;b). Color triples
// are skipped, so a "7" inside 38;5;7 does not count as reverse video.
//
// @created-by T017
func sgrFlags(line string) (reverse, background bool) {
	for _, match := range sgrPattern.FindAllStringSubmatch(line, -1) {
		params := strings.Split(match[1], ";")
		for i := 0; i < len(params); i++ {
			n, err := strconv.Atoi(params[i])
			if err != nil {
				continue
			}
			switch {
			case n == 38 || n == 48:
				if n == 48 {
					background = true
				}
				// Skip the color triple: 5;n or 2;r;g;b.
				if i+1 < len(params) && params[i+1] == "5" {
					i += 2
				} else if i+1 < len(params) && params[i+1] == "2" {
					i += 4
				}
			case n == 7:
				reverse = true
			case (n >= 40 && n <= 47) || (n >= 100 && n <= 107):
				background = true
			}
		}
	}
	return reverse, background
}

// profileSearchView renders Search with hits at 80x24 for the profile.
//
// @created-by T017
func profileSearchView(t *testing.T, p colorprofile.Profile) string {
	t.Helper()
	m := sc0SearchModel(t)
	m, _ = send(m, tea.ColorProfileMsg{Profile: p})
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return normalizeNewlines(viewText(m))
}

// sc0SearchModel builds the Search screen with hits, reusing the frame screens.
//
// @created-by T017
func sc0SearchModel(t *testing.T) Model {
	t.Helper()
	return frameScreens()[0].build(t)
}

// TestViewColorProfiles checks the color codes of Search at 80x24 for the four
// color profiles, and that every line has the window width in all of them.
//
// @created-by T017
// @spec FR-002 FR-003 FR-004
func TestViewColorProfiles(t *testing.T) {
	cases := []struct {
		name    string
		profile colorprofile.Profile
		check   func(t *testing.T, view string)
	}{
		{"TrueColor", colorprofile.TrueColor, func(t *testing.T, view string) {
			for _, code := range []string{"38;2;59;65;80", "48;2;38;48;74"} {
				if !strings.Contains(view, code) {
					t.Errorf("view has no %s", code)
				}
			}
			// An unselected list row is in the fg color, not the terminal default.
			found := false
			for _, line := range strings.Split(view, "\n") {
				if strings.Contains(line, "Card 02") {
					found = strings.Contains(line, "38;2;213;216;223")
				}
			}
			if !found {
				t.Error("unselected row has no fg 38;2;213;216;223")
			}
		}},
		{"ANSI256", colorprofile.ANSI256, func(t *testing.T, view string) {
			for _, code := range []string{"38;5;238", "48;5;236"} {
				if !strings.Contains(view, code) {
					t.Errorf("view has no %s", code)
				}
			}
		}},
		{"ANSI", colorprofile.ANSI, func(t *testing.T, view string) {
			rows := selectedRowLines(view)
			if len(rows) != 1 {
				t.Fatalf("want one selected row, got %d", len(rows))
			}
			reverse, background := sgrFlags(rows[0])
			if !reverse {
				t.Errorf("selected row has no reverse video: %q", rows[0])
			}
			if background {
				t.Errorf("selected row has a background code: %q", rows[0])
			}
			// The marker is accent (bright blue 94) without reverse video; the
			// rest of the row after it keeps reverse video.
			before, after, _ := strings.Cut(rows[0], "▌")
			idx := strings.LastIndex(before, "\x1b[")
			if idx < 0 {
				t.Fatalf("no SGR before the marker: %q", rows[0])
			}
			marker := before[idx:]
			if rev, _ := sgrFlags(marker); rev {
				t.Errorf("marker has reverse video: %q", marker)
			}
			if marker != "\x1b[94m" {
				t.Errorf("marker SGR = %q, want accent \\x1b[94m", marker)
			}
			if rev, _ := sgrFlags(after); !rev {
				t.Errorf("row after the marker has no reverse video: %q", after)
			}
			// The active tab keeps its accent background on ANSI by design
			// (tabActive), so the tab line is excluded from the check.
			for _, line := range strings.Split(view, "\n") {
				if strings.Contains(ansi.Strip(line), " 1 Search ") {
					continue
				}
				if _, bg := sgrFlags(line); bg {
					t.Errorf("ANSI line has a background code: %q", line)
				}
			}
		}},
		{"NoTTY", colorprofile.NoTTY, func(t *testing.T, view string) {
			if strings.Contains(view, "\x1b") {
				t.Errorf("NoTTY view has an escape code:\n%q", view)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := profileSearchView(t, tc.profile)
			tc.check(t, view)
			for i, line := range strings.Split(strings.TrimRight(view, "\n"), "\n") {
				if w := ansi.StringWidth(line); w != 80 {
					t.Errorf("line %d width = %d, want 80: %q", i, w, line)
				}
			}
		})
	}
}
