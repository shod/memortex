package obsidian

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"github.com/shod/memortex/internal/store"
)

// NoteKind tells which kind of note a Note is.
//
// @created-by T010
// @spec FR-003
type NoteKind string

// Note kinds.
//
// @created-by T010
// @spec FR-003
const (
	KindCard    NoteKind = "card"
	KindEntity  NoteKind = "entity"
	KindProject NoteKind = "project"
)

// Note is one rendered Markdown file, in memory.
//
// @created-by T010
// @spec FR-003
type Note struct {
	Kind     NoteKind
	Key      string // card:<id>, entity:<id> or project:<id>
	RelPath  string // slash path relative to the export folder
	LinkName string // file name without .md; the [[...]] target
	Body     []byte // full file content, LF line ends
	Hash     string // hex SHA-256 of Body
	BadAtoms bool   // the atom JSON of the card did not parse
}

// ExportCardView is a card with the data the renderer needs. All text
// fields are already redacted by the caller.
//
// @created-by T010
// @spec FR-003
type ExportCardView struct {
	Card        store.Card
	ProjectSlug string // empty when the card has no project
	ProjectName string // empty when the card has no project
	Source      store.SourceRef

	// ProjectLink is the final note name of the project note; the card
	// links to it. Empty means no project line is written.
	ProjectLink string
	// Related holds every link of the card in both directions. The renderer
	// sorts it by relation, then by title.
	Related []RelatedLink
	// Entities holds the entities of the card, in the order to write.
	Entities []EntityLink
	// SyncLinks holds the manual outgoing links of the card, as "<relation>
	// <target uid>@<target origin>" parts. Only the sync mode writes them.
	//
	// @created-by T018
	SyncLinks []SyncLink
}

// SyncLink is one manual outgoing link of a card, for the sync mode.
//
// @created-by T018
// @spec FR-006
// @spec FR-012
type SyncLink struct {
	Relation     string
	TargetUID    string
	TargetOrigin string
}

// RenderOptions switches the renderer to the sync mode.
//
// @created-by T018
// @spec FR-006
type RenderOptions struct {
	// Sync adds the machine fields of the sync folder to a card note and
	// names the file after the card uid.
	Sync bool
}

// RelatedLink is one row of the Related section. LinkName is the final note
// name of the other card.
//
// @created-by T014
// @spec FR-005
type RelatedLink struct {
	LinkName string
	Title    string
	Relation string
	Incoming bool // the other card points to this card
}

// EntityLink is one entity of a card. LinkName is the final note name from
// the name table of the run.
//
// @created-by T014
// @spec FR-005
type EntityLink struct {
	LinkName string
	Display  string
	// Kind is the entity kind; the sync mode writes "kind:display name".
	//
	// @created-by T018
	Kind string
}

// EntityView is an entity with the data the renderer needs. LinkName is the
// final note name from the name table of the run.
//
// @created-by T014
// @spec FR-003
type EntityView struct {
	ID       int64
	Kind     string
	Display  string
	LinkName string
}

// ProjectView is a project with the data the renderer needs. LinkName is the
// final note name; it is unique among projects, because project names are not
// unique in the database.
//
// @created-by T014
// @spec FR-003
type ProjectView struct {
	ID        int64
	Slug      string
	Name      string
	Namespace string
	LinkName  string
}

// linkText makes text safe for the display part of a [[target|display]] link:
// the characters | [ ] become spaces and all white space is collapsed.
//
// @created-by T015
// @spec FR-005
func linkText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '|' || r == '[' || r == ']' {
			return ' '
		}
		return r
	}, s)
	return oneLine(s)
}

// wikiLink returns "[[target|display]]".
//
// @created-by T015
// @spec FR-005
func wikiLink(target, display string) string {
	return "[[" + target + "|" + linkText(display) + "]]"
}

// finish builds the Note of a rendered body.
//
// @created-by T015
func finish(kind NoteKind, key, rel, name string, body []byte) Note {
	sum := sha256.Sum256(body)
	return Note{
		Kind:     kind,
		Key:      key,
		RelPath:  rel,
		LinkName: name,
		Body:     body,
		Hash:     hex.EncodeToString(sum[:]),
	}
}

// RenderEntity renders the note of one entity. It lists no cards.
//
// @created-by T014
// @modified-by T015
// @spec FR-003
func RenderEntity(v EntityView) Note {
	var buf bytes.Buffer
	// Writing to a bytes.Buffer cannot fail.
	_ = WriteFrontmatter(&buf, []Prop{
		Word("shodbrain", "entity"),
		Int("id", v.ID),
		Str("kind", v.Kind),
		Str("name", v.Display),
		List("tags", []string{"shodbrain/entity/" + v.Kind}),
	})
	buf.WriteString("\n# " + oneLine(v.Display) + "\n\nKind: " + oneLine(v.Kind) + "\n")
	return finish(KindEntity, "entity:"+strconv.FormatInt(v.ID, 10),
		"entities/"+v.LinkName+".md", v.LinkName, buf.Bytes())
}

// RenderProject renders the note of one project.
//
// @created-by T014
// @modified-by T015
// @spec FR-003
func RenderProject(v ProjectView) Note {
	var buf bytes.Buffer
	_ = WriteFrontmatter(&buf, []Prop{
		Word("shodbrain", "project"),
		Int("id", v.ID),
		Str("slug", v.Slug),
		Str("namespace", v.Namespace),
		List("tags", []string{"shodbrain/project"}),
	})
	buf.WriteString("\n# " + oneLine(v.Name) + "\n")
	return finish(KindProject, "project:"+strconv.FormatInt(v.ID, 10),
		"projects/"+v.LinkName+".md", v.LinkName, buf.Bytes())
}

// NameTable holds the final note name of every note of one snapshot. Every
// link of the run uses these names (FR-009).
//
// @created-by T015
// @spec FR-009
type NameTable struct {
	Cards    map[int64]string
	Entities map[int64]string
	Projects map[int64]string
}

// buildNameTable gives every card, entity and project of the snapshot its
// final note name. Entities and projects are claimed in ID order, so the
// lowest ID keeps the plain name and the result does not depend on the
// snapshot order.
//
// @created-by T015
// @spec FR-009
func buildNameTable(snap store.ExportSnapshot) NameTable {
	t := NameTable{
		Cards:    make(map[int64]string, len(snap.Cards)),
		Entities: make(map[int64]string, len(snap.Entities)),
		Projects: make(map[int64]string, len(snap.Projects)),
	}
	for _, c := range snap.Cards {
		t.Cards[c.Card.ID] = CardNoteName(c.Card.Title, c.Card.ID)
	}
	u := NewUniquer()
	ents := append([]store.Entity(nil), snap.Entities...)
	sort.Slice(ents, func(i, j int) bool { return ents[i].ID < ents[j].ID })
	for _, e := range ents {
		t.Entities[e.ID] = u.Claim(e.DisplayName, e.Kind, e.ID)
	}
	projs := append([]store.ExportProject(nil), snap.Projects...)
	sort.Slice(projs, func(i, j int) bool { return projs[i].ID < projs[j].ID })
	for _, p := range projs {
		t.Projects[p.ID] = u.ClaimProject(p.Name, p.ID)
	}
	return t
}

// writeLinkSections writes the Related and Entities sections. A link with an
// empty target name is dropped: its target is not in the snapshot (FR-008).
//
// @created-by T015
// @spec FR-005
// @spec FR-008
func writeLinkSections(buf *bytes.Buffer, v ExportCardView) {
	rel := make([]RelatedLink, 0, len(v.Related))
	for _, r := range v.Related {
		if r.LinkName != "" {
			rel = append(rel, r)
		}
	}
	sort.SliceStable(rel, func(i, j int) bool {
		if rel[i].Relation != rel[j].Relation {
			return rel[i].Relation < rel[j].Relation
		}
		return rel[i].Title < rel[j].Title
	})
	if len(rel) > 0 {
		buf.WriteString("\n## Related\n\n")
		for _, r := range rel {
			line := "- " + wikiLink(r.LinkName, r.Title) + " — " + oneLine(r.Relation)
			if r.Incoming {
				line += " (incoming)"
			}
			buf.WriteString(line + "\n")
		}
	}
	if ents := linkedEntities(v); len(ents) > 0 {
		buf.WriteString("\n## Entities\n\n")
		for _, e := range ents {
			buf.WriteString("- " + wikiLink(e.LinkName, e.Display) + "\n")
		}
	}
}

// linkedEntities returns the entities of the card that have a note name.
//
// @created-by T015
// @spec FR-008
func linkedEntities(v ExportCardView) []EntityLink {
	out := make([]EntityLink, 0, len(v.Entities))
	for _, e := range v.Entities {
		if e.LinkName != "" {
			out = append(out, e)
		}
	}
	return out
}

// entityNames returns the note names of the linked entities, for the
// entities property.
//
// @created-by T015
func entityNames(v ExportCardView) []string {
	out := []string{}
	for _, e := range linkedEntities(v) {
		out = append(out, e.LinkName)
	}
	return out
}

// noProjectFolder is the folder of the cards that have no project.
//
// @created-by T011
// @spec FR-009
const noProjectFolder = "_no-project"

// cardAtom is one atom of the card atom JSON.
//
// @created-by T011
// @modified-by T031
type cardAtom struct {
	Type string `json:"type,omitempty"`
	Text string `json:"text"`
}

// RenderCard renders the note of one card. It never logs card text. With
// RenderOptions{Sync: true} it adds the machine fields of the sync folder and
// names the file after the card uid.
//
// @created-by T010
// @modified-by T011
// @modified-by T015
// @modified-by T018
// @modified-by T025
// @spec FR-003
// @spec FR-006
func RenderCard(v ExportCardView, opts ...RenderOptions) Note {
	sync := len(opts) > 0 && opts[0].Sync
	c := v.Card
	name := CardNoteName(c.Title, c.ID)
	if sync {
		name = c.UID
	}
	folder := noProjectFolder
	if v.ProjectSlug != "" {
		folder = FolderName(v.ProjectSlug)
	}
	rel := "cards/" + folder + "/" + name + ".md"

	body := renderCardBody(v)

	props := []Prop{Word("shodbrain", "card")}
	if sync {
		props = append(props,
			Int("format", 1),
			Str("uid", c.UID),
			Str("origin", c.Origin),
		)
	}
	props = append(props,
		Int("id", c.ID),
		Str("type", c.Type),
	)
	if v.ProjectSlug != "" {
		props = append(props, Str("project", v.ProjectSlug))
		if sync {
			props = append(props, Str("project_name", v.ProjectName))
		}
	}
	props = append(props,
		Str("namespace", c.Namespace),
		Date("occurred", c.OccurredAt),
	)
	if sync {
		props = append(props,
			Str("occurred_at", c.OccurredAt.UTC().Format("2006-01-02T15:04:05.000Z")),
			Int("importance", int64(c.Importance)),
			Bool("pinned", c.Pinned),
			Str("title", c.Title),
			Str("summary", c.Summary),
			Str("keywords_raw", c.Keywords),
			Str("questions_raw", c.Questions),
			Str("atoms_json", c.AtomsJSON),
		)
	} else {
		props = append(props,
			Int("importance", int64(c.Importance)),
			Bool("pinned", c.Pinned),
		)
	}
	props = append(props,
		List("keywords", splitParts(c.Keywords)),
		List("entities", entityNames(v)),
	)
	if sync {
		props = append(props,
			List("entity_refs", entityRefs(v)),
			List("links", syncLinkParts(v)),
		)
	}
	props = append(props, Str("source", v.Source.SourceName))
	if sync {
		sum := sha256.Sum256(body)
		props = append(props, Str("body_sha256", hex.EncodeToString(sum[:])))
	}
	props = append(props, List("tags", []string{"shodbrain/" + c.Type}))

	var buf bytes.Buffer
	// Writing to a bytes.Buffer cannot fail.
	_ = WriteFrontmatter(&buf, props)
	buf.Write(body)

	all := buf.Bytes()
	sum := sha256.Sum256(all)
	_, ok := parseAtoms(c.AtomsJSON)
	return Note{
		Kind:     KindCard,
		Key:      "card:" + strconv.FormatInt(c.ID, 10),
		RelPath:  rel,
		LinkName: name,
		Body:     all,
		Hash:     hex.EncodeToString(sum[:]),
		BadAtoms: !ok,
	}
}

// renderCardBody renders everything after the frontmatter of a card note. It
// is the same in the plain and the sync mode.
//
// @created-by T025
// @spec FR-006
func renderCardBody(v ExportCardView) []byte {
	c := v.Card
	var buf bytes.Buffer
	buf.WriteString("\n# " + oneLine(c.Title) + "\n\n")
	if v.ProjectLink != "" {
		buf.WriteString("Project: " + wikiLink(v.ProjectLink, v.ProjectName) + "\n\n")
	}
	buf.WriteString(lf(strings.TrimSpace(c.Summary)) + "\n")

	if qs := splitParts(c.Questions); len(qs) > 0 {
		buf.WriteString("\n## Questions\n\n")
		for _, q := range qs {
			buf.WriteString("- " + q + "\n")
		}
	}

	atoms, _ := parseAtoms(c.AtomsJSON)
	if len(atoms) > 0 {
		buf.WriteString("\n## Atoms\n\n")
		for _, a := range atoms {
			text := oneLine(a.Text)
			if a.Type == "command" {
				text = codeSpan(text)
			}
			buf.WriteString("- **" + oneLine(a.Type) + "**: " + text + "\n")
		}
	}

	writeLinkSections(&buf, v)

	buf.WriteString("\n## Source\n\n")
	writeSourceLines(&buf, v.Source)
	return buf.Bytes()
}

// entityRefs returns "kind:display name" for every entity of the card. The
// import uses them to find or make the entities on another instance.
//
// @created-by T025
// @spec FR-006
func entityRefs(v ExportCardView) []string {
	out := []string{}
	for _, e := range v.Entities {
		out = append(out, e.Kind+":"+e.Display)
	}
	return out
}

// syncLinkParts returns the manual outgoing links as "<relation> <uid>@<origin>".
//
// @created-by T025
// @spec FR-012
func syncLinkParts(v ExportCardView) []string {
	out := []string{}
	for _, l := range v.SyncLinks {
		out = append(out, l.Relation+" "+l.TargetUID+"@"+l.TargetOrigin)
	}
	return out
}

// writeSourceLines writes the Source section rows; empty values are left out.
//
// @created-by T011
func writeSourceLines(buf *bytes.Buffer, s store.SourceRef) {
	if s.SourceName != "" {
		buf.WriteString("- Source: " + oneLine(s.SourceName) + "\n")
	}
	if s.RecordID != "" {
		kind := s.RecordKind
		if kind == "" {
			kind = "record"
		}
		buf.WriteString("- Record: " + oneLine(kind) + " " + codeSpan(oneLine(s.RecordID)) + "\n")
	}
	if s.RecordTitle != "" {
		buf.WriteString("- Title: " + oneLine(s.RecordTitle) + "\n")
	}
	if s.Location != "" {
		buf.WriteString("- Location: " + codeSpan(oneLine(s.Location)) + "\n")
	}
}

// parseAtoms reads the atom JSON. The bool is false when the JSON is broken.
// Atoms with empty text are dropped.
//
// @created-by T011
func parseAtoms(raw string) ([]cardAtom, bool) {
	if strings.TrimSpace(raw) == "" {
		return nil, true
	}
	var all []cardAtom
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		return nil, false
	}
	out := all[:0]
	for _, a := range all {
		if strings.TrimSpace(a.Text) != "" {
			out = append(out, a)
		}
	}
	return out, true
}

// splitParts splits s on commas and new lines, trims each part and drops
// the empty ones.
//
// @created-by T011
func splitParts(s string) []string {
	s = strings.ReplaceAll(lf(s), "\n", ",")
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// lf converts CRLF and CR line ends to LF.
//
// @created-by T011
func lf(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// oneLine joins all lines of s into one line with single spaces.
//
// @created-by T011
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// codeSpan wraps s in a Markdown code span. The fence is longer than any
// backtick run in s, and padded with a space when s starts or ends with a
// backtick.
//
// @created-by T011
func codeSpan(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	pre, post := "", ""
	if strings.HasPrefix(s, "`") {
		pre = " "
	}
	if strings.HasSuffix(s, "`") {
		post = " "
	}
	return fence + pre + s + post + fence
}
