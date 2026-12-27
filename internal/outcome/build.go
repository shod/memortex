package outcome

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/shod/memortex/internal/store"
)

const (
	// maxTitleRunes is the longest card and item title.
	maxTitleRunes = 120
	// outcomeImportance is the importance of every card that an agent records (R6).
	outcomeImportance = 4
)

// atom is one entry of atoms_json, in the carder format.
type atom struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// withPart joins a text and an optional part: "text label part", or just "text".
func withPart(text, label, part string) string {
	if part == "" {
		return text
	}
	return text + " " + label + " " + part
}

// titleOf returns the first line of s, cut to 120 runes.
func titleOf(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > maxTitleRunes {
		line = string(r[:maxTitleRunes])
	}
	return line
}

// tagEntities returns the topic entities of the tags: `key:value` gives `value`,
// a tag without a colon gives the tag. Empty names and duplicates are dropped.
func tagEntities(tags []string) []store.EntityInput {
	var out []store.EntityInput
	seen := map[string]bool{}
	for _, tag := range tags {
		name := strings.TrimSpace(tag)
		if _, v, ok := strings.Cut(name, ":"); ok {
			name = strings.TrimSpace(v)
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, store.EntityInput{Kind: "topic", Name: name})
	}
	return out
}

// newCard makes a card of an outcome from its atoms.
func newCard(seq int, typ, title, summary, keywords string, atoms []atom, at time.Time) store.CardInput {
	lines := make([]string, len(atoms))
	for i, a := range atoms {
		lines[i] = a.Type + ": " + a.Text
	}
	if atoms == nil {
		atoms = []atom{}
	}
	atomsJSON, err := json.Marshal(atoms)
	if err != nil { // a slice of two strings never fails to encode
		atomsJSON = []byte("[]")
	}
	return store.CardInput{Card: store.Card{
		Seq:        seq,
		Type:       typ,
		Title:      title,
		Summary:    summary,
		Keywords:   keywords,
		AtomsJSON:  string(atomsJSON),
		AtomsText:  strings.Join(lines, "\n"),
		Importance: outcomeImportance,
		OccurredAt: at,
	}}
}

// Build turns a masked outcome into the item, cards and entities to store.
// Cards[0] is the outcome card; each decision gives one more card. Entities[i]
// belongs to Cards[i]. No LLM is used.
//
// @created-by T030
// @modified-by T039
// @spec FR-043, FR-045
func Build(in Input, at time.Time) store.OutcomeRecord {
	title := titleOf(in.Summary)
	keywords := strings.Join(in.Tags, ", ")
	entities := tagEntities(in.Tags)

	rejected := make([]atom, len(in.Rejected))
	for i, r := range in.Rejected {
		rejected[i] = atom{Type: "rejected", Text: withPart(r.Option, "Reason:", r.Reason)}
	}

	var outAtoms []atom
	for _, p := range in.Problems {
		outAtoms = append(outAtoms, atom{Type: "problem", Text: withPart(p.Problem, "Fix:", p.Fix)})
	}
	outAtoms = append(outAtoms, rejected...)

	cards := []store.CardInput{newCard(0, "outcome", title, in.Summary, keywords, outAtoms, at)}
	ents := [][]store.EntityInput{entities}
	for i, d := range in.Decisions {
		atoms := []atom{{Type: "decision", Text: d.Text}}
		if d.Reason != "" {
			atoms = append(atoms, atom{Type: "reason", Text: d.Reason})
		}
		atoms = append(atoms, rejected...)
		cards = append(cards, newCard(i+1, "decision", titleOf(d.Text),
			withPart(d.Text, "Reason:", d.Reason), keywords, atoms, at))
		ents = append(ents, entities)
	}

	meta, err := json.Marshal(struct {
		Tags      []string `json:"tags"`
		Decisions int      `json:"decisions"`
		Rejected  int      `json:"rejected"`
		Problems  int      `json:"problems"`
	}{append([]string{}, in.Tags...), len(in.Decisions), len(in.Rejected), len(in.Problems)})
	if err != nil { // plain strings and numbers never fail to encode
		meta = []byte("{}")
	}

	return store.OutcomeRecord{
		Project: in.Project,
		Item: store.Item{
			ExternalID: "outcome:" + Hash(in),
			Kind:       "outcome",
			Title:      title,
			MetaJSON:   string(meta),
			OccurredAt: at,
		},
		Cards:    cards,
		Entities: ents,
	}
}
