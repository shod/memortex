package bundle

import (
	"maps"
	"slices"
)

// Layer names the place that gave a card type, a profile or a rule: `builtin`,
// `pack:<id>` or `bundle`.
//
// @created-by T017
type Layer string

// The layers that do not carry an id.
//
// @created-by T017
const (
	LayerBuiltin Layer = "builtin"
	LayerBundle  Layer = "bundle"
)

// ProfileState tells whether a profile can be used.
//
// @created-by T017
type ProfileState string

// The states of a Profile.
//
// @created-by T017
const (
	ProfileActive   ProfileState = "active"
	ProfileDisabled ProfileState = "disabled"
)

// DefaultProfileID is the id of the built-in profile. It is reserved for the
// builtin layer.
//
// @created-by T017
const DefaultProfileID = "default"

// SourceMarkdown is the only rule source kind, and the default one.
//
// @created-by T017
const SourceMarkdown = "markdown"

// CardType is a card type that a layer declares.
//
// @created-by T017
type CardType struct {
	ID          string
	Description string
	Layer       Layer
	File        string
	Line        int
}

// Profile is a card prompt profile.
//
// @created-by T017
type Profile struct {
	ID           string
	Version      int
	Title        string
	Instructions string
	CardTypes    []string
	ContentHash  string
	Layer        Layer
	State        ProfileState
	// File is the bundle-relative path of the profile file, as problems give it. The
	// file name can differ from the id.
	//
	// @created-by REVIEW-FIX-032
	File string
	// VersionLine and VersionColumn are the position of the profile_version value in File.
	//
	// @created-by REVIEW-FIX-032
	VersionLine, VersionColumn int
}

// Rule maps a path glob to a profile.
//
// @created-by T017
type Rule struct {
	Source  string
	Glob    string
	Profile string
	Layer   Layer
	File    string
	Line    int
	// Column is the column of the rule entry in File.
	//
	// @created-by T042
	Column int
}

// Catalog is the resolved result of all layers.
//
// @created-by T017
type Catalog struct {
	Types    map[string]CardType
	Profiles map[string]Profile
	Rules    []Rule
	Problems []Problem
	Packs    []string
}

// builtinTypes lists the built-in card types in schema order.
//
// @created-by T020
var builtinTypes = []CardType{
	{ID: "note", Description: "A fact, a summary or a piece of knowledge."},
	{ID: "decision", Description: "A decision with its reason."},
	{ID: "task", Description: "Work to do or work that was done."},
	{ID: "error_fix", Description: "An error and the fix for it."},
	{ID: "howto", Description: "A procedure that gives a result."},
	{ID: "person", Description: "A person and their role or context."},
	{ID: "idea", Description: "An idea or a proposal that is not decided."},
	{ID: "run", Description: "One run of a command, a job or an agent."},
}

// reservedTypeIDs lists the card type ids that a custom type may not use. The
// system writes these cards itself. They are not built-in types, so a profile
// cannot allow them. LoadCatalog adds the derived card types that the enabled
// modules register; the host passes them in.
//
// @created-by T053
// @spec FR-020
var reservedTypeIDs = []string{"case"}

// LoadCatalog reads the profiles, card types and rules of the bundle folder at
// root. An empty root gives the built-in catalog only. A problem in a file
// disables that file or item and never stops the load. A custom card type whose
// id is "case" or one of the derivedTypes (the derived card types that the
// enabled modules register) is refused with a problem.
//
// @created-by T017
// @modified-by T020
// @modified-by T037
// @modified-by T053
// @modified-by T062
// @spec FR-001
// @spec FR-020
func LoadCatalog(root string, derivedTypes ...string) *Catalog {
	c := &Catalog{
		Types:    make(map[string]CardType, len(builtinTypes)),
		Profiles: map[string]Profile{},
	}
	builtinIDs := make([]string, 0, len(builtinTypes))
	for _, t := range builtinTypes {
		t.Layer = LayerBuiltin
		c.Types[t.ID] = t
		builtinIDs = append(builtinIDs, t.ID)
	}
	c.Profiles[DefaultProfileID] = Profile{
		ID:          DefaultProfileID,
		Version:     1,
		Title:       "Default",
		CardTypes:   builtinIDs,
		ContentHash: contentHash("Default", "", builtinIDs),
		Layer:       LayerBuiltin,
		State:       ProfileActive,
	}
	if root == "" {
		return c
	}

	// Layers go from the lowest to the highest. A later item with the same id
	// replaces the earlier one as a whole.
	packs, packProblems := readPacks(root)
	c.Problems = append(c.Problems, packProblems...)
	layers := make([]layerData, 0, len(packs)+1)
	for _, p := range packs {
		c.Packs = append(c.Packs, p.ID)
		layers = append(layers, loadLayer(root, packsDir+"/"+p.ID+"/", Layer("pack:"+p.ID)))
	}
	layers = append(layers, loadLayer(root, "", LayerBundle))
	decls := map[string]profileDecl{}
	for _, ld := range layers {
		c.Problems = append(c.Problems, ld.problems...)
		for _, t := range ld.types {
			if slices.Contains(reservedTypeIDs, t.ID) || slices.Contains(derivedTypes, t.ID) {
				c.Problems = append(c.Problems, Problem{
					File: t.File, Line: t.Line, Column: 1,
					Message: "card type id " + quote(t.ID) + " is reserved",
				})
				continue
			}
			c.Types[t.ID] = t
		}
		for _, d := range ld.profiles {
			decls[d.ID] = d
		}
	}
	// Rules of the highest layer come first; the file order stays inside a layer.
	for _, ld := range slices.Backward(layers) {
		c.Rules = append(c.Rules, ld.rules...)
	}

	for _, id := range slices.Sorted(maps.Keys(decls)) {
		d := decls[id]
		c.Profiles[id] = d.Profile
		c.checkProfile(d)
	}
	for _, r := range c.Rules {
		if p, ok := c.Profiles[r.Profile]; !ok || p.State != ProfileActive {
			c.Problems = append(c.Problems, Problem{
				File: r.File, Line: r.Line, Column: r.Column,
				Message: "rule profile " + quote(r.Profile) + " is not active",
			})
		}
	}
	return c
}

// checkProfile disables a profile whose card type list is empty or names a type
// that no layer declares. Each failure is a problem.
//
// @created-by T020
// @modified-by T028
// @spec FR-021
func (c *Catalog) checkProfile(d profileDecl) {
	fail := func(msg string, line, col int) {
		c.Problems = append(c.Problems, Problem{File: d.File, Line: line, Column: col, Message: msg})
		d.State = ProfileDisabled
		c.Profiles[d.ID] = d.Profile
	}
	if len(d.CardTypes) == 0 {
		fail("card_types must not be empty", d.TypesLine, d.TypesCol)
		return
	}
	for i, id := range d.CardTypes {
		if _, ok := c.Types[id]; ok {
			continue
		}
		line, col := d.TypesLine, d.TypesCol
		if i < len(d.Entries) {
			line, col = d.Entries[i].Line, d.Entries[i].Col
		}
		fail("card type "+quote(id)+" is not declared", line, col)
	}
}

// Resolve returns the profile of the first rule that matches the path and has
// an active profile, with true. When no rule matches, it returns the built-in
// default profile and false.
//
// @created-by T017
// @modified-by T020
// @spec FR-008
func (c *Catalog) Resolve(path string) (Profile, bool) {
	for _, r := range c.Rules {
		if r.Source != SourceMarkdown || !Match(r.Glob, path) {
			continue
		}
		if p, ok := c.Profiles[r.Profile]; ok && p.State == ProfileActive {
			return p, true
		}
	}
	return c.Profiles[DefaultProfileID], false
}
