package panel

import (
	"strings"
	"testing"
)

// @created-by T006
// @spec FR-023

// glyphOf wraps a design shape in the 10x10 inline SVG of the design
// (docs/design/panel-visual.md, "Card types"). The shape uses currentColor.
func glyphOf(shape string) string {
	return `<svg aria-hidden="true" width="10" height="10" viewBox="0 0 10 10">` + shape + `</svg>`
}

var (
	noteShape = `<circle cx="5" cy="5" r="3.4" fill="none" stroke="currentColor" stroke-width="1.5"/>`
	cardGlyph = map[string]string{
		"note":      glyphOf(noteShape),
		"decision":  glyphOf(`<path d="M5 .4 9.6 5 5 9.6 .4 5Z" fill="currentColor"/>`),
		"error_fix": glyphOf(`<path d="M5 1 9.6 9H.4Z" fill="currentColor"/>`),
		"task": glyphOf(`<rect x="1.6" y="1.6" width="6.8" height="6.8" fill="none" ` +
			`stroke="currentColor" stroke-width="1.5"/>`),
		"howto": glyphOf(`<path d="M5 1.2 8.8 5 5 8.8 1.2 5Z" fill="none" stroke="currentColor" stroke-width="1.5"/>`),
		"idea": glyphOf(`<path d="M5 .3 6.3 3.7 9.7 5 6.3 6.3 5 9.7 3.7 6.3 .3 5 3.7 3.7Z" ` +
			`fill="currentColor"/>`),
		"person":  glyphOf(`<circle cx="5" cy="5" r="3.8" fill="currentColor"/>`),
		"run":     glyphOf(`<path d="M2 1 9.4 5 2 9Z" fill="currentColor"/>`),
		"outcome": glyphOf(`<path d="M1.2 5.4 4 8.2 8.8 2.2" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"/>`),
	}
)

func TestCardType(t *testing.T) {
	known := []string{"note", "decision", "error_fix", "task", "howto", "idea", "person", "run", "outcome"}
	for _, name := range known {
		t.Run(name, func(t *testing.T) {
			got := cardType(name)
			if want := "type-" + name; got.Class != want {
				t.Errorf("cardType(%q).Class = %q, want %q", name, got.Class, want)
			}
			if got.Name != name {
				t.Errorf("cardType(%q).Name = %q, want %q", name, got.Name, name)
			}
			if string(got.Glyph) != cardGlyph[name] {
				t.Errorf("cardType(%q).Glyph = %q, want %q", name, got.Glyph, cardGlyph[name])
			}
		})
	}
}

func TestCardTypeUnknown(t *testing.T) {
	got := cardType("mystery")
	if got.Class != "type-unknown" {
		t.Errorf("Class = %q, want %q", got.Class, "type-unknown")
	}
	if got.Name != "mystery" {
		t.Errorf("Name = %q, want %q", got.Name, "mystery")
	}
	if string(got.Glyph) != cardGlyph["note"] {
		t.Errorf("Glyph = %q, want the note glyph %q", got.Glyph, cardGlyph["note"])
	}
}

// TestCardTypeCustom checks that a custom type id from a card-types file shows
// its own name with the default class and the note glyph.
//
// @created-by T031
// @spec FR-023
func TestCardTypeCustom(t *testing.T) {
	got := cardType("incident")
	if got.Class != "type-unknown" {
		t.Errorf("Class = %q, want %q", got.Class, "type-unknown")
	}
	if got.Name != "incident" {
		t.Errorf("Name = %q, want %q", got.Name, "incident")
	}
	if string(got.Glyph) != cardGlyph["note"] {
		t.Errorf("Glyph = %q, want the note glyph %q", got.Glyph, cardGlyph["note"])
	}
}

func TestCardTypeGlyphShape(t *testing.T) {
	names := []string{
		"note", "decision", "error_fix", "task", "howto", "idea", "person", "run", "outcome", "unknown-type",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			g := string(cardType(name).Glyph)
			for _, part := range []string{`viewBox="0 0 10 10"`, `aria-hidden="true"`} {
				if !strings.Contains(g, part) {
					t.Errorf("glyph of %q lacks %s: %q", name, part, g)
				}
			}
			if strings.Contains(g, "style") {
				t.Errorf("glyph of %q has a style attribute: %q", name, g)
			}
		})
	}
}
