package panel

import "html/template"

// CardTypeStyle is the view value returned by the template function
// cardType: the CSS class, the displayed name and the SVG glyph of a
// card type.
//
// @created-by T006
// @spec FR-023
type CardTypeStyle struct {
	Class string
	Name  string
	Glyph template.HTML
}

// cardGlyphs holds the glyph of each known card type: the 10x10 inline SVG of
// docs/design/panel-visual.md ("Card types"), shapes in currentColor. Each
// value is one constant string, so template.HTML never wraps collected text.
//
// @created-by T010
// @spec FR-023
var cardGlyphs = map[string]template.HTML{
	"note":      template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><circle cx="5" cy="5" r="3.4" fill="none" stroke="currentColor" stroke-width="1.5"/></svg>`),
	"decision":  template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><path d="M5 .4 9.6 5 5 9.6 .4 5Z" fill="currentColor"/></svg>`),
	"error_fix": template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><path d="M5 1 9.6 9H.4Z" fill="currentColor"/></svg>`),
	"task":      template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><rect x="1.6" y="1.6" width="6.8" height="6.8" fill="none" stroke="currentColor" stroke-width="1.5"/></svg>`),
	"howto":     template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><path d="M5 1.2 8.8 5 5 8.8 1.2 5Z" fill="none" stroke="currentColor" stroke-width="1.5"/></svg>`),
	"idea":      template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><path d="M5 .3 6.3 3.7 9.7 5 6.3 6.3 5 9.7 3.7 6.3 .3 5 3.7 3.7Z" fill="currentColor"/></svg>`),
	"person":    template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><circle cx="5" cy="5" r="3.8" fill="currentColor"/></svg>`),
	"run":       template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><path d="M2 1 9.4 5 2 9Z" fill="currentColor"/></svg>`),
	"outcome":   template.HTML(`<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10"><path d="M1.2 5.4 4 8.2 8.8 2.2" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/></svg>`),
}

// cardType maps a store card type name to its CardTypeStyle. An unknown type
// gets the class type-unknown, its own name and the note glyph.
//
// @created-by T006
// @modified-by T010
// @spec FR-023
func cardType(name string) CardTypeStyle {
	if g, ok := cardGlyphs[name]; ok {
		return CardTypeStyle{Class: "type-" + name, Name: name, Glyph: g}
	}
	return CardTypeStyle{Class: "type-unknown", Name: name, Glyph: cardGlyphs["note"]}
}
