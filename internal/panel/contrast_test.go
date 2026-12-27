package panel

import (
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/panel/web"
)

// minContrast is the WCAG 2.x AA ratio for normal text (research R11, SC-002).
const minContrast = 4.5

// colorTokens are the 17 custom properties both theme blocks must define.
var colorTokens = []string{
	"--bg", "--side", "--surf", "--raised", "--line", "--text", "--muted", "--faint",
	"--accent", "--accent-hover", "--on-accent", "--ok", "--warn", "--fail",
	"--warn-bg", "--warn-line", "--input",
}

// textTokens must reach minContrast on every surface token.
var textTokens = []string{"--text", "--muted", "--faint", "--accent", "--ok", "--warn", "--fail"}

// surfaceTokens are the backgrounds the text tokens sit on.
var surfaceTokens = []string{"--bg", "--surf", "--raised"}

// typeNames are the nine card types; each has a `.type-<name>` color rule.
var typeNames = []string{
	"note", "decision", "error_fix", "task", "howto", "idea", "person", "run", "outcome",
}

var (
	cssComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssTokenDef = regexp.MustCompile(`(--[a-z-]+)\s*:\s*([^;}]+)`)
	cssColorDef = regexp.MustCompile(`(?:^|[;{\s])color\s*:\s*([^;}]+)`)
)

// blockAfter returns the text inside the braces that follow the first
// occurrence of header in css, with nested braces balanced.
func blockAfter(css, header string) (string, bool) {
	at := strings.Index(css, header)
	if at < 0 {
		return "", false
	}
	open := strings.Index(css[at:], "{")
	if open < 0 {
		return "", false
	}
	start := at + open + 1
	depth := 1
	for i := start; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return css[start:i], true
			}
		}
	}
	return "", false
}

// parseHex reads #rgb or #rrggbb into 0..255 channels.
func parseHex(s string) ([3]float64, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return [3]float64{}, false
	}
	h := s[1:]
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 {
		return [3]float64{}, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return [3]float64{}, false
	}
	return [3]float64{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}, true
}

// luminance is the WCAG 2.x relative luminance of an sRGB color.
func luminance(c [3]float64) float64 {
	var lin [3]float64
	for i, ch := range c {
		v := ch / 255
		if v <= 0.03928 {
			lin[i] = v / 12.92
		} else {
			lin[i] = math.Pow((v+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*lin[0] + 0.7152*lin[1] + 0.0722*lin[2]
}

// contrastRatio is the WCAG 2.x contrast ratio of two colors.
func contrastRatio(a, b [3]float64) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// parseTokens reads the custom property definitions of one block.
func parseTokens(block string) map[string]string {
	out := map[string]string{}
	for _, m := range cssTokenDef.FindAllStringSubmatch(block, -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	return out
}

// typeColors reads the color of every `.type-<name>` rule inside css.
func typeColors(css string) map[string]string {
	out := map[string]string{}
	for _, name := range typeNames {
		block, ok := blockAfter(css, ".type-"+name+" ")
		if !ok {
			block, ok = blockAfter(css, ".type-"+name+"{")
		}
		if !ok {
			continue
		}
		if m := cssColorDef.FindStringSubmatch(block); m != nil {
			out[name] = strings.TrimSpace(m[1])
		}
	}
	return out
}

// TestPanelCSSHiddenNotice checks that the hidden status banner stays hidden.
// `.notice` sets `display: flex`, which overrides the browser default for the
// `hidden` attribute, so panel.css needs its own `.notice[hidden]` rule.
func TestPanelCSSHiddenNotice(t *testing.T) {
	data, err := fs.ReadFile(web.Files, "static/panel.css")
	if err != nil {
		t.Fatalf("read static/panel.css: %v", err)
	}
	css := cssComment.ReplaceAllString(string(data), "")
	rule := regexp.MustCompile(`\.notice\[hidden\]\s*\{[^}]*display\s*:\s*none`)
	if !rule.MatchString(css) {
		t.Error("panel.css has no `.notice[hidden] { display: none }` rule; the empty status banner would show")
	}
}

// TestPanelCSSContrast checks the color tokens and the card type colors of
// panel.css against WCAG AA in the light and the dark theme (research R11,
// SC-002). It reads the embedded file, so it checks what the panel serves.
func TestPanelCSSContrast(t *testing.T) {
	data, err := fs.ReadFile(web.Files, "static/panel.css")
	if err != nil {
		t.Fatalf("read static/panel.css: %v", err)
	}
	css := cssComment.ReplaceAllString(string(data), "")

	darkHeader := "@media (prefers-color-scheme: dark)"
	darkBlock, hasDark := blockAfter(css, darkHeader)
	if !hasDark {
		t.Errorf("panel.css has no %q block", darkHeader)
	}
	// The light rules are everything outside the dark media block.
	lightCSS := css
	if hasDark {
		lightCSS = strings.Replace(css, darkHeader+" {"+darkBlock+"}", "", 1)
		lightCSS = strings.Replace(lightCSS, darkHeader+"{"+darkBlock+"}", "", 1)
	}

	themes := []struct {
		name   string
		css    string
		tokens map[string]string
	}{}
	lightRoot, hasLightRoot := blockAfter(lightCSS, ":root")
	if !hasLightRoot {
		t.Errorf("panel.css has no light :root block")
	}
	darkRoot, hasDarkRoot := blockAfter(darkBlock, ":root")
	if hasDark && !hasDarkRoot {
		t.Errorf("the dark media block has no :root block")
	}
	themes = append(themes,
		struct {
			name   string
			css    string
			tokens map[string]string
		}{"light", lightCSS, parseTokens(lightRoot)},
		struct {
			name   string
			css    string
			tokens map[string]string
		}{"dark", darkBlock, parseTokens(darkRoot)},
	)

	for _, th := range themes {
		t.Run(th.name, func(t *testing.T) {
			colors := map[string][3]float64{}
			for _, tok := range colorTokens {
				val, ok := th.tokens[tok]
				if !ok {
					t.Errorf("%s theme does not define %s", th.name, tok)
					continue
				}
				rgb, ok := parseHex(val)
				if !ok {
					t.Errorf("%s theme: %s = %q is not #rgb or #rrggbb", th.name, tok, val)
					continue
				}
				colors[tok] = rgb
			}

			check := func(fg, bg [3]float64, label string) {
				if r := contrastRatio(fg, bg); r < minContrast {
					t.Errorf("%s theme: %s contrast %.2f, want >= %.1f", th.name, label, r, minContrast)
				}
			}
			for _, tt := range textTokens {
				for _, st := range surfaceTokens {
					fg, okF := colors[tt]
					bg, okB := colors[st]
					if okF && okB {
						check(fg, bg, tt+" on "+st)
					}
				}
			}
			if fg, ok := colors["--on-accent"]; ok {
				if bg, ok := colors["--accent"]; ok {
					check(fg, bg, "--on-accent on --accent")
				}
			}

			surf, hasSurf := colors["--surf"]
			tc := typeColors(th.css)
			for _, name := range typeNames {
				val, ok := tc[name]
				if !ok {
					t.Errorf("%s theme has no color rule for .type-%s", th.name, name)
					continue
				}
				rgb, ok := parseHex(val)
				if !ok {
					t.Errorf("%s theme: .type-%s color %q is not #rgb or #rrggbb", th.name, name, val)
					continue
				}
				if hasSurf {
					check(rgb, surf, ".type-"+name+" on --surf")
				}
			}
		})
	}
}
